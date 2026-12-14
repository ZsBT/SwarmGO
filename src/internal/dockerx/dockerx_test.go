package dockerx

import (
	"testing"

	"github.com/docker/docker/api/types/swarm"
)

func TestClassifyNode(t *testing.T) {
	cases := []struct {
		state, avail string
		want         StatusKind
	}{
		{"ready", "active", KindAvailable},
		{"ready", "", KindAvailable},
		{"ready", "pause", KindPaused},
		{"ready", "drain", KindDrain},
		{"Ready", "Active", KindAvailable},
		{"down", "active", KindDown},
		{"disconnected", "active", KindDown},
		{"unknown", "drain", KindDown},
		{"", "active", KindDown},
	}
	for _, c := range cases {
		if got := ClassifyNode(c.state, c.avail); got != c.want {
			t.Errorf("ClassifyNode(%q,%q) = %d, want %d", c.state, c.avail, got, c.want)
		}
	}
}

func TestFormatManager(t *testing.T) {
	worker := swarm.Node{}
	if got := FormatManager(worker); got != "-" {
		t.Errorf("worker = %q, want -", got)
	}
	leader := swarm.Node{ManagerStatus: &swarm.ManagerStatus{Leader: true}}
	if got := FormatManager(leader); got != "leader" {
		t.Errorf("leader = %q", got)
	}
	reachable := swarm.Node{ManagerStatus: &swarm.ManagerStatus{Reachability: "reachable"}}
	if got := FormatManager(reachable); got != "reachable" {
		t.Errorf("reachable = %q", got)
	}
	bare := swarm.Node{ManagerStatus: &swarm.ManagerStatus{}}
	if got := FormatManager(bare); got != "manager" {
		t.Errorf("bare manager = %q", got)
	}
}

func TestFormatLabels(t *testing.T) {
	if got := FormatLabels(nil); got != "-" {
		t.Errorf("nil = %q, want -", got)
	}
	if got := FormatLabels(map[string]string{}); got != "-" {
		t.Errorf("empty = %q, want -", got)
	}
	got := FormatLabels(map[string]string{"b": "2", "a": "1"})
	if got != "a=1, b=2" {
		t.Errorf("got %q, want sorted pairs", got)
	}
}

func TestParseLabelKV(t *testing.T) {
	k, v, err := ParseLabelKV("key=value")
	if err != nil || k != "key" || v != "value" {
		t.Errorf("got %q=%q err=%v", k, v, err)
	}
	k, v, err = ParseLabelKV("  k = v=x  ")
	if err != nil || k != "k" || v != "v=x" {
		t.Errorf("got %q=%q err=%v", k, v, err)
	}
	for _, bad := range []string{"novalue", "k=", "=v", " = ", ""} {
		if _, _, err := ParseLabelKV(bad); err == nil {
			t.Errorf("ParseLabelKV(%q): expected error", bad)
		}
	}
}
