package web

import (
	"encoding/json"
	"html/template"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"

	"pianmu-nas/internal/pathx"
	"pianmu-nas/internal/queue"
	"pianmu-nas/internal/worker"
)

type Server struct {
	Q      *queue.DB
	W      *worker.Worker
	PanDir string
	SaveDir string
	tpl    *template.Template
}

func New(q *queue.DB, w *worker.Worker, panDir, saveDir string) (*Server, error) {
	tpl, err := template.New("home").Parse(homeHTML)
	if err != nil {
		return nil, err
	}
	return &Server{Q: q, W: w, PanDir: panDir, SaveDir: saveDir, tpl: tpl}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /api/jobs", s.apiList)
	mux.HandleFunc("GET /api/jobs/{id}", s.apiGet)
	mux.HandleFunc("POST /api/jobs", s.apiEnqueue)
	mux.HandleFunc("POST /api/jobs/{id}/pause", s.apiPause)
	mux.HandleFunc("POST /api/jobs/{id}/resume", s.apiResume)
	mux.HandleFunc("POST /api/jobs/{id}/priority", s.apiPrio)
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("POST /enqueue", s.formEnqueue)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func privateSource(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func (s *Server) requireLAN(w http.ResponseWriter, r *http.Request) bool {
	if privateSource(r) {
		return true
	}
	http.Error(w, "forbidden", http.StatusForbidden)
	return false
}

type enqueueReq struct {
	ItemID       int64  `json:"item_id"`
	Title        string `json:"title"`
	ShareID      string `json:"share_id"`
	ShareURL     string `json:"share_url"`
	SharePwd     string `json:"share_pwd"`
	RootFolderID string `json:"root_folder_id"`
	RelPath      string `json:"rel_path"`
	FolderID     string `json:"folder_id"`
	Priority     int    `json:"priority"`
}

func (s *Server) enqueue(req enqueueReq) (int64, error) {
	shareID := pathx.ParseShareID(req.ShareID)
	if shareID == "" {
		shareID = pathx.ParseShareID(req.ShareURL)
	}
	if shareID == "" {
		return 0, errBad("missing share_id")
	}
	if _, err := pathx.ParseRel(req.RelPath); err != nil {
		return 0, errBad(err.Error())
	}
	prio := req.Priority
	if prio <= 0 {
		prio = 10
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = pathx.FolderName("", req.RelPath)
	}
	return s.Q.Insert(queue.Job{
		ItemID:       req.ItemID,
		Title:        title,
		ShareID:      shareID,
		SharePwd:     req.SharePwd,
		RootFolderID: req.RootFolderID,
		RelPath:      strings.TrimSpace(req.RelPath),
		FolderID:     req.FolderID,
		Priority:     prio,
	})
}

type badErr struct{ msg string }

func errBad(m string) error { return &badErr{m} }
func (e *badErr) Error() string { return e.msg }

func (s *Server) apiEnqueue(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	var req enqueueReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", 400)
		return
	}
	id, err := s.enqueue(req)
	if err != nil {
		code := 400
		if _, ok := err.(*badErr); !ok {
			code = 500
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": id})
}

func (s *Server) formEnqueue(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	_ = r.ParseForm()
	_, err := s.enqueue(enqueueReq{
		Title:        r.FormValue("title"),
		ShareID:      r.FormValue("share_id"),
		SharePwd:     r.FormValue("share_pwd"),
		RootFolderID: r.FormValue("root_folder_id"),
		RelPath:      r.FormValue("rel_path"),
		FolderID:     r.FormValue("folder_id"),
	})
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) apiList(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.Q.List(80)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(jobs)
}

func (s *Server) apiGet(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	j, err := s.Q.Get(id)
	if err != nil || j == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(j)
}

func (s *Server) apiPause(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.Q.Pause(id); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s.W.CancelCurrent()
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) apiResume(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.Q.Resume(id); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) apiPrio(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.Q.BumpPriority(id); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.Q.List(80)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	counts, _ := s.Q.Counts()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.Execute(w, map[string]any{
		"Jobs":    jobs,
		"Counts":  counts,
		"PanDir":  s.PanDir,
		"SaveDir": s.SaveDir,
	}); err != nil {
		log.Print(err)
	}
}

const homeHTML = `<!doctype html>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>pianmu NAS 落盘</title>
<style>
body{font:15px/1.45 system-ui,sans-serif;margin:24px;max-width:960px;color:#222}
table{border-collapse:collapse;width:100%}
th,td{border-bottom:1px solid #ddd;padding:6px 8px;text-align:left;vertical-align:top}
.muted{color:#666;font-size:13px}
code{font-size:12px}
form.inline{display:inline}
button{margin-right:4px}
.log{white-space:pre-wrap;font:12px/1.3 ui-monospace,monospace;max-height:6em;overflow:auto;color:#444}
</style>
<h1>pianmu NAS 落盘</h1>
<p class="muted">转存目标 <code>{{.PanDir}}</code> · 本地 <code>{{.SaveDir}}</code> · 只转一条，不用官方 save</p>
<p>
待处理 {{index .Counts "pending"}}
· 转存中 {{index .Counts "saving"}}
· 下载中 {{index .Counts "downloading"}}
· 暂停 {{index .Counts "paused"}}
· 完成 {{index .Counts "done"}}
· 失败 {{index .Counts "failed"}}
</p>
<form method="post" action="/enqueue">
<p>
<input name="title" placeholder="片名" size="16">
<input name="share_id" placeholder="分享ID或链接" size="28" required>
<input name="share_pwd" placeholder="提取码" size="6">
<input name="rel_path" placeholder="RelPath 如 中国/活着.mkv" size="28" required>
<input name="root_folder_id" placeholder="root_folder_id" size="16">
<input name="folder_id" placeholder="深链 folder_id" size="16">
<button>入队</button>
</p>
</form>
<table>
<thead><tr><th>#</th><th>片名</th><th>状态</th><th>云盘路径</th><th></th></tr></thead>
<tbody>
{{range .Jobs}}
<tr>
<td>{{.ID}}</td>
<td>{{.Title}}<div class="muted">{{.RelPath}}</div></td>
<td>{{.Status}}{{if .Error}}<div class="muted">{{.Error}}</div>{{end}}{{if .Log}}<div class="log">{{.Log}}</div>{{end}}</td>
<td><code>{{.PanPath}}</code></td>
<td>
{{if or (eq .Status "pending") (eq .Status "saving") (eq .Status "downloading")}}
<form class="inline" method="post" action="/api/jobs/{{.ID}}/pause"><button>暂停</button></form>
{{end}}
{{if or (eq .Status "paused") (eq .Status "failed")}}
<form class="inline" method="post" action="/api/jobs/{{.ID}}/resume"><button>继续</button></form>
{{end}}
{{if or (eq .Status "pending") (eq .Status "paused")}}
<form class="inline" method="post" action="/api/jobs/{{.ID}}/priority"><button>优先</button></form>
{{end}}
</td>
</tr>
{{else}}
<tr><td colspan="5" class="muted">暂无任务</td></tr>
{{end}}
</tbody>
</table>
<script>setTimeout(function(){location.reload()},4000)</script>
`
