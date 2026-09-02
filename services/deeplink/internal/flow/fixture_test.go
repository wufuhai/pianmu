package flow

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func seedFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
CREATE TABLE items (
  id INTEGER PRIMARY KEY,
  category TEXT NOT NULL,
  path TEXT NOT NULL,
  title TEXT NOT NULL,
  douban_id TEXT,
  rating TEXT,
  poster TEXT,
  source TEXT NOT NULL DEFAULT 'aliyun'
);
CREATE TABLE shares (
  mount_path TEXT PRIMARY KEY,
  driver TEXT NOT NULL,
  share_id TEXT NOT NULL,
  share_pwd TEXT,
  root_folder_id TEXT
);
CREATE TABLE deep_links (
  path TEXT PRIMARY KEY,
  folder_id TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE deep_link_interest (
  path TEXT PRIMARY KEY,
  item_id INTEGER,
  title TEXT,
  source TEXT,
  hits INTEGER NOT NULL DEFAULT 1,
  first_seen_at TEXT NOT NULL,
  last_seen_at TEXT NOT NULL
);
INSERT INTO shares(mount_path, driver, share_id, share_pwd, root_folder_id)
VALUES('/电影', 'AliyundriveShare', 'share1', 'abcd', 'rootfolder');
INSERT INTO items(id, category, path, title, rating, poster, source) VALUES
 (1, 'movie', './电影/中国/活着.mkv', '活着', '9.2', 'https://img.example/p.webp', 'aliyun'),
 (2, 'movie', './电影/低分', '低分', '5.0', 'https://img.example/p.webp', 'aliyun'),
 (3, 'movie', './电影/无海报', '无海报', '9.0', '', 'aliyun'),
 (4, '115', './🏷️115/某部', '某部', '9.9', 'https://img.example/p.webp', '115');
INSERT INTO deep_link_interest(path, item_id, title, source, hits, first_seen_at, last_seen_at)
VALUES('/电影/中国/活着.mkv', 1, '活着', 'aliyun', 2, '2026-08-30 10:00:00', '2026-08-30 12:00:00');
`)
	if err != nil {
		t.Fatal(err)
	}
}
