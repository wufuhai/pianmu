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
	// Year 年份筛选：4 位年份（2024）或年代键（2020s/2010s/2000s/1990s/older）。
	Year string
	// Sort 排序：留空按阿里云优先 + 评分，"year" 按年份倒序。
	Sort  string
	Page  int
	Limit int
	// NoFolders 跳过子目录统计。整批拉条目去合并时不需要，省一次两万行的扫描。
	NoFolders bool
}

// yearRanges 是年代筛选键对应的闭区间。年份只在社区索引里以 4 位数字出现，
// 所以 CAST 空串得 0，天然被这些区间排除。
var yearRanges = map[string][2]int{
	"2020s": {2020, 2029},
	"2010s": {2010, 2019},
	"2000s": {2000, 2009},
	"1990s": {1990, 1999},
	"older": {1880, 1989},
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// NormalizeYear 只放行认得的年份键，认不出就当没筛，避免任意字符串拼进 SQL。
func NormalizeYear(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if allDigits(s) && len(s) == 4 {
		return s
	}
	if _, ok := yearRanges[s]; ok {
		return s
	}
	return ""
}

// NormalizeSort 目前只认「年份倒序」，其余一律回到默认排序。
func NormalizeSort(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), "year") {
		return "year"
	}
	return ""
}

// YearLabel 把年份筛选键显示成人话。
func YearLabel(s string) string {
	s = NormalizeYear(s)
	switch s {
	case "":
		return "不限年份"
	case "older":
		return "1989 年及更早"
	}
	if r, ok := yearRanges[s]; ok {
		return strconv.Itoa(r[0]) + " 年代"
	}
	return s + " 年"
}

// SortLabel 把排序键显示成人话。
func SortLabel(s string) string {
	if NormalizeSort(s) == "year" {
		return "年份最新"
	}
	return "评分优先"
}

func yearWhere(year string) (string, []any) {
	y := NormalizeYear(year)
	if y == "" {
		return "", nil
	}
	if r, ok := yearRanges[y]; ok {
		return "CAST(COALESCE(year, '') AS INTEGER) BETWEEN ? AND ?", []any{r[0], r[1]}
	}
	n, err := strconv.Atoi(y)
	if err != nil {
		return "", nil
	}
	return "CAST(COALESCE(year, '') AS INTEGER) = ?", []any{n}
}

const ratingOrder = `CASE WHEN COALESCE(source, 'aliyun') = 'aliyun' THEN 0 ELSE 1 END,
         CASE WHEN CAST(rating AS REAL) BETWEEN 0 AND 10 THEN CAST(rating AS REAL) ELSE 0 END DESC`

// yearOrder 把没有年份的条目沉到最后，其余按年份倒序，同年再按来源和评分。
const yearOrder = `CASE WHEN COALESCE(year, '') = '' THEN 1 ELSE 0 END,
         CAST(COALESCE(year, '') AS INTEGER) DESC,
         CASE WHEN COALESCE(source, 'aliyun') = 'aliyun' THEN 0 ELSE 1 END,
         CASE WHEN CAST(rating AS REAL) BETWEEN 0 AND 10 THEN CAST(rating AS REAL) ELSE 0 END DESC`

func orderBy(sort string) string {
	if NormalizeSort(sort) == "year" {
		return "ORDER BY " + yearOrder
	}
	return "ORDER BY " + ratingOrder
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
`+orderBy(opts.Sort)+`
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
	if yw, ya := yearWhere(opts.Year); yw != "" {
		parts = append(parts, yw)
		args = append(args, ya...)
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
