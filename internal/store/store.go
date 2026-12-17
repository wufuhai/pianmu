package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"path"
	"strings"

	_ "modernc.org/sqlite"
)

type Item struct {
	ID       int64
	Category string
	Path     string
	Title    string
	DoubanID string
	Rating   string
	Poster   string
	Source   string
	Year     string
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS items (
  id INTEGER PRIMARY KEY,
  category TEXT NOT NULL,
  path TEXT NOT NULL,
  title TEXT NOT NULL,
  douban_id TEXT,
  rating TEXT,
  poster TEXT,
  source TEXT NOT NULL DEFAULT 'aliyun'
);
CREATE INDEX IF NOT EXISTS idx_items_title ON items(title);
CREATE INDEX IF NOT EXISTS idx_items_path ON items(path);
CREATE INDEX IF NOT EXISTS idx_items_category ON items(category);
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS shares (
  mount_path TEXT PRIMARY KEY,
  driver TEXT NOT NULL,
  share_id TEXT NOT NULL,
  share_pwd TEXT,
  root_folder_id TEXT
);
`)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`ALTER TABLE items ADD COLUMN source TEXT NOT NULL DEFAULT 'aliyun'`)
	_, _ = s.db.Exec(`ALTER TABLE items ADD COLUMN year TEXT`)
	_, _ = s.db.Exec(`ALTER TABLE shares ADD COLUMN root_folder_id TEXT`)
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_items_source ON items(source)`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_items_year ON items(year)`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_items_cat_src ON items(category, source)`); err != nil {
		return err
	}
	_, err = s.db.Exec(`
UPDATE items SET source = '115' WHERE source = 'aliyun' AND (category = '115' OR path LIKE '%115%');
UPDATE items SET source = 'pikpak' WHERE source = 'aliyun' AND (lower(category) = 'pikpak' OR path LIKE '%PikPak%' OR path LIKE '%pikpak%');
UPDATE items SET source = 'quark' WHERE source = 'aliyun' AND (lower(category) = 'quark' OR path LIKE '%夸克%' OR lower(path) LIKE '%quark%');
`)
	if err != nil {
		return err
	}
	if err := s.migrateExcludes(); err != nil {
		return err
	}
	if err := s.migrateHomePicks(); err != nil {
		return err
	}
	if err := s.migrateDeepLinks(); err != nil {
		return err
	}
	if err := s.migrateDeepLinkInterest(); err != nil {
		return err
	}
	return s.migrateUsers()
}

func (s *Store) Meta(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) SetMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta(key, value) VALUES(?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) ReplaceAll(items []Item) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM items`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO items(category, path, title, douban_id, rating, poster, source, year) VALUES(?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		src := it.Source
		if src == "" {
			src = SourceFromIndex("", it.Category, it.Path)
		}
		if _, err := stmt.Exec(it.Category, it.Path, it.Title, it.DoubanID, it.Rating, it.Poster, src, it.Year); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&n)
	return n, err
}

const searchOrder = `ORDER BY CASE WHEN COALESCE(source, 'aliyun') = 'aliyun' THEN 0 ELSE 1 END,
         CASE WHEN CAST(rating AS REAL) BETWEEN 0 AND 10 THEN CAST(rating AS REAL) ELSE 0 END DESC`

// MaxFetch 是单次查询允许拉回的最大条数。
// 放宽是为了支持「整批拉回来按片合并」——索引里同一部片常有十几个版本。
const MaxFetch = 20000

func searchWhere(q string) (string, []any) {
	like := "%" + q + "%"
	return "(title LIKE ? OR path LIKE ?)", []any{like, like}
}

// SearchOpts 是带年份筛选和排序的搜索上下文，Search / SearchPage 的带参数版本。
type SearchOpts struct {
	Q      string
	Year   string
	Sort   string
	Offset int
	Limit  int
}

func (s *Store) searchWhereOpts(o SearchOpts) (string, []any, error) {
	q := strings.TrimSpace(o.Q)
	where, args := searchWhere(q)
	if yw, ya := yearWhere(o.Year); yw != "" {
		where += " AND " + yw
		args = append(args, ya...)
	}
	where, args, err := s.withExclude(where, args)
	return where, args, err
}

// SearchCountWith 返回带年份筛选的命中总数。
func (s *Store) SearchCountWith(o SearchOpts) (int, error) {
	if strings.TrimSpace(o.Q) == "" {
		return 0, nil
	}
	where, args, err := s.searchWhereOpts(o)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE `+where, args...).Scan(&n)
	return n, err
}

// SearchPageWith 按与 Search 相同的规则取一页，但允许按年份筛选和排序。
func (s *Store) SearchPageWith(o SearchOpts) ([]Item, error) {
	if strings.TrimSpace(o.Q) == "" {
		return []Item{}, nil
	}
	limit := o.Limit
	if limit <= 0 || limit > MaxFetch {
		limit = 50
	}
	offset := o.Offset
	if offset < 0 {
		offset = 0
	}
	where, args, err := s.searchWhereOpts(o)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
`+orderBy(o.Sort)+`
LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

func (s *Store) Search(q string, limit int) ([]Item, error) {
	q = strings.TrimSpace(q)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if q == "" {
		return []Item{}, nil
	}
	where, args := searchWhere(q)
	where, args, err := s.withExclude(where, args)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
`+searchOrder+`
LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

// SearchCount 返回搜索命中的总数，用于告诉用户结果是否被截断。
func (s *Store) SearchCount(q string) (int, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return 0, nil
	}
	where, args := searchWhere(q)
	where, args, err := s.withExclude(where, args)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE `+where, args...).Scan(&n)
	return n, err
}

// SearchPage 按与 Search 相同的排序取一页，列表翻页和条目页前后条共用。
func (s *Store) SearchPage(q string, offset, limit int) ([]Item, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []Item{}, nil
	}
	if limit <= 0 || limit > MaxFetch {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where, args := searchWhere(q)
	where, args, err := s.withExclude(where, args)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
`+searchOrder+`
LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

func (s *Store) Get(id int64) (Item, error) {
	var it Item
	err := s.db.QueryRow(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items WHERE id = ?`, id).Scan(&it.ID, &it.Category, &it.Path, &it.Title, &it.DoubanID, &it.Rating, &it.Poster, &it.Source, &it.Year)
	if err != nil {
		return it, fmt.Errorf("get item: %w", err)
	}
	return it, nil
}

// SameTitle 列出同豆瓣 ID 或同名同年的其它条目，详情页用来保留不同来源。
func (s *Store) SameTitle(it Item, limit int) ([]Item, error) {
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	var rows *sql.Rows
	var err error
	if id := strings.TrimSpace(it.DoubanID); id != "" && id != "0" {
		where, args, werr := s.withExclude("id != ? AND douban_id = ?", []any{it.ID, id})
		if werr != nil {
			return nil, werr
		}
		rows, err = s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
`+searchOrder+`
LIMIT ?`, append(args, limit)...)
	} else {
		where, args, werr := s.withExclude("id != ? AND title = ? AND COALESCE(year, '') = ?", []any{it.ID, it.Title, strings.TrimSpace(it.Year)})
		if werr != nil {
			return nil, werr
		}
		rows, err = s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
`+searchOrder+`
LIMIT ?`, append(args, limit)...)
	}
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

type Share struct {
	MountPath    string
	Driver       string
	ShareID      string
	SharePwd     string
	RootFolderID string
	RelPath      string
	URL          string
}

func (s *Store) ReplaceShares(shares []Share) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM shares`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO shares(mount_path, driver, share_id, share_pwd, root_folder_id) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, sh := range shares {
		if sh.ShareID == "" || sh.MountPath == "" {
			continue
		}
		if _, err := stmt.Exec(sh.MountPath, sh.Driver, sh.ShareID, sh.SharePwd, sh.RootFolderID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ShareCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM shares`).Scan(&n)
	return n, err
}

func NormalizePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return pathClean(p)
}

func pathClean(p string) string {
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, part)
	}
	return "/" + strings.Join(out, "/")
}

func (s *Store) ResolveShare(itemPath string) (Share, bool, error) {
	p := NormalizePath(itemPath)
	rows, err := s.db.Query(`SELECT mount_path, driver, share_id, share_pwd, COALESCE(root_folder_id, '') FROM shares`)
	if err != nil {
		return Share{}, false, err
	}
	defer rows.Close()
	var best Share
	bestLen := -1
	for rows.Next() {
		var sh Share
		if err := rows.Scan(&sh.MountPath, &sh.Driver, &sh.ShareID, &sh.SharePwd, &sh.RootFolderID); err != nil {
			return Share{}, false, err
		}
		mp := NormalizePath(sh.MountPath)
		if mp != "/" && !strings.HasPrefix(p, mp+"/") && p != mp {
			continue
		}
		if mp == "/" && p != "/" && !strings.HasPrefix(p, "/") {
			continue
		}
		if len(mp) > bestLen {
			sh.MountPath = mp
			sh.RelPath = RelPath(p, mp)
			sh.URL = ShareDeepURL(sh.Driver, sh.ShareID, sh.RootFolderID, sh.SharePwd)
			best = sh
			bestLen = len(mp)
		}
	}
	if err := rows.Err(); err != nil {
		return Share{}, false, err
	}
	if bestLen < 0 {
		return Share{}, false, nil
	}
	return best, true, nil
}

func RelPath(itemPath, mountPath string) string {
	p := NormalizePath(itemPath)
	mp := NormalizePath(mountPath)
	if mp == "/" {
		return strings.TrimPrefix(p, "/")
	}
	if p == mp {
		return ""
	}
	if strings.HasPrefix(p, mp+"/") {
		return p[len(mp)+1:]
	}
	return strings.TrimPrefix(p, "/")
}

// MediaFileName 若路径末段像视频文件，返回该文件名（用于大目录内 Ctrl+F 定位）。
// 官方分享页只有 /folder/{id}，到不了单文件；平铺几百条时靠文件名搜索。
func MediaFileName(itemPath string) string {
	p := NormalizePath(itemPath)
	base := path.Base(p)
	if base == "." || base == "/" || base == "" {
		return ""
	}
	ext := strings.ToLower(path.Ext(base))
	switch ext {
	case ".mkv", ".mp4", ".avi", ".ts", ".m2ts", ".iso", ".rmvb", ".wmv", ".mov",
		".flv", ".webm", ".m4v", ".mpg", ".mpeg", ".vob", ".strm":
		return base
	default:
		return ""
	}
}

func ShareURL(driver, shareID string) string {
	return ShareDeepURL(driver, shareID, "", "")
}

func ShareDeepURL(driver, shareID, folderID, pwd string) string {
	if shareID == "" {
		return ""
	}
	folderID = strings.TrimSpace(folderID)
	if strings.EqualFold(folderID, "root") {
		folderID = ""
	}
	var out string
	switch {
	case strings.Contains(strings.ToLower(driver), "pikpak"):
		out = "https://mypikpak.com/s/" + shareID
		if folderID != "" {
			out += "/" + folderID
		}
	case strings.Contains(driver, "115"):
		out = "https://115.com/s/" + shareID
	default:
		out = "https://www.alipan.com/s/" + shareID
		if folderID != "" {
			out += "/folder/" + folderID
		}
	}
	if pwd != "" {
		out += "?pwd=" + url.QueryEscape(pwd)
	}
	return out
}
