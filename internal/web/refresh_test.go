package web

import (
	"testing"
	"time"
)

func TestIntervalFromEnv(t *testing.T) {
	if intervalFromEnv("") != 168*time.Hour {
		t.Fatal("default")
	}
	if intervalFromEnv("72h") != 72*time.Hour {
		t.Fatal("72h")
	}
	if intervalFromEnv("720h") != 720*time.Hour {
		t.Fatal("monthly")
	}
	if intervalFromEnv("off") != 0 || intervalFromEnv("never") != 0 || intervalFromEnv("0") != 0 {
		t.Fatal("never aliases")
	}
	if intervalFromEnv("bad") != 168*time.Hour {
		t.Fatal("invalid falls back")
	}
	if intervalFromEnv("6h") != 168*time.Hour || intervalFromEnv("48h") != 168*time.Hour {
		t.Fatal("env only accepts presets")
	}
}

func TestIntervalFromMetaNormalizes(t *testing.T) {
	if intervalFromMeta("24h") != 24*time.Hour {
		t.Fatal("exact")
	}
	if intervalFromMeta("off") != 0 || intervalFromMeta("never") != 0 {
		t.Fatal("never")
	}
	if intervalFromMeta("6h") != 24*time.Hour {
		t.Fatal("6h snaps to daily")
	}
	if intervalFromMeta("48h") != 72*time.Hour {
		t.Fatal("48h snaps toward weekly → 72h")
	}
	if intervalFromMeta("800h") != 720*time.Hour {
		t.Fatal("800h snaps to monthly")
	}
	if intervalFromMeta("nope") != 168*time.Hour {
		t.Fatal("garbage → weekly")
	}
}

func TestParseRefreshHour(t *testing.T) {
	if parseRefreshHour("") != 3 {
		t.Fatal("default")
	}
	if parseRefreshHour("0") != 0 {
		t.Fatal("midnight")
	}
	if parseRefreshHour("23") != 23 {
		t.Fatal("23")
	}
	if parseRefreshHour("24") != 3 {
		t.Fatal("24 invalid")
	}
	if parseRefreshHour("-1") != 3 {
		t.Fatal("neg")
	}
}

func TestInDawnWindow(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	if !inDawnWindow(time.Date(2026, 8, 30, 3, 0, 0, 0, loc), 3) {
		t.Fatal("03:00")
	}
	if !inDawnWindow(time.Date(2026, 8, 30, 3, 59, 0, 0, loc), 3) {
		t.Fatal("03:59")
	}
	if inDawnWindow(time.Date(2026, 8, 30, 4, 0, 0, 0, loc), 3) {
		t.Fatal("04:00")
	}
	if inDawnWindow(time.Date(2026, 8, 30, 2, 59, 0, 0, loc), 3) {
		t.Fatal("02:59")
	}
}

func TestShouldAutoRefresh(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	hour := 3
	interval := 7 * 24 * time.Hour

	now := time.Date(2026, 8, 30, 15, 0, 0, 0, loc)
	if !shouldAutoRefresh(now, time.Time{}, interval, hour, 0) {
		t.Fatal("empty catalog should refresh")
	}
	if shouldAutoRefresh(now, time.Time{}, interval, hour, 100) {
		t.Fatal("has data but no last should not refresh on start")
	}
	if shouldAutoRefresh(now, time.Time{}, 0, hour, 0) {
		t.Fatal("never skips even empty scheduler path")
	}

	last := time.Date(2026, 8, 28, 3, 5, 0, 0, loc)
	now = time.Date(2026, 8, 30, 3, 10, 0, 0, loc)
	if shouldAutoRefresh(now, last, interval, hour, 100) {
		t.Fatal("not due yet")
	}

	last = time.Date(2026, 8, 20, 3, 0, 0, 0, loc)
	now = time.Date(2026, 8, 30, 15, 0, 0, 0, loc)
	if shouldAutoRefresh(now, last, interval, hour, 100) {
		t.Fatal("due in afternoon should wait for dawn")
	}

	now = time.Date(2026, 8, 30, 3, 20, 0, 0, loc)
	if !shouldAutoRefresh(now, last, interval, hour, 100) {
		t.Fatal("due in dawn window")
	}
	if shouldAutoRefresh(now, last, 0, hour, 100) {
		t.Fatal("never skips dawn")
	}

	last = time.Date(2026, 8, 30, 3, 5, 0, 0, loc)
	now = time.Date(2026, 8, 30, 3, 40, 0, 0, loc)
	if shouldAutoRefresh(now, last, interval, hour, 100) {
		t.Fatal("already succeeded today")
	}

	last = time.Date(2026, 8, 20, 3, 0, 0, 0, loc)
	now = time.Date(2026, 8, 30, 4, 0, 0, 0, loc)
	if shouldAutoRefresh(now, last, interval, hour, 100) {
		t.Fatal("after window")
	}
}

func TestNextAutoAt(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	hour := 3
	interval := 7 * 24 * time.Hour

	last := time.Date(2026, 8, 23, 3, 10, 0, 0, loc)
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, loc)
	got := nextAutoAt(now, last, interval, hour, 100)
	want := time.Date(2026, 8, 30, 3, 10, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("in-window due got %v want %v", got, want)
	}

	last = time.Date(2026, 8, 23, 15, 0, 0, 0, loc)
	got = nextAutoAt(now, last, interval, hour, 100)
	want = time.Date(2026, 8, 31, 3, 0, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("afternoon due snaps to next dawn got %v want %v", got, want)
	}

	last = time.Date(2026, 8, 20, 3, 0, 0, 0, loc)
	now = time.Date(2026, 8, 30, 15, 0, 0, 0, loc)
	got = nextAutoAt(now, last, interval, hour, 100)
	want = time.Date(2026, 8, 31, 3, 0, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("overdue afternoon waits next dawn got %v want %v", got, want)
	}

	now = time.Date(2026, 8, 30, 3, 20, 0, 0, loc)
	got = nextAutoAt(now, last, interval, hour, 100)
	if !got.Equal(now) {
		t.Fatalf("overdue in window is now got %v", got)
	}

	last = time.Date(2026, 8, 30, 10, 0, 0, 0, loc)
	now = time.Date(2026, 8, 30, 15, 0, 0, 0, loc)
	got = nextAutoAt(now, last, 24*time.Hour, hour, 100)
	want = time.Date(2026, 9, 1, 3, 0, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("new daily interval after today got %v want %v", got, want)
	}

	if !nextAutoAt(now, last, 0, hour, 100).IsZero() {
		t.Fatal("never has no next auto")
	}
	if formatNextRefresh(time.Time{}, now, 0, 100) != "仅手动更新" {
		t.Fatal("never label")
	}
}

func TestParseMetaTime(t *testing.T) {
	if !parseMetaTime("").IsZero() {
		t.Fatal("empty")
	}
	if parseMetaTime("2026-08-23T03:10:00+08:00").IsZero() {
		t.Fatal("rfc3339")
	}
	if parseMetaTime("2026-08-23 03:10").IsZero() {
		t.Fatal("display format")
	}
}

func TestIntervalLabelAndPreset(t *testing.T) {
	if intervalLabel(168*time.Hour) != "每周" || intervalPreset(168*time.Hour) != "168h" {
		t.Fatal("weekly")
	}
	if intervalLabel(720*time.Hour) != "每月" || intervalPreset(720*time.Hour) != "720h" {
		t.Fatal("monthly")
	}
	if intervalLabel(0) != "永不" || intervalPreset(0) != "off" || formatInterval(0) != "off" {
		t.Fatal("never")
	}
	if formatInterval(24*time.Hour) != "24h" {
		t.Fatal("format")
	}
	if nearestPreset(48*time.Hour) != 72*time.Hour {
		t.Fatal("nearest")
	}
}
