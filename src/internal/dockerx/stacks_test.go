package dockerx

import (
	"errors"
	"testing"

	"github.com/docker/docker/api/types/swarm"
)

var errTest = errors.New("test error")

func TestClassifyStack(t *testing.T) {
	cases := []struct {
		info StackInfo
		want StackState
	}{
		{StackInfo{Expected: 3, Actual: 3}, StackOK},
		{StackInfo{Expected: 3, Actual: 5}, StackOK},
		{StackInfo{Expected: 3, Actual: 1}, StackPartial},
		{StackInfo{Expected: 3, Actual: 0}, StackMissing},
		{StackInfo{Expected: -1, Actual: 0, LoadErr: errTest}, StackError},
		{StackInfo{Expected: 3, Actual: -1}, StackUnknown},
	}
	for _, c := range cases {
		if got := ClassifyStack(c.info); got != c.want {
			t.Errorf("ClassifyStack(%+v) = %d want %d", c.info, got, c.want)
		}
	}
	for st, want := range map[StackState]string{
		StackOK: "ok", StackPartial: "partial", StackMissing: "missing",
		StackError: "error", StackUnknown: "unknown",
	} {
		if got := StackStateText(st); got != want {
			t.Errorf("StackStateText(%d) = %q want %q", st, got, want)
		}
	}
}

func TestGroupByStack(t *testing.T) {
	mk := func(name, stack string) swarm.Service {
		var s swarm.Service
		s.Spec.Name = name
		if stack != "" {
			s.Spec.Labels = map[string]string{StackNamespaceLabel: stack}
		}
		return s
	}
	got := GroupByStack([]swarm.Service{
		mk("demo_web", "demo"), mk("demo_db", "demo"),
		mk("other", "other"), mk("plain", ""),
	})
	if len(got) != 2 || got["demo"] != 2 || got["other"] != 1 {
		t.Errorf("got %v", got)
	}
}
