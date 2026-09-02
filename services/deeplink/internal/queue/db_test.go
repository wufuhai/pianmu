package queue

import (
	"path/filepath"
	"testing"
)

func TestInsertAndStatus(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(filepath.Join(dir, "deeplink.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	ok, err := q.InsertJob(Job{
		Path:     "/电影/中国/活着",
		Title:    "活着",
		Source:   "aliyun",
		RelPath:  "中国/活着",
		ShareID:  "abc",
		Status:   "pending",
		Priority: PriorityP0,
	})
	if err != nil || !ok {
		t.Fatalf("insert ok=%v err=%v", ok, err)
	}
	ok, err = q.InsertJob(Job{Path: "/电影/中国/活着", Status: "pending"})
	if err != nil || ok {
		t.Fatalf("duplicate should ignore: ok=%v err=%v", ok, err)
	}
	counts, err := q.StatusCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts["pending"] != 1 {
		t.Fatalf("counts=%v", counts)
	}
	if err := q.MarkOK("/电影/中国/活着", "fid1"); err != nil {
		t.Fatal(err)
	}
	counts, _ = q.StatusCounts()
	if counts["ok"] != 1 {
		t.Fatalf("counts=%v", counts)
	}
}
