package pathx

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseShareID(t *testing.T) {
	cases := []struct{ in, want string }{
		{"ABCD1234wxyz", "ABCD1234wxyz"},
		{"https://www.alipan.com/s/ABCD1234wxyz", "ABCD1234wxyz"},
		{"https://www.alipan.com/s/ABCD1234wxyz/folder/xyz", "ABCD1234wxyz"},
		{"https://www.aliyundrive.com/s/ABCD1234wxyz?pwd=ab12", "ABCD1234wxyz"},
		{"", ""},
	}
	for _, c := range cases {
		if got := ParseShareID(c.in); got != c.want {
			t.Fatalf("ParseShareID(%q)=%q want %q", c.in, got, c.want)
		}
	}
}

func TestParseRel(t *testing.T) {
	got, err := ParseRel("中国/霸王别姬.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastIsFile || got.Last != "霸王别姬.mkv" || !reflect.DeepEqual(got.Dirs, []string{"中国"}) {
		t.Fatalf("%+v", got)
	}
	got, err = ParseRel("/电视剧/某某剧/")
	if err != nil {
		t.Fatal(err)
	}
	if got.LastIsFile || got.Last != "某某剧" {
		t.Fatalf("%+v", got)
	}
	if _, err := ParseRel(""); !errors.Is(err, ErrRelEmpty) {
		t.Fatalf("err=%v", err)
	}
	if _, err := ParseRel("/"); !errors.Is(err, ErrRelEmpty) {
		t.Fatalf("err=%v", err)
	}
}

func TestFolderName(t *testing.T) {
	if got := FolderName("霸王别姬", "中国/霸王别姬.mkv"); got != "霸王别姬" {
		t.Fatal(got)
	}
	if got := FolderName("", "中国/活着.mkv"); got != "活着" {
		t.Fatal(got)
	}
	if got := FolderName("a/b:c", "x"); got != "a_b_c" {
		t.Fatal(got)
	}
}
