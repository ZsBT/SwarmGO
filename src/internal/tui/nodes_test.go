package tui

import (
	"strings"
	"testing"

	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

func testNodesModel() *NodesModel {
	m := NewNodesModel(theme.Get("grayscale"))
	m.nodes = []dockerx.NodeInfo{
		{ID: "1", Hostname: "mgr", Manager: "leader"},
		{ID: "2", Hostname: "wrk", Manager: "-"},
	}
	m.refreshRows()
	return m
}

func TestNodeAltGuards(t *testing.T) {
	m := NewNodesModel(theme.Get("grayscale"))
	if msg := m.handleNodeAlt('m')().(StatusMsg); !strings.Contains(msg.Text, "no node selected") {
		t.Errorf("empty: %q", msg.Text)
	}
	m = testNodesModel() // cursor on the manager
	if msg := m.handleNodeAlt('m')().(StatusMsg); !strings.Contains(msg.Text, "already a manager") {
		t.Errorf("promote manager: %q", msg.Text)
	}
	m.table.Move(1) // cursor on the worker
	if msg := m.handleNodeAlt('w')().(StatusMsg); !strings.Contains(msg.Text, "already a worker") {
		t.Errorf("demote worker: %q", msg.Text)
	}
	if msg := m.handleNodeAlt('m')().(StatusMsg); !strings.Contains(msg.Text, "unreachable") {
		t.Errorf("promote without docker: %q", msg.Text)
	}
	if cmd := m.handleNodeAlt('z'); cmd != nil {
		t.Error("unknown alt should be ignored")
	}
}

func TestNodeAltRegistry(t *testing.T) {
	m := testNodesModel()
	for _, a := range NodeActions {
		if cmd := m.handleNodeAlt(a.Key); cmd == nil {
			t.Errorf("key %q does not dispatch", a.Key)
		}
	}
}
