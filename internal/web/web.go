package web

import (
	"embed"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"pianmu/internal/index"
	"pianmu/internal/store"
)

//go:embed templates/*
var templatesFS embed.FS

type Server struct {
	Store   *store.Store
	Fetcher *index.Fetcher
	DataDir string

	tpl *template.Template
	mu  sync.Mutex
}

func New(st *store.Store, fetcher *index.Fetcher, dataDir string) (*Server, error) {
	tpl, err := template.New("").Funcs(template.FuncMap{
		"sourceLabel":   store.SourceLabel,
		"quality":       store.QualityFromPath,
		"categoryLabel": store.CategoryLabel,
		"browseURL":     browseURL,
		"add":           func(a, b int) int { return a + b },
		"initial":       initial,
		"validRating":   store.ValidRating,
		"posterThumb":   store.PosterThumb,
	}).ParseFS(templatesFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{Store: st, Fetcher: fetcher, DataDir: dataDir, tpl: tpl}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /", s.home)
	mux.HandleFunc("GET /item", s.item)
	mux.HandleFunc("POST /refresh", s.refresh)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	cat := strings.TrimSpace(r.URL.Query().Get("cat"))
	dir := strings.TrimSpace(r.URL.Query().Get("dir"))
	src := strings.TrimSpace(r.URL.Query().Get("src"))
	min := strings.TrimSpace(r.URL.Query().Get("min"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}

	browsing := q == "" && (cat != "" || dir != "")
	if q == "" {
		if r.URL.Query().Has("src") {
			if src == "all" {
				src = ""
			}
		} else {
			src = store.DefaultSource(cat)
		}
	}

	var items []store.Item
	var folders []store.Folder
	var picks []store.Item
	var crumbs []crumb
	total := 0
	var err error
	if q != "" {
		items, err = s.Store.Search(q, 80)
	} else if browsing {
		folders, items, total, err = s.Store.Browse(store.BrowseOpts{
			Category:  cat,
			Dir:       dir,
			Source:    src,
			MinRating: store.ParseMinRating(min),
			Page:      page,
			Limit:     60,
		})
		crumbs = dirCrumbs(cat, dir, src, min)
	} else {
		picks, err = s.Store.ListPicks(40)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	pages := (total + 59) / 60
	cats, _ := s.Store.Categories()
	n, _ := s.Store.Count()
	shares, _ := s.Store.ShareCount()
	ver, _ := s.Store.Meta("version")
	updated, _ := s.Store.Meta("updated_at")
	s.render(w, "home.html", map[string]any{
		"Query":      q,
		"Cat":        cat,
		"Dir":        dir,
		"Src":        src,
		"Min":        min,
		"Page":       page,
		"Pages":      pages,
		"Total":      total,
		"Items":      items,
		"Folders":    folders,
		"Picks":      picks,
		"Categories": cats,
		"Crumbs":     crumbs,
		"Browsing":   browsing,
		"Count":      n,
		"Shares":     shares,
		"Version":    ver,
		"Updated":    updated,
	})
}

type crumb struct {
	Name string
	URL  string
}

func browseURL(cat, dir, src, min, q string, page int) string {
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
	if src == "" && q == "" {
		v.Set("src", "all")
	} else if src != "" && src != "aliyun" {
		v.Set("src", src)
	}
	if min != "" {
		v.Set("min", min)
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

func initial(s string) string {
	for _, r := range s {
		return string(r)
	}
	return "?"
}

func dirCrumbs(cat, dir, src, min string) []crumb {
	out := []crumb{{Name: "目录", URL: "/"}}
	if cat != "" {
		out = append(out, crumb{Name: store.CategoryLabel(cat), URL: browseURL(cat, "", src, min, "", 1)})
	}
	prefix := ""
	for _, part := range strings.Split(strings.Trim(store.NormalizePath(dir), "/"), "/") {
		if part == "" {
			continue
		}
		if prefix == "" {
			prefix = "/" + part
		} else {
			prefix += "/" + part
		}
		out = append(out, crumb{Name: part, URL: browseURL(cat, prefix, src, min, "", 1)})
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
	sh, ok, err := s.Store.ResolveShare(it.Path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "item.html", map[string]any{
		"Item":  it,
		"Share": sh,
		"HasShare": ok,
	})
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	if err := s.Refresh(); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) Refresh() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ver, err := s.Fetcher.RemoteVersion()
	if err != nil {
		log.Printf("version.txt skipped: %v", err)
		ver = "unknown"
	}
	indexZip := filepath.Join(s.DataDir, "index.zip")
	if err := s.Fetcher.DownloadIndex(indexZip); err != nil {
		return err
	}
	n, err := index.ImportZip(indexZip, s.Store)
	if err != nil {
		return err
	}
	shares := 0
	updateZip := filepath.Join(s.DataDir, "update.zip")
	if err := s.Fetcher.DownloadUpdate(updateZip); err != nil {
		log.Printf("update.zip skipped: %v", err)
	} else if shares, err = index.ImportUpdateZip(updateZip, s.Store); err != nil {
		log.Printf("update.zip import skipped: %v", err)
	}
	if err := s.Store.SetMeta("version", ver); err != nil {
		return err
	}
	if err := s.Store.SetMeta("updated_at", time.Now().Format("2006-01-02 15:04")); err != nil {
		return err
	}
	log.Printf("index refreshed version=%s items=%d shares=%d", ver, n, shares)
	return nil
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}
