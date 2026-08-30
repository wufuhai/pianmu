package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Exclude 是一条本地排除规则：搜索/浏览不再出现该前缀下的条目。
type Exclude struct {
	ID         int64
	ShareID    string
	FolderID   string
	PathPrefix string
	Note       string
	CreatedAt  string
}

func (s *Store) migrateExcludes() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS excludes (
  id INTEGER PRIMARY KEY,
  share_id TEXT NOT NULL DEFAULT '',
  folder_id TEXT,
  path_prefix TEXT NOT NULL UNIQUE,
  note TEXT,
  created_at TEXT NOT NULL
);`)
	return err
}

// PathCoveredByPrefix 判断 NormalizePath 后的条目是否落在排除前缀下。
func PathCoveredByPrefix(itemPath, prefix string) bool {
	p := NormalizePath(itemPath)
	pre := NormalizePath(prefix)
	if pre == "/" || pre == "" {
		return false
	}
	return p == pre || strings.HasPrefix(p, pre+"/")
}

// ParentPath 返回 NormalizePath 后的父目录。根目录仍是 "/"。
func ParentPath(itemPath string) string {
	p := NormalizePath(itemPath)
	if p == "/" {
		return "/"
	}
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

// FolderExcludePrefix 是「排除这个文件夹」：条目所在目录（path 的 parent）。
// 不会越过挂载根，也不会只排除这一部的文件名。
func FolderExcludePrefix(itemPath, mountPath string) string {
	p := NormalizePath(itemPath)
	parent := ParentPath(p)
	if parent == "/" {
		parent = p
	}
	if mp := NormalizePath(mountPath); mp != "" && mp != "/" {
		if p == mp || strings.HasPrefix(p, mp+"/") {
			if parent != mp && !strings.HasPrefix(parent, mp+"/") {
				return mp
			}
		}
	}
	return parent
}

// MountExcludePrefix 是「排除整个挂载/分享」。
func MountExcludePrefix(mountPath string) string {
	mp := NormalizePath(mountPath)
	if mp == "/" {
		return ""
	}
	return mp
}

// ValidateExcludePrefix 规范化用户填写的排除前缀。
// 必须是绝对风格 /...，不能是空或根 /（避免整库消失）。
// 有挂载时：必须仍落在该 mount_path 下（整挂载或其子路径）。
// 无挂载时：必须是 recommended 的祖先、自身或子孙。
func ValidateExcludePrefix(prefix, mount, recommended string) (string, error) {
	p := NormalizePath(prefix)
	if p == "" || p == "/" {
		return "", fmt.Errorf("不能排除整个目录库，请填写一条具体的目录路径")
	}
	mp := NormalizePath(mount)
	if mp != "" && mp != "/" {
		if p != mp && !strings.HasPrefix(p, mp+"/") {
			return "", fmt.Errorf("路径必须落在当前挂载「%s」之下", mp)
		}
		return p, nil
	}
	sug := NormalizePath(recommended)
	if sug != "" && sug != "/" {
		if p == sug || strings.HasPrefix(p, sug+"/") || strings.HasPrefix(sug, p+"/") {
			return p, nil
		}
		return "", fmt.Errorf("路径必须是「%s」的祖先、自身或子路径", sug)
	}
	return p, nil
}

func (s *Store) AddExclude(e Exclude) error {
	e.PathPrefix = NormalizePath(e.PathPrefix)
	if e.PathPrefix == "" || e.PathPrefix == "/" {
		return fmt.Errorf("invalid exclude prefix")
	}
	if e.CreatedAt == "" {
		e.CreatedAt = time.Now().Format("2006-01-02 15:04:05")
	}
	_, err := s.db.Exec(`
INSERT INTO excludes(share_id, folder_id, path_prefix, note, created_at)
VALUES(?,?,?,?,?)
ON CONFLICT(path_prefix) DO UPDATE SET
  share_id = excluded.share_id,
  folder_id = excluded.folder_id,
  note = excluded.note`,
		strings.TrimSpace(e.ShareID), nullIfEmpty(e.FolderID), e.PathPrefix, e.Note, e.CreatedAt)
	return err
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func (s *Store) RemoveExclude(id int64) error {
	_, err := s.db.Exec(`DELETE FROM excludes WHERE id = ?`, id)
	return err
}

func (s *Store) GetExclude(id int64) (Exclude, error) {
	var e Exclude
	err := s.db.QueryRow(`
SELECT id, COALESCE(share_id, ''), COALESCE(folder_id, ''), path_prefix, COALESCE(note, ''), created_at
FROM excludes WHERE id = ?`, id).Scan(
		&e.ID, &e.ShareID, &e.FolderID, &e.PathPrefix, &e.Note, &e.CreatedAt)
	if err == sql.ErrNoRows {
		return Exclude{}, fmt.Errorf("exclude not found")
	}
	return e, err
}

func (s *Store) UpdateExcludePrefix(id int64, prefix string) error {
	prefix = NormalizePath(prefix)
	if prefix == "" || prefix == "/" {
		return fmt.Errorf("不能排除整个目录库，请填写一条具体的目录路径")
	}
	var other int64
	err := s.db.QueryRow(`SELECT id FROM excludes WHERE path_prefix = ? AND id != ?`, prefix, id).Scan(&other)
	if err == nil {
		return fmt.Errorf("这条路径已经在排除列表里")
	}
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	res, err := s.db.Exec(`UPDATE excludes SET path_prefix = ? WHERE id = ?`, prefix, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("exclude not found")
	}
	return nil
}

func (s *Store) ListExcludes() ([]Exclude, error) {
	rows, err := s.db.Query(`
SELECT id, COALESCE(share_id, ''), COALESCE(folder_id, ''), path_prefix, COALESCE(note, ''), created_at
FROM excludes
ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Exclude
	for rows.Next() {
		var e Exclude
		if err := rows.Scan(&e.ID, &e.ShareID, &e.FolderID, &e.PathPrefix, &e.Note, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) ExcludePrefixes() ([]string, error) {
	rows, err := s.db.Query(`SELECT path_prefix FROM excludes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if p = NormalizePath(p); p != "" && p != "/" {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

func (s *Store) PathIsExcluded(itemPath string) (bool, error) {
	prefixes, err := s.ExcludePrefixes()
	if err != nil {
		return false, err
	}
	for _, pre := range prefixes {
		if PathCoveredByPrefix(itemPath, pre) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) ExcludeShareIDs() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT share_id FROM excludes WHERE TRIM(COALESCE(share_id, '')) != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		id = strings.TrimSpace(id)
		if id != "" {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

func (s *Store) dropExcludedShares(items []Item) ([]Item, error) {
	ids, err := s.ExcludeShareIDs()
	if err != nil || len(ids) == 0 {
		return items, err
	}
	hit := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		hit[id] = struct{}{}
	}
	out := make([]Item, 0, len(items))
	for _, it := range items {
		sh, ok, err := s.ResolveShare(it.Path)
		if err != nil {
			return nil, err
		}
		if ok {
			if _, skip := hit[sh.ShareID]; skip {
				continue
			}
		}
		out = append(out, it)
	}
	return out, nil
}

func (s *Store) ExcludeCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM excludes`).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}

func likeEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func pathSQLVariants(prefix string) (equals []string, likes []string) {
	p := NormalizePath(prefix)
	if p == "" || p == "/" {
		return nil, nil
	}
	trim := strings.TrimPrefix(p, "/")
	equals = []string{"./" + trim, "/" + trim, trim}
	esc := likeEscape(trim)
	likes = []string{"./" + esc + "/%", "/" + esc + "/%", esc + "/%"}
	return equals, likes
}

// withExclude 在已有 WHERE 上追加「path 不落在任一排除前缀下」。
func (s *Store) withExclude(where string, args []any) (string, []any, error) {
	prefixes, err := s.ExcludePrefixes()
	if err != nil {
		return "", nil, err
	}
	if len(prefixes) == 0 {
		return where, args, nil
	}
	var parts []string
	outArgs := append([]any{}, args...)
	for _, pre := range prefixes {
		eq, likes := pathSQLVariants(pre)
		if len(eq) == 0 {
			continue
		}
		parts = append(parts, `(path != ? AND path != ? AND path != ? AND path NOT LIKE ? ESCAPE '\' AND path NOT LIKE ? ESCAPE '\' AND path NOT LIKE ? ESCAPE '\')`)
		outArgs = append(outArgs, eq[0], eq[1], eq[2], likes[0], likes[1], likes[2])
	}
	if len(parts) == 0 {
		return where, args, nil
	}
	extra := strings.Join(parts, " AND ")
	if strings.TrimSpace(where) == "" {
		return extra, outArgs, nil
	}
	return where + " AND " + extra, outArgs, nil
}
