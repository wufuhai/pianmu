package web

import (
	"encoding/json"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"pianmu-nas/internal/alicfg"
	"pianmu-nas/internal/install"
	"pianmu-nas/internal/pathx"
	"pianmu-nas/internal/queue"
	"pianmu-nas/internal/settings"
	"pianmu-nas/internal/worker"
)

type Options struct {
	DataDir string
	Q       *queue.DB
	W       *worker.Worker
}

type Server struct {
	dataDir string
	Q       *queue.DB
	W       *worker.Worker
	tpl     *template.Template
}

func New(opt Options) (*Server, error) {
	tpl, err := template.New("nas").Parse(homeHTML + settingsHTML)
	if err != nil {
		return nil, err
	}
	return &Server{dataDir: opt.DataDir, Q: opt.Q, W: opt.W, tpl: tpl}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /api/status", s.apiStatus)
	mux.HandleFunc("GET /api/jobs", s.apiList)
	mux.HandleFunc("GET /api/jobs/{id}", s.apiGet)
	mux.HandleFunc("POST /api/jobs", s.apiEnqueue)
	mux.HandleFunc("POST /api/jobs/{id}/pause", s.apiPause)
	mux.HandleFunc("POST /api/jobs/{id}/resume", s.apiResume)
	mux.HandleFunc("POST /api/jobs/{id}/priority", s.apiPrio)
	mux.HandleFunc("POST /api/install-cli", s.apiInstallCLI)
	mux.HandleFunc("GET /settings", s.settingsPage)
	mux.HandleFunc("POST /settings", s.settingsSave)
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

func (s *Server) currentSettings() settings.Settings {
	return settings.MergeEnv(s.dataDir)
}

func (s *Server) applySettings(st settings.Settings) {
	bin := strings.TrimSpace(st.Bin)
	if bin == "" {
		bin = install.BinPath(s.dataDir)
	}
	s.W.SetConfig(worker.Config{
		Bin:       bin,
		ConfigDir: st.ConfigDir,
		PanDir:    st.PanDir,
		SaveDir:   st.SaveDir,
	})
}

func (s *Server) pageData(msg string) map[string]any {
	st := s.currentSettings()
	bin := strings.TrimSpace(st.Bin)
	if bin == "" {
		bin = install.BinPath(s.dataDir)
	}
	cli := install.Inspect(s.dataDir, bin)
	login := alicfg.LoginStatus(st.ConfigDir)
	return map[string]any{
		"Settings": st,
		"CLI":      cli,
		"Login":    login,
		"Message":  msg,
	}
}

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	st := s.currentSettings()
	bin := strings.TrimSpace(st.Bin)
	if bin == "" {
		bin = install.BinPath(s.dataDir)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"settings": st,
		"cli":      install.Inspect(s.dataDir, bin),
		"login":    alicfg.LoginStatus(st.ConfigDir),
	})
}

func (s *Server) apiInstallCLI(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	force := r.FormValue("force") == "1"
	bin, err := install.Ensure(s.dataDir, force)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(500)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	st := s.currentSettings()
	if strings.TrimSpace(os.Getenv("PIANMU_NAS_BIN")) == "" {
		st.Bin = bin
		_ = settings.Save(s.dataDir, st)
	}
	s.applySettings(st)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "bin": bin, "cli": install.Inspect(s.dataDir, bin)})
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
	data := s.pageData("")
	data["Jobs"] = jobs
	data["Counts"] = counts
	cfg := s.W.Config()
	data["PanDir"] = cfg.PanDir
	data["SaveDir"] = cfg.SaveDir
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, "home", data); err != nil {
		log.Print(err)
	}
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	data := s.pageData("")
	if r.URL.Query().Get("saved") == "1" {
		data["Saved"] = true
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, "settings", data); err != nil {
		log.Print(err)
	}
}

func (s *Server) settingsSave(w http.ResponseWriter, r *http.Request) {
	if !s.requireLAN(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	cur := s.currentSettings()
	st := settings.Settings{
		ConfigDir:   strings.TrimSpace(r.FormValue("config_dir")),
		Bin:         strings.TrimSpace(r.FormValue("bin")),
		PanDir:      strings.TrimSpace(r.FormValue("pan_dir")),
		PanFolderID: strings.TrimSpace(r.FormValue("pan_folder_id")),
		SaveDir:     strings.TrimSpace(r.FormValue("save_dir")),
	}
	if st.ConfigDir == "" {
		st.ConfigDir = cur.ConfigDir
	}
	if st.PanDir == "" {
		st.PanDir = cur.PanDir
	}
	if st.SaveDir == "" {
		st.SaveDir = cur.SaveDir
	}
	if strings.TrimSpace(os.Getenv("PIANMU_NAS_BIN")) != "" {
		st.Bin = cur.Bin
	}
	if err := settings.Save(s.dataDir, st); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if err := os.MkdirAll(st.ConfigDir, 0o700); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if err := os.MkdirAll(st.SaveDir, 0o755); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	s.applySettings(settings.MergeEnv(s.dataDir))
	http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
}

const homeHTML = `{{define "home"}}<!doctype html>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>pianmu NAS 落盘</title>
<style>
body{font:15px/1.45 system-ui,sans-serif;margin:24px;max-width:960px;color:#222}
table{border-collapse:collapse;width:100%}
th,td{border-bottom:1px solid #ddd;padding:6px 8px;text-align:left;vertical-align:top}
.muted{color:#666;font-size:13px}
.ok{color:#0a7}
.warn{color:#a60}
code{font-size:12px}
form.inline{display:inline}
button{margin-right:4px}
.log{white-space:pre-wrap;font:12px/1.3 ui-monospace,monospace;max-height:6em;overflow:auto;color:#444}
.card{border:1px solid #ddd;border-radius:8px;padding:12px 14px;margin:12px 0}
nav a{margin-right:12px}
</style>
<nav><a href="/">队列</a><a href="/settings">设置</a></nav>
<h1>pianmu NAS 落盘</h1>
<div class="card">
<p><strong>CLI</strong>
{{if .CLI.Exists}}<span class="ok">已安装</span>{{else}}<span class="warn">未安装</span>{{end}}
· <code>{{.CLI.BinPath}}</code>
{{if .CLI.Version}}· {{.CLI.Version}}{{end}}
</p>
<p><strong>登录</strong> {{.Login.Message}}</p>
<p class="muted">转存 <code>{{.PanDir}}</code> · 本地 <code>{{.SaveDir}}</code> · 只转一条，不用官方 save</p>
</div>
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
{{end}}`

const settingsHTML = `{{define "settings"}}<!doctype html>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>NAS 设置 · pianmu</title>
<style>
body{font:15px/1.45 system-ui,sans-serif;margin:24px;max-width:720px;color:#222}
label{display:block;margin:12px 0 4px;font-weight:600}
input[type=text]{width:100%;box-sizing:border-box;padding:8px;font:inherit}
.muted{color:#666;font-size:13px}
.ok{color:#0a7}
.warn{color:#a60}
.card{border:1px solid #ddd;border-radius:8px;padding:12px 14px;margin:12px 0}
nav a{margin-right:12px}
button{padding:8px 14px;font:inherit;cursor:pointer}
</style>
<nav><a href="/">队列</a><strong>设置</strong></nav>
<h1>NAS 设置</h1>
{{if .Saved}}<p class="ok">已保存</p>{{end}}
<div class="card">
<p><strong>CLI</strong>
{{if .CLI.Exists}}<span class="ok">已安装</span>{{else}}<span class="warn">未安装</span>{{end}}
· <code>{{.CLI.BinPath}}</code>
{{if .CLI.Version}}<br>{{.CLI.Version}}{{else if .CLI.VersionErr}}<br><span class="warn">{{.CLI.VersionErr}}</span>{{end}}
</p>
<p><strong>登录</strong> {{.Login.Message}}</p>
<p class="muted">网页扫码登录为 P1；目前请在 NAS 上对官方 aliyunpan 执行 <code>login</code>（授权 + 扫码两次），配置写入下方「配置目录」。</p>
<p>
<button type="button" id="install-btn">安装 / 更新 CLI</button>
<span id="install-msg" class="muted"></span>
</p>
</div>
<form method="post" action="/settings">
<label>配置目录 <span class="muted">ALIYUNPAN_CONFIG_DIR</span></label>
<input type="text" name="config_dir" value="{{.Settings.ConfigDir}}" required>
<label>CLI 路径 <span class="muted">留空则用 {data}/bin/aliyunpan；环境变量 PIANMU_NAS_BIN 优先</span></label>
<input type="text" name="bin" value="{{.Settings.Bin}}" placeholder="自动安装后填入">
<label>云盘父路径 <span class="muted">PIANMU_NAS_PAN_DIR</span></label>
<input type="text" name="pan_dir" value="{{.Settings.PanDir}}" required>
<label>云盘父 folder_id <span class="muted">预留，转存仍以路径为准</span></label>
<input type="text" name="pan_folder_id" value="{{.Settings.PanFolderID}}" placeholder="可选">
<label>本地落盘目录 <span class="muted">PIANMU_NAS_SAVE_DIR</span></label>
<input type="text" name="save_dir" value="{{.Settings.SaveDir}}" required>
<p><button type="submit">保存设置</button></p>
</form>
<script>
document.getElementById('install-btn').onclick=function(){
  var m=document.getElementById('install-msg');
  m.textContent='下载中…';
  fetch('/api/install-cli',{method:'POST'}).then(function(r){return r.json()}).then(function(j){
    m.textContent=j.ok?('完成：'+j.bin):(j.error||'失败');
    if(j.ok) setTimeout(function(){location.reload()},800);
  }).catch(function(e){m.textContent=e;});
};
</script>
{{end}}`
