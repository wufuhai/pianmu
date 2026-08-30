package store

import "testing"

func item(id int64, title, doubanID, path string) Item {
	return Item{ID: id, Title: title, DoubanID: doubanID, Path: path, Source: "aliyun"}
}

func TestGroupPageCollapsesVersions(t *testing.T) {
	// 同一部片的三个版本（豆瓣 ID 相同）应当只留一张卡。
	items := []Item{
		item(1, "霸王别姬", "1291546", "/电影/霸王别姬.1080p"),
		item(2, "霸王别姬", "1291546", "/电影/霸王别姬.4K"),
		item(3, "霸王别姬", "1291546", "/电影/霸王别姬.720p"),
		item(4, "活着", "1292365", "/电影/活着.1080p"),
	}

	got, total := GroupPage(items, 1, 60)
	if total != 2 {
		t.Fatalf("total = %d, want 2", total)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
}

func TestGroupPagePrefersBestVersion(t *testing.T) {
	// 4K 版本应当顶替 480p 当主条目，卡片才不会显示最差的那版。
	items := []Item{
		item(1, "某片", "1", "/电影/某片.480p"),
		item(2, "某片", "1", "/电影/某片.4K"),
	}
	got, _ := GroupPage(items, 1, 60)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].ID != 2 {
		t.Fatalf("primary = %d, want 2 (4K 版本)", got[0].ID)
	}
}

func TestGroupPagePaginatesGroupsNotRows(t *testing.T) {
	items := []Item{
		item(1, "A", "1", "/a"), item(2, "A", "1", "/a.4k"),
		item(3, "B", "2", "/b"), item(4, "B", "2", "/b.4k"),
		item(5, "C", "3", "/c"),
	}

	got, total := GroupPage(items, 1, 2)
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(got) != 2 || got[0].Title != "A" || got[1].Title != "B" {
		t.Fatalf("page 1 = %v", titles(got))
	}

	got, _ = GroupPage(items, 2, 2)
	if len(got) != 1 || got[0].Title != "C" {
		t.Fatalf("page 2 = %v", titles(got))
	}

	// 越界页返回空，但不报错。
	if got, _ := GroupPage(items, 99, 2); len(got) != 0 {
		t.Fatalf("page 99 = %v", titles(got))
	}
}

func TestGroupPageEmpty(t *testing.T) {
	got, total := GroupPage(nil, 1, 60)
	if total != 0 || len(got) != 0 {
		t.Fatalf("got %d items, total %d", len(got), total)
	}
}

func titles(items []Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}
