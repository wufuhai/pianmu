package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"pianmu/internal/store"
)

func nasBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("PIANMU_NAS_URL")), "/")
}

func (s *Server) canRequestNasFetch(r *http.Request) bool {
	return s.canRegisteredActions(r) && nasBaseURL() != ""
}

func nasDashboardURL() string {
	base := nasBaseURL()
	if base == "" {
		return ""
	}
	if !probeNasAlive(base) {
		return ""
	}
	if p := strings.TrimSpace(os.Getenv("PIANMU_NAS_PUBLIC_PATH")); p != "" {
		return strings.TrimRight(p, "/") + "/"
	}
	return base
}

var (
	nasProbeMu  sync.Mutex
	nasProbeAt  time.Time
	nasProbeURL string
	nasProbeOK  bool
	nasProbeTTL = 45 * time.Second
)

func probeNasAlive(base string) bool {
	nasProbeMu.Lock()
	defer nasProbeMu.Unlock()
	if nasProbeURL == base && time.Since(nasProbeAt) < nasProbeTTL {
		return nasProbeOK
	}
	ok := false
	req, err := http.NewRequest(http.MethodGet, base+"/health", nil)
	if err == nil {
		res, err := deeplinkProbeHTTP.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 512))
			_ = res.Body.Close()
			ok = res.StatusCode >= 200 && res.StatusCode < 300
		}
	}
	nasProbeURL = base
	nasProbeAt = time.Now()
	nasProbeOK = ok
	return ok
}

func resetNasProbeForTest() {
	nasProbeMu.Lock()
	defer nasProbeMu.Unlock()
	nasProbeAt = time.Time{}
	nasProbeURL = ""
	nasProbeOK = false
}

func (s *Server) nasFetchPost(w http.ResponseWriter, r *http.Request) {
	if !s.canRequestNasFetch(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil || id <= 0 {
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
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "没有匹配到分享挂载"})
		return
	}
	if !isAliyunShareDriver(sh.Driver) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "只支持阿里云分享落到 NAS"})
		return
	}
	if strings.TrimSpace(sh.RelPath) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "这条在分享根目录，拒绝整库转存"})
		return
	}
	_, folderID, _ := applyDeepLink(s.Store, it, sh, ok)
	msg, status, err := postNasJob(nasBaseURL(), it, sh, folderID)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "联系落盘服务失败：" + err.Error()})
		return
	}
	if status >= 400 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func postNasJob(base string, it store.Item, sh store.Share, folderID string) (string, int, error) {
	body, _ := json.Marshal(map[string]any{
		"item_id":        it.ID,
		"title":          it.Title,
		"share_id":       sh.ShareID,
		"share_pwd":      sh.SharePwd,
		"root_folder_id": sh.RootFolderID,
		"rel_path":       sh.RelPath,
		"folder_id":      folderID,
		"priority":       5,
	})
	req, err := http.NewRequest(http.MethodPost, base+"/api/jobs", bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 25 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var parsed struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		ID    int64  `json:"id"`
	}
	_ = json.Unmarshal(data, &parsed)
	msg := parsed.Error
	if parsed.OK {
		msg = fmt.Sprintf("已加入落盘队列 #%d", parsed.ID)
	}
	if msg == "" {
		msg = strings.TrimSpace(string(data))
	}
	if msg == "" {
		msg = fmt.Sprintf("落盘服务返回 %d", res.StatusCode)
	}
	return msg, res.StatusCode, nil
}
