package store

import (
	"path/filepath"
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
		{MountPath: "/电影/日本", Driver: "AliyundriveShare", ShareID: "long", SharePwd: "73mn"},
		{MountPath: "/电视剧", Driver: "PikPakShare", ShareID: "pk1"},
	}); err != nil {
		t.Fatal(err)
	}

	sh, ok, err := st.ResolveShare("./电影/日本/某部.mkv")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if sh.ShareID != "long" || sh.SharePwd != "73mn" {
		t.Fatalf("%+v", sh)
	}
	if sh.URL != "https://www.alipan.com/s/long" {
		t.Fatalf("url %s", sh.URL)
	}

	sh, ok, err = st.ResolveShare("/电视剧/某剧")
	if err != nil || !ok || sh.ShareID != "pk1" {
		t.Fatalf("ok=%v err=%v %+v", ok, err, sh)
	}
	if sh.URL != "https://mypikpak.com/s/pk1" {
		t.Fatalf("url %s", sh.URL)
	}

	_, ok, err = st.ResolveShare("./纪录片/x")
	if err != nil || ok {
		t.Fatalf("expected miss, ok=%v err=%v", ok, err)
	}
}
