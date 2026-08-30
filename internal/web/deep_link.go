package web

import (
	"net/http"
	"strconv"
	"strings"

	"pianmu/internal/store"
)

func (s *Server) deepLinkPost(w http.ResponseWriter, r *http.Request) {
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
	folderID := strings.TrimSpace(r.FormValue("folder_id"))
	if err := s.Store.SetDeepLink(it.Path, folderID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/item?id="+strconv.FormatInt(it.ID, 10), http.StatusSeeOther)
}

// applyDeepLink 若有本地深链 folder_id，覆盖打开 URL；挂载根链接仍保留在 Share.URL。
func applyDeepLink(st *store.Store, it store.Item, sh store.Share, hasShare bool) (deepURL string, folderID string, ok bool) {
	if st == nil {
		return "", "", false
	}
	dl, found, err := st.GetDeepLink(it.Path)
	if err != nil || !found || dl.FolderID == "" {
		return "", "", false
	}
	if !hasShare {
		return "", dl.FolderID, true
	}
	return store.ShareDeepURL(sh.Driver, sh.ShareID, dl.FolderID, sh.SharePwd), dl.FolderID, true
}
