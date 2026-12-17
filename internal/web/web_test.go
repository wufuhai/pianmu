package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pianmu/internal/store"
)

func TestTemplatesParse(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := New(st, nil, t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func TestBrowseURLSearchAndFilters(t *testing.T) {
	if got := browseURL("movie", "/电影", "aliyun", "8", "4k", "", "", "", 2); got != "/?cat=movie&dir=%2F%E7%94%B5%E5%BD%B1&min=8&page=2&qual=4k" {
		t.Fatalf("browse %s", got)
	}
	if got := browseURL("", "", "", "", "", "霸王别姬", "", "", 3); got != "/?page=3&q=%E9%9C%B8%E7%8E%8B%E5%88%AB%E5%A7%AC" {
		t.Fatalf("search %s", got)
	}
	if got := browseURL("movie", "", "", "", "", "", "", "", 1); got != "/?cat=movie&src=all" {
		t.Fatalf("all sources %s", got)
	}
	if got := browseURL("", "", "", "", "", "", "2024", "year", 1); got != "/?sort=year&src=all&year=2024" {
		t.Fatalf("year sort %s", got)
	}
	if got := browseURL("video", "", "aliyun", "", "", "", "2020s", "", 2); got != "/?cat=video&page=2&year=2020s" {
		t.Fatalf("decade %s", got)
	}
}

func TestListPagesRenderWithYearAndSort(t *testing.T) {
	_, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	for _, target := range []string{
		"/?cat=movie",
		"/?cat=movie&year=2024&sort=year",
		"/?year=2020s",
		"/?sort=year",
		"/?q=%E6%9F%90%E9%83%A8&year=2024&sort=year",
		"/item?id=" + strconv.FormatInt(id, 10) + "&year=2024&sort=year",
	} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+target, nil)
		req.RemoteAddr = "127.0.0.1:9"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s code=%d body=%s", target, rec.Code, rec.Body.String())
		}
	}
}

func TestParseQueryNormalizesYearAndSort(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/?year=20x4&sort=nope", nil)
	qq := parseQuery(r)
	if qq.Year != "" || qq.Sort != "" {
		t.Fatalf("bad year/sort should be dropped: %+v", qq)
	}
	if qq.browsing() {
		t.Fatal("invalid year alone should not enter browse mode")
	}
	r = httptest.NewRequest(http.MethodGet, "/?year=2024&sort=year", nil)
	qq = parseQuery(r)
	if qq.Year != "2024" || qq.Sort != "year" || !qq.browsing() {
		t.Fatalf("year/sort not parsed: %+v", qq)
	}
}

func TestPageWindow(t *testing.T) {
	got := pageWindow(1, 10)
	if len(got) != 5 || got[0] != 1 || got[4] != 5 {
		t.Fatalf("%v", got)
	}
	got = pageWindow(10, 10)
	if got[0] != 6 || got[len(got)-1] != 10 {
		t.Fatalf("%v", got)
	}
}

func TestPrivateSource(t *testing.T) {
	cases := []struct {
		addr string
		xff  string
		ok   bool
	}{
		{"127.0.0.1:9", "", true},
		{"[::1]:9", "", true},
		{"10.0.0.15:9", "", true},
		{"172.17.0.1:9", "", true},
		{"192.168.1.8:9", "", true},
		{"8.8.8.8:9", "", false},
		{"8.8.8.8:9", "10.0.0.15", true},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.addr
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := privateSource(r); got != c.ok {
			t.Fatalf("addr=%s xff=%s got=%v want=%v", c.addr, c.xff, got, c.ok)
		}
	}
}

func seedExcludeItem(t *testing.T) (*store.Store, *Server, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]store.Item{
		{Category: "movie", Path: "./电影/无效分享/测试/某部.mkv", Title: "某部", Rating: "8.1", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceShares([]store.Share{
		{MountPath: "/电影/无效分享", Driver: "AliyundriveShare", ShareID: "wtT3hMC4vti", RootFolderID: "folder1"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Search("某部", 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("seed search %+v err=%v", got, err)
	}
	srv, err := New(st, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv.Public = false
	return st, srv, got[0].ID
}

func postExclude(h http.Handler, remote, origin, host string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://"+host+"/admin/exclude", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestExcludePostRejectsNonPrivate(t *testing.T) {
	_, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	form := url.Values{"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}}
	rec := postExclude(h, "8.8.8.8:9", "http://example.com", "example.com", form)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public ip code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestExcludePostRejectsWhenPublicMode(t *testing.T) {
	_, srv, id := seedExcludeItem(t)
	srv.Public = true
	h := srv.Handler()
	form := url.Values{"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}}
	rec := postExclude(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", form)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public mode code=%d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin/excludes", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin excludes page code=%d", rec.Code)
	}
}

func TestExcludePostRejectsCrossOrigin(t *testing.T) {
	_, srv, id := seedExcludeItem(t)
	form := url.Values{"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}}
	rec := postExclude(srv.Handler(), "127.0.0.1:9", "http://evil.example", "127.0.0.1:8787", form)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf code=%d", rec.Code)
	}
}

func TestExcludePostAllowsLoopbackAndDocker(t *testing.T) {
	st, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	form := url.Values{"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	if rec.Code != 200 || strings.Contains(string(body), `data-exclude-open data-id`) || strings.Contains(string(body), `<dialog id="exclude-dialog"`) {
		t.Fatalf("public item page must not show exclude, code=%d", rec.Code)
	}
	if !strings.Contains(string(body), `action="/deep-link"`) {
		t.Fatal("loopback item page should show deep-link edit form")
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ = io.ReadAll(rec.Result().Body)
	if rec.Code != 200 || !strings.Contains(string(body), `data-exclude-open`) || !strings.Contains(string(body), "排除") {
		t.Fatalf("admin item page should show exclude, code=%d", rec.Code)
	}

	rec = postExclude(h, "172.17.0.1:9", "http://10.0.0.200:8787", "10.0.0.200:8787", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("docker private code=%d body=%s", rec.Code, rec.Body.String())
	}
	n, err := st.SearchCount("某部")
	if err != nil || n != 0 {
		t.Fatalf("excluded search count=%d err=%v", n, err)
	}

	req = httptest.NewRequest(http.MethodGet, "http://8.8.8.8/admin/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public admin item code=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://8.8.8.8/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ = io.ReadAll(rec.Result().Body)
	if strings.Contains(string(body), `action="/admin/deep-link"`) {
		t.Fatal("public item page must not show deep-link edit form")
	}
}

func TestExcludePostAcceptsCustomPrefix(t *testing.T) {
	st, srv, id := seedExcludeItem(t)
	form := url.Values{
		"action":      {"add"},
		"id":          {strconv.FormatInt(id, 10)},
		"scope":       {"folder"},
		"path_prefix": {"/电影/无效分享/测试/更深"},
	}
	rec := postExclude(srv.Handler(), "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("custom prefix code=%d body=%s", rec.Code, rec.Body.String())
	}
	list, err := st.ListExcludes()
	if err != nil || len(list) != 1 || list[0].PathPrefix != "/电影/无效分享/测试/更深" {
		t.Fatalf("list %+v err=%v", list, err)
	}
}

func TestExcludePostRejectsRootAndOutsideMount(t *testing.T) {
	_, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	root := postExclude(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{
		"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}, "path_prefix": {"/"},
	})
	if root.Code != http.StatusBadRequest || !strings.Contains(root.Body.String(), "整个目录库") {
		t.Fatalf("root code=%d body=%s", root.Code, root.Body.String())
	}
	out := postExclude(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{
		"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}, "path_prefix": {"/电影"},
	})
	if out.Code != http.StatusBadRequest || !strings.Contains(out.Body.String(), "挂载") {
		t.Fatalf("outside code=%d body=%s", out.Code, out.Body.String())
	}
}

func TestExcludePostEmptyPathMeansWholeMount(t *testing.T) {
	st, srv, id := seedExcludeItem(t)
	rec := postExclude(srv.Handler(), "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{
		"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"}, "path_prefix": {""},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("empty path code=%d body=%s", rec.Code, rec.Body.String())
	}
	list, err := st.ListExcludes()
	if err != nil || len(list) != 1 || list[0].PathPrefix != "/电影/无效分享" {
		t.Fatalf("want whole mount, got %+v err=%v", list, err)
	}
	if !strings.Contains(list[0].Note, "整个挂载") {
		t.Fatalf("note=%q", list[0].Note)
	}
}

func TestExcludeUpdatePrefix(t *testing.T) {
	st, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	add := postExclude(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{
		"action": {"add"}, "id": {strconv.FormatInt(id, 10)}, "scope": {"folder"},
	})
	if add.Code != http.StatusSeeOther {
		t.Fatalf("add code=%d", add.Code)
	}
	list, err := st.ListExcludes()
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v err=%v", list, err)
	}
	upd := postExclude(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{
		"action": {"update"}, "id": {strconv.FormatInt(list[0].ID, 10)}, "path_prefix": {"/电影/无效分享"},
	})
	if upd.Code != http.StatusSeeOther {
		t.Fatalf("update code=%d body=%s", upd.Code, upd.Body.String())
	}
	got, err := st.GetExclude(list[0].ID)
	if err != nil || got.PathPrefix != "/电影/无效分享" {
		t.Fatalf("updated %+v err=%v", got, err)
	}
	bad := postExclude(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{
		"action": {"update"}, "id": {strconv.FormatInt(list[0].ID, 10)}, "path_prefix": {"/"},
	})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("root update code=%d", bad.Code)
	}
	pub := postExclude(h, "8.8.8.8:9", "http://example.com", "example.com", url.Values{
		"action": {"update"}, "id": {strconv.FormatInt(list[0].ID, 10)}, "path_prefix": {"/电影/无效分享/测试"},
	})
	if pub.Code != http.StatusForbidden {
		t.Fatalf("public update code=%d", pub.Code)
	}
}

func TestDeepLinkPostAndItemPage(t *testing.T) {
	st, srv, id := seedExcludeItem(t)
	h := srv.Handler()
	form := url.Values{"id": {strconv.FormatInt(id, 10)}, "folder_id": {"deepFolder99"}}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/admin/deep-link", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save code=%d body=%s", rec.Code, rec.Body.String())
	}
	it, _ := st.Get(id)
	dl, ok, err := st.GetDeepLink(it.Path)
	if err != nil || !ok || dl.FolderID != "deepFolder99" {
		t.Fatalf("stored %+v ok=%v err=%v", dl, ok, err)
	}
	ireq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/item?id="+strconv.FormatInt(id, 10), nil)
	ireq.RemoteAddr = "127.0.0.1:9"
	irec := httptest.NewRecorder()
	h.ServeHTTP(irec, ireq)
	page := irec.Body.String()
	if !strings.Contains(page, "打开网盘") || !strings.Contains(page, "/folder/deepFolder99") {
		t.Fatalf("item page missing deep link UI")
	}
	if !strings.Contains(page, `action="/deep-link"`) {
		t.Fatal("loopback item page should show deep-link edit form")
	}
	if strings.Contains(page, `<dialog id="exclude-dialog"`) {
		t.Fatal("user item page must not show exclude dialog")
	}
}

func TestExcludeItemPageShowsConfirmDialog(t *testing.T) {
	_, srv, id := seedExcludeItem(t)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin/item?id="+strconv.FormatInt(id, 10), nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	page := string(body)
	if rec.Code != 200 {
		t.Fatalf("code=%d", rec.Code)
	}
	for _, want := range []string{
		`id="exclude-dialog"`,
		"留空 = 排除整个分享文件夹",
		"不会改阿里云分享",
		`name="path_prefix"`,
		"匹配到的官方分享",
		"alipan.com/s/",
		`action="/admin/exclude"`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("missing %q", want)
		}
	}
}

func postRefresh(h http.Handler, remote, origin, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://"+host+"/admin/refresh", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRefreshPostRejectsNonPrivate(t *testing.T) {
	_, srv, _ := seedExcludeItem(t)
	rec := postRefresh(srv.Handler(), "8.8.8.8:9", "http://example.com", "example.com")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public ip code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRefreshPostRejectsWhenPublicMode(t *testing.T) {
	_, srv, _ := seedExcludeItem(t)
	srv.Public = true
	rec := postRefresh(srv.Handler(), "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public mode code=%d", rec.Code)
	}
}

func TestRefreshButtonHiddenWhenNotManage(t *testing.T) {
	_, srv, _ := seedExcludeItem(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	page := string(body)
	if rec.Code != 200 {
		t.Fatalf("home code=%d", rec.Code)
	}
	if strings.Contains(page, `id="manage-btn"`) || strings.Contains(page, `id="refresh-form"`) || strings.Contains(page, "保存频率") || strings.Contains(page, `id="refresh-btn"`) {
		t.Fatal("home must not show admin controls")
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ = io.ReadAll(rec.Result().Body)
	page = string(body)
	if rec.Code != 200 || !strings.Contains(page, `class="admin-nav"`) || !strings.Contains(page, `data-admin-dash`) {
		t.Fatalf("loopback /admin should show shell dashboard, code=%d", rec.Code)
	}
	if strings.Contains(page, `id="refresh-form"`) {
		t.Fatal("dashboard must not host refresh form; that lives on /admin/catalog")
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin/catalog", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	page = rec.Body.String()
	if rec.Code != 200 || !strings.Contains(page, `id="refresh-form"`) || !strings.Contains(page, "保存频率") || !strings.Contains(page, "更新目录") {
		t.Fatalf("loopback /admin/catalog should show refresh, code=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://8.8.8.8/admin", nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public /admin code=%d", rec.Code)
	}

	srv.Public = true
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("PIANMU_PUBLIC /admin code=%d", rec.Code)
	}
}

func postRefreshInterval(h http.Handler, remote, origin, host string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://"+host+"/admin/refresh-interval", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRefreshIntervalPostSavesMeta(t *testing.T) {
	st, srv, _ := seedExcludeItem(t)
	form := url.Values{"interval": {"24h"}}
	rec := postRefreshInterval(srv.Handler(), "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save code=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := st.Meta("refresh_interval")
	if err != nil || got != "24h" {
		t.Fatalf("meta=%q err=%v", got, err)
	}
	if srv.refreshInterval() != 24*time.Hour {
		t.Fatalf("effective interval %s", srv.refreshInterval())
	}
}

func TestRefreshIntervalPostRejectsNonPrivateAndPublicMode(t *testing.T) {
	st, srv, _ := seedExcludeItem(t)
	form := url.Values{"interval": {"24h"}}
	rec := postRefreshInterval(srv.Handler(), "8.8.8.8:9", "http://example.com", "example.com", form)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public ip code=%d", rec.Code)
	}
	srv.Public = true
	rec = postRefreshInterval(srv.Handler(), "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", form)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public mode code=%d", rec.Code)
	}
	got, _ := st.Meta("refresh_interval")
	if got != "" {
		t.Fatalf("should not save, got %q", got)
	}
}

func TestRefreshIntervalPostRejectsUnknown(t *testing.T) {
	_, srv, _ := seedExcludeItem(t)
	h := srv.Handler()
	custom := postRefreshInterval(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{"interval": {"custom"}, "hours": {"48"}})
	if custom.Code != http.StatusBadRequest {
		t.Fatalf("custom code=%d", custom.Code)
	}
	odd := postRefreshInterval(h, "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{"interval": {"48h"}})
	if odd.Code != http.StatusBadRequest {
		t.Fatalf("48h code=%d", odd.Code)
	}
}

func TestRefreshIntervalPostSavesNever(t *testing.T) {
	st, srv, _ := seedExcludeItem(t)
	rec := postRefreshInterval(srv.Handler(), "127.0.0.1:9", "http://127.0.0.1:8787", "127.0.0.1:8787", url.Values{"interval": {"off"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save code=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := st.Meta("refresh_interval")
	if err != nil || got != "off" {
		t.Fatalf("meta=%q err=%v", got, err)
	}
	if srv.refreshInterval() != 0 {
		t.Fatalf("effective %s", srv.refreshInterval())
	}
}

func TestRefreshIntervalNormalizesWeirdMeta(t *testing.T) {
	st, srv, _ := seedExcludeItem(t)
	if err := st.SetMeta("refresh_interval", "48h"); err != nil {
		t.Fatal(err)
	}
	if srv.refreshInterval() != 72*time.Hour {
		t.Fatalf("got %s", srv.refreshInterval())
	}
	got, _ := st.Meta("refresh_interval")
	if got != "72h" {
		t.Fatalf("canon=%q", got)
	}
}

func TestRefreshIntervalPageOverridesEnv(t *testing.T) {
	st, srv, _ := seedExcludeItem(t)
	srv.EnvInterval = 168 * time.Hour
	if err := st.SetMeta("refresh_interval", "72h"); err != nil {
		t.Fatal(err)
	}
	if srv.refreshInterval() != 72*time.Hour {
		t.Fatalf("page value should win, got %s", srv.refreshInterval())
	}
}

func TestAdminSidecarEmbedAndDashboard(t *testing.T) {
	resetDeeplinkProbeForTest()
	resetSidecarSummariesForTest()
	t.Cleanup(func() {
		resetDeeplinkProbeForTest()
		resetSidecarSummariesForTest()
		t.Setenv("PIANMU_DEEPLINK_URL", "")
		t.Setenv("PIANMU_DEEPLINK_PUBLIC_PATH", "")
		t.Setenv("PIANMU_NAS_URL", "")
		t.Setenv("PIANMU_NAS_PUBLIC_PATH", "")
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total":3,"counts":{"pending":1,"running":0,"ok":1,"error":1}}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	t.Setenv("PIANMU_DEEPLINK_URL", ts.URL)
	t.Setenv("PIANMU_DEEPLINK_PUBLIC_PATH", "/_deeplink")
	_, srv, _ := seedExcludeItem(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	page := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(page, "在线") || !strings.Contains(page, "待处理 1") {
		t.Fatalf("dashboard should summarize deeplink, code=%d body=%s", rec.Code, page)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin/deeplink", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	page = rec.Body.String()
	if rec.Code != 200 || !strings.Contains(page, `src="/_deeplink/"`) {
		t.Fatalf("deeplink embed should iframe public path, code=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin/nas", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	page = rec.Body.String()
	if rec.Code != 200 || !strings.Contains(page, "未配置 NAS 旁路") {
		t.Fatalf("nas embed without URL should show hint, code=%d body=%s", rec.Code, page)
	}

	req = httptest.NewRequest(http.MethodGet, "http://8.8.8.8/admin", nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public /admin code=%d", rec.Code)
	}
}

func TestLegacyAdminPathsRedirect(t *testing.T) {
	_, srv, _ := seedExcludeItem(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/excludes", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPermanentRedirect {
		t.Fatalf("legacy excludes code=%d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/admin/excludes" {
		t.Fatalf("location=%q", loc)
	}

	req = httptest.NewRequest(http.MethodGet, "http://8.8.8.8/excludes", nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public legacy excludes code=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/status", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status LAN code=%d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "http://8.8.8.8/api/status", nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status public code=%d", rec.Code)
	}
}
