// Package tui is the Bubble Tea terminal user interface.
package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Window IDs.
const (
	WinNodes    = "nodes"
	WinStacks   = "stacks"
	WinServices = "services"
	WinNetworks = "networks"
	WinSecrets  = "secrets"
	WinConfigs  = "configs"
	WinSettings = "settings"
)

// MenuItem is one top-menu entry; the bracketed letter is its Alt shortcut.
type MenuItem struct {
	Key   rune // lowercase Alt shortcut
	Win   string
	Label string
}

// Menu lists the top-menu entries in display order.
var Menu = []MenuItem{
	{'o', WinNodes, "N[O]DES"},
	{'t', WinStacks, "S[T]ACKS"},
	{'e', WinServices, "S[E]RVICES"},
	{'n', WinNetworks, "[N]ETWORKS"},
	{'r', WinSecrets, "SEC[R]ETS"},
	{'c', WinConfigs, "[C]ONFIGS"},
	{'g', WinSettings, "SETTIN[G]S"},
}

// StackAction is one stack-window action; Alt shortcuts are unique app-wide.
type StackAction struct {
	Key    rune // lowercase Alt shortcut
	Action string
	Label  string
}

// StackActions lists the stack-window action shortcuts.
var StackActions = []StackAction{
	{'s', "start", "[S]TART"},
	{'p', "stop", "STO[P]"},
	{'d', "edit", "E[D]IT"},
	{'u', "guided", "G[U]IDED"},
}

// ServiceAction is one services-window action; Alt shortcuts are unique
// app-wide and apply to the currently selected service.
type ServiceAction struct {
	Key    rune
	Action string
	Label  string
}

// ServiceActions lists the service action shortcuts in runAction order.
var ServiceActions = []ServiceAction{
	{'k', "tasks", "TAS[K]S"},
	{'a', "update", "UPD[A]TE"},
	{'l', "delete", "DE[L]ETE"},
	{'v', "advanced", "AD[V]ANCED"},
	{'f', "follow", "[F]OLLOW"},
}

// ServiceItemActions are shortcuts for row items without cell buttons.
var ServiceItemActions = []ServiceAction{
	{'i', "image", "IMAGE"},
}

// NodeAction is one nodes-window action; Alt shortcuts are unique app-wide.
type NodeAction struct {
	Key    rune
	Action string
	Label  string
}

// NodeActions lists the node action shortcuts.
var NodeActions = []NodeAction{
	{'m', "promote", "PRO[M]OTE"},
	{'w', "demote", "DEMOTE to [W]ORKER"},
}

// QuitKey is the global Alt shortcut that quits the app.
const QuitKey = 'q'

// AltRune returns the lowercased rune of an Alt+key press.
func AltRune(msg tea.KeyMsg) (rune, bool) {
	if !msg.Alt || len(msg.Runes) != 1 {
		return 0, false
	}
	return []rune(strings.ToLower(string(msg.Runes)))[0], true
}

// AllShortcutKeys returns every registered Alt shortcut in lowercase.
func AllShortcutKeys() []rune {
	keys := make([]rune, 0, len(Menu)+len(StackActions)+len(ServiceActions)+len(NodeActions)+1)
	for _, m := range Menu {
		keys = append(keys, m.Key)
	}
	for _, a := range StackActions {
		keys = append(keys, a.Key)
	}
	for _, a := range ServiceActions {
		keys = append(keys, a.Key)
	}
	for _, a := range ServiceItemActions {
		keys = append(keys, a.Key)
	}
	for _, a := range NodeActions {
		keys = append(keys, a.Key)
	}
	return append(keys, QuitKey)
}

// ShortcutsUnique reports whether all Alt shortcuts are unique app-wide.
func ShortcutsUnique() bool {
	seen := map[rune]bool{}
	for _, k := range AllShortcutKeys() {
		if seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

// MenuIndex returns the menu position of a window ID, or -1.
func MenuIndex(win string) int {
	for i, m := range Menu {
		if m.Win == win {
			return i
		}
	}
	return -1
}

// MenuWindow returns the window ID for an Alt shortcut rune.
func MenuWindow(key rune) (string, bool) {
	for _, m := range Menu {
		if m.Key == key {
			return m.Win, true
		}
	}
	return "", false
}
