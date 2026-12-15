package tui

import (
	"testing"

	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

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
