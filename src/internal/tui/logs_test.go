package tui

import (
	"testing"
)

func TestLogViewerFollowAndScroll(t *testing.T) {
	v := &LogViewer{height: 5, follow: true}
	v.pushLines([]string{"1", "2", "3", "4", "5", "6", "7"})
	vis := v.visible()
	if len(vis) != 5 || vis[4] != "7" {
		t.Fatalf("tail = %v", vis)
	}
	v.scroll(2)
	if v.follow {
		t.Error("scroll should pause follow")
	}
	vis = v.visible()
	if len(vis) != 5 || vis[0] != "1" || vis[4] != "5" {
		t.Fatalf("scrolled = %v", vis)
	}
	v.pushLines([]string{"8"})
	vis = v.visible()
	if len(vis) != 5 || vis[4] != "5" {
		t.Fatalf("paused view moved = %v", vis)
	}
	v.scrollToBottom()
	if !v.follow {
		t.Error("should follow again")
	}
	vis = v.visible()
	if vis[len(vis)-1] != "8" {
		t.Fatalf("resumed = %v", vis)
	}
	v.scrollToTop()
	if v.visible()[0] != "1" {
		t.Error("top wrong")
	}
}

func TestLogViewerRingCap(t *testing.T) {
	v := &LogViewer{height: 5, follow: true}
	big := make([]string, 0, maxLogLines+10)
	for i := 0; i < maxLogLines+10; i++ {
		big = append(big, "x")
	}
	v.pushLines(big)
	if len(v.lines) != maxLogLines {
		t.Fatalf("len = %d", len(v.lines))
	}
}
