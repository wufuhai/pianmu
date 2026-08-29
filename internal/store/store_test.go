package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveShareLongestPrefix(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if err := st.ReplaceShares([]Share{
		{MountPath: "/电影", Driver: "AliyundriveShare", ShareID: "short"},
		{MountPath: "/电影/日本", Driver: "AliyundriveShare", ShareID: "long", SharePwd: "73mn", RootFolderID: "folderjp"},
		{MountPath: "/电视剧", Driver: "PikPakShare", ShareID: "pk1", RootFolderID: "pkfolder"},
	}); err != nil {
		t.Fatal(err)
	}

	sh, ok, err := st.ResolveShare("./电影/日本/某部.mkv")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if sh.ShareID != "long" || sh.SharePwd != "73mn" || sh.RelPath != "某部.mkv" {
		t.Fatalf("%+v", sh)
	}
	if sh.URL != "https://www.alipan.com/s/long/folder/folderjp?pwd=73mn" {
		t.Fatalf("url %s", sh.URL)
	}

	sh, ok, err = st.ResolveShare("/电视剧/某剧")
	if err != nil || !ok || sh.ShareID != "pk1" {
		t.Fatalf("ok=%v err=%v %+v", ok, err, sh)
	}
	if sh.RelPath != "某剧" || sh.URL != "https://mypikpak.com/s/pk1/pkfolder" {
		t.Fatalf("url %s rel=%s", sh.URL, sh.RelPath)
	}

	if got := RelPath("./电影/中国/霸王别姬", "/电影/中国"); got != "霸王别姬" {
		t.Fatalf("rel %q", got)
	}
	if got := RelPath("/电影/中国", "/电影/中国"); got != "" {
		t.Fatalf("empty rel %q", got)
	}

	_, ok, err = st.ResolveShare("./纪录片/x")
	if err != nil || ok {
		t.Fatalf("expected miss, ok=%v err=%v", ok, err)
	}
}

func TestSourceFromIndex(t *testing.T) {
	if g := SourceFromIndex("index.115.txt", "115", "./🏷️我的115分享/x"); g != "115" {
		t.Fatalf("got %q", g)
	}
	if g := SourceFromIndex("index.movie.txt", "movie", "./电影/x"); g != "aliyun" {
		t.Fatalf("got %q", g)
	}
}

func TestPosterThumb(t *testing.T) {
	got := PosterThumb("https://img9.doubanio.com/view/photo/l/public/p1.webp")
	if !strings.Contains(got, "/photo/s_ratio_poster/") {
		t.Fatalf("got %s", got)
	}
	if PosterThumb("") != "" || PosterThumb("not-a-url") != "" {
		t.Fatal("expected empty")
	}
}

func TestQualityFromPath(t *testing.T) {
	if g := QualityFromPath("./电影/Foo.2019.2160p.BluRay.REMUX.mkv"); g != "4K REMUX" {
		t.Fatalf("got %q", g)
	}
	if g := QualityFromPath("./剧/Bar.1080p.WEB-DL.mkv"); g != "1080p" {
		t.Fatalf("got %q", g)
	}
	if g := QualityFromPath("./电影/无分辨率"); g != "" {
		t.Fatalf("got %q", g)
	}
}

func TestSearchPrefersAliyun(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "115", Path: "./🏷️我的115分享/某部.1080p.mkv", Title: "某部", Rating: "9.9", Source: "115"},
		{Category: "movie", Path: "./电影/某部.2160p.mkv", Title: "某部", Rating: "8.0", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Search("某部", 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("len=%d err=%v", len(got), err)
	}
	if got[0].Source != "aliyun" || got[1].Source != "115" {
		t.Fatalf("order %+v %+v", got[0], got[1])
	}
}

func TestBrowseFoldersAndFilter(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/中国/霸王别姬", Title: "霸王别姬", Rating: "9.6", Source: "aliyun"},
		{Category: "movie", Path: "./电影/日本/某部", Title: "某部", Rating: "8.1", Source: "aliyun"},
		{Category: "movie", Path: "./🏷️我的115分享/某部", Title: "某部115", Rating: "9.9", Source: "115"},
		{Category: "tv", Path: "./电视剧/庆余年", Title: "庆余年", Rating: "8.0", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	cats, err := st.Categories()
	if err != nil || len(cats) != 2 {
		t.Fatalf("cats=%+v err=%v", cats, err)
	}
	folders, items, total, err := st.Browse(BrowseOpts{Category: "movie", Source: "aliyun", Page: 1, Limit: 20})
	if err != nil || total != 2 {
		t.Fatalf("total=%d err=%v", total, err)
	}
	if len(items) != 2 || items[0].Title != "霸王别姬" {
		t.Fatalf("items=%+v", items)
	}
	if len(folders) == 0 || folders[0].Name != "电影" {
		t.Fatalf("folders=%+v", folders)
	}
	folders, _, total, err = st.Browse(BrowseOpts{Category: "movie", Dir: "/电影", Source: "aliyun", Page: 1, Limit: 20})
	if err != nil || total != 2 {
		t.Fatalf("dir total=%d err=%v", total, err)
	}
	if len(folders) != 2 {
		t.Fatalf("subfolders=%+v", folders)
	}
}
