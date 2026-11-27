package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pianmu/internal/store"
)

const (
	sessionCookie = "pianmu_session"
	sessionDays   = 14
	minPassword   = 8
)

func (s *Server) currentUser(r *http.Request) *store.User {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		u, err := s.Store.UserBySession(c.Value)
		if err == nil && u != nil && u.Status == store.UserStatusActive {
			return u
		}
	}
	return nil
}

func (s *Server) isLANAdmin(r *http.Request) bool {
	return !s.Public && privateSource(r)
}

// Public 是公网搜索站。前面的 Nginx 把请求转到本机，RemoteAddr 也是回环，
// 不能据此当成内网管理员。公开模式只保留搜索、翻目录和官方分享链接；
// 深链定位与 NAS 落盘在公网没有旁路，一律关闭。
func (s *Server) canManage(r *http.Request) bool {
	if s.Public {
		return false
	}
	if s.isLANAdmin(r) {
		return true
	}
	u := s.currentUser(r)
	return u != nil && u.Role == store.UserRoleAdmin && u.Status == store.UserStatusActive
}

func (s *Server) canRegisteredActions(r *http.Request) bool {
	if s.Public {
		return false
	}
	if s.isLANAdmin(r) {
		return true
	}
	u := s.currentUser(r)
	return u != nil && u.Status == store.UserStatusActive &&
		(u.Role == store.UserRoleAdmin || u.Role == store.UserRoleUser)
}

func (s *Server) allowExclude(r *http.Request) bool {
	return s.canManage(r)
}

func (s *Server) authView(r *http.Request) map[string]any {
	u := s.currentUser(r)
	name := ""
	role := ""
	if u != nil {
		name = u.Username
		switch u.Role {
		case store.UserRoleAdmin:
			role = "管理员"
		case store.UserRoleUser:
			role = "注册用户"
		}
	}
	showLinks := !s.Public && !privateSource(r) && u == nil
	lanAdmin := s.isLANAdmin(r)
	return map[string]any{
		"AuthUser":      name,
		"AuthRole":      role,
		"ShowAuthLinks": showLinks,
		"LANAdmin":      lanAdmin,
	}
}

func (s *Server) mergeAuthView(dst map[string]any, r *http.Request) {
	for k, v := range s.authView(r) {
		dst[k] = v
	}
}

func (s *Server) requireRegistered(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.canRegisteredActions(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func newSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func checkPassword(hash, pw string) bool {
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func validatePassword(pw string) error {
	if len(pw) < minPassword {
		return fmt.Errorf("密码至少 %d 位", minPassword)
	}
	return nil
}

func (s *Server) setSession(w http.ResponseWriter, userID int64) error {
	token, err := newSessionToken()
	if err != nil {
		return err
	}
	expires := time.Now().Add(sessionDays * 24 * time.Hour)
	if err := s.Store.CreateSession(userID, token, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   int(sessionDays * 24 * time.Hour / time.Second),
	})
	return nil
}

func (s *Server) clearSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		_ = s.Store.DeleteSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
}
