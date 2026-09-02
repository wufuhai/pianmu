package aliyunshare

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	apiBase = "https://api.aliyundrive.com"
	ua      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

// Client talks to anonymous alipan share APIs.
type Client struct {
	HTTP    *http.Client
	Pause   time.Duration // sleep between list calls
	lastCall time.Time
}

func New(pause time.Duration) *Client {
	if pause <= 0 {
		pause = 500 * time.Millisecond
	}
	return &Client{
		HTTP:  &http.Client{Timeout: 45 * time.Second},
		Pause: pause,
	}
}

func (c *Client) throttle() {
	if c.lastCall.IsZero() {
		c.lastCall = time.Now()
		return
	}
	wait := c.Pause - time.Since(c.lastCall)
	if wait > 0 {
		time.Sleep(wait)
	}
	c.lastCall = time.Now()
}

type tokenResp struct {
	ShareToken string `json:"share_token"`
	Code       string `json:"code"`
	Message    string `json:"message"`
}

type listResp struct {
	Items      []listItem `json:"items"`
	NextMarker string     `json:"next_marker"`
	Code       string     `json:"code"`
	Message    string     `json:"message"`
}

type listItem struct {
	FileID   string `json:"file_id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // folder | file
	ParentID string `json:"parent_file_id"`
}

// ResolveError classifies share/list failures for the worker.
type ResolveError struct {
	Code    string
	Message string
}

func (e *ResolveError) Error() string {
	if e.Code != "" {
		return e.Code + ": " + e.Message
	}
	return e.Message
}

func (c *Client) getShareToken(shareID, sharePwd string) (string, error) {
	c.throttle()
	body := map[string]any{"share_id": shareID}
	if sharePwd != "" {
		body["share_pwd"] = sharePwd
	}
	var out tokenResp
	if err := c.post(apiBase+"/v2/share_link/get_share_token", "", body, &out); err != nil {
		return "", err
	}
	if out.Code != "" {
		return "", &ResolveError{Code: mapCode(out.Code), Message: out.Message}
	}
	if out.ShareToken == "" {
		return "", &ResolveError{Code: "token_empty", Message: "empty share_token"}
	}
	return out.ShareToken, nil
}

func mapCode(code string) string {
	switch code {
	case "ShareLinkTokenInvalid", "ShareLinkExpired", "ShareLinkNotExist", "NotFound.ShareLink":
		return "share_invalid"
	case "ForbiddenShareLinkCancelled", "ShareLinkCancelled":
		return "share_invalid"
	case "InvalidSharePwd", "SharePwdError":
		return "auth_required"
	case "UserDeviceLimitExceeded", "TooManyRequests":
		return "rate_limited"
	case "Captcha", "NeedVerify", "Forbidden":
		return "captcha_blocked"
	default:
		if strings.Contains(strings.ToLower(code), "captcha") {
			return "captcha_blocked"
		}
		return code
	}
}

func (c *Client) listFolder(shareID, shareToken, parentFileID string) ([]listItem, error) {
	var all []listItem
	marker := ""
	for {
		c.throttle()
		body := map[string]any{
			"share_id":         shareID,
			"parent_file_id":   parentFileID,
			"limit":            100,
			"order_by":         "name",
			"order_direction":  "ASC",
			"image_thumbnail_process": "image/resize,w_160/format,jpeg",
			"image_url_process":       "image/resize,w_1920/format,jpeg",
			"video_thumbnail_process": "video/snapshot,t_1000,f_jpg,ar_auto,w_300",
		}
		if marker != "" {
			body["marker"] = marker
		}
		var out listResp
		if err := c.post(apiBase+"/adrive/v2/file/list_by_share", shareToken, body, &out); err != nil {
			return nil, err
		}
		if out.Code != "" {
			return nil, &ResolveError{Code: mapCode(out.Code), Message: out.Message}
		}
		all = append(all, out.Items...)
		if out.NextMarker == "" {
			break
		}
		marker = out.NextMarker
	}
	return all, nil
}

func (c *Client) post(url, shareToken string, body any, dest any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://www.alipan.com/")
	req.Header.Set("Origin", "https://www.alipan.com")
	req.Header.Set("x-canary", "client=web,app=share,version=v2")
	if shareToken != "" {
		req.Header.Set("x-share-token", shareToken)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		var er struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &er)
		if er.Code != "" {
			return &ResolveError{Code: mapCode(er.Code), Message: er.Message}
		}
		return &ResolveError{Code: "http_error", Message: fmt.Sprintf("status %d", res.StatusCode)}
	}
	return json.Unmarshal(data, dest)
}

// ResolveDir walks directory segments under startFolderID and returns the final folder_id.
// segments are directory names only (media filename already stripped).
func (c *Client) ResolveDir(shareID, sharePwd, startFolderID string, segments []string) (folderID string, err error) {
	if startFolderID == "" || strings.EqualFold(startFolderID, "root") {
		startFolderID = "root"
	}
	token, err := c.getShareToken(shareID, sharePwd)
	if err != nil {
		return "", err
	}
	cur := startFolderID
	if len(segments) == 0 {
		return cur, nil
	}
	for _, name := range segments {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		items, err := c.listFolder(shareID, token, cur)
		if err != nil {
			return "", err
		}
		var matched *listItem
		for i := range items {
			it := &items[i]
			if it.Type != "folder" {
				continue
			}
			if it.Name == name {
				matched = it
				break
			}
		}
		if matched == nil {
			// case-insensitive fallback
			lower := strings.ToLower(name)
			for i := range items {
				it := &items[i]
				if it.Type != "folder" {
					continue
				}
				if strings.ToLower(it.Name) == lower {
					matched = it
					break
				}
			}
		}
		if matched == nil {
			return "", &ResolveError{
				Code:    "not_found",
				Message: fmt.Sprintf("folder %q not under %s", name, cur),
			}
		}
		cur = matched.FileID
	}
	return cur, nil
}
