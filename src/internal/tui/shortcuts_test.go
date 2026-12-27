package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestShortcutsValid(t *testing.T) {
	if !ShortcutsValid() {
		t.Error("shortcut registry is not dispatch-safe")
	}
}

func TestShortcutCount(t *testing.T) {
	n := len(Menu) + len(StackActions) + len(ServiceActions) + len(ServiceItemActions) + len(NodeActions) + 1
	if n != 20 {
		t.Errorf("registered = %d, want 20 (7 menu + 5 stack + 4 service + 1 item + 2 node + quit)", n)
	}
}

func TestSharedKeysIntentional(t *testing.T) {
	shared := SharedKeys()
	if len(shared) != 3 || shared[0] != 'd' || shared[1] != 'p' || shared[2] != 'u' {
		t.Errorf("shared = %q, want 'dpu' (stacks/nodes P,D; services/stacks U)", string(shared))
	}
}

func TestQuitKeyGlobal(t *testing.T) {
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
