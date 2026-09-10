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

func deeplinkBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("PIANMU_DEEPLINK_URL")), "/")
}

func (s *Server) canRequestDeeplinkScan(r *http.Request) bool {
	return s.canRegisteredActions(r) && deeplinkBaseURL() != ""
}

// deeplinkDashboardURL 内网设置里用：配置了地址且探活成功才返回，避免挂死链。
// 若设 PIANMU_DEEPLINK_PUBLIC_PATH（如 /_deeplink），返回同源路径供反代统一入口。
func deeplinkDashboardURL() string {
	base := deeplinkBaseURL()
	if base == "" {
		return ""
	}
	if !probeDeeplinkAlive(base) {
		return ""
	}
	if p := strings.TrimSpace(os.Getenv("PIANMU_DEEPLINK_PUBLIC_PATH")); p != "" {
		return strings.TrimRight(p, "/") + "/"
	}
	return base
}

var (
	deeplinkProbeMu   sync.Mutex
	deeplinkProbeAt   time.Time
	deeplinkProbeURL  string
	deeplinkProbeOK   bool
	deeplinkProbeTTL  = 45 * time.Second
	deeplinkProbeHTTP = &http.Client{Timeout: 2 * time.Second}
)

func probeDeeplinkAlive(base string) bool {
	deeplinkProbeMu.Lock()
	defer deeplinkProbeMu.Unlock()
	if deeplinkProbeURL == base && time.Since(deeplinkProbeAt) < deeplinkProbeTTL {
		return deeplinkProbeOK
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
	deeplinkProbeURL = base
	deeplinkProbeAt = time.Now()
	deeplinkProbeOK = ok
	return ok
}

// resetDeeplinkProbeForTest clears the probe cache (tests only).
func resetDeeplinkProbeForTest() {
	deeplinkProbeMu.Lock()
	defer deeplinkProbeMu.Unlock()
	deeplinkProbeAt = time.Time{}
	deeplinkProbeURL = ""
	deeplinkProbeOK = false
}

func (s *Server) deeplinkScanPost(w http.ResponseWriter, r *http.Request) {
	if !s.canRequestDeeplinkScan(r) {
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
	if _, ok, _ := s.Store.GetDeepLink(it.Path); ok {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok": false, "error": "已经有精确位置了，不用再扫",
		})
		return
	}
	sh, ok, err := s.Store.ResolveShare(it.Path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "error": "没有匹配到分享挂载",
		})
		return
	}
	if !isAliyunShareDriver(sh.Driver) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "error": "目前只支持阿里云分享的定位扫描",
		})
		return
	}
	_ = s.Store.TouchDeepLinkInterest(it.Path, it.ID, it.Title, it.Source)

	msg, status, already, err := postDeeplinkScanItem(deeplinkBaseURL(), it)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "error": "联系扫描服务失败：" + err.Error(),
		})
		return
	}
	if status >= 400 {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "error": msg,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "already": already, "message": msg,
	})
}

func isAliyunShareDriver(driver string) bool {
	d := strings.ToLower(driver)
	return strings.Contains(d, "aliyun") || strings.Contains(d, "alipan") || strings.Contains(d, "aliyundrive")
}

func postDeeplinkScanItem(base string, it store.Item) (message string, status int, already bool, err error) {
	body, _ := json.Marshal(map[string]any{
		"item_id": it.ID,
		"path":    it.Path,
		"title":   it.Title,
		"source":  it.Source,
	})
	req, err := http.NewRequest(http.MethodPost, base+"/api/scan-item", bytes.NewReader(body))
	if err != nil {
		return "", 0, false, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Requested-With", "fetch")
	client := &http.Client{Timeout: 90 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return "", 0, false, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var parsed struct {
		OK       bool   `json:"ok"`
		Error    string `json:"error"`
		Message  string `json:"message"`
		Status   string `json:"status"`
		FolderID string `json:"folder_id"`
	}
	_ = json.Unmarshal(data, &parsed)
	msg := parsed.Message
	if msg == "" {
		msg = parsed.Error
	}
	if msg == "" {
		msg = strings.TrimSpace(string(data))
	}
	if msg == "" {
		msg = fmt.Sprintf("扫描服务返回 %d", res.StatusCode)
	}
	already = parsed.Status == "already" || parsed.Status == "bumped" || parsed.Status == "have_dl" || parsed.Status == "ok"
	return msg, res.StatusCode, already, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
