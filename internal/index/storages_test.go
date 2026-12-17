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
	if shares[0].ShareID != "KNeWdavJkkK" || shares[0].SharePwd != "73mn" || shares[0].RootFolderID != "abc" {
		t.Fatalf("%+v", shares[0])
	}
	if shares[0].URL != "https://www.alipan.com/s/KNeWdavJkkK/folder/abc?pwd=73mn" {
		t.Fatalf("url %s", shares[0].URL)
	}
}

func TestParseStoragesSQL115ShareCode(t *testing.T) {
	sql := `INSERT INTO x_storages VALUES(12800,'/电影/蓝光5600部（115）',0,'115 Share',10,'work','{"cookie":"xxx","root_folder_id":"2950","share_code":"swzjtqy33du","receive_code":"u6d3"}','','2022-09-29',0,'name','ASC','front',0,'302_redirect','');`
	shares, err := parseStoragesSQL(strings.NewReader(sql))
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 {
		t.Fatalf("got %d shares", len(shares))
	}
	if shares[0].ShareID != "swzjtqy33du" || shares[0].SharePwd != "u6d3" {
		t.Fatalf("%+v", shares[0])
	}
	if shares[0].URL != "https://115.com/s/swzjtqy33du?pwd=u6d3" {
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

func TestYearOKRejectsTypos(t *testing.T) {
	for _, ok := range []string{"1896", "1993", "2019", "2026"} {
		if !yearOK(ok) {
			t.Fatalf("%s should be a year", ok)
		}
	}
	// 社区索引里的笔误和别的 4 位数字不能当年份，否则会顶到「年份最新」最前面。
	for _, bad := range []string{"2925", "2926", "2150", "1879", "20x4", "201", "20245", ""} {
		if yearOK(bad) {
			t.Fatalf("%q should be rejected", bad)
		}
	}
	it, ok := parseLine("daily", "./每日更新/电视剧/美剧/不完美的女人#不完美的女人#1#7.0#https://x/p.jpg#2926#美国#剧情")
	if !ok || it.Year != "" {
		t.Fatalf("typo year should be dropped, got %+v", it)
	}
}
