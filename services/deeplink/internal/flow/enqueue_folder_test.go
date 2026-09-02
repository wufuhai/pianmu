package flow

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

func TestStartFolderScanNoShare(t *testing.T) {
	dir := t.TempDir()
	pianmuPath := filepath.Join(dir, "pianmu.db")
	seedFixture(t, pianmuPath)
	pdb, err := pianmudb.Open(pianmuPath)
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	qdb, err := queue.Open(filepath.Join(dir, "deeplink.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer qdb.Close()

	res, err := StartFolderScan(pdb, qdb, "https://www.alipan.com/s/nosuchshare/folder/abc123def")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(res.Message, "找不到对应的分享") {
		t.Fatalf("message=%q err=%v", res.Message, err)
	}
}

func TestStartFolderScanOKAndActive(t *testing.T) {
	dir := t.TempDir()
	pianmuPath := filepath.Join(dir, "pianmu.db")
	seedFixture(t, pianmuPath)
	pdb, err := pianmudb.Open(pianmuPath)
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	qdb, err := queue.Open(filepath.Join(dir, "deeplink.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer qdb.Close()

	res, err := StartFolderScan(pdb, qdb, "https://www.alipan.com/s/share1/folder/rootfolder")
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted < 1 {
		t.Fatalf("%+v", res)
	}
	_, err = StartFolderScan(pdb, qdb, "https://www.alipan.com/s/share1/folder/rootfolder")
	if !errors.Is(err, queue.ErrRunActive) {
		t.Fatalf("want active err got %v", err)
	}
}
