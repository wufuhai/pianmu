package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	if got := MediaFileName("./电影/中国/[那山].Postmen.2002.mkv"); got != "[那山].Postmen.2002.mkv" {
		t.Fatalf("media name=%q", got)
	}
	if got := MediaFileName("./电影/中国/活着"); got != "" {
		t.Fatalf("folder should have no media name, got %q", got)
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

func TestBrowseQualityFilter(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/Foo.2019.2160p.mkv", Title: "Foo", Rating: "8.0", Source: "aliyun"},
		{Category: "movie", Path: "./电影/Bar.1080p.mkv", Title: "Bar", Rating: "8.1", Source: "aliyun"},
		{Category: "movie", Path: "./电影/Baz.720p.mkv", Title: "Baz", Rating: "8.2", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	_, items, total, err := st.Browse(BrowseOpts{Category: "movie", Quality: "4k", Page: 1, Limit: 20})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "Foo" {
		t.Fatalf("4k total=%d items=%+v err=%v", total, items, err)
	}
	_, items, total, err = st.Browse(BrowseOpts{Category: "movie", Quality: "1080p", Page: 1, Limit: 20})
	if err != nil || total != 1 || items[0].Title != "Bar" {
		t.Fatalf("1080p total=%d items=%+v err=%v", total, items, err)
	}
}

func TestSearchPageAndCount(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/某部.2160p.mkv", Title: "某部", Rating: "8.0", Source: "aliyun"},
		{Category: "movie", Path: "./电影/某部续.1080p.mkv", Title: "某部续", Rating: "7.5", Source: "aliyun"},
		{Category: "115", Path: "./🏷️我的115分享/某部.mkv", Title: "某部", Rating: "9.0", Source: "115"},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := st.SearchCount("某部")
	if err != nil || n != 3 {
		t.Fatalf("count=%d err=%v", n, err)
	}
	page, err := st.SearchPage("某部", 1, 1)
	if err != nil || len(page) != 1 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	all, err := st.Search("某部", 10)
	if err != nil || len(all) != 3 || all[1].ID != page[0].ID {
		t.Fatalf("order mismatch all=%+v page=%+v", all, page)
	}
}

func TestGroupItemsKeepsSources(t *testing.T) {
	items := []Item{
		{ID: 1, Title: "某部", DoubanID: "1291546", Source: "115", Path: "./115/某部.1080p.mkv", Rating: "9.6"},
		{ID: 2, Title: "某部", DoubanID: "1291546", Source: "aliyun", Path: "./电影/某部.2160p.mkv", Rating: "9.6"},
		{ID: 3, Title: "另一部", Year: "2019", Source: "aliyun", Path: "./电影/另一部.mkv"},
		{ID: 4, Title: "另一部", Year: "2024", Source: "aliyun", Path: "./电影/另一部2.mkv"},
	}
	got := GroupItems(items)
	if len(got) != 3 {
		t.Fatalf("groups=%d", len(got))
	}
	if got[0].Primary.Source != "aliyun" || got[0].Primary.ID != 2 {
		t.Fatalf("primary %+v", got[0].Primary)
	}
	if len(got[0].Alts) != 1 || got[0].Alts[0].Source != "115" {
		t.Fatalf("alts %+v", got[0].Alts)
	}
	if got[1].Primary.Year != "2019" || got[2].Primary.Year != "2024" {
		t.Fatalf("years should stay split: %+v", got)
	}
}

func TestPathCoveredByPrefix(t *testing.T) {
	if !PathCoveredByPrefix("./电影/无效分享/测试/某部.mkv", "/电影/无效分享") {
		t.Fatal("child should match")
	}
	if !PathCoveredByPrefix("/电影/无效分享", "/电影/无效分享") {
		t.Fatal("exact should match")
	}
	if PathCoveredByPrefix("./电影/有效分享/某部.mkv", "/电影/无效分享") {
		t.Fatal("sibling should not match")
	}
	if PathCoveredByPrefix("./电影/无效分享2/某部.mkv", "/电影/无效分享") {
		t.Fatal("prefix must not swallow a longer sibling name")
	}
	if PathCoveredByPrefix("./电影/某部.mkv", "/") {
		t.Fatal("root prefix is ignored")
	}
}

func TestValidateExcludePrefix(t *testing.T) {
	mount := "/电影/无效分享"
	sug := "/电影/无效分享/测试"

	got, err := ValidateExcludePrefix("/电影/无效分享/测试", mount, sug)
	if err != nil || got != sug {
		t.Fatalf("self %q err=%v", got, err)
	}
	got, err = ValidateExcludePrefix("电影/无效分享", mount, sug)
	if err != nil || got != mount {
		t.Fatalf("mount via relative %q err=%v", got, err)
	}
	got, err = ValidateExcludePrefix("/电影/无效分享/测试/更深", mount, sug)
	if err != nil || got != "/电影/无效分享/测试/更深" {
		t.Fatalf("child %q err=%v", got, err)
	}
	if _, err := ValidateExcludePrefix("/", mount, sug); err == nil {
		t.Fatal("root should fail")
	}
	if _, err := ValidateExcludePrefix("  ", mount, sug); err == nil {
		t.Fatal("empty should fail")
	}
	if _, err := ValidateExcludePrefix("/电影", mount, sug); err == nil {
		t.Fatal("above mount should fail")
	}
	if _, err := ValidateExcludePrefix("/电影/有效分享", mount, sug); err == nil {
		t.Fatal("sibling mount should fail")
	}
	got, err = ValidateExcludePrefix("/电影", "", sug)
	if err != nil || got != "/电影" {
		t.Fatalf("no-mount ancestor %q err=%v", got, err)
	}
	if _, err := ValidateExcludePrefix("/别的", "", sug); err == nil {
		t.Fatal("unrelated without mount should fail")
	}
}

func TestUpdateExcludePrefix(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.AddExclude(Exclude{PathPrefix: "/电影/无效分享/测试", Note: "文件夹"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddExclude(Exclude{PathPrefix: "/电影/另一条", Note: "其它"}); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListExcludes()
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v err=%v", list, err)
	}
	var id int64
	for _, e := range list {
		if e.PathPrefix == "/电影/无效分享/测试" {
			id = e.ID
		}
	}
	if err := st.UpdateExcludePrefix(id, "/电影/无效分享"); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetExclude(id)
	if err != nil || got.PathPrefix != "/电影/无效分享" {
		t.Fatalf("updated %+v err=%v", got, err)
	}
	if err := st.UpdateExcludePrefix(id, "/"); err == nil {
		t.Fatal("root update should fail")
	}
	if err := st.UpdateExcludePrefix(id, "/电影/另一条"); err == nil {
		t.Fatal("duplicate update should fail")
	}
}

func TestFolderExcludePrefix(t *testing.T) {
	got := FolderExcludePrefix("./电影/无效分享/测试/某部.mkv", "/电影/无效分享")
	if got != "/电影/无效分享/测试" {
		t.Fatalf("folder %s", got)
	}
	got = FolderExcludePrefix("./电影/无效分享/某部.mkv", "/电影/无效分享")
	if got != "/电影/无效分享" {
		t.Fatalf("parent is mount %s", got)
	}
	if MountExcludePrefix("/电影/无效分享") != "/电影/无效分享" {
		t.Fatal("mount")
	}
	if MountExcludePrefix("/") != "" {
		t.Fatal("root mount rejected")
	}
}

func TestExcludeFiltersSearchBrowsePicks(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/无效分享/测试/某部.mkv", Title: "某部", Rating: "9.1", Poster: "https://img9.doubanio.com/view/photo/s_ratio_poster/public/p1.webp", Source: "aliyun"},
		{Category: "movie", Path: "./电影/无效分享/另一部.mkv", Title: "另一部", Rating: "8.2", Poster: "https://img9.doubanio.com/view/photo/s_ratio_poster/public/p2.webp", Source: "aliyun"},
		{Category: "movie", Path: "./电影/有效分享/某部.mkv", Title: "某部", Rating: "8.5", Poster: "https://img9.doubanio.com/view/photo/s_ratio_poster/public/p3.webp", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceShares([]Share{
		{MountPath: "/电影/无效分享", Driver: "AliyundriveShare", ShareID: "wtT3hMC4vti", RootFolderID: "6884e97ae2ff249cc28e49e18826118c5067ab4f"},
		{MountPath: "/电影/有效分享", Driver: "AliyundriveShare", ShareID: "good"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := st.Search("某部", 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("before exclude len=%d err=%v", len(got), err)
	}

	folder := FolderExcludePrefix("./电影/无效分享/测试/某部.mkv", "/电影/无效分享")
	if err := st.AddExclude(Exclude{ShareID: "wtT3hMC4vti", PathPrefix: folder, Note: "文件夹"}); err != nil {
		t.Fatal(err)
	}
	got, err = st.Search("某部", 10)
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Path, "有效分享") {
		t.Fatalf("after folder exclude %+v err=%v", got, err)
	}
	n, err := st.SearchCount("某部")
	if err != nil || n != 1 {
		t.Fatalf("count=%d err=%v", n, err)
	}
	_, items, total, err := st.Browse(BrowseOpts{Category: "movie", Source: "aliyun", Page: 1, Limit: 20})
	if err != nil || total != 2 {
		t.Fatalf("browse after folder total=%d items=%d err=%v", total, len(items), err)
	}

	if err := st.AddExclude(Exclude{ShareID: "wtT3hMC4vti", PathPrefix: MountExcludePrefix("/电影/无效分享"), Note: "整挂载"}); err != nil {
		t.Fatal(err)
	}
	got, err = st.Search("某部", 10)
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Path, "有效分享") {
		t.Fatalf("after mount exclude %+v err=%v", got, err)
	}
	_, items, total, err = st.Browse(BrowseOpts{Category: "movie", Source: "aliyun", Page: 1, Limit: 20})
	if err != nil || total != 1 || len(items) != 1 || !strings.Contains(items[0].Path, "有效分享") {
		t.Fatalf("browse after mount total=%d items=%+v err=%v", total, items, err)
	}
	picks, err := st.ListPicks(40)
	if err != nil || len(picks) != 1 || !strings.Contains(picks[0].Path, "有效分享") {
		t.Fatalf("picks %+v err=%v", picks, err)
	}

	list, err := st.ListExcludes()
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if err := st.RemoveExclude(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveExclude(list[1].ID); err != nil {
		t.Fatal(err)
	}
	n, err = st.SearchCount("某部")
	if err != nil || n != 2 {
		t.Fatalf("after undo count=%d err=%v", n, err)
	}
}

func TestDeepLinkInterestTouchAndClear(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	path := "./电影/有效/活着"
	if err := st.TouchDeepLinkInterest(path, 7, "活着", "aliyun"); err != nil {
		t.Fatal(err)
	}
	if err := st.TouchDeepLinkInterest(path, 7, "活着", "aliyun"); err != nil {
		t.Fatal(err)
	}
	n, err := st.DeepLinkInterestCount()
	if err != nil || n != 1 {
		t.Fatalf("count=%d err=%v", n, err)
	}
	if err := st.SetDeepLink(path, "folderABC"); err != nil {
		t.Fatal(err)
	}
	n, err = st.DeepLinkInterestCount()
	if err != nil || n != 0 {
		t.Fatalf("interest should clear after deep link count=%d err=%v", n, err)
	}
	if err := st.TouchDeepLinkInterest(path, 7, "活着", "aliyun"); err != nil {
		t.Fatal(err)
	}
	n, err = st.DeepLinkInterestCount()
	if err != nil || n != 0 {
		t.Fatalf("should not re-touch when deep link exists count=%d err=%v", n, err)
	}
}

func TestDeepLinkSurvivesReplaceAll(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	path := "./电影/有效/活着"
	if err := st.SetDeepLink(path, "folderABC"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: path, Title: "活着", Rating: "9.2", Poster: "https://x/p.webp", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	dl, ok, err := st.GetDeepLink(path)
	if err != nil || !ok || dl.FolderID != "folderABC" {
		t.Fatalf("deep link after replace %+v ok=%v err=%v", dl, ok, err)
	}
	if err := st.SetDeepLink(path, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.GetDeepLink(path); err != nil || ok {
		t.Fatalf("clear should remove ok=%v err=%v", ok, err)
	}
}

func TestNeedsHomePicksRebuild(t *testing.T) {
	now := time.Date(2026, 8, 30, 10, 0, 0, 0, time.Local)
	if !NeedsHomePicksRebuild("", now) {
		t.Fatal("empty needs rebuild")
	}
	if !NeedsHomePicksRebuild("2026-08-29 03:00:00", now) {
		t.Fatal("yesterday needs rebuild")
	}
	if NeedsHomePicksRebuild("2026-08-30 03:00:00", now) {
		t.Fatal("today should be fresh")
	}
}

func TestRebuildHomePicks(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/有效/活着", Title: "活着", DoubanID: "1", Rating: "9.2", Poster: "https://img9.doubanio.com/p1.webp", Source: "aliyun"},
		{Category: "daily", Path: "./每日更新/电影/新片", Title: "新片", DoubanID: "2", Rating: "8.8", Poster: "https://img9.doubanio.com/p2.webp", Source: "aliyun"},
		{Category: "movie", Path: "./电影/4K REMUX/死盘", Title: "死盘", DoubanID: "3", Rating: "9.9", Poster: "https://img9.doubanio.com/p3.webp", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceShares([]Share{
		{MountPath: "/电影/有效", Driver: "AliyundriveShare", ShareID: "good"},
		{MountPath: "/每日更新", Driver: "AliyundriveShare", ShareID: "daily"},
		{MountPath: "/", Driver: "AliyundriveShare", ShareID: "dead"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddExclude(Exclude{ShareID: "dead", PathPrefix: "/电影/4K REMUX", Note: "死"}); err != nil {
		t.Fatal(err)
	}
	n, err := st.RebuildHomePicks(24)
	if err != nil || n != 2 {
		t.Fatalf("rebuild n=%d err=%v", n, err)
	}
	picks, err := st.ListHomePicks()
	if err != nil || len(picks) != 2 {
		t.Fatalf("list=%+v err=%v", picks, err)
	}
	for _, it := range picks {
		if strings.Contains(it.Path, "死盘") {
			t.Fatalf("dead share in picks: %+v", it)
		}
	}
	built, err := st.HomePicksBuiltAt()
	if err != nil || NeedsHomePicksRebuild(built, time.Now()) {
		t.Fatalf("built_at=%q err=%v", built, err)
	}
	// EnsureHomePicks 同日不重算条数结构
	again, err := st.EnsureHomePicks(time.Now(), 24)
	if err != nil || len(again) != 2 {
		t.Fatalf("ensure %+v err=%v", again, err)
	}
}

func TestListPicksBoostsDailyUpdate(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/经典/老王别姬", Title: "霸王别姬", DoubanID: "1", Rating: "9.6", Poster: "https://img9.doubanio.com/p1.webp", Source: "aliyun"},
		{Category: "daily", Path: "./每日更新/电影/新片A", Title: "新片A", DoubanID: "2", Rating: "8.7", Poster: "https://img9.doubanio.com/p2.webp", Source: "aliyun"},
		{Category: "movie", Path: "./电影/其他/普通高分", Title: "普通高分", DoubanID: "3", Rating: "9.0", Poster: "https://img9.doubanio.com/p3.webp", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	picks, err := st.ListPicks(10)
	if err != nil || len(picks) < 2 {
		t.Fatalf("picks=%+v err=%v", picks, err)
	}
	// 8.7+1.0=9.7 > 9.6，每日更新应压过同级老片。
	if !strings.Contains(picks[0].Path, "每日更新") {
		t.Fatalf("want daily-update first, got %+v", picks)
	}
	if !DailyUpdatePath("./每日更新/六大合集/某部") || DailyUpdatePath("./电影/某部") {
		t.Fatal("DailyUpdatePath")
	}
}

func TestListPicksDropsSameShareAsExclude(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/4K REMUX/霸王别姬", Title: "霸王别姬", DoubanID: "1", Rating: "9.5", Poster: "https://img9.doubanio.com/p1.webp", Source: "aliyun"},
		{Category: "movie", Path: "./动漫/国漫/动漫系列/猫和老鼠", Title: "猫和老鼠", DoubanID: "2", Rating: "9.8", Poster: "https://img9.doubanio.com/p2.webp", Source: "aliyun"},
		{Category: "movie", Path: "./电影/中国/有效/活着", Title: "活着", DoubanID: "3", Rating: "9.2", Poster: "https://img9.doubanio.com/p3.webp", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceShares([]Share{
		{MountPath: "/", Driver: "AliyundriveShare", ShareID: "wtT3hMC4vti", RootFolderID: "deadfolder"},
		{MountPath: "/电影/中国", Driver: "AliyundriveShare", ShareID: "goodshare"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddExclude(Exclude{ShareID: "wtT3hMC4vti", PathPrefix: "/电影/4K REMUX", Note: "文件夹"}); err != nil {
		t.Fatal(err)
	}
	picks, err := st.ListPicks(40)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range picks {
		if strings.Contains(it.Path, "猫和老鼠") || strings.Contains(it.Path, "霸王别姬") {
			t.Fatalf("same dead share still recommended: %+v", it)
		}
		if !strings.Contains(it.Path, "活着") {
			t.Fatalf("expected surviving pick, got %+v", it)
		}
	}
	if len(picks) != 1 {
		t.Fatalf("picks=%+v", picks)
	}
}

func TestSameTitle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/某部.mkv", Title: "某部", DoubanID: "1291546", Rating: "9.6", Source: "aliyun"},
		{Category: "115", Path: "./115/某部.mkv", Title: "某部", DoubanID: "1291546", Rating: "9.6", Source: "115"},
		{Category: "movie", Path: "./电影/别的.mkv", Title: "别的", DoubanID: "1", Rating: "8.0", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}
	all, err := st.Search("某部", 10)
	if err != nil || len(all) < 1 {
		t.Fatalf("seed search: %v", err)
	}
	var aliyun Item
	for _, it := range all {
		if it.Source == "aliyun" {
			aliyun = it
			break
		}
	}
	same, err := st.SameTitle(aliyun, 8)
	if err != nil || len(same) != 1 || same[0].Source != "115" {
		t.Fatalf("same=%+v err=%v", same, err)
	}
}

func TestYearFilterAndSort(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.ReplaceAll([]Item{
		{Category: "movie", Path: "./电影/老片.mkv", Title: "老片", Rating: "9.6", Source: "aliyun", Year: "1988"},
		{Category: "movie", Path: "./电影/新片.mkv", Title: "新片", Rating: "7.0", Source: "aliyun", Year: "2024"},
		{Category: "movie", Path: "./电影/中间.mkv", Title: "中间", Rating: "8.0", Source: "aliyun", Year: "2016"},
		{Category: "movie", Path: "./电影/没年份.mkv", Title: "没年份", Rating: "9.9", Source: "aliyun"},
	}); err != nil {
		t.Fatal(err)
	}

	_, items, total, err := st.Browse(BrowseOpts{Category: "movie", Year: "2024", Page: 1, Limit: 20})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "新片" {
		t.Fatalf("exact year total=%d items=%+v err=%v", total, items, err)
	}

	_, items, total, err = st.Browse(BrowseOpts{Category: "movie", Year: "2010s", Page: 1, Limit: 20})
	if err != nil || total != 1 || items[0].Title != "中间" {
		t.Fatalf("decade total=%d items=%+v err=%v", total, items, err)
	}

	_, items, total, err = st.Browse(BrowseOpts{Category: "movie", Year: "older", Page: 1, Limit: 20})
	if err != nil || total != 1 || items[0].Title != "老片" {
		t.Fatalf("older total=%d items=%+v err=%v", total, items, err)
	}

	// 年份倒序：没有年份的沉底，同年再按评分。
	_, items, total, err = st.Browse(BrowseOpts{Category: "movie", Sort: "year", Page: 1, Limit: 20})
	if err != nil || total != 4 {
		t.Fatalf("sort total=%d err=%v", total, err)
	}
	want := []string{"新片", "中间", "老片", "没年份"}
	for i, w := range want {
		if items[i].Title != w {
			t.Fatalf("sort order %+v", items)
		}
	}

	// 认不出的年份键一律当没筛，不能拼进 SQL。
	if NormalizeYear("20x4") != "" || NormalizeYear("2024 ") != "2024" || NormalizeYear("2020S") != "2020s" {
		t.Fatal("normalize year")
	}
	if NormalizeSort("YEAR") != "year" || NormalizeSort("rating") != "" {
		t.Fatal("normalize sort")
	}
	if YearLabel("2020s") != "2020 年代" || YearLabel("older") != "1989 年及更早" || YearLabel("2024") != "2024 年" {
		t.Fatal("year label")
	}

	n, err := st.SearchCountWith(SearchOpts{Q: "片", Year: "2024"})
	if err != nil || n != 1 {
		t.Fatalf("search year count=%d err=%v", n, err)
	}
	got, err := st.SearchPageWith(SearchOpts{Q: "片", Sort: "year", Limit: 10})
	if err != nil || len(got) != 2 || got[0].Title != "新片" {
		t.Fatalf("search year sort %+v err=%v", got, err)
	}
}
