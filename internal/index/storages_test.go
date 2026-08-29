package index

import (
	"strings"
	"testing"

	"pianmu/internal/store"
)

func TestParseLine(t *testing.T) {
	it, ok := parseLine("movie", "./电影/日本/某部.mkv#某部#123456#9.1#https://img9.doubanio.com/view/photo/l/public/p1.webp#2019")
	if !ok {
		t.Fatal("expected item")
	}
	if it.Title != "某部" || it.DoubanID != "123456" || it.Rating != "9.1" || it.Year != "2019" {
		t.Fatalf("%+v", it)
	}
	if !strings.Contains(it.Poster, "s_ratio_poster") {
		t.Fatalf("poster %s", it.Poster)
	}
}

func TestParseStoragesSQL(t *testing.T) {
	sql := `INSERT INTO x_storages VALUES(88,'/电影/日本',0,'AliyundriveShare',10,'work','{"refresh_token":"secret","share_id":"KNeWdavJkkK","share_pwd":"73mn","root_folder_id":"abc"}','','2023-05-21',0,'name','ASC','front',0,'302_redirect','');`
	shares, err := parseStoragesSQL(strings.NewReader(sql))
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 {
		t.Fatalf("got %d shares", len(shares))
	}
	if shares[0].ShareID != "KNeWdavJkkK" || shares[0].SharePwd != "73mn" {
		t.Fatalf("%+v", shares[0])
	}
	if shares[0].URL != "https://www.alipan.com/s/KNeWdavJkkK" {
		t.Fatalf("url %s", shares[0].URL)
	}
}

func TestNormalizeAndMatch(t *testing.T) {
	p := store.NormalizePath("./电影/日本/某部.mkv")
	if p != "/电影/日本/某部.mkv" {
		t.Fatalf("path %s", p)
	}
}

func TestParseStoragesSQLEscapedQuotes(t *testing.T) {
	sql := `INSERT INTO x_storages VALUES(1,'/电视剧',0,'AliyundriveShare',10,'work','{""share_id"":""abc123"",""share_pwd"":""xy""}','','2023-05-21',0,'name','ASC','front',0,'302_redirect','');`
	shares, err := parseStoragesSQL(strings.NewReader(sql))
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 || shares[0].ShareID != "abc123" || shares[0].SharePwd != "xy" {
		t.Fatalf("%+v", shares)
	}
}
