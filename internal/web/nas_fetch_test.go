package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"pianmu/internal/store"
)

func TestNasFetchProxiesJob(t *testing.T) {
	resetNasProbeForTest()
	t.Cleanup(func() {
		resetNasProbeForTest()
		t.Setenv("PIANMU_NAS_URL", "")
	})

	var gotBody string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /api/jobs", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"id":7}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	t.Setenv("PIANMU_NAS_URL", ts.URL)

	_, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/admin/nas-fetch", strings.NewReader("id="+strconv.FormatInt(id, 10)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(gotBody, "rel_path") || !strings.Contains(gotBody, "某部") {
		t.Fatalf("sidecar body %s", gotBody)
	}
	if strings.Contains(gotBody, `"rel_path":""`) {
		t.Fatal("empty rel_path must not be sent")
	}
}

func TestNasFetchRejectsEmptyRel(t *testing.T) {
	resetNasProbeForTest()
	t.Cleanup(func() {
		resetNasProbeForTest()
		t.Setenv("PIANMU_NAS_URL", "")
	})
	t.Setenv("PIANMU_NAS_URL", "http://127.0.0.1:9")

	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]store.Item{
		{Category: "movie", Path: "./电影/无效分享", Title: "整挂载", Rating: "8.1", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceShares([]store.Share{
		{MountPath: "/电影/无效分享", Driver: "AliyundriveShare", ShareID: "wtT3hMC4vti", RootFolderID: "folder1"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Search("整挂载", 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("seed %+v err=%v", got, err)
	}
	srv, err := New(st, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv.Public = false
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/admin/nas-fetch", strings.NewReader("id="+strconv.FormatInt(got[0].ID, 10)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "拒绝整库") {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPublicHidesNasEvenFromLoopback(t *testing.T) {
	resetNasProbeForTest()
	t.Cleanup(func() {
		resetNasProbeForTest()
		t.Setenv("PIANMU_NAS_URL", "")
	})
	t.Setenv("PIANMU_NAS_URL", "http://127.0.0.1:9")

	_, srv, id := seedExcludeItem(t)
	srv.Public = true
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("item code=%d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, `id="req-nas"`) || strings.Contains(body, "下载到 NAS") {
		t.Fatal("public mode must not offer NAS, even when the URL is set and the peer is loopback")
	}

	post := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/nas-fetch", strings.NewReader("id="+strconv.FormatInt(id, 10)))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("Origin", "http://127.0.0.1:8787")
	post.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, post)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("nas post code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestItemHidesNasWithoutEnv(t *testing.T) {
	t.Setenv("PIANMU_NAS_URL", "")
	_, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code=%d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `id="req-nas"`) {
		t.Fatal("nas button should be hidden without PIANMU_NAS_URL")
	}
}
