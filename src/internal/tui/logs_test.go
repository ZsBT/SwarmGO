package tui

import (
	"strings"
	"testing"

	"swarmgo/internal/theme"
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

func TestWrapLine(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  []string
	}{
		{"hello world", 20, []string{"hello world"}},
		{"hello world foo", 10, []string{"hello", "world foo"}},
		{"abcdefghijklm", 5, []string{"abcde", "fghij", "klm"}},
		{"", 5, []string{""}},
		{"aaaaaaaaaa b", 10, []string{"aaaaaaaaaa", "b"}},
		{"héllo wörld", 5, []string{"héllo", "wörld"}},
	}
	for _, c := range cases {
		got := wrapLine(c.in, c.width)
		if len(got) != len(c.want) {
			t.Fatalf("wrapLine(%q, %d) = %v, want %v", c.in, c.width, got, c.want)
		}
		for i := range c.want {
			if got[i] != c.want[i] {
				t.Fatalf("wrapLine(%q, %d) = %v, want %v", c.in, c.width, got, c.want)
			}
		}
	}
}

func TestLogViewerWrappedViewport(t *testing.T) {
	v := &LogViewer{height: 2, width: 10, follow: true}
	v.pushLines([]string{"hello world foo", "short"})
	vis := v.visible()
	if len(vis) != 2 || vis[0] != "world foo" || vis[1] != "short" {
		t.Fatalf("wrapped tail = %v", vis)
	}
	v.scroll(1)
	if v.follow {
		t.Error("scroll should pause follow")
	}
	vis = v.visible()
	if len(vis) != 2 || vis[0] != "hello" || vis[1] != "world foo" {
		t.Fatalf("scrolled = %v", vis)
	}
	v.pushLines([]string{"aaaa bbbb cccc"})
	vis = v.visible()
	if len(vis) != 2 || vis[0] != "hello" || vis[1] != "world foo" {
		t.Fatalf("paused view moved = %v", vis)
	}
	v.scrollToBottom()
	vis = v.visible()
	if len(vis) != 2 || vis[0] != "aaaa bbbb" || vis[1] != "cccc" {
		t.Fatalf("resumed = %v", vis)
	}
}

func TestLogViewWrapsNotCrops(t *testing.T) {
	v := &LogViewer{follow: true}
	v.pushLines([]string{"alpha beta gamma delta epsilon tail"})
	st := theme.Get("grayscale").Styles()
	out := v.View(st, 22, 12)
	if !strings.Contains(out, "delta epsilon tail") {
		t.Errorf("wrapped tail missing:\n%s", out)
	}
	if strings.Contains(out, "…") {
		t.Errorf("log line cropped:\n%s", out)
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
