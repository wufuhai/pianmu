package pianmudb

import (
	"path/filepath"
	"testing"

	"pianmu-deeplink/internal/pathx"
)

func TestSetDeepLinkRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pianmu.db")
	d, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// minimal tables for share resolve elsewhere; here only deep_links
	if err := d.EnsureDeepLinks(); err != nil {
		t.Fatal(err)
	}
	p := pathx.NormalizePath("./电影/中国/活着")
	if err := d.SetDeepLink(p, "folderABC"); err != nil {
		t.Fatal(err)
	}
	id, ok, err := d.GetDeepLink("./电影/中国/活着")
	if err != nil || !ok || id != "folderABC" {
		t.Fatalf("got id=%q ok=%v err=%v", id, ok, err)
	}
	if err := d.SetDeepLink(p, ""); err != nil {
		t.Fatal(err)
	}
	_, ok, err = d.GetDeepLink(p)
	if err != nil || ok {
		t.Fatalf("expected deleted, ok=%v err=%v", ok, err)
	}
}
