package pianmudb

import (
	"database/sql"
	"fmt"
	"path"
	"strings"
	"time"

	"pianmu-deeplink/internal/pathx"

	_ "modernc.org/sqlite"
)

// DB is a thin accessor for pianmu.db (read items/shares; write deep_links only).
type DB struct {
	db *sql.DB
}

func Open(path string) (*DB, error) {
	dsn := path + "?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db}, nil
}

func (d *DB) Close() error { return d.db.Close() }

// EnsureDeepLinks creates deep_links if missing (same DDL as pianmu).
func (d *DB) EnsureDeepLinks() error {
	_, err := d.db.Exec(`
CREATE TABLE IF NOT EXISTS deep_links (
  path TEXT PRIMARY KEY,
  folder_id TEXT NOT NULL,
  updated_at TEXT NOT NULL
);`)
	return err
}

type Item struct {
	ID     int64
	Path   string
	Title  string
	Rating string
	Poster string
	Source string
}

// ListP0Candidates returns aliyun items with rating>=minRating and non-empty poster.
// Deep-link filtering and share matching happen in the caller (paths may be unnormalized in items).
func (d *DB) ListP0Candidates(minRating float64, limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := d.db.Query(`
SELECT id, path, title, COALESCE(rating,''), COALESCE(poster,''), COALESCE(source,'aliyun')
FROM items
WHERE source = 'aliyun'
  AND poster IS NOT NULL AND TRIM(poster) != ''
  AND CAST(rating AS REAL) >= ?
ORDER BY CAST(rating AS REAL) DESC
LIMIT ?`, minRating, max(limit*5, 2000)) // over-fetch; caller filters deep_links / shares
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Path, &it.Title, &it.Rating, &it.Poster, &it.Source); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (d *DB) LoadShares() ([]pathx.Share, error) {
	rows, err := d.db.Query(`
SELECT mount_path, driver, share_id, COALESCE(share_pwd,''), COALESCE(root_folder_id,'')
FROM shares`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pathx.Share
	for rows.Next() {
		var sh pathx.Share
		if err := rows.Scan(&sh.MountPath, &sh.Driver, &sh.ShareID, &sh.SharePwd, &sh.RootFolderID); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// DeepLinkPaths returns NormalizePath keys that already have a deep link.
func (d *DB) DeepLinkPaths() (map[string]struct{}, error) {
	// Table may not exist yet on fresh DBs.
	var n int
	err := d.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='deep_links'`).Scan(&n)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{})
	if n == 0 {
		return set, nil
	}
	rows, err := d.db.Query(`SELECT path FROM deep_links`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		set[pathx.NormalizePath(p)] = struct{}{}
	}
	return set, rows.Err()
}

// SetDeepLink mirrors pianmu store.SetDeepLink.
func (d *DB) SetDeepLink(itemPath, folderID string) error {
	if err := d.EnsureDeepLinks(); err != nil {
		return err
	}
	p := pathx.NormalizePath(itemPath)
	if p == "" || p == "/" {
		return fmt.Errorf("invalid path")
	}
	folderID = strings.TrimSpace(folderID)
	if strings.EqualFold(folderID, "root") {
		folderID = ""
	}
	if folderID == "" {
		_, err := d.db.Exec(`DELETE FROM deep_links WHERE path = ?`, p)
		return err
	}
	now := time.Now().In(time.Local).Format("2006-01-02 15:04:05")
	_, err := d.db.Exec(`
INSERT INTO deep_links(path, folder_id, updated_at) VALUES(?,?,?)
ON CONFLICT(path) DO UPDATE SET
  folder_id = excluded.folder_id,
  updated_at = excluded.updated_at`, p, folderID, now)
	if err != nil {
		return err
	}
	_ = d.ClearInterest(p)
	return nil
}

// GetItem returns one items row by id.
func (d *DB) GetItem(id int64) (Item, bool, error) {
	if id <= 0 {
		return Item{}, false, nil
	}
	var it Item
	err := d.db.QueryRow(`
SELECT id, path, title, COALESCE(rating,''), COALESCE(poster,''), COALESCE(source,'')
FROM items WHERE id = ?`, id).Scan(&it.ID, &it.Path, &it.Title, &it.Rating, &it.Poster, &it.Source)
	if err == sql.ErrNoRows {
		return Item{}, false, nil
	}
	if err != nil {
		return Item{}, false, err
	}
	return it, true, nil
}

// GetItemByPath looks up by normalized path (exact match on stored path or normalized form).
func (d *DB) GetItemByPath(itemPath string) (Item, bool, error) {
	np := pathx.NormalizePath(itemPath)
	if np == "" || np == "/" {
		return Item{}, false, nil
	}
	var it Item
	err := d.db.QueryRow(`
SELECT id, path, title, COALESCE(rating,''), COALESCE(poster,''), COALESCE(source,'')
FROM items WHERE path = ? LIMIT 1`, np).Scan(&it.ID, &it.Path, &it.Title, &it.Rating, &it.Poster, &it.Source)
	if err == sql.ErrNoRows {
		// items 里可能存了未规范化路径，再扫一遍小范围（按尾段）。
		rows, qerr := d.db.Query(`
SELECT id, path, title, COALESCE(rating,''), COALESCE(poster,''), COALESCE(source,'')
FROM items WHERE path LIKE ? LIMIT 50`, "%"+path.Base(np))
		if qerr != nil {
			return Item{}, false, qerr
		}
		defer rows.Close()
		for rows.Next() {
			var cand Item
			if err := rows.Scan(&cand.ID, &cand.Path, &cand.Title, &cand.Rating, &cand.Poster, &cand.Source); err != nil {
				return Item{}, false, err
			}
			if pathx.NormalizePath(cand.Path) == np {
				return cand, true, nil
			}
		}
		return Item{}, false, rows.Err()
	}
	if err != nil {
		return Item{}, false, err
	}
	return it, true, nil
}

// GetDeepLink returns folder_id if present.
func (d *DB) GetDeepLink(itemPath string) (string, bool, error) {
	p := pathx.NormalizePath(itemPath)
	if p == "" || p == "/" {
		return "", false, nil
	}
	var n int
	err := d.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='deep_links'`).Scan(&n)
	if err != nil {
		return "", false, err
	}
	if n == 0 {
		return "", false, nil
	}
	var id string
	err = d.db.QueryRow(`SELECT folder_id FROM deep_links WHERE path = ?`, p).Scan(&id)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}
