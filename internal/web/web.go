package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"pianmu/internal/index"
	"pianmu/internal/store"
)

//go:embed templates/*
var templatesFS embed.FS

//go:embed assets/favicon.svg
var faviconSVG []byte

//go:embed assets/posters/*.svg
var postersFS embed.FS

// posterKeys 是有默认海报的分类，键名与 store.CategoryLabel 一致。
var posterKeys = map[string]bool{
	"movie": true, "tv": true, "docu": true, "reality": true,
	"comics": true, "video": true, "unknown": true,
}

// posterPH 给出分类默认海报的站内地址，未收录的分类退回 unknown。
func posterPH(category string) string {
	if !posterKeys[category] {
		category = "unknown"
	}
	return "/ph/" + category + ".svg"
}

const pageSize = 60

// progressState 是可序列化的更新进度快照。
type progressState struct {
	Running  bool   `json:"running"`
	Phase    string `json:"phase"`
	Error    string `json:"error"`
	Version  string `json:"version"`
	Updated  string `json:"updated"`
	Count    int    `json:"count"`
	Shares   int    `json:"shares"`
	Finished string `json:"finished"`
}

// progress 记录一次目录更新的执行状态，供前端轮询。
type progress struct {
	mu sync.Mutex
	st progressState
}

func (p *progress) set(fn func(*progressState)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.st)
}

func (p *progress) snapshot() progressState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

// tryStart 抢占更新任务，已经在跑则返回 false。
func (p *progress) tryStart() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st.Running {
		return false
	}
	p.st.Running, p.st.Error, p.st.Phase, p.st.Finished = true, "", "准备中", ""
	return true
}

type Server struct {
	Store   *store.Store
	Fetcher *index.Fetcher
	DataDir string
	Public  bool // PIANMU_PUBLIC=1：关掉排除与手动更新

	EnvInterval time.Duration
	EnvHour     int

	tpl            *template.Template
	mu             sync.Mutex
	prog           *progress
	autoMu         sync.Mutex
	autoAttemptDay string

	picksMu       sync.Mutex
	picksBuilding bool
}

func New(st *store.Store, fetcher *index.Fetcher, dataDir string) (*Server, error) {
	tpl, err := template.New("").Funcs(template.FuncMap{
		"sourceLabel":   store.SourceLabel,
		"quality":       store.QualityFromPath,
		"qualityLabel":  store.QualityLabel,
		"yearLabel":     store.YearLabel,
		"sortLabel":     store.SortLabel,
		"categoryLabel": store.CategoryLabel,
		"browseURL":     browseURL,
		"itemURL":       itemURL,
		"add":           func(a, b int) int { return a + b },
		"sub":           func(a, b int) int { return a - b },
		"initial":       initial,
		"validRating":   store.ValidRating,
		"posterThumb":   store.PosterThumb,
		"seq":           seq,
		"pageWindow":    pageWindow,
		"catAccent":     catAccent,
		"takeItems":     takeItems,
		"srcClass":      srcClass,
		"dict":          dict,
		"nf":            formatInt,
		"posterPH":      posterPH,
	}).ParseFS(templatesFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	envInterval, envHour := initRefreshEnv()
	return &Server{
		Store: st, Fetcher: fetcher, DataDir: dataDir, Public: publicMode(),
		EnvInterval: envInterval, EnvHour: envHour,
		tpl: tpl, prog: &progress{},
	}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /favicon.svg", s.favicon)
	mux.HandleFunc("GET /ph/{cat}", s.posterPHFile)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginPost)
	mux.HandleFunc("GET /register", s.registerPage)
	mux.HandleFunc("POST /register", s.registerPost)
	mux.HandleFunc("POST /logout", s.logoutPost)
	mux.HandleFunc("GET /admin/users", s.requireManage(s.adminUsers))
	mux.HandleFunc("POST /admin/users/approve", s.requireManage(s.adminUserApprove))
	mux.HandleFunc("POST /admin/users/disable", s.requireManage(s.adminUserDisable))
	mux.HandleFunc("GET /admin/password", s.requireManage(s.adminPasswordPage))
	mux.HandleFunc("POST /admin/password", s.requireManage(s.adminPasswordPost))
	mux.HandleFunc("GET /", s.home)
	mux.HandleFunc("GET /item", s.item)
	mux.HandleFunc("GET /admin", s.requireManage(s.adminHome))
	mux.HandleFunc("GET /admin/catalog", s.requireManage(s.adminCatalog))
	mux.HandleFunc("GET /admin/deeplink", s.requireManage(s.adminDeeplink))
	mux.HandleFunc("GET /admin/nas", s.requireManage(s.adminNas))
	mux.HandleFunc("GET /admin/excludes", s.requireManage(s.excludes))
	mux.HandleFunc("GET /admin/item", s.requireManage(s.adminItem))
	mux.HandleFunc("POST /admin/exclude", s.requireManage(s.excludePost))
	mux.HandleFunc("POST /admin/deep-link", s.requireManage(s.deepLinkPost))
	mux.HandleFunc("POST /deep-link", s.requireRegistered(s.deepLinkPost))
	mux.HandleFunc("POST /admin/deeplink-scan", s.requireManage(s.deeplinkScanPost))
	mux.HandleFunc("POST /deeplink-scan", s.requireRegistered(s.deeplinkScanPost))
	mux.HandleFunc("POST /admin/nas-fetch", s.requireManage(s.nasFetchPost))
	mux.HandleFunc("POST /nas-fetch", s.requireRegistered(s.nasFetchPost))
	mux.HandleFunc("POST /admin/refresh", s.requireManage(s.refresh))
	mux.HandleFunc("POST /admin/refresh-interval", s.requireManage(s.refreshIntervalPost))
	mux.HandleFunc("GET /excludes", s.legacyAdminRedirect("/admin/excludes"))
	mux.HandleFunc("POST /exclude", s.legacyAdminRedirect("/admin/exclude"))
	mux.HandleFunc("POST /refresh", s.legacyAdminRedirect("/admin/refresh"))
	mux.HandleFunc("POST /refresh-interval", s.legacyAdminRedirect("/admin/refresh-interval"))
	mux.HandleFunc("GET /api/status", s.status)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// favicon 返回内嵌的 SVG 标识。资源随二进制走，多缓存一周。
func (s *Server) favicon(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(faviconSVG)
}

// posterPHFile 分发分类默认海报。只认 posterKeys 里的键，避免路径穿越。
func (s *Server) posterPHFile(w http.ResponseWriter, r *http.Request) {
	// 通配符必须是完整路径段，所以文件名后缀在这里剥掉。
	cat := strings.TrimSuffix(r.PathValue("cat"), ".svg")
	if !posterKeys[cat] {
		cat = "unknown"
	}
	b, err := postersFS.ReadFile("assets/posters/ph-" + cat + ".svg")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(b)
}

// query 是列表页与条目页共用的上下文，用于翻页和「上一条/下一条」。
type query struct {
	Q    string
	Cat  string
	Dir  string
	Src  string
	Min  string
	Qual string
	Year string
	Sort string
	Page int
}

func parseQuery(r *http.Request) query {
	qq := query{
		Q:    strings.TrimSpace(r.URL.Query().Get("q")),
		Cat:  strings.TrimSpace(r.URL.Query().Get("cat")),
		Dir:  strings.TrimSpace(r.URL.Query().Get("dir")),
		Src:  strings.TrimSpace(r.URL.Query().Get("src")),
		Min:  strings.TrimSpace(r.URL.Query().Get("min")),
		Qual: strings.TrimSpace(r.URL.Query().Get("qual")),
		Year: store.NormalizeYear(r.URL.Query().Get("year")),
		Sort: store.NormalizeSort(r.URL.Query().Get("sort")),
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	qq.Page = page
	if qq.Q == "" {
		if r.URL.Query().Has("src") {
			if qq.Src == "all" {
				qq.Src = ""
			}
		} else {
			qq.Src = store.DefaultSource(qq.Cat)
		}
	}
	return qq
}

func (qq query) searching() bool { return qq.Q != "" }
func (qq query) browsing() bool {
	return qq.Q == "" && (qq.Cat != "" || qq.Dir != "" || qq.Qual != "" || qq.Year != "" || qq.Sort != "")
}

// groupCap 是「整批拉回来按片合并」的条数上限。
// 索引里同一部片常有十几个版本，不合并的话一页 60 张卡可能只有 4 部不同的片。
// 超过这个量级就只合并当前页，并提示用户用筛选收窄。
const groupCap = 20000

// listResult 是一页要展示的条目，以及分页要用的总数。
type listResult struct {
	Items    []store.Item
	Folders  []store.Folder
	Total    int  // 分页依据：合并后是部数，否则是原始条数
	RawTotal int  // 合并前的原始条数
	Grouped  bool // 是否整批合并过
}

func (qq query) browseOpts(limit, page int, noFolders bool) store.BrowseOpts {
	return store.BrowseOpts{
		Category:  qq.Cat,
		Dir:       qq.Dir,
		Source:    qq.Src,
		Quality:   qq.Qual,
		MinRating: store.ParseMinRating(qq.Min),
		Year:      qq.Year,
		Sort:      qq.Sort,
		Limit:     limit,
		Page:      page,
		NoFolders: noFolders,
	}
}

// fetchPage 按当前上下文取一页条目，列表页和条目页共用同一套排序和合并规则。
func (s *Server) fetchPage(qq query) (listResult, error) {
	if qq.searching() {
		opts := store.SearchOpts{Q: qq.Q, Year: qq.Year, Sort: qq.Sort}
		raw, err := s.Store.SearchCountWith(opts)
		if err != nil {
			return listResult{}, err
		}
		if raw > 0 && raw <= groupCap {
			all, err := s.Store.SearchPageWith(store.SearchOpts{Q: qq.Q, Year: qq.Year, Sort: qq.Sort, Limit: groupCap})
			if err != nil {
				return listResult{}, err
			}
			items, total := store.GroupPage(all, qq.Page, pageSize)
			return listResult{Items: items, Total: total, RawTotal: raw, Grouped: true}, nil
		}
		items, err := s.Store.SearchPageWith(store.SearchOpts{
			Q: qq.Q, Year: qq.Year, Sort: qq.Sort,
			Offset: (qq.Page - 1) * pageSize, Limit: pageSize,
		})
		if err != nil {
			return listResult{}, err
		}
		return listResult{Items: items, Total: raw, RawTotal: raw}, nil
	}

	if !qq.browsing() {
		return listResult{}, nil
	}

	raw, err := s.Store.BrowseCount(qq.browseOpts(pageSize, qq.Page, false))
	if err != nil {
		return listResult{}, err
	}
	if raw > 0 && raw <= groupCap {
		_, all, _, err := s.Store.Browse(qq.browseOpts(groupCap, 1, true))
		if err != nil {
			return listResult{}, err
		}
		items, total := store.GroupPage(all, qq.Page, pageSize)
		// 子目录只在第一页需要，且合并后不应重复扫一遍两万行。
		var folders []store.Folder
		if qq.Page <= 1 {
			folders, _, _, _ = s.Store.Browse(qq.browseOpts(1, 1, false))
		}
		return listResult{Items: items, Folders: folders, Total: total, RawTotal: raw, Grouped: true}, nil
	}

	folders, items, total, err := s.Store.Browse(qq.browseOpts(pageSize, qq.Page, false))
	if err != nil {
		return listResult{}, err
	}
	return listResult{Items: items, Folders: folders, Total: total, RawTotal: raw}, nil
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	qq := parseQuery(r)

	var items []store.Item
	var folders []store.Folder
	var picks []store.Item
	var crumbs []crumb
	total := 0
	rawTotal := 0
	grouped := false
	var err error

	switch {
	case qq.searching():
		var res listResult
		res, err = s.fetchPage(qq)
		items, total, rawTotal, grouped = res.Items, res.Total, res.RawTotal, res.Grouped
	case qq.browsing():
		var res listResult
		res, err = s.fetchPage(qq)
		items, folders, total, rawTotal, grouped = res.Items, res.Folders, res.Total, res.RawTotal, res.Grouped
		crumbs = dirCrumbs(qq)
	default:
		// 半动态：有快照直接读；空表才同步重建；隔日过期则先吐旧快照再后台重算。
		picks, err = s.homePicks()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	pages := (total + pageSize - 1) / pageSize
	// 目录极深时页数会失真，封顶避免分页条失控。
	if pages > 2000 {
		pages = 2000
	}
	cats, _ := s.Store.Categories()
	n, _ := s.Store.Count()
	shares, _ := s.Store.ShareCount()
	ver, _ := s.Store.Meta("version")
	updated, _ := s.Store.Meta("updated_at")

	raw := items
	if len(picks) > 0 {
		raw = picks
	}
	cards := store.GroupItems(raw)

	data := map[string]any{
		"Q":          qq,
		"Query":      qq.Q,
		"Cat":        qq.Cat,
		"Dir":        qq.Dir,
		"Src":        qq.Src,
		"Min":        qq.Min,
		"Qual":       qq.Qual,
		"Year":       qq.Year,
		"Sort":       qq.Sort,
		"Page":       qq.Page,
		"Pages":      pages,
		"Total":      total,
		"Items":      items,
		"Cards":      cards,
		// Merged 表示这一页确实把重复版本收掉了，用来决定要不要显示「合并为 N 部」。
		"Merged":     grouped && rawTotal > total,
		"Folders":    folders,
		"Picks":      picks,
		"Categories": cats,
		"Crumbs":     crumbs,
		"Browsing":   qq.browsing(),
		"Searching":  qq.searching(),
		"Count":      n,
		"Shares":     shares,
		"Version":    ver,
		"Updated":    updated,
		"RawTotal":   rawTotal,
		"Grouped":    grouped,
	}
	s.mergeAuthView(data, r)
	s.render(w, "home.html", data)
}

type crumb struct {
	Name string
	URL  string
}

func browseURL(cat, dir, src, min, qual, q, year, sort string, page int) string {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if cat != "" {
		v.Set("cat", cat)
	}
	if dir != "" {
		v.Set("dir", dir)
	}
	if qual != "" {
		v.Set("qual", qual)
	}
	if src == "" && q == "" {
		v.Set("src", "all")
	} else if src != "" && src != "aliyun" {
		v.Set("src", src)
	}
	if min != "" {
		v.Set("min", min)
	}
	if year != "" {
		v.Set("year", year)
	}
	if sort != "" {
		v.Set("sort", sort)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	enc := v.Encode()
	if enc == "" {
		return "/"
	}
	return "/?" + enc
}

// itemURL 保留列表上下文，条目页才能给出「返回」和「上一条/下一条」。
func itemURL(id int64, cat, dir, src, min, qual, q, year, sort string, page int) string {
	v := url.Values{}
	v.Set("id", strconv.FormatInt(id, 10))
	if q != "" {
		v.Set("q", q)
	}
	if cat != "" {
		v.Set("cat", cat)
	}
	if dir != "" {
		v.Set("dir", dir)
	}
	if src != "" {
		v.Set("src", src)
	}
	if min != "" {
		v.Set("min", min)
	}
	if qual != "" {
		v.Set("qual", qual)
	}
	if year != "" {
		v.Set("year", year)
	}
	if sort != "" {
		v.Set("sort", sort)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	return "/item?" + v.Encode()
}

func initial(s string) string {
	for _, r := range s {
		return string(r)
	}
	return "?"
}

// seq 生成分页窗口用的页码序列。
func seq(from, to int) []int {
	if to < from {
		return nil
	}
	out := make([]int, 0, to-from+1)
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}

// pageWindow 算出围绕当前页的页码范围，前后各留 2 页。
func pageWindow(page, pages int) []int {
	if pages <= 1 {
		return nil
	}
	from := page - 2
	to := page + 2
	if from < 1 {
		to += 1 - from
		from = 1
	}
	if to > pages {
		from -= to - pages
		to = pages
	}
	if from < 1 {
		from = 1
	}
	return seq(from, to)
}

// catAccent 给分类卡片一个稳定的色相，避免图标只用文字显得单调。
func catAccent(name string) int {
	h := 0
	for _, r := range name {
		h = (h*31 + int(r)) % 360
	}
	return h
}

// srcClass 把来源映射成 CSS 类名（115 不能以数字开头）。
func srcClass(source string) string {
	switch source {
	case "115":
		return "p115"
	case "pikpak":
		return "pikpak"
	case "quark":
		return "quark"
	default:
		return "aliyun"
	}
}

// dict 让模板能把上下文塞进子模板。
func dict(vals ...any) (map[string]any, error) {
	if len(vals)%2 != 0 {
		return nil, fmt.Errorf("dict: odd number of arguments")
	}
	m := make(map[string]any, len(vals)/2)
	for i := 0; i < len(vals); i += 2 {
		m[fmt.Sprint(vals[i])] = vals[i+1]
	}
	return m, nil
}

// formatInt 加千分位，数字大一点好读。
func formatInt(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	out := make([]byte, 0, len(s)+len(s)/3)
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}

// takeItems 截取切片前 n 项。模板里既要处理条目也要处理分类，所以走反射。
func takeItems(n int, items any) any {
	v := reflect.ValueOf(items)
	if v.Kind() != reflect.Slice {
		return items
	}
	if n <= 0 || v.Len() == 0 {
		return v.Slice(0, 0).Interface()
	}
	if n >= v.Len() {
		return items
	}
	return v.Slice(0, n).Interface()
}

func dirCrumbs(qq query) []crumb {
	out := []crumb{{Name: "首页", URL: "/"}}
	if qq.Cat != "" {
		out = append(out, crumb{Name: store.CategoryLabel(qq.Cat), URL: browseURL(qq.Cat, "", qq.Src, qq.Min, qq.Qual, "", qq.Year, qq.Sort, 1)})
	}
	prefix := ""
	for _, part := range strings.Split(strings.Trim(store.NormalizePath(qq.Dir), "/"), "/") {
		if part == "" {
			continue
		}
		if prefix == "" {
			prefix = "/" + part
		} else {
			prefix += "/" + part
		}
		out = append(out, crumb{Name: part, URL: browseURL(qq.Cat, prefix, qq.Src, qq.Min, qq.Qual, "", qq.Year, qq.Sort, 1)})
	}
	return out
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	it, err := s.Store.Get(id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	data, err := s.itemView(r, it, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.mergeAuthView(data, r)
	s.render(w, "item.html", data)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	if !s.canManage(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	p := s.prog.snapshot()
	n, _ := s.Store.Count()
	shares, _ := s.Store.ShareCount()
	p.Version, _ = s.Store.Meta("version")
	p.Updated, _ = s.Store.Meta("updated_at")
	p.Count, p.Shares = n, shares

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(p)
}

// RefreshAsync 后台拉一次目录，重复调用只会触发一次。
func (s *Server) RefreshAsync() bool {
	if !s.prog.tryStart() {
		return false
	}
	go func() {
		if err := s.Refresh(); err != nil {
			log.Printf("refresh failed: %v", err)
			s.prog.set(func(p *progressState) {
				p.Running, p.Error, p.Phase = false, err.Error(), "更新失败"
			})
			return
		}
		s.prog.set(func(p *progressState) {
			p.Running, p.Error, p.Phase = false, "", "就绪"
			p.Finished = time.Now().Format("2006-01-02 15:04")
		})
	}()
	return true
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	if !s.canManage(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	started := s.RefreshAsync()
	// 有 JS 时前端用 fetch 提交并轮询，否则退化成整页跳转。
	if r.Header.Get("X-Requested-With") == "fetch" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"started": started})
		return
	}
	http.Redirect(w, r, "/admin/catalog", http.StatusSeeOther)
}

func (s *Server) Refresh() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	step := func(phase string) {
		s.prog.set(func(p *progressState) { p.Phase = phase })
	}

	step("读取远端版本")
	ver, err := s.Fetcher.RemoteVersion()
	if err != nil {
		log.Printf("version.txt skipped: %v", err)
		ver = "unknown"
	}

	step("下载 index.zip")
	indexZip := filepath.Join(s.DataDir, "index.zip")
	if err := s.Fetcher.DownloadIndex(indexZip); err != nil {
		return err
	}

	step("导入目录")
	n, err := index.ImportZip(indexZip, s.Store)
	if err != nil {
		return err
	}

	step("拉取分享挂载")
	shares := 0
	updateZip := filepath.Join(s.DataDir, "update.zip")
	if err := s.Fetcher.DownloadUpdate(updateZip); err != nil {
		log.Printf("update.zip skipped: %v", err)
	} else if shares, err = index.ImportUpdateZip(updateZip, s.Store); err != nil {
		log.Printf("update.zip import skipped: %v", err)
	}

	step("写入元信息")
	now := time.Now()
	if err := s.Store.SetMeta("version", ver); err != nil {
		return err
	}
	if err := s.Store.SetMeta("updated_at", now.Format("2006-01-02 15:04")); err != nil {
		return err
	}
	if err := s.Store.SetMeta(metaLastRefresh, now.Format(time.RFC3339)); err != nil {
		return err
	}
	log.Printf("index refreshed version=%s items=%d shares=%d", ver, n, shares)
	s.rebuildHomePicks("catalog")
	return nil
}

// homePicks 读半动态缓存：冷启动空表同步算一次；有数据则立刻返回，隔日再异步刷新。
func (s *Server) homePicks() ([]store.Item, error) {
	picks, err := s.Store.ListHomePicks()
	if err != nil {
		return nil, err
	}
	if len(picks) == 0 {
		return s.Store.EnsureHomePicks(time.Now(), store.DefaultHomePicksLimit)
	}
	built, _ := s.Store.HomePicksBuiltAt()
	if store.NeedsHomePicksRebuild(built, time.Now()) {
		s.rebuildHomePicksAsync("stale")
	}
	return picks, nil
}

func (s *Server) rebuildHomePicks(reason string) {
	s.picksMu.Lock()
	if s.picksBuilding {
		s.picksMu.Unlock()
		return
	}
	s.picksBuilding = true
	s.picksMu.Unlock()
	defer func() {
		s.picksMu.Lock()
		s.picksBuilding = false
		s.picksMu.Unlock()
	}()
	n, err := s.Store.RebuildHomePicks(store.DefaultHomePicksLimit)
	if err != nil {
		log.Printf("home picks rebuild failed (%s): %v", reason, err)
		return
	}
	log.Printf("home picks rebuilt %d (%s)", n, reason)
}

func (s *Server) rebuildHomePicksAsync(reason string) {
	go s.rebuildHomePicks(reason)
}

// StartHomePicks 启动时若无今日快照则后台重建，不挡监听。
func (s *Server) StartHomePicks() {
	go func() {
		built, _ := s.Store.HomePicksBuiltAt()
		n, _ := s.Store.HomePicksCount()
		if n == 0 || store.NeedsHomePicksRebuild(built, time.Now()) {
			s.rebuildHomePicks("startup")
		}
	}()
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}
