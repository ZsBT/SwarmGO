package tui

import (
	"errors"
	"testing"

	"swarmgo/internal/settings"
)

func TestRefreshActive(t *testing.T) {
	m := New(nil, errors.New("no docker"), settings.Default(), false)
	for _, win := range []string{WinNodes, WinNetworks, WinServices, WinStacks, WinSecrets, WinConfigs} {
		m.active = win
		if m.refreshActive() == nil {
			t.Errorf("%s: no refresh command", win)
		}
	}
	m.active = WinSettings
	if m.refreshActive() != nil {
		t.Error("settings must not auto-refresh")
	}
}

func TestRefreshIntervalApplied(t *testing.T) {
	m := New(nil, errors.New("no docker"), settings.Default(), false)
	if m.refreshSecs != settings.DefaultRefreshSecs {
		t.Fatalf("refreshSecs = %d", m.refreshSecs)
	}
	applied := settings.Default()
	applied.RefreshSecs = 30
	updated, _ := m.Update(settingsAppliedMsg{settings: applied})
	m2 := updated.(Model)
	if m2.refreshSecs != 30 {
		t.Errorf("refreshSecs = %d, want 30", m2.refreshSecs)
	}
	if m2.tickGen != m.tickGen+1 {
		t.Error("tick generation not bumped")
	}
	_, cmd := m2.Update(refreshTickMsg{gen: m.tickGen})
	if cmd != nil {
		t.Error("stale tick should be ignored")
	}
	if m2.tickCmd() == nil {
		t.Error("expected a tick command")
	}
	m2.refreshSecs = 0
	if m2.tickCmd() != nil {
		t.Error("0 should disable the tick")
	}
}
