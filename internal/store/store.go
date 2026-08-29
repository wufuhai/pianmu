package store

import (
	"database/sql"
	"fmt"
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
  poster TEXT
);
CREATE INDEX IF NOT EXISTS idx_items_title ON items(title);
CREATE INDEX IF NOT EXISTS idx_items_path ON items(path);
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS shares (
  mount_path TEXT PRIMARY KEY,
  driver TEXT NOT NULL,
  share_id TEXT NOT NULL,
  share_pwd TEXT
);
`)
	return err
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
	stmt, err := tx.Prepare(`INSERT INTO items(category, path, title, douban_id, rating, poster) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, it := range items {
		if _, err := stmt.Exec(it.Category, it.Path, it.Title, it.DoubanID, it.Rating, it.Poster); err != nil {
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

func (s *Store) Search(q string, limit int) ([]Item, error) {
	q = strings.TrimSpace(q)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if q == "" {
		return []Item{}, nil
	}
	like := "%" + q + "%"
	rows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster
FROM items
WHERE title LIKE ? OR path LIKE ?
ORDER BY rating DESC
LIMIT ?`, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Category, &it.Path, &it.Title, &it.DoubanID, &it.Rating, &it.Poster); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) Get(id int64) (Item, error) {
	var it Item
	err := s.db.QueryRow(`
SELECT id, category, path, title, douban_id, rating, poster
FROM items WHERE id = ?`, id).Scan(&it.ID, &it.Category, &it.Path, &it.Title, &it.DoubanID, &it.Rating, &it.Poster)
	if err != nil {
		return it, fmt.Errorf("get item: %w", err)
	}
	return it, nil
}

type Share struct {
	MountPath string
	Driver    string
	ShareID   string
	SharePwd  string
	URL       string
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
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO shares(mount_path, driver, share_id, share_pwd) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, sh := range shares {
		if sh.ShareID == "" || sh.MountPath == "" {
			continue
		}
		if _, err := stmt.Exec(sh.MountPath, sh.Driver, sh.ShareID, sh.SharePwd); err != nil {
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
	rows, err := s.db.Query(`SELECT mount_path, driver, share_id, share_pwd FROM shares`)
	if err != nil {
		return Share{}, false, err
	}
	defer rows.Close()
	var best Share
	bestLen := -1
	for rows.Next() {
		var sh Share
		if err := rows.Scan(&sh.MountPath, &sh.Driver, &sh.ShareID, &sh.SharePwd); err != nil {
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
			sh.URL = ShareURL(sh.Driver, sh.ShareID)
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

func ShareURL(driver, shareID string) string {
	if shareID == "" {
		return ""
	}
	switch {
	case strings.Contains(strings.ToLower(driver), "pikpak"):
		return "https://mypikpak.com/s/" + shareID
	case strings.Contains(driver, "115"):
		return "https://115.com/s/" + shareID
	default:
		return "https://www.alipan.com/s/" + shareID
	}
}
