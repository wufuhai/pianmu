package pathx

import "testing"

func TestNormalizePath(t *testing.T) {
	cases := []struct{ in, want string }{
		{"./电影/中国/活着", "/电影/中国/活着"},
		{"电影/中国/活着", "/电影/中国/活着"},
		{"/电影/../电影/中国", "/电影/中国"},
		{"", "/"},
		{"./", "/"},
		{`.\电影\x`, "/电影/x"},
	}
	for _, c := range cases {
		if g := NormalizePath(c.in); g != c.want {
			t.Fatalf("NormalizePath(%q)=%q want %q", c.in, g, c.want)
		}
	}
}

func TestRelPath(t *testing.T) {
	if g := RelPath("./电影/日本/某部.mkv", "/电影/日本"); g != "某部.mkv" {
		t.Fatalf("got %q", g)
	}
	if g := RelPath("/电影/日本", "/电影/日本"); g != "" {
		t.Fatalf("got %q", g)
	}
	if g := RelPath("/a/b/c", "/"); g != "a/b/c" {
		t.Fatalf("got %q", g)
	}
}

func TestDirRelPathStripsMedia(t *testing.T) {
	if g := DirRelPath("./电影/日本/某部.mkv", "/电影"); g != "日本" {
		t.Fatalf("got %q", g)
	}
	if g := DirRelPath("./电影/日本/某部", "/电影"); g != "日本/某部" {
		t.Fatalf("got %q", g)
	}
	if g := DirRelPath("./电影/日本", "/电影/日本"); g != "" {
		t.Fatalf("got %q", g)
	}
}

func TestShareDeepURLAliyun(t *testing.T) {
	u := ShareDeepURL("AliyundriveShare", "abc", "folder1", "73mn")
	want := "https://www.alipan.com/s/abc/folder/folder1?pwd=73mn"
	if u != want {
		t.Fatalf("got %q want %q", u, want)
	}
}

func TestIsAliyunDriver(t *testing.T) {
	if !IsAliyunDriver("AliyundriveShare") {
		t.Fatal("expected aliyun")
	}
	if IsAliyunDriver("PikPakShare") {
		t.Fatal("pikpak")
	}
	if IsAliyunDriver("115 Share") {
		t.Fatal("115")
	}
}
