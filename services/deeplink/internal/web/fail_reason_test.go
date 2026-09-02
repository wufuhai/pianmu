package web

import (
	"strings"
	"testing"
)

func TestFormatFailReason(t *testing.T) {
	got := formatFailReason("share_invalid", "ShareLinkExpired")
	if !strings.Contains(got, "无效") {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, "ShareLinkExpired") {
		t.Fatalf("got %q", got)
	}
	got = formatFailReason("", "rate_limited: TooManyRequests")
	if !strings.Contains(got, "限流") {
		t.Fatalf("got %q", got)
	}
	got = formatFailReason("weird", "detail")
	if got != "weird — detail" {
		t.Fatalf("got %q", got)
	}
}
