package index

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"pianmu/internal/store"
)

type Fetcher struct {
	BaseURL string
	Client  *http.Client
}

func NewFetcher(baseURL string) *Fetcher {
	return &Fetcher{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Client:  &http.Client{Timeout: 15 * time.Minute},
	}
}

func defaultMirrors() []string {
	return []string{
		"https://tvv.tw/https://raw.githubusercontent.com/xiaoyaDev/data/main",
		"https://ghproxy.net/https://raw.githubusercontent.com/xiaoyaDev/data/main",
		"https://raw.gitmirror.com/xiaoyaDev/data/main",
		"https://cdn.jsdelivr.net/gh/xiaoyaDev/data@main",
		"https://fastly.jsdelivr.net/gh/xiaoyaDev/data@main",
	}
}

func (f *Fetcher) bases() []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	add(f.BaseURL)
	if extra := os.Getenv("PIANMU_INDEX_MIRRORS"); extra != "" {
		for _, part := range strings.Split(extra, ",") {
			add(part)
		}
	}
	for _, m := range defaultMirrors() {
		add(m)
	}
	return out
}

func (f *Fetcher) RemoteVersion() (string, error) {
	body, err := f.get("/version.txt")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}

func (f *Fetcher) DownloadIndex(destZip string) error {
	return f.downloadTo("/index.zip", destZip)
}

func (f *Fetcher) get(rel string) ([]byte, error) {
	if !strings.HasPrefix(rel, "/") {
		rel = "/" + rel
	}
	var last error
	for _, base := range f.bases() {
		url := base + rel
		body, err := f.getURL(url)
		if err != nil {
			log.Printf("pianmu miss %s: %v", url, err)
			last = err
			continue
		}
		log.Printf("pianmu hit %s (%d bytes)", url, len(body))
		return body, nil
	}
	if last == nil {
		return nil, fmt.Errorf("no index URL configured")
	}
	return nil, last
}

func (f *Fetcher) getURL(url string) ([]byte, error) {
	res, err := f.doGET(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(res.Body)
}

func (f *Fetcher) downloadTo(rel, dest string) error {
	if !strings.HasPrefix(rel, "/") {
		rel = "/" + rel
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	var last error
	for _, base := range f.bases() {
		url := base + rel
		n, err := f.downloadURL(url, dest)
		if err != nil {
			log.Printf("pianmu miss %s: %v", url, err)
			last = err
			continue
		}
		log.Printf("pianmu hit %s (%d bytes)", url, n)
		return nil
	}
	if last == nil {
		return fmt.Errorf("no index URL configured")
	}
	return last
}

func (f *Fetcher) downloadURL(url, dest string) (int64, error) {
	res, err := f.doGET(url)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	tmp := dest + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, res.Body)
	closeErr := out.Close()
	if err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return 0, closeErr
	}
	if n < 64 {
		_ = os.Remove(tmp)
		return 0, fmt.Errorf("GET %s: payload too small (%d bytes)", url, n)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return n, nil
}

func (f *Fetcher) doGET(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pianmu/0.1")
	res, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return res, nil
}

func ImportZip(zipPath string, st *store.Store) (int, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer r.Close()

	var items []store.Item
	for _, f := range r.File {
		name := path.Base(f.Name)
		if !strings.HasPrefix(name, "index.") || !strings.HasSuffix(name, ".txt") {
			continue
		}
		if strings.Contains(name, "music") || strings.Contains(name, "book") || strings.Contains(name, "non.video") {
			continue
		}
		cat := categoryFromName(name)
		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			if it, ok := parseLine(cat, sc.Text()); ok {
				it.Source = store.SourceFromIndex(name, cat, it.Path)
				items = append(items, it)
			}
		}
		err = sc.Err()
		rc.Close()
		if err != nil {
			return 0, err
		}
	}
	if err := st.ReplaceAll(items); err != nil {
		return 0, err
	}
	return len(items), nil
}

func categoryFromName(name string) string {
	name = strings.TrimPrefix(name, "index.")
	name = strings.TrimSuffix(name, ".txt")
	if i := strings.IndexByte(name, '.'); i > 0 {
		return name[:i]
	}
	return name
}

func parseLine(category, line string) (store.Item, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return store.Item{}, false
	}
	parts := strings.Split(line, "#")
	it := store.Item{Category: category, Path: parts[0]}
	if len(parts) > 1 {
		it.Title = parts[1]
	}
	if it.Title == "" {
		it.Title = path.Base(strings.ReplaceAll(it.Path, "\\", "/"))
	}
	if len(parts) > 2 {
		it.DoubanID = parts[2]
	}
	if len(parts) > 3 {
		it.Rating = parts[3]
	}
	if len(parts) > 4 {
		it.Poster = store.PosterThumb(parts[4])
	}
	if len(parts) > 5 && yearOK(parts[5]) {
		it.Year = parts[5]
	}
	return it, it.Path != ""
}

// yearOK 只认像样的年份。社区索引里 parts[5] 偶尔是笔误（2925、2926）或别的 4 位数字，
// 不设上限的话它们会永远排在「年份最新」最前面。
func yearOK(s string) bool {
	if len(s) != 4 {
		return false
	}
	n := 0
	for i := 0; i < 4; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n >= 1880 && n <= time.Now().Year()+1
}
