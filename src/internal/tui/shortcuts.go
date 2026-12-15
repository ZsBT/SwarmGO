// Package tui is the Bubble Tea terminal user interface.
package tui

import (
	"sort"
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
	{'z', "guided", "GUIDED"},
	{'u', "bulk", "[U]PDATE STACK"},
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
	{'u', "update", "[U]PDATE"},
	{'l', "delete", "DE[L]ETE"},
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

// shortcutScopes returns the key lists whose internal uniqueness matters:
// the global menu scope (plus quit) and one scope per window with Alt
// actions. ServiceItemActions belong to the services scope.
func shortcutScopes() (global []rune, windows [][]rune) {
	for _, m := range Menu {
		global = append(global, m.Key)
	}
	global = append(global, QuitKey)
	var stack, service, node []rune
	for _, a := range StackActions {
		stack = append(stack, a.Key)
	}
	for _, a := range ServiceActions {
		service = append(service, a.Key)
	}
	for _, a := range ServiceItemActions {
		service = append(service, a.Key)
	}
	for _, a := range NodeActions {
		node = append(node, a.Key)
	}
	return global, [][]rune{stack, service, node}
}

func runesUnique(keys []rune) bool {
	seen := map[rune]bool{}
	for _, k := range keys {
		if seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

// ShortcutsValid reports whether the registry is dispatch-safe: the menu
// scope is unique, every window scope is internally unique, and no window
// action collides with the menu or quit (those take precedence globally).
// The same letter may repeat across windows for the same action.
func ShortcutsValid() bool {
	global, windows := shortcutScopes()
	if !runesUnique(global) {
		return false
	}
	reserved := map[rune]bool{}
	for _, k := range global {
		reserved[k] = true
	}
	for _, scope := range windows {
		if !runesUnique(scope) {
			return false
		}
		for _, k := range scope {
			if reserved[k] {
				return false
			}
		}
	}
	return true
}

// SharedKeys returns letters registered in more than one window scope,
// sorted. Only intentional same-action shares belong here.
func SharedKeys() []rune {
	_, windows := shortcutScopes()
	counts := map[rune]int{}
	for _, scope := range windows {
		seen := map[rune]bool{}
		for _, k := range scope {
			if !seen[k] {
				seen[k] = true
				counts[k]++
			}
		}
	}
	var out []rune
	for k, n := range counts {
		if n > 1 {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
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
