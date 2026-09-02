package sharewalk

import "testing"

func TestMatchName(t *testing.T) {
	items := []Item{
		{FileID: "f1", Name: "中国", IsFolder: true},
		{FileID: "f2", Name: "活着.mkv", IsFolder: false},
	}
	wantFile := true
	hit := matchName(items, "活着.mkv", &wantFile)
	if hit == nil || hit.FileID != "f2" {
		t.Fatalf("%+v", hit)
	}
	wantFolder := false
	hit = matchName(items, "中国", &wantFolder)
	if hit == nil || hit.FileID != "f1" {
		t.Fatalf("%+v", hit)
	}
}
