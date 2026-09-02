package pathx

import (
	"net/url"
	"path"
	"strings"
)

// NormalizePath matches pianmu/internal/store.NormalizePath.
func NormalizePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return pathClean(p)
}

func pathClean(p string) string {
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, part)
	}
	return "/" + strings.Join(out, "/")
}

// RelPath matches pianmu/internal/store.RelPath.
func RelPath(itemPath, mountPath string) string {
	p := NormalizePath(itemPath)
	mp := NormalizePath(mountPath)
	if mp == "/" {
		return strings.TrimPrefix(p, "/")
	}
	if p == mp {
		return ""
	}
	if strings.HasPrefix(p, mp+"/") {
		return p[len(mp)+1:]
	}
	return strings.TrimPrefix(p, "/")
}

// ShareDeepURL matches pianmu/internal/store.ShareDeepURL.
func ShareDeepURL(driver, shareID, folderID, pwd string) string {
	if shareID == "" {
		return ""
	}
	folderID = strings.TrimSpace(folderID)
	if strings.EqualFold(folderID, "root") {
		folderID = ""
	}
	var out string
	switch {
	case strings.Contains(strings.ToLower(driver), "pikpak"):
		out = "https://mypikpak.com/s/" + shareID
		if folderID != "" {
			out += "/" + folderID
		}
	case strings.Contains(driver, "115"):
		out = "https://115.com/s/" + shareID
	default:
		out = "https://www.alipan.com/s/" + shareID
		if folderID != "" {
			out += "/folder/" + folderID
		}
	}
	if pwd != "" {
		out += "?pwd=" + url.QueryEscape(pwd)
	}
	return out
}

// IsAliyunDriver is true when ShareDeepURL would use the alipan branch.
func IsAliyunDriver(driver string) bool {
	d := strings.ToLower(driver)
	if strings.Contains(d, "pikpak") {
		return false
	}
	if strings.Contains(driver, "115") {
		return false
	}
	if strings.Contains(d, "quark") || strings.Contains(driver, "夸克") {
		return false
	}
	return true
}

var mediaExt = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".ts": true, ".m2ts": true,
	".iso": true, ".rmvb": true, ".wmv": true, ".mov": true, ".flv": true,
	".webm": true, ".m4v": true, ".mpg": true, ".mpeg": true, ".vob": true,
	".strm": true,
}

// LooksLikeMediaFile reports whether the last path segment looks like a media file.
func LooksLikeMediaFile(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return mediaExt[ext]
}

// MediaFileName returns the trailing media filename of an item path, or "".
func MediaFileName(itemPath string) string {
	p := NormalizePath(itemPath)
	base := path.Base(p)
	if base == "." || base == "/" || base == "" {
		return ""
	}
	if LooksLikeMediaFile(base) {
		return base
	}
	return ""
}

// DirRelPath returns RelPath with a trailing media filename stripped so the
// deep link targets the containing folder.
func DirRelPath(itemPath, mountPath string) string {
	rel := RelPath(itemPath, mountPath)
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return ""
	}
	parts := strings.Split(rel, "/")
	last := parts[len(parts)-1]
	if LooksLikeMediaFile(last) {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "/")
}
