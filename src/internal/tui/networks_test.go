package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

func TestNetworksAddNetwork(t *testing.T) {
	m := NewNetworksModel(theme.Get("grayscale"))
	if msg := m.openAdd()().(StatusMsg); !strings.Contains(msg.Text, "cannot add network") {
		t.Errorf("no-docker add: %q", msg.Text)
	}
	if m.input != nil {
		t.Fatal("input opened without docker")
	}
	m.SetDocker(&dockerx.Client{}) // non-nil client, unreachable daemon
	if cmd := m.openAdd(); cmd == nil {
		t.Fatal("openAdd should focus the name input")
	}
	if m.input == nil {
		t.Fatal("name input not opened")
	}
	if msg := m.addNetwork("  ")().(StatusMsg); !strings.Contains(msg.Text, "name is required") {
		t.Errorf("empty name: %q", msg.Text)
	}
	msg := m.addNetwork(" newnet ")().(networksOpMsg)
	if msg.err == nil || !strings.Contains(msg.what, "newnet") {
		t.Errorf("add op = %+v, want error mentioning newnet", msg)
	}
	m2 := NewNetworksModel(theme.Get("grayscale"))
	m2.SetDocker(&dockerx.Client{})
	_ = m2.Update(tea.KeyMsg{Type: tea.KeyInsert})
	if m2.input == nil {
		t.Error("INSERT should open the add-network input")
	}
	if !m2.ModalOpen() {
		t.Error("input modal should block auto-refresh")
	}
}

func TestNetworksServicesModal(t *testing.T) {
	m := NewNetworksModel(theme.Get("grayscale"))
	m.networks = []dockerx.NetworkInfo{
		{Name: "net1", Services: []string{"st_api", "st_web"}},
		{Name: "net2"},
	}
	m.refreshRows()
	if cmd := m.openServicesModal(); cmd != nil {
		t.Error("services modal should not emit status")
	}
	if m.modal == nil || len(m.modal.Options) != 2 || m.modal.Options[0] != "st_api" {
		t.Fatalf("modal = %+v", m.modal)
	}
	m.modal = nil
	m.table.Cursor = 1
	if cmd := m.openServicesModal(); cmd == nil {
		t.Error("empty services should emit status")
	}
	if m.modal != nil {
		t.Fatalf("modal opened for empty services: %+v", m.modal)
	}
}
