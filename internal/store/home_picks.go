package store

import (
	"database/sql"
	"fmt"
	"time"
)

const (
	DefaultHomePicksLimit = 24
	metaHomePicksBuiltAt  = "home_picks_built_at"
)

func (s *Store) migrateHomePicks() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS home_picks (
  pos INTEGER PRIMARY KEY,
  item_id INTEGER NOT NULL,
  category TEXT NOT NULL,
  path TEXT NOT NULL,
  title TEXT NOT NULL,
  douban_id TEXT,
  rating TEXT,
  poster TEXT,
  source TEXT NOT NULL DEFAULT 'aliyun',
  year TEXT,
  built_at TEXT NOT NULL
);`)
	return err
}

// NeedsHomePicksRebuild：缓存空或 built_at 不是本地今天。
func NeedsHomePicksRebuild(builtAt string, now time.Time) bool {
	if builtAt == "" {
		return true
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", builtAt, now.Location())
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02 15:04", builtAt, now.Location())
	}
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02", builtAt, now.Location())
	}
	if err != nil {
		return true
	}
	ty, tm, td := t.Date()
	ny, nm, nd := now.Date()
	return ty != ny || tm != nm || td != nd
}

func (s *Store) HomePicksBuiltAt() (string, error) {
	return s.Meta(metaHomePicksBuiltAt)
}

func (s *Store) HomePicksCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM home_picks`).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}

// ListHomePicks 按 pos 读半动态缓存；空表返回 nil。
func (s *Store) ListHomePicks() ([]Item, error) {
	rows, err := s.db.Query(`
SELECT item_id, category, path, title, COALESCE(douban_id, ''), COALESCE(rating, ''),
       COALESCE(poster, ''), COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM home_picks
ORDER BY pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Category, &it.Path, &it.Title, &it.DoubanID, &it.Rating, &it.Poster, &it.Source, &it.Year); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// RebuildHomePicks 用当前 ListPicks + 同名收拢规则重算快照并整表替换。
func (s *Store) RebuildHomePicks(limit int) (int, error) {
	if limit <= 0 {
		limit = DefaultHomePicksLimit
	}
	raw, err := s.ListPicks(200)
	if err != nil {
		return 0, err
	}
	groups := GroupItems(raw)
	picks := make([]Item, 0, limit)
	for _, g := range groups {
		picks = append(picks, g.Primary)
		if len(picks) >= limit {
			break
		}
	}
	builtAt := time.Now().In(time.Local).Format("2006-01-02 15:04:05")
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM home_picks`); err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(`
INSERT INTO home_picks(pos, item_id, category, path, title, douban_id, rating, poster, source, year, built_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	for i, it := range picks {
		if _, err := stmt.Exec(i+1, it.ID, it.Category, it.Path, it.Title, it.DoubanID, it.Rating, it.Poster, it.Source, it.Year, builtAt); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`
INSERT INTO meta(key, value) VALUES(?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, metaHomePicksBuiltAt, builtAt); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(picks), nil
}

// EnsureHomePicks 若今日无快照则重建；返回当前缓存。
func (s *Store) EnsureHomePicks(now time.Time, limit int) ([]Item, error) {
	built, err := s.HomePicksBuiltAt()
	if err != nil {
		return nil, err
	}
	n, err := s.HomePicksCount()
	if err != nil {
		return nil, err
	}
	if n == 0 || NeedsHomePicksRebuild(built, now) {
		if _, err := s.RebuildHomePicks(limit); err != nil {
			return nil, fmt.Errorf("rebuild home picks: %w", err)
		}
	}
	return s.ListHomePicks()
}
