package queue

import (
	"path/filepath"
	"testing"
)

func TestRunPauseResume(t *testing.T) {
	q, err := Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	run, err := q.CreateRun(Run{
		ShareID: "abc", FolderID: "folder1", ShareURL: "https://www.alipan.com/s/abc/folder/folder1",
		MountPath: "/电影", Driver: "AliyundriveShare", Status: "running",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = q.CreateRun(Run{ShareID: "abc", FolderID: "folder1"})
	if err != ErrRunActive {
		t.Fatalf("want ErrRunActive got %v", err)
	}
	if err := q.PauseRun(run.ID, "手动暂停"); err != nil {
		t.Fatal(err)
	}
	got, err := q.GetRun(run.ID)
	if err != nil || got.Status != "paused" {
		t.Fatalf("%+v err=%v", got, err)
	}
	if err := q.ResumeRun(run.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = q.GetRun(run.ID)
	if got.Status != "running" || got.FailStreak != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestClaimHotBeforeFolder(t *testing.T) {
	q, err := Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	run, err := q.CreateRun(Run{ShareID: "s1", FolderID: "f1", Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := q.InsertJob(Job{
		Path: "/folder/a", RelPath: "a", ShareID: "s1", RootFolderID: "f1",
		Status: "pending", Priority: PriorityFolder, RunID: run.ID,
	})
	if err != nil || !ok {
		t.Fatal(err)
	}
	ok, err = q.InsertJob(Job{
		Path: "/hot/b", RelPath: "b", ShareID: "s1", RootFolderID: "f1",
		Status: "pending", Priority: PriorityHot,
	})
	if err != nil || !ok {
		t.Fatal(err)
	}
	j, claimed, err := q.ClaimNext()
	if err != nil || !claimed {
		t.Fatalf("claim %v %v", claimed, err)
	}
	if j.Path != "/hot/b" {
		t.Fatalf("want hot first, got %s", j.Path)
	}
}

func TestClaimPath(t *testing.T) {
	q, err := Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	ok, err := q.InsertJob(Job{
		Path: "/x/y", RelPath: "y", ShareID: "s", RootFolderID: "r",
		Status: "pending", Priority: PriorityHot,
	})
	if err != nil || !ok {
		t.Fatal(err)
	}
	j, claimed, err := q.ClaimPath("/x/y")
	if err != nil || !claimed || j.Status != "running" {
		t.Fatalf("%+v claimed=%v err=%v", j, claimed, err)
	}
	_, claimed, err = q.ClaimPath("/x/y")
	if err != nil || claimed {
		t.Fatalf("second claim should miss claimed=%v err=%v", claimed, err)
	}
}
