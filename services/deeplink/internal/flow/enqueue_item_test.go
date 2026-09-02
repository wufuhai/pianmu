package flow

import (
	"path/filepath"
	"testing"

	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

func TestEnqueueItemHot(t *testing.T) {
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

	res, err := EnqueueItem(pdb, qdb, pianmudb.Item{
		ID: 1, Path: "/电影/中国/活着", Title: "活着", Source: "aliyun",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Status != "inserted" {
		t.Fatalf("res=%+v", res)
	}
	jobs, err := qdb.ListByStatuses([]string{"pending"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Priority != queue.PriorityHot {
		t.Fatalf("jobs=%+v", jobs)
	}

	res2, err := EnqueueItem(pdb, qdb, pianmudb.Item{Path: "/电影/中国/活着"})
	if err != nil {
		t.Fatal(err)
	}
	if !res2.OK || (res2.Status != "bumped" && res2.Status != "already") {
		t.Fatalf("second=%+v", res2)
	}
}
