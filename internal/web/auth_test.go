package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pianmu/internal/store"
)

func testServer(t *testing.T) (*store.Store, *Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv, err := New(st, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return st, srv
}

func TestLANAdminWithoutLogin(t *testing.T) {
	_, srv := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/admin", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d", rec.Code)
	}
}

func TestPublicAnonymousForbiddenAdmin(t *testing.T) {
	_, srv := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "http://8.8.8.8/admin", nil)
	req.RemoteAddr = "8.8.8.8:9"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("code=%d", rec.Code)
	}
}

func TestRegisteredUserDeepLink(t *testing.T) {
	st, srv := testServer(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	_ = st.CreateUser("bob", string(hash), store.UserRoleUser, store.UserStatusPending)
	pending, _ := st.ListPendingUsers()
	_ = st.ApproveUser(pending[0].ID)
	u, _ := st.UserByUsername("bob")
	_ = st.CreateSession(u.ID, "sess-bob", mustFuture(t))

	req := httptest.NewRequest(http.MethodPost, "http://8.8.8.8/deep-link", strings.NewReader("id=1&folder_id=abc"))
	req.RemoteAddr = "8.8.8.8:9"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://8.8.8.8")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "sess-bob"})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusForbidden {
		t.Fatal("registered user should pass requireRegistered")
	}
}

func TestAnonymousDeepLinkForbidden(t *testing.T) {
	_, srv := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "http://8.8.8.8/deep-link", strings.NewReader("id=1&folder_id=abc"))
	req.RemoteAddr = "8.8.8.8:9"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("code=%d", rec.Code)
	}
}

func mustFuture(t *testing.T) time.Time {
	t.Helper()
	return time.Now().Add(24 * time.Hour)
}
