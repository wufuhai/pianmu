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
	Quality   string
	MinRating float64
	Page      int
	Limit     int
	// NoFolders 跳过子目录统计。整批拉条目去合并时不需要，省一次两万行的扫描。
	NoFolders bool
}

// QualityLabel 把画质筛选值显示成人话。
func QualityLabel(q string) string {
	switch q {
	case "4k":
		return "4K"
	case "1080p":
		return "1080p"
	case "720p":
		return "720p"
	case "remux":
		return "REMUX"
	default:
		return "不限画质"
	}
}

// qualityPatterns 是画质筛选对应的路径匹配式。SQLite 的 LIKE 对 ASCII 默认不区分大小写。
var qualityPatterns = map[string]string{
	"4k":    "(path LIKE '%2160p%' OR path LIKE '%4k%')",
	"1080p": "path LIKE '%1080p%'",
	"720p":  "path LIKE '%720p%'",
	"remux": "path LIKE '%remux%'",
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

// DailyUpdatePath 判断是否落在社区「每日更新」目录下，首页推荐会加权。
func DailyUpdatePath(itemPath string) bool {
	p := NormalizePath(itemPath)
	return strings.Contains(p, "/每日更新")
}

// ListPicks 取高分且有海报的条目。上限放宽是因为首页会按片合并去重后再截取。
// 「每日更新」路径加权约 +1.0 分，避免整墙都是老片，也不至于淹没真正的高分。
func (s *Store) ListPicks(limit int) ([]Item, error) {
	if limit <= 0 || limit > 400 {
		limit = 40
	}
	where, args, err := s.withExclude(`COALESCE(source, 'aliyun') = 'aliyun'
  AND CAST(rating AS REAL) BETWEEN 8 AND 10
  AND poster != ''`, nil)
	if err != nil {
		return nil, err
	}
	fetch := limit
	if ids, err := s.ExcludeShareIDs(); err == nil && len(ids) > 0 {
		fetch = 400
	}
	rows, err := s.db.Query(`
SELECT id, category, path, title, douban_id, rating, poster, COALESCE(source, 'aliyun'), COALESCE(year, '')
FROM items
WHERE `+where+`
ORDER BY (CAST(rating AS REAL) + CASE WHEN instr(path, '每日更新') > 0 THEN 1.0 ELSE 0 END) DESC,
         CAST(rating AS REAL) DESC
LIMIT ?`, append(args, fetch)...)
	if err != nil {
		return nil, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	items, err = s.dropExcludedShares(items)
	if err != nil {
		return nil, err
	}
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// BrowseCount 只取条数，用来决定能不能整批拉回来合并。
func (s *Store) BrowseCount(opts BrowseOpts) (int, error) {
	where, args := browseWhere(opts)
	where, args, err := s.withExclude(where, args)
	if err != nil {
		return 0, err
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE `+where, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) Browse(opts BrowseOpts) (folders []Folder, items []Item, total int, err error) {
	if opts.Limit <= 0 || opts.Limit > MaxFetch {
		opts.Limit = 60
	}
	if opts.Page < 1 {
		opts.Page = 1
	}

	where, args := browseWhere(opts)
	where, args, err = s.withExclude(where, args)
	if err != nil {
		return nil, nil, 0, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE `+where, args...).Scan(&total); err != nil {
		return nil, nil, 0, err
	}

	if opts.Page <= 1 && !opts.NoFolders {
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
	if pat, ok := qualityPatterns[strings.ToLower(opts.Quality)]; ok {
		parts = append(parts, pat)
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
