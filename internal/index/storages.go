package index

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"pianmu/internal/store"
)

var insertRe = regexp.MustCompile(`(?i)INSERT INTO x_storages VALUES\((\d+),'((?:[^']|'')*)',\d+,'([^']+)',`)

type addition struct {
	ShareID      string `json:"share_id"`
	SharePwd     string `json:"share_pwd"`
	ShareCode    string `json:"share_code"`
	ReceiveCode  string `json:"receive_code"`
	RootFolderID string `json:"root_folder_id"`
}

func (f *Fetcher) DownloadUpdate(destZip string) error {
	return f.downloadTo("/update.zip", destZip)
}

func ImportUpdateZip(zipPath string, st *store.Store) (int, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	var shares []store.Share
	for _, f := range r.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".sql") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		parsed, err := parseStoragesSQL(rc)
		rc.Close()
		if err != nil {
			return 0, err
		}
		shares = append(shares, parsed...)
	}
	if err := st.ReplaceShares(shares); err != nil {
		return 0, err
	}
	return len(shares), nil
}

func parseStoragesSQL(r io.Reader) ([]store.Share, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var out []store.Share
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "#") || !strings.Contains(strings.ToLower(line), "insert into x_storages") {
			continue
		}
		m := insertRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		mount := strings.ReplaceAll(m[2], "''", "'")
		driver := m[3]
		add := extractJSONObject(line)
		var extra addition
		if add != "" {
			if err := json.Unmarshal([]byte(add), &extra); err != nil {
				_ = json.Unmarshal([]byte(strings.ReplaceAll(add, `""`, `"`)), &extra)
			}
		}
		if extra.ShareID == "" {
			extra.ShareID = extra.ShareCode
		}
		if extra.SharePwd == "" {
			extra.SharePwd = extra.ReceiveCode
		}
		if extra.ShareID == "" {
			continue
		}
		out = append(out, store.Share{
			MountPath:    store.NormalizePath(mount),
			Driver:       driver,
			ShareID:      extra.ShareID,
			SharePwd:     extra.SharePwd,
			RootFolderID: extra.RootFolderID,
			URL:          store.ShareDeepURL(driver, extra.ShareID, extra.RootFolderID, extra.SharePwd),
		})
	}
	return out, sc.Err()
}

func extractJSONObject(line string) string {
	start := strings.Index(line, "{")
	end := strings.LastIndex(line, "}")
	if start < 0 || end <= start {
		return ""
	}
	return line[start : end+1]
}
