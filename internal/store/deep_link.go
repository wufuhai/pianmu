package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// DeepLink 是条目路径到官方分享深层 folder_id 的本地覆盖。
// 不随 index 全量替换清掉；定时扫描或人手填写后，打开分享优先用它。
type DeepLink struct {
	Path      string
	FolderID  string
	UpdatedAt string
}

func (s *Store) migrateDeepLinks() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS deep_links (
  path TEXT PRIMARY KEY,
  folder_id TEXT NOT NULL,
  updated_at TEXT NOT NULL
);`)
	return err
}

func (s *Store) GetDeepLink(itemPath string) (DeepLink, bool, error) {
	p := NormalizePath(itemPath)
	if p == "" || p == "/" {
		return DeepLink{}, false, nil
	}
	var d DeepLink
	err := s.db.QueryRow(`
SELECT path, folder_id, updated_at FROM deep_links WHERE path = ?`, p).
		Scan(&d.Path, &d.FolderID, &d.UpdatedAt)
	if err == sql.ErrNoRows {
		return DeepLink{}, false, nil
	}
	if err != nil {
		return DeepLink{}, false, err
	}
	return d, true, nil
}

// SetDeepLink 写入或更新；folderID 空则删除。
func (s *Store) SetDeepLink(itemPath, folderID string) error {
	p := NormalizePath(itemPath)
	if p == "" || p == "/" {
		return fmt.Errorf("invalid path")
	}
	folderID = strings.TrimSpace(folderID)
	if strings.EqualFold(folderID, "root") {
		folderID = ""
	}
	if folderID == "" {
		_, err := s.db.Exec(`DELETE FROM deep_links WHERE path = ?`, p)
		return err
	}
	now := time.Now().In(time.Local).Format("2006-01-02 15:04:05")
	_, err := s.db.Exec(`
INSERT INTO deep_links(path, folder_id, updated_at) VALUES(?,?,?)
ON CONFLICT(path) DO UPDATE SET
  folder_id = excluded.folder_id,
  updated_at = excluded.updated_at`, p, folderID, now)
	if err != nil {
		return err
	}
	_ = s.ClearDeepLinkInterest(p)
	return nil
}

func (s *Store) DeepLinkCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM deep_links`).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}
