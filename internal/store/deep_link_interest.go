package store

import (
	"database/sql"
	"time"
)

// DeepLinkInterest 记录局域网用户点开过、尚无深链的条目，供旁路扫描器按需补全（避免全库扫）。
type DeepLinkInterest struct {
	Path        string
	ItemID      int64
	Title       string
	Source      string
	Hits        int
	FirstSeenAt string
	LastSeenAt  string
}

func (s *Store) migrateDeepLinkInterest() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS deep_link_interest (
  path TEXT PRIMARY KEY,
  item_id INTEGER,
  title TEXT,
  source TEXT,
  hits INTEGER NOT NULL DEFAULT 1,
  first_seen_at TEXT NOT NULL,
  last_seen_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dli_last ON deep_link_interest(last_seen_at DESC);
`)
	return err
}

// TouchDeepLinkInterest 在条目被打开且尚无深链时记一笔；已有深链则忽略。
func (s *Store) TouchDeepLinkInterest(itemPath string, itemID int64, title, source string) error {
	p := NormalizePath(itemPath)
	if p == "" || p == "/" {
		return nil
	}
	if _, ok, err := s.GetDeepLink(p); err != nil {
		return err
	} else if ok {
		return nil
	}
	now := time.Now().In(time.Local).Format("2006-01-02 15:04:05")
	_, err := s.db.Exec(`
INSERT INTO deep_link_interest(path, item_id, title, source, hits, first_seen_at, last_seen_at)
VALUES(?,?,?,?,1,?,?)
ON CONFLICT(path) DO UPDATE SET
  item_id = COALESCE(excluded.item_id, deep_link_interest.item_id),
  title = CASE WHEN excluded.title != '' THEN excluded.title ELSE deep_link_interest.title END,
  source = CASE WHEN excluded.source != '' THEN excluded.source ELSE deep_link_interest.source END,
  hits = deep_link_interest.hits + 1,
  last_seen_at = excluded.last_seen_at`,
		p, itemID, title, source, now, now)
	return err
}

func (s *Store) ClearDeepLinkInterest(itemPath string) error {
	p := NormalizePath(itemPath)
	if p == "" || p == "/" {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM deep_link_interest WHERE path = ?`, p)
	return err
}

func (s *Store) DeepLinkInterestCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM deep_link_interest`).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}
