package web

import (
	"net/http"
	"net/url"
	"strconv"

	"pianmu/internal/store"
)

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.Public || privateSource(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	data := map[string]any{"Error": r.URL.Query().Get("err")}
	s.mergeAuthView(data, r)
	s.render(w, "login.html", data)
}

func (s *Server) loginPost(w http.ResponseWriter, r *http.Request) {
	if s.Public || privateSource(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	username := r.FormValue("username")
	password := r.FormValue("password")
	u, err := s.Store.UserByUsername(username)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if u == nil || !checkPassword(u.PasswordHash, password) {
		http.Redirect(w, r, "/login?err="+url.QueryEscape("用户名或密码错误"), http.StatusSeeOther)
		return
	}
	switch u.Status {
	case store.UserStatusPending:
		http.Redirect(w, r, "/login?err="+url.QueryEscape("账号待管理员审批"), http.StatusSeeOther)
		return
	case store.UserStatusDisabled:
		http.Redirect(w, r, "/login?err="+url.QueryEscape("账号已停用"), http.StatusSeeOther)
		return
	}
	if u.Role == store.UserRoleAdmin && u.PasswordHash == "" {
		http.Redirect(w, r, "/login?err="+url.QueryEscape("管理员尚未设置密码，请在内网打开 /admin/password"), http.StatusSeeOther)
		return
	}
	if err := s.setSession(w, u.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logoutPost(w http.ResponseWriter, r *http.Request) {
	s.clearSession(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) registerPage(w http.ResponseWriter, r *http.Request) {
	if s.Public || privateSource(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	data := map[string]any{"Error": r.URL.Query().Get("err"), "OK": r.URL.Query().Get("ok") != ""}
	s.mergeAuthView(data, r)
	s.render(w, "register.html", data)
}

func (s *Server) registerPost(w http.ResponseWriter, r *http.Request) {
	if s.Public || privateSource(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	username := r.FormValue("username")
	pw := r.FormValue("password")
	pw2 := r.FormValue("password2")
	if pw != pw2 {
		http.Redirect(w, r, "/register?err="+url.QueryEscape("两次密码不一致"), http.StatusSeeOther)
		return
	}
	if err := validatePassword(pw); err != nil {
		http.Redirect(w, r, "/register?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := s.Store.CreateUser(username, hash, store.UserRoleUser, store.UserStatusPending); err != nil {
		http.Redirect(w, r, "/register?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/register?ok=1", http.StatusSeeOther)
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	pending, _ := s.Store.ListPendingUsers()
	active, _ := s.Store.ListActiveUsers()
	admin, _ := s.Store.UserByUsername("admin")
	adminHasPW := admin != nil && admin.PasswordHash != ""
	data := map[string]any{
		"Pending":      pending,
		"ActiveUsers":  active,
		"AdminHasPass": adminHasPW,
	}
	mergeView(data, s.manageView(r))
	s.mergeAuthView(data, r)
	s.render(w, "admin_users.html", data)
}

func (s *Server) adminUserApprove(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err := s.Store.ApproveUser(id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func (s *Server) adminUserDisable(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err := s.Store.DisableUser(id); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

func (s *Server) adminPasswordPage(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{"Error": r.URL.Query().Get("err"), "OK": r.URL.Query().Get("ok") != ""}
	mergeView(data, s.manageView(r))
	s.mergeAuthView(data, r)
	s.render(w, "admin_password.html", data)
}

func (s *Server) adminPasswordPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	pw := r.FormValue("password")
	pw2 := r.FormValue("password2")
	if pw != pw2 {
		http.Redirect(w, r, "/admin/password?err="+url.QueryEscape("两次密码不一致"), http.StatusSeeOther)
		return
	}
	if err := validatePassword(pw); err != nil {
		http.Redirect(w, r, "/admin/password?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	admin, err := s.Store.UserByUsername("admin")
	if err != nil || admin == nil {
		http.Error(w, "admin missing", http.StatusInternalServerError)
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := s.Store.SetUserPassword(admin.ID, hash); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/password?ok=1", http.StatusSeeOther)
}
