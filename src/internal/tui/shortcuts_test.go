package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestShortcutsUnique(t *testing.T) {
	if !ShortcutsUnique() {
		t.Errorf("duplicate Alt shortcut in %v", AllShortcutKeys())
	}
}

func TestShortcutCount(t *testing.T) {
	if got := len(AllShortcutKeys()); got != 20 {
		t.Errorf("len = %d, want 20 (7 menu + 4 stack + 5 service + 1 item + 2 node + quit)", got)
	}
}

func TestQuitKeyRegistered(t *testing.T) {
	found := false
	for _, k := range AllShortcutKeys() {
		if k == QuitKey {
			found = true
		}
	}
	if !found {
		t.Errorf("quit key %q not registered", QuitKey)
	}
	if _, ok := MenuWindow(QuitKey); ok {
		t.Error("quit key must not collide with a menu window")
	}
}

func TestMenuWindow(t *testing.T) {
	cases := map[rune]string{
		'o': WinNodes, 't': WinStacks, 'e': WinServices, 'n': WinNetworks,
		'r': WinSecrets, 'c': WinConfigs, 'g': WinSettings,
	}
	for key, want := range cases {
		got, ok := MenuWindow(key)
		if !ok || got != want {
			t.Errorf("MenuWindow(%q) = %q,%v want %q", key, got, ok, want)
		}
	}
	if _, ok := MenuWindow('z'); ok {
		t.Error("MenuWindow(z) unexpectedly found")
	}
}

func TestMenuIndex(t *testing.T) {
	for _, m := range Menu {
		if got := MenuIndex(m.Win); got < 0 {
			t.Errorf("MenuIndex(%q) = %d", m.Win, got)
		}
	}
	if got := MenuIndex("nope"); got != -1 {
		t.Errorf("MenuIndex(nope) = %d, want -1", got)
	}
}

func TestAltRune(t *testing.T) {
	r, ok := AltRune(tea.KeyMsg{Alt: true, Runes: []rune{'O'}})
	if !ok || r != 'o' {
		t.Errorf("Alt+O = %q,%v want 'o',true", r, ok)
	}
	if _, ok := AltRune(tea.KeyMsg{Runes: []rune{'o'}}); ok {
		t.Error("plain key reported as Alt")
	}
	if _, ok := AltRune(tea.KeyMsg{Alt: true, Runes: []rune{'a', 'b'}}); ok {
		t.Error("multi-rune Alt reported ok")
	}
}
