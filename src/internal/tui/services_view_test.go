package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

func testServicesModel() *ServicesModel {
	m := NewServicesModel(theme.Get("grayscale"))
	m.services = []dockerx.ServiceInfo{
		{Name: "demo_web", Image: "nginx", Digest: "12345678", Actual: 2, Expected: 2, Nodes: "n1", Scalable: true},
		{Name: "demo_db", Image: "postgres", Digest: "-", Actual: 1, Expected: 1, Nodes: "n2", Scalable: true},
	}
	m.loading = false
	m.refreshRows()
	m.table.Height = 10
	return m
}

func TestServicesColumnsNoActions(t *testing.T) {
	m := testServicesModel()
	out := m.View(200, 20)
	if strings.Contains(out, "ACTIONS") || strings.Contains(out, "TAS[K]S") {
		t.Error("action buttons still rendered")
	}
	for _, h := range []string{"NAME", "IMAGE", "SHA", "REPLICAS", "NODES"} {
		if !strings.Contains(out, h) {
			t.Errorf("header misses %s", h)
		}
	}
	if !strings.Contains(out, "Alt-K Tasks") {
		t.Error("footer misses per-action shortcuts")
	}
}

func TestServiceAltRegistry(t *testing.T) {
	m := testServicesModel()
	for _, a := range ServiceActions {
		if cmd := m.handleServiceAlt(a.Key); cmd == nil {
			t.Errorf("key %q does not dispatch", a.Key)
		}
	}
	for _, a := range ServiceItemActions {
		if cmd := m.handleServiceAlt(a.Key); cmd == nil {
			t.Errorf("key %q does not dispatch", a.Key)
		}
	}
	if cmd := m.handleServiceAlt('z'); cmd != nil {
		t.Error("unknown alt should be ignored")
	}
}

func TestActionsRowNav(t *testing.T) {
	m := testServicesModel()
	m.SetFocus(svcActions)
	m.handleActionKey("down")
	if m.table.Cursor != 1 {
		t.Fatalf("down: cursor = %d", m.table.Cursor)
	}
	m.handleActionKey("up")
	if m.table.Cursor != 0 {
		t.Fatalf("up: cursor = %d", m.table.Cursor)
	}
	m.handleActionKey("end")
	if m.table.Cursor != 1 {
		t.Fatalf("end: cursor = %d", m.table.Cursor)
	}
	m.handleActionKey("home")
	if m.table.Cursor != 0 {
		t.Fatalf("home: cursor = %d", m.table.Cursor)
	}
	m.handleActionKey("right")
	if m.actionCursor != 1 {
		t.Fatalf("right: action = %d", m.actionCursor)
	}
	m.handleActionKey("right")
	if m.actionCursor != 0 {
		t.Fatalf("wrap: action = %d", m.actionCursor)
	}
	m.handleActionKey("left")
	if m.actionCursor != 1 {
		t.Fatalf("wrap back: action = %d", m.actionCursor)
	}
}

func TestSetReplicasValidation(t *testing.T) {
	m := testServicesModel()
	msg := m.setReplicas("abc")()
	st, ok := msg.(StatusMsg)
	if !ok {
		t.Fatalf("got %T", msg)
	}
	if !strings.Contains(st.Text, "non-negative") {
		t.Errorf("text = %q", st.Text)
	}
	msg = m.setReplicas("-2")()
	if st, ok := msg.(StatusMsg); !ok || !strings.Contains(st.Text, "non-negative") {
		t.Errorf("negative: %v", msg)
	}
}

func TestGlobalReplicasGlob(t *testing.T) {
	m := testServicesModel()
	m.services = append(m.services, dockerx.ServiceInfo{
		Name: "demo_agent", Image: "agent", Digest: "-", Actual: 3, Expected: 3, Nodes: "all", Global: true,
	})
	m.refreshRows()
	out := m.View(200, 20)
	lines := strings.Split(out, "\n")
	found := false
	for _, line := range lines {
		if strings.Contains(line, "demo_agent") {
			found = strings.Contains(line, "glob")
		}
	}
	if !found {
		t.Error("global service replicas cell is not 'glob'")
	}
}

func TestServiceSearchFilter(t *testing.T) {
	m := testServicesModel()
	m.searchQuery = "post"
	m.refreshRows()
	if len(m.visible) != 1 || m.visible[0].Name != "demo_db" {
		t.Fatalf("image search: %+v", m.visible)
	}
	m.searchQuery = "N1"
	m.refreshRows()
	if len(m.visible) != 1 || m.visible[0].Name != "demo_web" {
		t.Fatalf("nodes search: %+v", m.visible)
	}
	m.searchQuery = "DEMO"
	m.refreshRows()
	if len(m.visible) != 2 {
		t.Fatalf("name search: %+v", m.visible)
	}
	svc, ok := m.selected()
	if !ok || svc.Name != "demo_web" {
		t.Fatalf("selected = %+v %v", svc, ok)
	}
}

func TestServiceSearchKeys(t *testing.T) {
	m := testServicesModel()
	m.openSearch()
	if !m.searchOpen {
		t.Fatal("search did not open")
	}
	for _, r := range []rune{'p', 'o'} {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if m.searchQuery != "" || len(m.visible) != 2 {
		t.Fatalf("2 chars filtered: %q", m.searchQuery)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if m.searchQuery != "pos" || len(m.visible) != 1 {
		t.Fatalf("query = %q visible = %d", m.searchQuery, len(m.visible))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.searchOpen || m.searchQuery != "pos" {
		t.Fatal("enter should keep the filter and close the box")
	}
	if out := m.View(200, 20); !strings.Contains(out, "[filter: pos]") {
		t.Error("active filter not shown")
	}
	m.openSearch()
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.searchOpen || m.searchQuery != "" || len(m.visible) != 2 {
		t.Fatal("esc did not clear search")
	}
}

func TestServiceMismatchInverse(t *testing.T) {
	m := testServicesModel()
	m.services = append(m.services, dockerx.ServiceInfo{
		Name: "demo_bad", Image: "x", Digest: "-", Actual: 1, Expected: 3, Nodes: "n1", Scalable: true,
	})
	m.refreshRows()
	if _, noColor := m.table.Rows[0].Style.GetBackground().(lipgloss.NoColor); !noColor {
		t.Error("converged service styled inverse")
	}
	bad := m.table.Rows[2].Style
	if bad.GetForeground() != m.st.Inverse.GetForeground() {
		t.Errorf("mismatched fg = %v, want inverse fg", bad.GetForeground())
	}
	if bad.GetBackground() != m.st.Inverse.GetBackground() {
		t.Errorf("mismatched bg = %v, want inverse bg", bad.GetBackground())
	}
	if bad.GetForeground() == theme.StatusDown {
		t.Error("mismatched service still styled red")
	}
}

func TestServiceOpWarningsModal(t *testing.T) {
	m := testServicesModel()
	m.Update(serviceOpMsg{what: "image updated", warnings: []string{"w1", "w2"}})
	if m.info == nil {
		t.Fatal("no warnings modal")
	}
	if len(m.info.Options) != 2 {
		t.Fatalf("options = %v", m.info.Options)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.info != nil {
		t.Error("modal did not close")
	}
}

func TestServiceOpNoWarningsNoModal(t *testing.T) {
	m := testServicesModel()
	m.Update(serviceOpMsg{what: "scaled to 2"})
	if m.info != nil {
		t.Error("unexpected modal")
	}
}
