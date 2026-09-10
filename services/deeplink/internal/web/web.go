package web

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"pianmu-deeplink/internal/flow"
	"pianmu-deeplink/internal/pathx"
	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
	"pianmu-deeplink/internal/worker"
)

// Server is a small LAN dashboard for queue progress.
type Server struct {
	Queue   *queue.DB
	Pianmu  *pianmudb.DB // may be nil if only viewing queue
	Worker  *worker.Runner
	DataDir string
	Public  bool // PIANMU_DEEPLINK_PUBLIC=1：关掉入队等写操作

	mu        sync.Mutex
	enqueuing bool
	lastMsg   string
	tpl       *template.Template
}

func New(q *queue.DB, pdb *pianmudb.DB, dataDir string, public bool) (*Server, error) {
	tpl, err := template.New("home").Parse(homeHTML)
	if err != nil {
		return nil, err
	}
	return &Server{Queue: q, Pianmu: pdb, DataDir: dataDir, Public: public, tpl: tpl}, nil
}

// StartInterestSync periodically pulls pianmu deep_link_interest into the local queue.
func (s *Server) StartInterestSync(every time.Duration) {
	if s.Public || s.Pianmu == nil || every <= 0 {
		return
	}
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		s.runInterestEnqueue("auto")
		for range t.C {
			s.runInterestEnqueue("auto")
		}
	}()
}

func (s *Server) runInterestEnqueue(reason string) {
	s.mu.Lock()
	if s.enqueuing {
		s.mu.Unlock()
		return
	}
	s.enqueuing = true
	s.lastMsg = reason + " sync interest…"
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.enqueuing = false
		s.mu.Unlock()
	}()
	stats, err := flow.EnqueueInterest(s.Pianmu, s.Queue, 100)
	if err != nil {
		s.mu.Lock()
		s.lastMsg = "sync failed: " + err.Error()
		s.mu.Unlock()
		log.Printf("interest sync: %v", err)
		return
	}
	_ = s.Queue.SetMeta("last_enqueue_at", time.Now().In(time.Local).Format("2006-01-02 15:04:05"))
	msg := fmt.Sprintf("%s sync: inserted=%d auto_root=%d have_dl=%d queued=%d interest=%d",
		reason, stats.Inserted, stats.AutoRoot, stats.SkippedHaveDL, stats.SkippedQueued, stats.Candidates)
	s.mu.Lock()
	s.lastMsg = msg
	s.mu.Unlock()
	log.Print(msg)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /api/status", s.apiStatus)
	mux.HandleFunc("POST /api/scan-item", s.scanItemPost)
	mux.HandleFunc("GET /export.csv", s.exportCSV)
	mux.HandleFunc("POST /enqueue", s.enqueuePost)
	mux.HandleFunc("POST /scan", s.scanPost)
	mux.HandleFunc("POST /scan/{id}/pause", s.scanPause)
	mux.HandleFunc("POST /scan/{id}/resume", s.scanResume)
	mux.HandleFunc("GET /{$}", s.home)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// scanItemPost enqueues a single item path for deep-link scanning.
// JSON body: {"path":"..."} and/or {"item_id":123}. LAN only; used by pianmu.
func (s *Server) scanItemPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if s.Public || s.Pianmu == nil {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "forbidden"})
		return
	}
	if !isPrivate(r) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "LAN only"})
		return
	}

	var body struct {
		Path   string `json:"path"`
		ItemID int64  `json:"item_id"`
		Title  string `json:"title"`
		Source string `json:"source"`
	}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
	} else {
		_ = r.ParseForm()
		body.Path = r.FormValue("path")
		body.Title = r.FormValue("title")
		body.Source = r.FormValue("source")
		body.ItemID, _ = strconv.ParseInt(r.FormValue("item_id"), 10, 64)
	}

	it := pianmudb.Item{
		ID:     body.ItemID,
		Path:   strings.TrimSpace(body.Path),
		Title:  strings.TrimSpace(body.Title),
		Source: strings.TrimSpace(body.Source),
	}
	if it.ID > 0 {
		got, ok, err := s.Pianmu.GetItem(it.ID)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "条目不存在"})
			return
		}
		if it.Path == "" {
			it.Path = got.Path
		}
		if it.Title == "" {
			it.Title = got.Title
		}
		if it.Source == "" {
			it.Source = got.Source
		}
		it.ID = got.ID
	} else if it.Path != "" {
		if got, ok, err := s.Pianmu.GetItemByPath(it.Path); err == nil && ok {
			it.ID = got.ID
			if it.Title == "" {
				it.Title = got.Title
			}
			if it.Source == "" {
				it.Source = got.Source
			}
			it.Path = got.Path
		}
	}
	if it.Path == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "需要 path 或 item_id"})
		return
	}

	res, err := flow.EnqueueItem(s.Pianmu, s.Queue, it)
	if res.OK && s.Worker != nil && (res.Status == "inserted" || res.Status == "bumped") {
		fid, st, rerr := s.Worker.RunNow(res.Path)
		if rerr != nil {
			res.OK = false
			res.Status = "error"
			res.Message = "定位失败：" + rerr.Error()
			err = rerr
		} else if st == "ok" {
			res.Status = "ok"
			res.FolderID = fid
			res.Message = "已定位并写入精确位置"
			err = nil
		} else if st == "not_pending" {
			// 可能被后台 worker 抢先处理完
			if fid, ok, gerr := s.Pianmu.GetDeepLink(res.Path); gerr == nil && ok {
				res.Status = "ok"
				res.FolderID = fid
				res.Message = "已定位并写入精确位置"
				err = nil
			} else {
				res.Message = "已加入队列，后台正在处理"
			}
		}
	}
	status := http.StatusOK
	if err != nil && !res.OK {
		switch res.Status {
		case "invalid", "no_share", "bad_driver", "skipped_root", "error":
			status = http.StatusBadRequest
		default:
			if res.Status == "" {
				status = http.StatusInternalServerError
			} else {
				status = http.StatusBadRequest
			}
		}
	}
	s.mu.Lock()
	s.lastMsg = res.Message
	s.mu.Unlock()
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(res)
}

type statusPayload struct {
	Total         int            `json:"total"`
	Counts        map[string]int `json:"counts"`
	LastEnqueueAt string         `json:"last_enqueue_at"`
	Enqueuing     bool           `json:"enqueuing"`
	LastMsg       string         `json:"last_msg"`
	CanEnqueue    bool           `json:"can_enqueue"`
	Recent        []jobView      `json:"recent,omitempty"`
	Runs          []runView      `json:"runs,omitempty"`
}

type jobView struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Path       string `json:"path"`
	RelPath    string `json:"rel_path"`
	Status     string `json:"status"`
	ShareURL   string `json:"share_url"`
	HasPwd     bool   `json:"has_pwd"`
	FolderID   string `json:"folder_id"`
	ErrorCode  string `json:"error_code,omitempty"`
	ErrorDetail string `json:"error_detail,omitempty"`
	FailReason string `json:"fail_reason,omitempty"`
	UpdatedAt  string `json:"updated_at"`
}

type runView struct {
	ID         int64  `json:"id"`
	ShareID    string `json:"share_id"`
	FolderID   string `json:"folder_id"`
	ShareURL   string `json:"share_url"`
	MountPath  string `json:"mount_path"`
	Status     string `json:"status"`
	FailStreak int    `json:"fail_streak"`
	LastError  string `json:"last_error"`
	FailReason string `json:"fail_reason,omitempty"`
	JobsTotal  int    `json:"jobs_total"`
	JobsOK     int    `json:"jobs_ok"`
	JobsFail   int    `json:"jobs_fail"`
	UpdatedAt  string `json:"updated_at"`
	CanPause   bool   `json:"can_pause"`
	CanResume  bool   `json:"can_resume"`
}

// formatFailReason turns stored error_code/detail into a short Chinese explanation.
func formatFailReason(code, detail string) string {
	code = strings.TrimSpace(code)
	detail = strings.TrimSpace(detail)
	if code == "" && detail != "" {
		if c, d, ok := strings.Cut(detail, ": "); ok {
			code, detail = strings.TrimSpace(c), strings.TrimSpace(d)
		}
	}
	label := map[string]string{
		"share_invalid":   "分享无效、过期或已取消",
		"auth_required":   "提取码错误，或需要登录验证",
		"rate_limited":    "请求过频，被阿里云限流",
		"captcha_blocked": "触发验证码 / 风控，暂时扫不了",
		"not_found":       "分享里找不到这条相对路径",
		"write_error":     "解析成功但写入深链失败",
		"http_error":      "调用分享接口 HTTP 失败",
		"token_empty":     "拿不到 share_token",
		"mount_missing":   "pianmu 里找不到对应分享挂载",
		"cleared":         "深链已被清理",
	}
	if l, ok := label[code]; ok {
		if detail != "" && detail != code {
			return l + " — " + detail
		}
		return l
	}
	if code != "" && detail != "" {
		return code + " — " + detail
	}
	if detail != "" {
		return detail
	}
	return code
}

func (s *Server) snapshot(includeRecent bool) (statusPayload, error) {
	total, err := s.Queue.Total()
	if err != nil {
		return statusPayload{}, err
	}
	counts, err := s.Queue.StatusCounts()
	if err != nil {
		return statusPayload{}, err
	}
	last, _ := s.Queue.Meta("last_enqueue_at")
	s.mu.Lock()
	enqueuing := s.enqueuing
	msg := s.lastMsg
	s.mu.Unlock()
	p := statusPayload{
		Total:         total,
		Counts:        counts,
		LastEnqueueAt: last,
		Enqueuing:     enqueuing,
		LastMsg:       msg,
		CanEnqueue:    !s.Public && s.Pianmu != nil,
	}
	runs, err := s.Queue.ListRuns(30)
	if err != nil {
		return p, err
	}
	for _, r := range runs {
		p.Runs = append(p.Runs, runView{
			ID: r.ID, ShareID: r.ShareID, FolderID: r.FolderID, ShareURL: r.ShareURL,
			MountPath: r.MountPath, Status: r.Status, FailStreak: r.FailStreak,
			LastError: r.LastError, FailReason: formatFailReason("", r.LastError),
			JobsTotal: r.JobsTotal, JobsOK: r.JobsOK, JobsFail: r.JobsFail,
			UpdatedAt: r.UpdatedAt,
			CanPause:  r.Status == "pending" || r.Status == "running",
			CanResume: r.Status == "paused",
		})
	}
	if includeRecent {
		jobs, err := s.Queue.ListRecent(50)
		if err != nil {
			return p, err
		}
		for _, j := range jobs {
			p.Recent = append(p.Recent, jobView{
				ID: j.ID, Title: j.Title, Path: j.Path, RelPath: j.RelPath,
				Status: j.Status, FolderID: j.FolderID, UpdatedAt: j.UpdatedAt,
				HasPwd: j.SharePwd != "",
				ShareURL: pathx.ShareDeepURL(j.Driver, j.ShareID, j.RootFolderID, ""),
				ErrorCode: j.ErrorCode, ErrorDetail: j.ErrorDetail,
				FailReason: formatFailReason(j.ErrorCode, j.ErrorDetail),
			})
		}
	}
	return p, nil
}

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	p, err := s.snapshot(r.URL.Query().Get("recent") == "1")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(p)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	p, err := s.snapshot(true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	order := []string{"pending", "needs_review", "ok", "skipped", "not_found", "share_invalid", "error", "running", "captcha_blocked", "auth_required", "rate_limited"}
	type row struct {
		Status string
		Count  int
	}
	var rows []row
	seen := map[string]bool{}
	for _, st := range order {
		if n, ok := p.Counts[st]; ok {
			rows = append(rows, row{st, n})
			seen[st] = true
		}
	}
	for st, n := range p.Counts {
		if !seen[st] {
			rows = append(rows, row{st, n})
		}
	}
	flash := r.URL.Query().Get("msg")
	flashErr := r.URL.Query().Get("err")
	data := map[string]any{
		"Total":         p.Total,
		"Rows":          rows,
		"LastEnqueueAt": p.LastEnqueueAt,
		"Enqueuing":     p.Enqueuing,
		"LastMsg":       p.LastMsg,
		"CanEnqueue":    p.CanEnqueue,
		"Recent":        p.Recent,
		"Runs":          p.Runs,
		"PrivateOK":     isPrivate(r),
		"Flash":         flash,
		"FlashErr":      flashErr,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.tpl.Execute(w, data); err != nil {
		log.Printf("template: %v", err)
	}
}

func (s *Server) exportCSV(w http.ResponseWriter, _ *http.Request) {
	jobs, err := s.Queue.ListByStatuses([]string{"pending", "needs_review"}, 10000)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="deeplink-review.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"path", "folder_id", "title", "rel_path", "find_name", "mount_path",
		"share_id", "share_url", "has_pwd", "root_folder_id", "status", "action",
	})
	for _, j := range jobs {
		hasPwd := "0"
		if j.SharePwd != "" {
			hasPwd = "1"
		}
		findName := pathx.MediaFileName(j.Path)
		shareURL := pathx.ShareDeepURL(j.Driver, j.ShareID, j.RootFolderID, "")
		action := "Open share_url; walk rel_path; paste /folder/{id} into folder_id; deeplink commit"
		if findName != "" {
			action = "Flat file: open folder, Ctrl+F find_name; paste parent /folder/{id}; " + action
		}
		if j.SharePwd != "" {
			action = "Copy extract code from pianmu first; " + action
		}
		_ = cw.Write([]string{
			j.Path, j.FolderID, j.Title, j.RelPath, findName, j.MountPath,
			j.ShareID, shareURL, hasPwd, j.RootFolderID, j.Status, action,
		})
	}
	cw.Flush()
}

func (s *Server) enqueuePost(w http.ResponseWriter, r *http.Request) {
	if s.Public || s.Pianmu == nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !isPrivate(r) {
		http.Error(w, "forbidden: LAN only", http.StatusForbidden)
		return
	}
	go s.runInterestEnqueue("manual")

	if r.Header.Get("X-Requested-With") == "fetch" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"started": true})
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) scanPost(w http.ResponseWriter, r *http.Request) {
	if s.Public || s.Pianmu == nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !isPrivate(r) {
		http.Error(w, "forbidden: LAN only", http.StatusForbidden)
		return
	}
	rawURL := readScanURL(r)
	wantJSON := r.Header.Get("X-Requested-With") == "fetch" ||
		strings.Contains(r.Header.Get("Accept"), "application/json")

	if rawURL == "" {
		msg := "请粘贴带 /folder/ 的阿里云分享链接"
		if wantJSON {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
			return
		}
		http.Redirect(w, r, "/?err="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}

	res, err := flow.BeginFolderScan(s.Pianmu, s.Queue, rawURL)
	if err != nil {
		status := http.StatusBadRequest
		msg := err.Error()
		if res.AlreadyActive || errors.Is(err, queue.ErrRunActive) {
			status = http.StatusConflict
			if res.Message != "" {
				msg = res.Message
			}
		} else if res.Message != "" {
			msg = res.Message
		}
		s.mu.Lock()
		s.lastMsg = msg
		s.mu.Unlock()
		if wantJSON {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": false, "error": msg, "already_active": res.AlreadyActive,
				"run_id": res.Run.ID,
			})
			return
		}
		http.Redirect(w, r, "/?err="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}
	runID := res.Run.ID
	s.mu.Lock()
	s.lastMsg = res.Message
	s.mu.Unlock()
	go func() {
		filled, ferr := flow.FillFolderRun(s.Pianmu, s.Queue, runID)
		s.mu.Lock()
		if ferr != nil {
			s.lastMsg = "入队失败: " + ferr.Error()
			log.Printf("fill run #%d: %v", runID, ferr)
		} else {
			s.lastMsg = filled.Message
			log.Print(filled.Message)
		}
		s.mu.Unlock()
	}()
	if wantJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "message": res.Message, "run_id": runID, "accepted": true,
		})
		return
	}
	http.Redirect(w, r, "/?msg="+url.QueryEscape(res.Message), http.StatusSeeOther)
}

func readScanURL(r *http.Request) string {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") {
		var body struct {
			URL string `json:"url"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
		return strings.TrimSpace(body.URL)
	}
	_ = r.ParseMultipartForm(4 << 20)
	if v := strings.TrimSpace(r.FormValue("url")); v != "" {
		return v
	}
	return strings.TrimSpace(r.PostFormValue("url"))
}

func (s *Server) scanPause(w http.ResponseWriter, r *http.Request) {
	s.scanControl(w, r, true)
}

func (s *Server) scanResume(w http.ResponseWriter, r *http.Request) {
	s.scanControl(w, r, false)
}

func (s *Server) scanControl(w http.ResponseWriter, r *http.Request, pause bool) {
	if s.Public {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !isPrivate(r) {
		http.Error(w, "forbidden: LAN only", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	wantJSON := r.Header.Get("X-Requested-With") == "fetch"
	var msg string
	if pause {
		err = s.Queue.PauseRun(id, "手动暂停")
		msg = fmt.Sprintf("已暂停 run #%d", id)
	} else {
		err = s.Queue.ResumeRun(id)
		msg = fmt.Sprintf("已继续 run #%d", id)
	}
	if err != nil {
		msg = err.Error()
		if wantJSON {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/?err="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}
	s.mu.Lock()
	s.lastMsg = msg
	s.mu.Unlock()
	if wantJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "message": msg})
		return
	}
	http.Redirect(w, r, "/?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func isPrivate(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// RFC1918 + Docker bridge-ish 172.16/12
		if ip4[0] == 10 {
			return true
		}
		if ip4[0] == 192 && ip4[1] == 168 {
			return true
		}
		if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
			return true
		}
	}
	return false
}

func PublicMode() bool {
	v := strings.TrimSpace(os.Getenv("PIANMU_DEEPLINK_PUBLIC"))
	return v == "1" || strings.EqualFold(v, "true")
}

const homeHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
  <title>pianmu 深链队列</title>
  <style>
    :root {
      --bg: #f5f6f8; --surface: #fff; --line: #dfe3e9; --text: #16191d;
      --muted: #6f7885; --acc: #2f6bff; --ok: #12a06f; --warn: #b7791f; --danger: #d64545;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
      background: var(--bg); color: var(--text); font-size: 15px; line-height: 1.5;
    }
    .wrap { max-width: 960px; margin: 0 auto; padding: 1.25rem 1rem 3rem; }
    h1 { font-size: 1.35rem; margin: 0 0 .35rem; }
    .sub { color: var(--muted); font-size: .9rem; margin: 0 0 1.2rem; }
    .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: .55rem; margin-bottom: 1rem; }
    .card {
      background: var(--surface); border: 1px solid var(--line); border-radius: 10px;
      padding: .7rem .75rem;
    }
    .card .k { color: var(--muted); font-size: .75rem; }
    .card .v { font-size: 1.25rem; font-weight: 700; font-variant-numeric: tabular-nums; }
    .card.pending .v { color: var(--acc); }
    .card.ok .v { color: var(--ok); }
    .card.error .v, .card.not_found .v, .card.share_invalid .v { color: var(--danger); }
    .card.needs_review .v { color: var(--warn); }
    .bar {
      display: flex; flex-wrap: wrap; gap: .5rem; align-items: center;
      margin: 0 0 1rem;
    }
    .btn {
      border: 1px solid var(--line); background: var(--surface); color: var(--text);
      border-radius: 9px; padding: .55rem .9rem; font: inherit; font-weight: 550; cursor: pointer;
      text-decoration: none; display: inline-flex; align-items: center;
    }
    .btn.primary { background: var(--acc); border-color: var(--acc); color: #fff; }
    .btn:disabled { opacity: .55; cursor: not-allowed; }
    .msg { color: var(--muted); font-size: .88rem; }
    .flash { padding: .65rem .8rem; border-radius: 9px; margin: 0 0 1rem; font-size: .9rem; }
    .flash.ok { background: #e8f7ef; color: #0d6b45; }
    .flash.err { background: #fdecec; color: #a12828; }
    .scan-box {
      background: var(--surface); border: 1px solid var(--line); border-radius: 10px;
      padding: .85rem 1rem; margin: 0 0 1rem;
    }
    .scan-box label { display: block; font-weight: 600; margin-bottom: .35rem; }
    .scan-box input[type=url], .scan-box input[type=text] {
      width: 100%; font: inherit; padding: .55rem .65rem; border: 1px solid var(--line);
      border-radius: 8px; margin-bottom: .55rem;
    }
    .scan-row { display: flex; flex-wrap: wrap; gap: .5rem; align-items: center; }
    .btn.warn { background: #fff8e8; border-color: #e6c56e; }
    .btn.ok { background: #e8f7ef; border-color: #8fd4b0; }
    h2 { font-size: 1.05rem; margin: 1.4rem 0 .55rem; }
    table { width: 100%; border-collapse: collapse; background: var(--surface); border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
    th, td { text-align: left; padding: .55rem .65rem; border-bottom: 1px solid var(--line); font-size: .86rem; vertical-align: top; }
    th { color: var(--muted); font-weight: 600; background: #fafbfc; }
    tr:last-child td { border-bottom: 0; }
    .st { font-weight: 650; font-size: .78rem; }
    .st.paused { color: var(--warn); }
    .st.running { color: var(--acc); }
    .st.done { color: var(--ok); }
    .st.error, .fail { color: var(--danger); }
    .path { word-break: break-all; color: var(--muted); font-size: .78rem; font-family: ui-monospace, Consolas, monospace; }
    .fail-reason { word-break: break-word; color: var(--danger); font-size: .82rem; margin-top: .2rem; line-height: 1.35; }
    a { color: var(--acc); }
    .hint { color: var(--muted); font-size: .84rem; margin-top: 1rem; }
    .acts-inline { display: flex; flex-wrap: wrap; gap: .35rem; }
    .acts-inline form { margin: 0; }
    .acts-inline .btn { padding: .35rem .6rem; font-size: .8rem; }
  </style>
</head>
<body>
  <main class="wrap">
    <h1>深链扫描队列</h1>
    <p class="sub">pianmu-deeplink · 按分享文件夹扫描 · 共 {{.Total}} 条任务
      {{if .LastEnqueueAt}} · 上次入队 {{.LastEnqueueAt}}{{end}}
    </p>

    {{if .FlashErr}}<div class="flash err">{{.FlashErr}}</div>{{end}}
    {{if .Flash}}<div class="flash ok">{{.Flash}}</div>{{end}}

    {{if and .CanEnqueue .PrivateOK}}
    <div class="scan-box">
      <label for="scan-url">粘贴有效的阿里云分享文件夹链接</label>
      <form id="scan" method="post" action="/scan">
        <input id="scan-url" name="url" type="text" required autocomplete="off" spellcheck="false" placeholder="https://www.alipan.com/s/…/folder/…">
        <div class="scan-row">
          <button class="btn primary" type="submit">开始扫描此文件夹</button>
          <span class="msg">会关联该分享下尚未有深链的条目；已在跑的同一 folder 会提示。</span>
        </div>
      </form>
    </div>
    {{end}}

    <div class="cards">
      <div class="card"><div class="k">合计</div><div class="v">{{.Total}}</div></div>
      {{range .Rows}}
      <div class="card {{.Status}}"><div class="k">{{.Status}}</div><div class="v">{{.Count}}</div></div>
      {{end}}
    </div>

    <div class="bar">
      <a class="btn" href="/export.csv">导出待填 CSV</a>
      <a class="btn" href="/api/status?recent=1">JSON</a>
      {{if and .CanEnqueue .PrivateOK}}
      <form id="enq" method="post" action="/enqueue" style="margin:0">
        <button class="btn" type="submit" id="enq-btn" {{if .Enqueuing}}disabled{{end}}>
          {{if .Enqueuing}}同步中…{{else}}同步兴趣入队{{end}}
        </button>
      </form>
      {{end}}
      <span class="msg" id="msg">{{.LastMsg}}</span>
    </div>

    <h2>文件夹扫描任务</h2>
    <table>
      <thead>
        <tr><th>状态</th><th>分享文件夹</th><th>进度</th><th>操作</th></tr>
      </thead>
      <tbody>
        {{range .Runs}}
        <tr>
          <td><span class="st {{.Status}}">{{.Status}}</span>
            {{if ge .FailStreak 1}}<div class="path">连续失败 {{.FailStreak}}/5</div>{{end}}
            {{if .FailReason}}<div class="fail-reason">{{.FailReason}}</div>{{else if .LastError}}<div class="fail-reason">{{.LastError}}</div>{{end}}
          </td>
          <td>
            <div class="path">{{.MountPath}}</div>
            <div class="path">{{.ShareID}} / {{.FolderID}}</div>
            {{if .ShareURL}}<div><a href="{{.ShareURL}}" target="_blank" rel="noreferrer">打开链接</a></div>{{end}}
            <div class="path">{{.UpdatedAt}}</div>
          </td>
          <td>{{.JobsOK}} / {{.JobsTotal}} 成功 · 失败 {{.JobsFail}}</td>
          <td class="acts-inline">
            {{if .CanPause}}
            <form method="post" action="/scan/{{.ID}}/pause"><button class="btn warn" type="submit">暂停</button></form>
            {{end}}
            {{if .CanResume}}
            <form method="post" action="/scan/{{.ID}}/resume"><button class="btn ok" type="submit">继续</button></form>
            {{end}}
          </td>
        </tr>
        {{else}}
        <tr><td colspan="4">还没有文件夹扫描。把片目条目页上的官方分享 <code>/folder/…</code> 链接粘贴到上方开始。</td></tr>
        {{end}}
      </tbody>
    </table>

    <h2>最近任务</h2>
    <table>
      <thead>
        <tr><th>状态</th><th>标题</th><th>相对路径</th><th>失败原因</th><th>更新</th></tr>
      </thead>
      <tbody>
        {{range .Recent}}
        <tr>
          <td><span class="st {{.Status}}">{{.Status}}</span>
            {{if .ErrorCode}}<div class="path">{{.ErrorCode}}</div>{{end}}
          </td>
          <td>
            <div>{{if .Title}}{{.Title}}{{else}}—{{end}}</div>
            <div class="path">{{.Path}}</div>
            {{if .ShareURL}}<div><a href="{{.ShareURL}}" target="_blank" rel="noreferrer">打开分享</a>{{if .HasPwd}} · 需提取码{{end}}</div>{{end}}
            {{if .FolderID}}<div class="path">folder {{.FolderID}}</div>{{end}}
          </td>
          <td class="path">{{if .RelPath}}{{.RelPath}}{{else}}（挂载根）{{end}}</td>
          <td>{{if .FailReason}}<div class="fail-reason">{{.FailReason}}</div>{{else if or (eq .Status "error") (eq .Status "not_found") (eq .Status "share_invalid") (eq .Status "captcha_blocked") (eq .Status "auth_required") (eq .Status "rate_limited")}}<span class="fail">（无详情）</span>{{else}}—{{end}}</td>
          <td>{{.UpdatedAt}}</td>
        </tr>
        {{else}}
        <tr><td colspan="5">队列还是空的。粘贴分享文件夹链接，或同步兴趣入队。</td></tr>
        {{end}}
      </tbody>
    </table>
    <p class="hint">Worker 按安全间隔自动解析。连续 5 次失败会暂停该文件夹；可点「继续」。失败原因会留在本页便于排查。提取码不会出现在页面上。</p>
  </main>
  <script>
    (function () {
      var scan = document.getElementById("scan");
      if (scan) {
        scan.addEventListener("submit", function (ev) {
          ev.preventDefault();
          var input = document.getElementById("scan-url");
          var raw = (input && input.value || "").trim();
          if (!raw) {
            alert("请先粘贴分享文件夹链接");
            return;
          }
          fetch("/scan", {
            method: "POST",
            headers: {
              "Content-Type": "application/json; charset=utf-8",
              "X-Requested-With": "fetch",
              "Accept": "application/json"
            },
            body: JSON.stringify({ url: raw })
          })
            .then(function (r) { return r.json().then(function (j) { return { ok: r.ok, status: r.status, j: j }; }); })
            .then(function (x) {
              if (!x.ok) {
                alert(x.j.error || ("失败 " + x.status));
                return;
              }
              location.href = "/?msg=" + encodeURIComponent(x.j.message || "已开始");
            })
            .catch(function (e) { alert("请求失败：" + e.message); });
        });
      }
      var form = document.getElementById("enq");
      var btn = document.getElementById("enq-btn");
      var msg = document.getElementById("msg");
      if (!form) return;
      form.addEventListener("submit", function (ev) {
        ev.preventDefault();
        if (btn) { btn.disabled = true; btn.textContent = "同步中…"; }
        fetch("/enqueue", { method: "POST", headers: { "X-Requested-With": "fetch" } })
          .then(function (r) {
            if (!r.ok) throw new Error(r.statusText || String(r.status));
            if (msg) msg.textContent = "已提交同步，几秒后刷新…";
            setTimeout(function () { location.reload(); }, 2500);
          })
          .catch(function (e) {
            if (msg) msg.textContent = "同步失败：" + e.message;
            if (btn) { btn.disabled = false; btn.textContent = "同步兴趣入队"; }
          });
      });
      setInterval(function () {
        fetch("/api/status").then(function (r) { return r.json(); }).then(function (p) {
          if (p.enqueuing && btn) { btn.disabled = true; btn.textContent = "同步中…"; }
          if (p.last_msg && msg) msg.textContent = p.last_msg;
        }).catch(function () {});
      }, 4000);
    })();
  </script>
</body>
</html>
`

