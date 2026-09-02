package pathx

import "testing"

func TestParseAlipanFolderURL(t *testing.T) {
	ref, err := ParseAlipanFolderURL("https://www.alipan.com/s/4m8bahoXjQm/folder/64cf81d47970ef65ec1140d4bd07ba8701c610ac")
	if err != nil {
		t.Fatal(err)
	}
	if ref.ShareID != "4m8bahoXjQm" || ref.FolderID != "64cf81d47970ef65ec1140d4bd07ba8701c610ac" {
		t.Fatalf("%+v", ref)
	}
	_, err = ParseAlipanFolderURL("https://www.alipan.com/s/4m8bahoXjQm")
	if err == nil {
		t.Fatal("expected error without folder")
	}
	ref2, err := ParseAlipanFolderURL("www.aliyundrive.com/s/abc/folder/def123")
	if err != nil || ref2.ShareID != "abc" || ref2.FolderID != "def123" {
		t.Fatalf("%+v err=%v", ref2, err)
	}
}
