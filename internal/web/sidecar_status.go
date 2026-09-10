package web

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type DeeplinkSummary struct {
	Configured bool
	Alive      bool
	EmbedURL   string
	Total      int
	Pending    int
	Running    int
	OK         int
	Error      int
	Message    string
}

type NasSummary struct {
	Configured bool
	Alive      bool
	EmbedURL   string
	CLIExists  bool
	LoggedIn   bool
	LoginMsg   string
	Message    string
}

var (
	sidecarSumMu   sync.Mutex
	sidecarSumAt   time.Time
	sidecarDL      DeeplinkSummary
	sidecarNas     NasSummary
	sidecarSumTTL  = 20 * time.Second
	sidecarHTTP    = &http.Client{Timeout: 3 * time.Second}
)

func deeplinkEmbedURL() string {
	if p := strings.TrimSpace(os.Getenv("PIANMU_DEEPLINK_PUBLIC_PATH")); p != "" {
		return strings.TrimRight(p, "/") + "/"
	}
	if base := deeplinkBaseURL(); base != "" {
		return base + "/"
	}
	return ""
}

func nasEmbedURL() string {
	if p := strings.TrimSpace(os.Getenv("PIANMU_NAS_PUBLIC_PATH")); p != "" {
		return strings.TrimRight(p, "/") + "/"
	}
	if base := nasBaseURL(); base != "" {
		return base + "/"
	}
	return ""
}

func (s *Server) sidecarSummaries() (DeeplinkSummary, NasSummary) {
	sidecarSumMu.Lock()
	defer sidecarSumMu.Unlock()
	if time.Since(sidecarSumAt) < sidecarSumTTL && !sidecarSumAt.IsZero() {
		return sidecarDL, sidecarNas
	}
	sidecarDL = fetchDeeplinkSummary()
	sidecarNas = fetchNasSummary()
	sidecarSumAt = time.Now()
	return sidecarDL, sidecarNas
}

func resetSidecarSummariesForTest() {
	sidecarSumMu.Lock()
	defer sidecarSumMu.Unlock()
	sidecarSumAt = time.Time{}
	sidecarDL = DeeplinkSummary{}
	sidecarNas = NasSummary{}
}

func fetchDeeplinkSummary() DeeplinkSummary {
	out := DeeplinkSummary{EmbedURL: deeplinkEmbedURL()}
	base := deeplinkBaseURL()
	out.Configured = base != "" || out.EmbedURL != ""
	if base == "" {
		out.Message = "未配置 PIANMU_DEEPLINK_URL"
		return out
	}
	if !probeDeeplinkAlive(base) {
		out.Message = "深链服务未响应"
		return out
	}
	out.Alive = true
	req, err := http.NewRequest(http.MethodGet, base+"/api/status", nil)
	if err != nil {
		return out
	}
	res, err := sidecarHTTP.Do(req)
	if err != nil {
		out.Message = "状态接口不可用"
		return out
	}
	defer res.Body.Close()
	var body struct {
		Total  int            `json:"total"`
		Counts map[string]int `json:"counts"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body)
	out.Total = body.Total
	if body.Counts != nil {
		out.Pending = body.Counts["pending"]
		out.Running = body.Counts["running"]
		out.OK = body.Counts["ok"]
		out.Error = body.Counts["error"]
	}
	return out
}

func fetchNasSummary() NasSummary {
	out := NasSummary{EmbedURL: nasEmbedURL()}
	base := nasBaseURL()
	out.Configured = base != "" || out.EmbedURL != ""
	if base == "" {
		out.Message = "未配置 PIANMU_NAS_URL"
		return out
	}
	if !probeNasAlive(base) {
		out.Message = "NAS 落盘服务未响应"
		return out
	}
	out.Alive = true
	req, err := http.NewRequest(http.MethodGet, base+"/api/status", nil)
	if err != nil {
		return out
	}
	res, err := sidecarHTTP.Do(req)
	if err != nil {
		out.Message = "状态接口不可用"
		return out
	}
	defer res.Body.Close()
	var body struct {
		CLI struct {
			Exists bool `json:"exists"`
		} `json:"cli"`
		Login struct {
			LoggedIn bool   `json:"logged_in"`
			Message  string `json:"message"`
		} `json:"login"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body)
	out.CLIExists = body.CLI.Exists
	out.LoggedIn = body.Login.LoggedIn
	out.LoginMsg = body.Login.Message
	return out
}
