package web

import (
	"net/http"
	"strconv"
	"strings"

	"pianmu/internal/store"
)

type excludeView struct {
	store.Exclude
	ShareURL string
}

func (s *Server) excludes(w http.ResponseWriter, r *http.Request) {
	if !s.allowExclude(r) {
		http.NotFound(w, r)
		return
	}
	list, err := s.Store.ListExcludes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	views := make([]excludeView, 0, len(list))
	for _, e := range list {
		v := excludeView{Exclude: e}
		if sh, ok, rerr := s.Store.ResolveShare(e.PathPrefix); rerr == nil && ok {
			v.ShareURL = sh.URL
		}
		views = append(views, v)
	}
	data := map[string]any{
		"Excludes":   views,
		"CanExclude": true,
	}
	mergeView(data, s.manageView(r))
	s.render(w, "excludes.html", data)
}

func (s *Server) excludePost(w http.ResponseWriter, r *http.Request) {
	if !s.allowExclude(r) {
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
	switch strings.TrimSpace(r.FormValue("action")) {
	case "undo":
		id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		if err := s.Store.RemoveExclude(id); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/excludes", http.StatusSeeOther)
	case "update":
		if err := s.updateExcludePrefix(r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/excludes", http.StatusSeeOther)
	default:
		if err := s.addExcludeFromItem(r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/excludes", http.StatusSeeOther)
	}
}

func (s *Server) addExcludeFromItem(r *http.Request) error {
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return errBadID
	}
	it, err := s.Store.Get(id)
	if err != nil {
		return err
	}
	sh, ok, err := s.Store.ResolveShare(it.Path)
	if err != nil {
		return err
	}
	scope := strings.TrimSpace(r.FormValue("scope"))
	note := strings.TrimSpace(r.FormValue("note"))
	shareID := ""
	mount := ""
	if ok {
		shareID = sh.ShareID
		mount = sh.MountPath
	}
	var suggested string
	switch scope {
	case "mount":
		if !ok {
			return errNoMount
		}
		suggested = store.MountExcludePrefix(sh.MountPath)
		if note == "" {
			note = "整个挂载 · " + suggested
		}
	default:
		suggested = store.FolderExcludePrefix(it.Path, mount)
		if note == "" {
			note = "文件夹 · " + it.Title
		}
	}
	raw := strings.TrimSpace(r.FormValue("path_prefix"))
	if raw == "" {
		// 目录路径留空：排除整个分享挂载文件夹；没有挂载时退回建议的文件夹前缀。
		if mp := store.MountExcludePrefix(mount); mp != "" {
			raw = mp
			if note == "" || strings.HasPrefix(note, "文件夹 ·") {
				note = "整个挂载 · " + mp
			}
		} else {
			raw = suggested
		}
	}
	prefix, err := store.ValidateExcludePrefix(raw, mount, suggested)
	if err != nil {
		return err
	}
	return s.Store.AddExclude(store.Exclude{
		ShareID:    shareID,
		FolderID:   "",
		PathPrefix: prefix,
		Note:       note,
	})
}

func (s *Server) updateExcludePrefix(r *http.Request) error {
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return errBadID
	}
	ex, err := s.Store.GetExclude(id)
	if err != nil {
		return err
	}
	mount := ""
	if sh, ok, rerr := s.Store.ResolveShare(ex.PathPrefix); rerr != nil {
		return rerr
	} else if ok {
		mount = sh.MountPath
	}
	prefix, err := store.ValidateExcludePrefix(r.FormValue("path_prefix"), mount, ex.PathPrefix)
	if err != nil {
		return err
	}
	return s.Store.UpdateExcludePrefix(id, prefix)
}

var (
	errBadID   = errString("bad id")
	errNoMount = errString("no share mount")
)

type errString string

func (e errString) Error() string { return string(e) }
