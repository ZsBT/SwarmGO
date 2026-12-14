package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestCheckListToggleAndSelect(t *testing.T) {
	m := NewCheckListModal("Pick", []string{"a", "b", "c"})
	m.SetChecked([]string{"b"})
	if done, _ := m.Handle("enter"); done {
		t.Fatal("toggle should not close")
	}
	if got := m.Selected(); len(got) != 2 {
		t.Fatalf("selected = %v", got)
	}
	m.Handle("tab")
	m.Handle("tab") // cancel
	if done, ok := m.Handle("enter"); !done || ok {
		t.Errorf("cancel: done=%v ok=%v", done, ok)
	}
}

func TestCheckListDone(t *testing.T) {
	m := NewCheckListModal("Pick", []string{"a"})
	m.Handle("tab") // done
	done, ok := m.Handle("enter")
	if !done || !ok {
		t.Errorf("done=%v ok=%v", done, ok)
	}
	if _, ok := m.Handle("esc"); ok {
		t.Error("esc should not confirm")
	}
}

func TestOptionModalWrap(t *testing.T) {
	m := &OptionModal{Options: []string{"a", "b"}}
	m.Handle("up")
	if m.Cursor != 1 {
		t.Errorf("wrap up: %d", m.Cursor)
	}
	m.Handle("down")
	if m.Cursor != 0 {
		t.Errorf("wrap down: %d", m.Cursor)
	}
	if idx, done := m.Handle("enter"); !done || idx != 0 {
		t.Errorf("enter: %d %v", idx, done)
	}
}

func searchKeyMsg(s string) tea.Msg {
	switch s {
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func TestSearchModalFilter(t *testing.T) {
	m := NewSearchModal("Add", []SearchItem{
		{Kind: "network", Label: "front"},
		{Kind: "secret", Label: "db_pw"},
		{Kind: "config", Label: "app_cfg"},
	})
	_ = m.Focus()
	m.Handle(searchKeyMsg("d"))
	m.Handle(searchKeyMsg("b"))
	got := m.Filtered()
	if len(got) != 1 || got[0].Label != "db_pw" {
		t.Fatalf("filtered = %+v", got)
	}
	if m.Cursor != 0 {
		t.Errorf("cursor not reset: %d", m.Cursor)
	}
}

func TestSearchModalConfirmAndCancel(t *testing.T) {
	m := NewSearchModal("Add", []SearchItem{
		{Kind: "secret", Label: "a"}, {Kind: "secret", Label: "b"},
	})
	_ = m.Focus()
	m.Handle(searchKeyMsg("down"))
	item, _, done, cancelled := m.Handle(searchKeyMsg("enter"))
	if !done || cancelled || item.Label != "b" {
		t.Fatalf("confirm = %+v %v %v", item, done, cancelled)
	}
	m2 := NewSearchModal("Add", nil)
	_, _, done, cancelled = m2.Handle(searchKeyMsg("esc"))
	if !done || !cancelled {
		t.Fatal("esc should cancel")
	}
}

func TestSearchModalEmptyStaysOpen(t *testing.T) {
	m := NewSearchModal("Add", []SearchItem{{Kind: "secret", Label: "a"}})
	_ = m.Focus()
	m.Handle(searchKeyMsg("z"))
	m.Handle(searchKeyMsg("z"))
	if len(m.Filtered()) != 0 {
		t.Fatalf("filtered = %+v", m.Filtered())
	}
	if _, _, done, _ := m.Handle(searchKeyMsg("enter")); done {
		t.Error("enter on no matches should stay open")
	}
}
