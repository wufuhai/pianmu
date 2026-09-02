package pathx

import "testing"

func TestResolveShareLongestPrefix(t *testing.T) {
	shares := []Share{
		{MountPath: "/电影", Driver: "AliyundriveShare", ShareID: "short"},
		{MountPath: "/电影/日本", Driver: "AliyundriveShare", ShareID: "long", SharePwd: "73mn", RootFolderID: "folderjp"},
		{MountPath: "/电视剧", Driver: "PikPakShare", ShareID: "pk1", RootFolderID: "pkfolder"},
	}
	sh, ok := ResolveShare("./电影/日本/某部.mkv", shares)
	if !ok {
		t.Fatal("expected match")
	}
	if sh.ShareID != "long" || sh.RelPath != "某部.mkv" {
		t.Fatalf("got %+v", sh)
	}
	sh, ok = ResolveShare("/电视剧/某剧", shares)
	if !ok || sh.ShareID != "pk1" {
		t.Fatalf("got %+v ok=%v", sh, ok)
	}
	_, ok = ResolveShare("./纪录片/x", shares)
	if ok {
		t.Fatal("expected no match")
	}
}
