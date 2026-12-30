package tui

import (
	"errors"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/compose"
	"swarmgo/internal/dockerx"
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

func TestStartStackUsesSelection(t *testing.T) {
	m := testStacksModel()
	m.stacks = []dockerx.StackInfo{{Name: "demo"}, {Name: "other"}}
	m.table.Cursor = 1
	cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}, Alt: true})
	if cmd == nil {
		t.Fatal("alt+s returned no cmd")
	}
	st, ok := cmd().(StatusMsg)
	if !ok {
		t.Fatalf("got %T", cmd())
	}
	// No docker in tests: proves Alt+S went straight to the selected
	// stack's deploy path instead of opening a picker.
	if !strings.Contains(st.Text, "cannot deploy") {
		t.Errorf("text = %q", st.Text)
	}
	if strings.Contains(m.View(80, 24), "Start stack") {
		t.Error("Start stack picker still shown")
	}
	empty := testStacksModel()
	cmd = empty.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}, Alt: true})
	if st, ok := cmd().(StatusMsg); !ok || !strings.Contains(st.Text, "no stack selected") {
		t.Errorf("empty alt+s = %#v", cmd())
	}
}

func TestStartStackPlanConfirm(t *testing.T) {
	m := testStacksModel()
	plan := &compose.Plan{Stack: "demo", Services: []compose.ServicePlan{
		{Name: "web", Exists: true},
		{Name: "db", Exists: false},
	}}
	cmd := m.Update(stackPlanMsg{plan: plan, unchanged: []string{"web"}})
	if cmd != nil {
		t.Fatalf("expected nil cmd, got %v", cmd)
	}
	if m.confirm == nil || m.confirmAction != confirmDeploy {
		t.Fatal("no deploy confirmation")
	}
	if !strings.Contains(m.confirm.Title, "Deploy demo? 1 create, 0 update, 1 unchanged, 0 remove") {
		t.Errorf("title = %q", m.confirm.Title)
	}
}

func TestGuidedSaveAsksBeforeDeploy(t *testing.T) {
	m := testStacksModel()
	g := testGuidedModel(t)
	g.focus = gSave
	g.replicas = 3
	m.guided = g
	if cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatalf("expected nil cmd, got %v", cmd)
	}
	if m.guided != nil {
		t.Fatal("guided editor still open")
	}
	if m.confirm == nil || m.confirmAction != confirmGuided || m.pendingGuided != g {
		t.Fatal("deploy not asked")
	}
	if !strings.Contains(m.confirm.Title, "Deploy stack s now") || !strings.Contains(m.confirm.Title, "web") {
		t.Errorf("title = %q", m.confirm.Title)
	}
	if len(m.confirm.Options) != 2 || m.confirm.Options[0] != "Save only" || m.confirm.Options[1] != "Deploy" {
		t.Fatalf("options = %v", m.confirm.Options)
	}
	raw, err := os.ReadFile(g.File().Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "replicas") {
		t.Fatal("file written before asking")
	}
	cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("save-only choice returned no cmd")
	}
	saved, ok := cmd().(guidedSavedMsg)
	if !ok {
		t.Fatalf("got %T", cmd())
	}
	if saved.err != nil || saved.stack != "s" || saved.svc != "web" {
		t.Fatalf("saved = %+v", saved)
	}
	if m.confirm != nil || m.pendingGuided != nil {
		t.Fatal("confirm state not cleared")
	}
	raw, err = os.ReadFile(g.File().Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "replicas: 3") {
		t.Fatalf("file not saved:\n%s", raw)
	}
	found := false
	if batch, ok := m.Update(saved)().(tea.BatchMsg); ok {
		for _, c := range batch {
			if st, ok := c().(StatusMsg); ok && strings.Contains(st.Text, "saved s/web (not deployed)") {
				found = true
			}
		}
	}
	if !found {
		t.Error("no not-deployed status")
	}
}

func TestGuidedDeployAndEscChoices(t *testing.T) {
	m := testStacksModel()
	g := testGuidedModel(t)
	_ = m.askGuidedDeploy(g)
	if cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown}); cmd != nil {
		t.Fatalf("move cmd = %v", cmd)
	}
	if m.confirm.Cursor != 1 {
		t.Fatalf("cursor = %d, want Deploy", m.confirm.Cursor)
	}
	cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("deploy choice returned no cmd")
	}
	// No docker in tests: deploy falls back to saving without deploying.
	saved, ok := cmd().(guidedSavedMsg)
	if !ok || saved.err != nil {
		t.Fatalf("deploy choice msg = %#v", cmd())
	}
	if m.pendingGuided != nil {
		t.Fatal("pending guided not cleared")
	}

	m2 := testStacksModel()
	g2 := testGuidedModel(t)
	_ = m2.askGuidedDeploy(g2)
	cmd = m2.Update(tea.KeyMsg{Type: tea.KeyEscape})
	if cmd == nil {
		t.Fatal("esc choice returned no cmd")
	}
	if saved, ok := cmd().(guidedSavedMsg); !ok || saved.err != nil {
		t.Fatalf("esc choice msg = %#v", cmd())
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

func TestStackRedStatesInverse(t *testing.T) {
	m := testStacksModel()
	m.stacks = []dockerx.StackInfo{
		{Name: "ok", Expected: 3, Actual: 3},
		{Name: "partial", Expected: 3, Actual: 1},
		{Name: "missing", Expected: 3, Actual: 0},
		{Name: "error", Expected: 3, Actual: 0, LoadErr: errors.New("boom")},
		{Name: "unknown", Expected: 3, Actual: -1},
	}
	m.refreshRows()
	for _, idx := range []int{2, 3} {
		style := m.table.Rows[idx].Style
		if style.GetForeground() != m.st.Inverse.GetForeground() {
			t.Errorf("row %d fg = %v, want inverse fg", idx, style.GetForeground())
		}
		if style.GetBackground() != m.st.Inverse.GetBackground() {
			t.Errorf("row %d bg = %v, want inverse bg", idx, style.GetBackground())
		}
		if style.GetForeground() == theme.StatusDown {
			t.Errorf("row %d still styled red", idx)
		}
	}
	if partial := m.table.Rows[1].Style; partial.GetForeground() != theme.StatusPaused {
		t.Errorf("partial fg = %v, want yellow", partial.GetForeground())
	}
	for _, idx := range []int{0, 1, 4} {
		if m.table.Rows[idx].Style.GetBackground() == m.st.Inverse.GetBackground() {
			t.Errorf("row %d styled inverse", idx)
		}
	}
}
