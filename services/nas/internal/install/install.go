package install

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	repoAPI     = "https://api.github.com/repos/tickstep/aliyunpan/releases/latest"
	downloadUA  = "pianmu-nas/1.0"
	metaName    = "install.json"
)

type Meta struct {
	Version     string `json:"version"`
	Asset       string `json:"asset"`
	Path        string `json:"path"`
	InstalledAt string `json:"installed_at"`
}

type Status struct {
	BinPath     string `json:"bin_path"`
	Exists      bool   `json:"exists"`
	Version     string `json:"version"`
	VersionErr  string `json:"version_err,omitempty"`
	MetaVersion string `json:"meta_version,omitempty"`
}

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func BinPath(dataDir string) string {
	name := "aliyunpan"
	if runtime.GOOS == "windows" {
		name = "aliyunpan.exe"
	}
	return filepath.Join(dataDir, "bin", name)
}

func metaPath(dataDir string) string {
	return filepath.Join(dataDir, metaName)
}

func LoadMeta(dataDir string) (Meta, bool) {
	b, err := os.ReadFile(metaPath(dataDir))
	if err != nil {
		return Meta{}, false
	}
	var m Meta
	if json.Unmarshal(b, &m) != nil {
		return Meta{}, false
	}
	return m, true
}

func PlatformAssetSuffix() (string, error) {
	switch runtime.GOOS {
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return "linux-amd64", nil
		case "arm64":
			return "linux-arm64", nil
		case "386":
			return "linux-386", nil
		case "arm":
			return "linux-armv7", nil
		}
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "darwin-macos-arm64", nil
		}
		return "darwin-macos-amd64", nil
	case "windows":
		switch runtime.GOARCH {
		case "amd64":
			return "windows-x64", nil
		case "arm64":
			return "windows-arm64", nil
		case "386":
			return "windows-x86", nil
		}
	}
	return "", fmt.Errorf("unsupported platform %s/%s", runtime.GOOS, runtime.GOARCH)
}

func pickAsset(rel release) (name, url string, err error) {
	suffix, err := PlatformAssetSuffix()
	if err != nil {
		return "", "", err
	}
	needle := "-" + suffix + ".zip"
	for _, a := range rel.Assets {
		if strings.HasSuffix(a.Name, needle) {
			return a.Name, a.BrowserDownloadURL, nil
		}
	}
	return "", "", fmt.Errorf("no release asset for %s", suffix)
}

// Ensure 若 bin 不存在或 force 则从 GitHub Release 安装。
func Ensure(dataDir string, force bool) (string, error) {
	bin := BinPath(dataDir)
	if !force {
		if st, err := os.Stat(bin); err == nil && st.Size() > 0 {
			return bin, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	rel, err := fetchLatest(ctx)
	if err != nil {
		return "", err
	}
	assetName, assetURL, err := pickAsset(rel)
	if err != nil {
		return "", err
	}
	zipPath := filepath.Join(dataDir, ".dl-"+assetName)
	if err := downloadFile(ctx, assetURL, zipPath); err != nil {
		return "", err
	}
	defer os.Remove(zipPath)

	tmpDir := filepath.Join(dataDir, ".extract")
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	extracted, err := unzipBinary(zipPath, tmpDir)
	if err != nil {
		return "", err
	}
	if err := copyFile(extracted, bin); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(bin, 0o755)
	}

	meta := Meta{
		Version:     strings.TrimPrefix(rel.TagName, "v"),
		Asset:       assetName,
		Path:        bin,
		InstalledAt: time.Now().Format(time.RFC3339),
	}
	b, _ := json.MarshalIndent(meta, "", "  ")
	_ = os.WriteFile(metaPath(dataDir), b, 0o644)
	return bin, nil
}

func Inspect(dataDir, bin string) Status {
	if bin == "" {
		bin = BinPath(dataDir)
	}
	st := Status{BinPath: bin}
	if fi, err := os.Stat(bin); err == nil && fi.Size() > 0 {
		st.Exists = true
	}
	if m, ok := LoadMeta(dataDir); ok {
		st.MetaVersion = m.Version
	}
	if st.Exists {
		ver, err := CLIVersion(bin)
		if err != nil {
			st.VersionErr = err.Error()
		} else {
			st.Version = ver
		}
	}
	return st
}

func CLIVersion(bin string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func fetchLatest(ctx context.Context) (release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, repoAPI, nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", downloadUA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return release{}, fmt.Errorf("github api %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return release{}, err
	}
	if rel.TagName == "" {
		return release{}, fmt.Errorf("empty release tag")
	}
	return rel, nil
}

func downloadFile(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", downloadUA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s", resp.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func unzipBinary(zipPath, destDir string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer r.Close()
	var found string
	for _, f := range r.File {
		base := filepath.Base(f.Name)
		if base != "aliyunpan" && base != "aliyunpan.exe" {
			continue
		}
		out := filepath.Join(destDir, base)
		if err := extractZipFile(f, out); err != nil {
			return "", err
		}
		found = out
		break
	}
	if found == "" {
		return "", fmt.Errorf("aliyunpan binary not found in zip")
	}
	return found, nil
}

func extractZipFile(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	w, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, rc)
	closeErr := w.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
