package queue

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInsertClaimPause(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(filepath.Join(dir, "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	id, err := q.Insert(Job{Title: "活着", ShareID: "abc", RelPath: "中国/活着.mkv", Priority: 10})
	if err != nil {
		t.Fatal(err)
	}
	j, err := q.ClaimNext()
	if err != nil || j == nil || j.ID != id || j.Status != "saving" {
		t.Fatalf("claim %+v %v", j, err)
	}
	if err := q.Pause(id); err != nil {
		t.Fatal(err)
	}
	j, _ = q.Get(id)
	if j.Status != "paused" {
		t.Fatal(j.Status)
	}
	if err := q.Resume(id); err != nil {
		t.Fatal(err)
	}
	if err := q.BumpPriority(id); err != nil {
		t.Fatal(err)
	}
	j, _ = q.Get(id)
	if j.Priority != 1 || j.Status != "pending" {
		t.Fatalf("%+v", j)
	}
	_ = os.Remove(filepath.Join(dir, "jobs.db"))
}
