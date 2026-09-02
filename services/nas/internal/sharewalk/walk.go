package sharewalk

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"pianmu-nas/internal/pathx"
)

const (
	shareAPI = "https://api.aliyundrive.com"
	shareUA  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

type Item struct {
	FileID   string
	Name     string
	IsFolder bool
	Size     int64
}

type Client struct {
	HTTP  *http.Client
	Pause time.Duration
	last  time.Time
}

func New() *Client {
	return &Client{
		HTTP:  &http.Client{Timeout: 45 * time.Second},
		Pause: 400 * time.Millisecond,
	}
}

func (c *Client) throttle() {
	if c.last.IsZero() {
		c.last = time.Now()
		return
	}
	wait := c.Pause - time.Since(c.last)
	if wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func (c *Client) post(url, shareToken string, body any, dest any) error {
	c.throttle()
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", shareUA)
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
			return fmt.Errorf("%s: %s", er.Code, er.Message)
		}
		return fmt.Errorf("share http %d", res.StatusCode)
	}
	return json.Unmarshal(data, dest)
}

func (c *Client) ShareToken(shareID, sharePwd string) (string, error) {
	var out struct {
		ShareToken string `json:"share_token"`
		Code       string `json:"code"`
		Message    string `json:"message"`
	}
	body := map[string]any{"share_id": shareID}
	if sharePwd != "" {
		body["share_pwd"] = sharePwd
	}
	if err := c.post(shareAPI+"/v2/share_link/get_share_token", "", body, &out); err != nil {
		return "", err
	}
	if out.Code != "" {
		return "", fmt.Errorf("%s: %s", out.Code, out.Message)
	}
	if out.ShareToken == "" {
		return "", fmt.Errorf("empty share_token")
	}
	return out.ShareToken, nil
}

func (c *Client) listFolder(shareToken, shareID, parentFileID string) ([]Item, error) {
	if parentFileID == "" || strings.EqualFold(parentFileID, "root") {
		parentFileID = "root"
	}
	var all []Item
	marker := ""
	for {
		body := map[string]any{
			"share_id":        shareID,
			"parent_file_id":  parentFileID,
			"limit":           100,
			"order_by":        "name",
			"order_direction": "ASC",
		}
		if marker != "" {
			body["marker"] = marker
		}
		var out struct {
			Items []struct {
				FileID string `json:"file_id"`
				Name   string `json:"name"`
				Type   string `json:"type"`
				Size   int64  `json:"size"`
			} `json:"items"`
			NextMarker string `json:"next_marker"`
			Code       string `json:"code"`
			Message    string `json:"message"`
		}
		if err := c.post(shareAPI+"/adrive/v2/file/list_by_share", shareToken, body, &out); err != nil {
			return nil, err
		}
		if out.Code != "" {
			return nil, fmt.Errorf("%s: %s", out.Code, out.Message)
		}
		for _, it := range out.Items {
			all = append(all, Item{
				FileID:   it.FileID,
				Name:     it.Name,
				IsFolder: it.Type == "folder",
				Size:     it.Size,
			})
		}
		if out.NextMarker == "" {
			break
		}
		marker = out.NextMarker
	}
	return all, nil
}

func matchName(items []Item, name string, wantFile *bool) *Item {
	pick := func(eq func(a, b string) bool) *Item {
		for i := range items {
			it := &items[i]
			if !eq(it.Name, name) {
				continue
			}
			if wantFile != nil {
				if *wantFile && it.IsFolder {
					continue
				}
				if !*wantFile && !it.IsFolder {
					continue
				}
			}
			return it
		}
		return nil
	}
	if hit := pick(func(a, b string) bool { return a == b }); hit != nil {
		return hit
	}
	return pick(func(a, b string) bool { return strings.EqualFold(a, b) })
}

// Resolve finds the single file or folder to 转存. Never walks to save a share root.
func (c *Client) Resolve(shareToken, shareID, startFolderID, relPath, folderIDHint string) (*Item, error) {
	if shareID == "" {
		return nil, fmt.Errorf("empty share_id")
	}
	target, err := pathx.ParseRel(relPath)
	if err != nil {
		return nil, err
	}
	cur := startFolderID
	if cur == "" || strings.EqualFold(cur, "root") {
		cur = "root"
	}
	if folderIDHint != "" && !strings.EqualFold(folderIDHint, "root") {
		if target.LastIsFile {
			items, err := c.listFolder(shareToken, shareID, folderIDHint)
			if err != nil {
				return nil, err
			}
			want := true
			hit := matchName(items, target.Last, &want)
			if hit == nil {
				return nil, fmt.Errorf("分享内找不到文件 %s", target.Last)
			}
			return hit, nil
		}
		return &Item{FileID: folderIDHint, Name: target.Last, IsFolder: true}, nil
	}
	for _, dir := range target.Dirs {
		items, err := c.listFolder(shareToken, shareID, cur)
		if err != nil {
			return nil, err
		}
		wantFolder := false
		hit := matchName(items, dir, &wantFolder)
		if hit == nil {
			return nil, fmt.Errorf("分享内找不到目录 %q", dir)
		}
		cur = hit.FileID
	}
	items, err := c.listFolder(shareToken, shareID, cur)
	if err != nil {
		return nil, err
	}
	wantFile := target.LastIsFile
	hit := matchName(items, target.Last, &wantFile)
	if hit == nil {
		hit = matchName(items, target.Last, nil)
	}
	if hit == nil {
		return nil, fmt.Errorf("分享内找不到 %s", target.Last)
	}
	return hit, nil
}
