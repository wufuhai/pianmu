package pathx

import "strings"

// Share is a mount record used for longest-prefix resolution (pianmu ResolveShare).
type Share struct {
	MountPath    string
	Driver       string
	ShareID      string
	SharePwd     string
	RootFolderID string
	RelPath      string // filled by ResolveShare
	URL          string
}

// ResolveShare picks the longest mount_path prefix, matching pianmu semantics.
func ResolveShare(itemPath string, shares []Share) (Share, bool) {
	p := NormalizePath(itemPath)
	var best Share
	bestLen := -1
	for _, sh := range shares {
		mp := NormalizePath(sh.MountPath)
		if mp != "/" && !strings.HasPrefix(p, mp+"/") && p != mp {
			continue
		}
		if mp == "/" && p != "/" && !strings.HasPrefix(p, "/") {
			continue
		}
		if len(mp) > bestLen {
			out := sh
			out.MountPath = mp
			out.RelPath = RelPath(p, mp)
			out.URL = ShareDeepURL(out.Driver, out.ShareID, out.RootFolderID, out.SharePwd)
			best = out
			bestLen = len(mp)
		}
	}
	if bestLen < 0 {
		return Share{}, false
	}
	return best, true
}
