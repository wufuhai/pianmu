package install

import (
	"strings"
	"testing"
)

func TestPickAssetMatchesPlatform(t *testing.T) {
	suffix, err := PlatformAssetSuffix()
	if err != nil {
		t.Skip(err)
	}
	rel := release{
		TagName: "v0.4.0",
		Assets: []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}{
			{Name: "aliyunpan-v0.4.0-linux-amd64.zip", BrowserDownloadURL: "https://example.com/a.zip"},
			{Name: "aliyunpan-v0.4.0-" + suffix + ".zip", BrowserDownloadURL: "https://example.com/match.zip"},
		},
	}
	name, url, err := pickAsset(rel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, suffix+".zip") {
		t.Fatalf("name %q suffix %q", name, suffix)
	}
	if url != "https://example.com/match.zip" {
		t.Fatalf("url %q", url)
	}
}
