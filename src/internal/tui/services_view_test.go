package tui

import (
	"strings"
	"testing"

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

func TestRowActionsRendered(t *testing.T) {
	m := testServicesModel()
	out := m.View(200, 20)
	for _, label := range []string{"TAS[K]S", "UPD[A]TE", "DE[L]ETE", "AD[V]ANCED"} {
		if !strings.Contains(out, label) {
			t.Errorf("view misses %s", label)
		}
	}
	if got := strings.Count(out, "TAS[K]S"); got != 2 {
		t.Errorf("want per-row buttons, got %d", got)
	}
}

func TestRowActionsFocus(t *testing.T) {
	m := testServicesModel()
	m.SetFocus(svcActions)
	out := m.View(200, 20)
	if got := strings.Count(out, "AD[V]ANCED"); got != 2 {
		t.Errorf("want per-row buttons, got %d", got)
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
	m.actionCursor = actCount - 1
	m.handleActionKey("right")
	if m.actionCursor != 0 {
		t.Fatalf("wrap: action = %d", m.actionCursor)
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

func TestNodesColumnLast(t *testing.T) {
	m := testServicesModel()
	out := m.View(200, 20)
	ia, in := strings.Index(out, "ACTIONS"), strings.Index(out, "NODES")
	if ia < 0 || in < 0 || in < ia {
		t.Fatalf("header order wrong: ACTIONS at %d, NODES at %d", ia, in)
	}
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "demo_web") {
			continue
		}
		ib, in := strings.Index(line, "[F]OLLOW"), strings.Index(line, "n1")
		if ib < 0 || in < 0 || in < ib {
			t.Fatalf("nodes not after buttons: %q", line)
		}
	}
}
