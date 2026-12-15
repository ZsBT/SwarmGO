package tui

import (
	"strings"
	"testing"

	"swarmgo/internal/theme"
)

func testStacksModel() *StacksModel {
	return NewStacksModel(theme.Get("grayscale"))
}

func TestApplyBulkCheckConfirm(t *testing.T) {
	m := testStacksModel()
	cmd := m.Update(bulkCheckedMsg{
		stack: "demo",
		outdated: []bulkItem{
			{id: "1", name: "demo_web", pinned: "x@sha256:aaa"},
			{id: "2", name: "demo_db", pinned: "y@sha256:bbb"},
		},
		current: 1,
	})
	if cmd != nil {
		t.Fatalf("expected nil cmd, got %v", cmd)
	}
	if m.confirm == nil {
		t.Fatal("no confirm modal")
	}
	if !strings.Contains(m.confirm.Title, "demo_web") || !strings.Contains(m.confirm.Title, "2 in demo") {
		t.Errorf("title = %q", m.confirm.Title)
	}
	if m.confirmAction != confirmBulk || m.pendingBulk == nil || len(m.pendingBulk.outdated) != 2 {
		t.Fatal("pending bulk not stored")
	}
}

func TestApplyBulkCheckCurrent(t *testing.T) {
	m := testStacksModel()
	cmd := m.Update(bulkCheckedMsg{stack: "demo", current: 3})
	if cmd == nil {
		t.Fatal("expected status cmd")
	}
	st, ok := cmd().(StatusMsg)
	if !ok {
		t.Fatalf("got %T", cmd())
	}
	if !strings.Contains(st.Text, "all 3 current") {
		t.Errorf("text = %q", st.Text)
	}
	if m.confirm != nil {
		t.Error("unexpected confirm modal")
	}
}

func TestBulkAppliedStatus(t *testing.T) {
	m := testStacksModel()
	cmd := m.Update(bulkAppliedMsg{stack: "demo", updated: 2, current: 1, failed: 1, firstErr: "demo_x: boom"})
	st, ok := cmd().(StatusMsg)
	if !ok {
		t.Fatalf("got %T", cmd())
	}
	for _, want := range []string{"demo", "2 updated", "1 current", "1 failed"} {
		if !strings.Contains(st.Text, want) {
			t.Errorf("text misses %q: %q", want, st.Text)
		}
	}
}
