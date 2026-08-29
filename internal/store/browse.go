package store

import (
	"sort"
	"strconv"
	"strings"
)

type CatCount struct {
	Name  string
	Label string
	Count int
}

type Folder struct {
	Name  string
	Dir   string
	Count int
}

type BrowseOpts struct {
	Category  string
	Dir       string
	Source    string
	MinRating float64
	Page      int
	Limit     int
}

func CategoryLabel(name string) string {
	switch name {
	case "movie":
		return "电影"
	case "tv":
		return "电视剧"
	case "video":
		return "综合视频"
	case "docu":
		return "纪录片"
	case "daily":
		return "每日更新"
	case "reality":
		return "真人秀"
	case "comics":
		return "漫画"
	case "115":
		return "115"
	case "pikpak":
		return "PikPak"
	case "quark":
		return "夸克"
	default:
		if name == "" {
			return "未分类"
		}
		return name
	}
}

func (s *Store) Categories() ([]CatCount, error) {
	rows, err := s.db.Query(`SELECT category, COUNT(*) FROM items GROUP BY category ORDER BY COUNT(*) DESC, category`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CatCount
	for rows.Next() {
		var c CatCount
		if err := rows.Scan(&c.Name, &c.Count); err != nil {
			return nil, err
		}
		c.Label = CategoryLabel(c.Name)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := categoryRank(out[i].Name), categoryRank(out[j].Name)
		if ri != rj {
			return ri < rj
		}
		return out[i].Count > out[j].Count
	})
	return out, nil
}

func categoryRank(name string) int {
	switch name {
	case "movie":
		return 0
	case "tv":
		return 1
	case "video":
		return 2
	case "daily":
		return 3
	case "docu":
		return 4
	case "reality":
		return 5
	case "115", "pikpak", "quark":
		return 80
	default:
		return 40
	}
}

func DefaultSource(category string) string {
	switch category {
	case "115", "pikpak", "quark":
		return ""
	default:
		return "aliyun"
	}
}

func (s *Store) ListPicks(limit int) ([]Item, error) {
	if limit <= 0 || limit > 80 {
		limit = 40
	}
	rows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE COALESCE(source, 'aliyun') = 'aliyun'
  AND CAST(rating AS REAL) BETWEEN 8 AND 10
  AND poster != ''
ORDER BY CAST(rating AS REAL) DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

func (s *Store) Browse(opts BrowseOpts) (folders []Folder, items []Item, total int, err error) {
	if opts.Limit <= 0 || opts.Limit > 200 {
		opts.Limit = 60
	}
	if opts.Page < 1 {
		opts.Page = 1
	}

	where, args := browseWhere(opts)
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE `+where, args...).Scan(&total); err != nil {
		return nil, nil, 0, err
	}

	if opts.Page <= 1 {
		pathRows, qerr := s.db.Query(`SELECT path FROM items WHERE `+where+` LIMIT 20000`, args...)
		if qerr != nil {
			return nil, nil, 0, qerr
		}
		folders = collectFolders(pathRows, opts.Dir)
		_ = pathRows.Close()
	}

	offset := (opts.Page - 1) * opts.Limit
	itemRows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
ORDER BY CASE WHEN COALESCE(source, 'aliyun') = 'aliyun' THEN 0 ELSE 1 END,
         CASE WHEN CAST(rating AS REAL) BETWEEN 0 AND 10 THEN CAST(rating AS REAL) ELSE 0 END DESC
LIMIT ? OFFSET ?`, append(args, opts.Limit, offset)...)
	if err != nil {
		return nil, nil, 0, err
	}
	items, err = scanItems(itemRows)
	return folders, items, total, err
}

func browseWhere(opts BrowseOpts) (string, []any) {
	var parts []string
	var args []any
	if opts.Category != "" {
		parts = append(parts, "category = ?")
		args = append(args, opts.Category)
	}
	if opts.Source != "" {
		parts = append(parts, "COALESCE(source, 'aliyun') = ?")
		args = append(args, opts.Source)
	}
	if opts.MinRating > 0 {
		parts = append(parts, "CAST(rating AS REAL) BETWEEN ? AND 10")
		args = append(args, opts.MinRating)
	}
	if dir := strings.TrimSpace(opts.Dir); dir != "" && dir != "/" {
		p := strings.Trim(NormalizePath(dir), "/")
		parts = append(parts, "(path = ? OR path LIKE ? OR path = ? OR path LIKE ?)")
		args = append(args, "./"+p, "./"+p+"/%", "/"+p, "/"+p+"/%")
	}
	if len(parts) == 0 {
		return "1=1", args
	}
	return strings.Join(parts, " AND "), args
}

func collectFolders(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}, dir string) []Folder {
	type acc struct {
		count int
		dir   string
	}
	seen := map[string]*acc{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			break
		}
		name, folderDir, ok := nextFolder(raw, dir)
		if !ok {
			continue
		}
		a := seen[name]
		if a == nil {
			a = &acc{dir: folderDir}
			seen[name] = a
		}
		a.count++
	}
	out := make([]Folder, 0, len(seen))
	for name, a := range seen {
		out = append(out, Folder{Name: name, Dir: a.dir, Count: a.count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}

func nextFolder(itemPath, dir string) (name, folderDir string, ok bool) {
	p := NormalizePath(itemPath)
	prefix := NormalizePath(dir)
	var rest string
	if prefix == "/" {
		rest = strings.TrimPrefix(p, "/")
	} else if p == prefix {
		return "", "", false
	} else if strings.HasPrefix(p, prefix+"/") {
		rest = p[len(prefix)+1:]
	} else {
		return "", "", false
	}
	if rest == "" {
		return "", "", false
	}
	name, _, _ = strings.Cut(rest, "/")
	if name == "" {
		return "", "", false
	}
	if prefix == "/" {
		return name, "/" + name, true
	}
	return name, prefix + "/" + name, true
}

func scanItems(rows interface {
	Next() bool
	Scan(dest ...any) error
	Close() error
	Err() error
}) ([]Item, error) {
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

func ParseMinRating(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return n
}
