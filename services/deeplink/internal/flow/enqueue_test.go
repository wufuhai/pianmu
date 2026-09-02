package flow

import (
	"path/filepath"
	"testing"

	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

func TestEnqueueAndCommitFixture(t *testing.T) {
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

	st, err := EnqueueInterest(pdb, qdb, 50)
	if err != nil {
		t.Fatal(err)
	}
	if st.Inserted != 1 {
		t.Fatalf("stats=%+v want inserted=1", st)
	}
	jobs, err := qdb.ListByStatuses([]string{"pending"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].RelPath != "中国" {
		t.Fatalf("jobs=%+v", jobs)
	}

	if err := pdb.SetDeepLink(jobs[0].Path, "fid_live"); err != nil {
		t.Fatal(err)
	}
	_ = qdb.MarkOK(jobs[0].Path, "fid_live")
	_ = pdb.ClearInterest(jobs[0].Path)
	id, ok, err := pdb.GetDeepLink(jobs[0].Path)
	if err != nil || !ok || id != "fid_live" {
		t.Fatalf("deeplink id=%q ok=%v err=%v", id, ok, err)
	}

	st2, err := EnqueueInterest(pdb, qdb, 50)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Inserted != 0 {
		t.Fatalf("expected 0 new inserts, got %+v", st2)
	}
}
