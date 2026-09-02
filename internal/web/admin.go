package web

import (
	"net/http"
	"strconv"
	"strings"

	"pianmu/internal/store"
)

func (s *Server) requireManage(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.canManage(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// legacyAdminRedirect 旧书签/表单 → /admin…；公网仍 403。
func (s *Server) legacyAdminRedirect(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.canManage(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		u := target
		if q := r.URL.RawQuery; q != "" && !strings.Contains(target, "?") {
			u = target + "?" + q
		}
		http.Redirect(w, r, u, http.StatusPermanentRedirect)
	}
}

func (s *Server) adminHome(w http.ResponseWriter, r *http.Request) {
	n, _ := s.Store.Count()
	shares, _ := s.Store.ShareCount()
	ver, _ := s.Store.Meta("version")
	updated, _ := s.Store.Meta("updated_at")
	excludeN, _ := s.Store.ExcludeCount()
	data := map[string]any{
		"Count":    n,
		"Shares":   shares,
		"Version":  ver,
		"Updated":  updated,
		"ExcludeN": excludeN,
	}
	mergeView(data, s.manageView(r))
	s.mergeAuthView(data, r)
	s.render(w, "admin.html", data)
}

func (s *Server) adminItem(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	it, err := s.Store.Get(id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	data, err := s.itemView(r, it, true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.mergeAuthView(data, r)
	s.render(w, "admin_item.html", data)
}

// itemView 组装条目页数据；admin=true 时带排除 / 深链编辑 / 定位扫描。
func (s *Server) itemView(r *http.Request, it store.Item, admin bool) (map[string]any, error) {
	sh, ok, err := s.Store.ResolveShare(it.Path)
	if err != nil {
		return nil, err
	}

	qq := parseQuery(r)
	back := "/"
	if admin {
		back = "/admin"
	} else if qq.searching() || qq.browsing() {
		back = browseURL(qq.Cat, qq.Dir, qq.Src, qq.Min, qq.Qual, qq.Q, qq.Page)
	}

	var prev, next *store.Item
	if !admin {
		if res, qerr := s.fetchPage(qq); qerr == nil {
			siblings := res.Items
			for i := range siblings {
				if siblings[i].ID != it.ID {
					continue
				}
				if i > 0 {
					p := siblings[i-1]
					prev = &p
				}
				if i+1 < len(siblings) {
					n := siblings[i+1]
					next = &n
				}
				break
			}
		}
	}

	same, _ := s.Store.SameTitle(it, 8)

	folderPref, mountPref := "", ""
	already := false
	canExclude := admin
	if canExclude {
		mount := ""
		if ok {
			mount = sh.MountPath
			mountPref = store.MountExcludePrefix(mount)
		}
		folderPref = store.FolderExcludePrefix(it.Path, mount)
		already, _ = s.Store.PathIsExcluded(it.Path)
	}

	canEditDeepLink := s.canRegisteredActions(r)
	deepURL, deepFolder, hasDeep := applyDeepLink(s.Store, it, sh, ok)
	openURL := ""
	if hasDeep && deepURL != "" {
		openURL = deepURL
	} else if ok {
		openURL = sh.URL
	}
	findName := store.MediaFileName(it.Path)
	if ok && !hasDeep {
		_ = s.Store.TouchDeepLinkInterest(it.Path, it.ID, it.Title, it.Source)
	}
	canScan := s.canRegisteredActions(r) && deeplinkBaseURL() != "" && ok && !hasDeep && isAliyunShareDriver(sh.Driver)
	canNas := s.canRegisteredActions(r) && nasBaseURL() != "" && ok && sh.RelPath != "" && isAliyunShareDriver(sh.Driver)

	data := map[string]any{
		"Item":            it,
		"Share":           sh,
		"HasShare":        ok,
		"OpenURL":         openURL,
		"HasDeepLink":     hasDeep,
		"DeepURL":         deepURL,
		"DeepFolderID":    deepFolder,
		"FindName":        findName,
		"CanRequestScan":  canScan,
		"CanRequestNas":   canNas,
		"CanEditDeepLink": canEditDeepLink,
		"Q":               qq,
		"Prev":            prev,
		"Next":            next,
		"Back":            back,
		"Same":            same,
		"CanExclude":      canExclude,
		"AlreadyExcluded": already,
		"FolderPrefix":    folderPref,
		"MountPrefix":     mountPref,
		"AdminMode":       admin,
	}
	if admin {
		mergeView(data, s.manageView(r))
	}
	return data, nil
}
