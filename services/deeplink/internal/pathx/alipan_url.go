package pathx

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	reAlipanShare  = regexp.MustCompile(`(?i)/(?:s|t)/([A-Za-z0-9_-]+)`)
	reAlipanFolder = regexp.MustCompile(`(?i)/folder/([A-Za-z0-9]+)`)
)

// AlipanFolderRef is a parsed alipan share folder URL.
type AlipanFolderRef struct {
	ShareID  string
	FolderID string // empty means share root (no /folder/ segment)
	RawURL   string
}

// ParseAlipanFolderURL extracts share_id and folder_id from an alipan/aliyundrive share URL.
func ParseAlipanFolderURL(raw string) (AlipanFolderRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return AlipanFolderRef{}, fmt.Errorf("empty url")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return AlipanFolderRef{}, fmt.Errorf("bad url: %w", err)
	}
	host := strings.ToLower(u.Host)
	if !strings.Contains(host, "alipan.com") && !strings.Contains(host, "aliyundrive.com") {
		return AlipanFolderRef{}, fmt.Errorf("not an alipan share url")
	}
	path := u.Path
	sm := reAlipanShare.FindStringSubmatch(path)
	if len(sm) < 2 {
		return AlipanFolderRef{}, fmt.Errorf("share_id not found in url")
	}
	ref := AlipanFolderRef{ShareID: sm[1], RawURL: u.String()}
	fm := reAlipanFolder.FindStringSubmatch(path)
	if len(fm) >= 2 {
		ref.FolderID = fm[1]
	}
	if ref.FolderID == "" {
		return AlipanFolderRef{}, fmt.Errorf("folder_id required: paste a /folder/{{id}} link")
	}
	return ref, nil
}
