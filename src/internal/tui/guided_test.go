package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/compose"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

func testGuidedModel(t *testing.T) *GuidedModel {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "s.yaml")
	if err := os.WriteFile(path, []byte("services:\n  web:\n    image: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	nodes := []dockerx.NodeInfo{
		{ID: "id1", Hostname: "mgr", Role: "manager",
			PlatformOS: "linux", PlatformArch: "x86_64",
			Labels:       map[string]string{"disktype": "ssd"},
			EngineLabels: map[string]string{"os": "ubuntu"}},
		{ID: "id2", Hostname: "wrk", Role: "worker",
			PlatformOS: "linux", PlatformArch: "arm64"},
	}
	return NewGuidedModel("s", "web", f,
		[]string{"front"}, []string{"pw"}, []string{"cfg"}, nodes)
}

func TestGuidedStopSection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.yaml")
	doc := "services:\n  web:\n    image: x\n    stop_grace_period: 30s\n    stop_signal: SIGTERM\n"
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	g := NewGuidedModel("s", "web", f, nil, nil, nil, nil)
	if len(g.stop) != 2 || g.stop[0] != "stop_signal=SIGTERM" || g.stop[1] != "stop_grace_period=30s" {
		t.Fatalf("stop = %v", g.stop)
	}
	if cmd := g.applyKV(gtStop, "stop_grace_period=45s", &g.stop); cmd != nil {
		t.Error("valid grace rejected")
	}
	if g.stop[1] != "stop_grace_period=45s" {
		t.Fatalf("stop after edit = %v", g.stop)
	}
	if cmd := g.applyKV(gtStop, "stop_grace_period=xx", &g.stop); cmd == nil {
		t.Error("bad duration accepted")
	}
	if cmd := g.applyKV(gtStop, "bogus=1", &g.stop); cmd == nil {
		t.Error("unknown key accepted")
	}
	if g.stop[1] != "stop_grace_period=45s" {
		t.Fatalf("rejected input mutated stop = %v", g.stop)
	}
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	f2, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f2.GetStopConfig("web")
	if err != nil || got["stop_signal"] != "SIGTERM" || got["stop_grace_period"] != "45s" {
		t.Fatalf("saved stop = %+v %v", got, err)
	}
}

func guidedKeyPress(g *GuidedModel, msg tea.KeyMsg) {
	g.Update(msg)
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func TestGuidedVerticalMove(t *testing.T) {
	g := testGuidedModel(t)
	up := tea.KeyMsg{Type: tea.KeyUp}
	down := tea.KeyMsg{Type: tea.KeyDown}
	if g.focus != gImage {
		t.Fatalf("initial focus = %d", g.focus)
	}
	guidedKeyPress(g, down)
	if g.focus != gEntrypoint {
		t.Fatalf("down from image: focus=%d", g.focus)
	}
	guidedKeyPress(g, runeKey('j'))
	if g.focus != gEntrypoint || g.entrypoint.Value() != "j" {
		t.Fatalf("j in entrypoint: focus=%d value=%q", g.focus, g.entrypoint.Value())
	}
	guidedKeyPress(g, down)
	if g.focus != gCommand {
		t.Fatalf("down from entrypoint: focus=%d", g.focus)
	}
	guidedKeyPress(g, down)
	if g.focus != gReplicas || g.replicas != 1 {
		t.Fatalf("down from command: focus=%d replicas=%d", g.focus, g.replicas)
	}
	guidedKeyPress(g, runeKey('+'))
	guidedKeyPress(g, runeKey('-'))
	if g.replicas != 1 {
		t.Fatalf("replicas after +/- = %d", g.replicas)
	}
	guidedKeyPress(g, runeKey('j'))
	if g.focus != gMode {
		t.Fatalf("j from replicas: focus=%d", g.focus)
	}
	guidedKeyPress(g, runeKey('k'))
	if g.focus != gReplicas {
		t.Fatalf("k from mode: focus=%d", g.focus)
	}
	guidedKeyPress(g, up)
	guidedKeyPress(g, up)
	guidedKeyPress(g, up)
	guidedKeyPress(g, up)
	if g.focus != gImage {
		t.Fatalf("up clamp: focus=%d", g.focus)
	}
	guidedKeyPress(g, runeKey('j'))
	if g.focus != gImage || g.image.Value() != "xj" {
		t.Fatalf("j in image: focus=%d value=%q", g.focus, g.image.Value())
	}
	guidedKeyPress(g, runeKey('l'))
	if g.mode != "replicated" {
		t.Fatalf("l leaked out of image, mode=%q", g.mode)
	}
	g.focus = gMode
	guidedKeyPress(g, runeKey('l'))
	if g.mode != "global" {
		t.Fatalf("l on mode: %q", g.mode)
	}
	guidedKeyPress(g, runeKey('h'))
	if g.mode != "replicated" {
		t.Fatalf("h on mode: %q", g.mode)
	}
}

func TestGuidedListCrossing(t *testing.T) {
	g := testGuidedModel(t)
	g.env = []string{"A=1", "B=2"}
	g.focus = gEnv
	up := tea.KeyMsg{Type: tea.KeyUp}
	down := tea.KeyMsg{Type: tea.KeyDown}
	guidedKeyPress(g, down)
	if g.focus != gEnv || g.envCursor != 1 {
		t.Fatalf("down in list: focus=%d cursor=%d", g.focus, g.envCursor)
	}
	guidedKeyPress(g, down)
	if g.focus != gLabels {
		t.Fatalf("down past list end: focus=%d", g.focus)
	}
	guidedKeyPress(g, up)
	if g.focus != gEnv || g.envCursor != 1 {
		t.Fatalf("up into list: focus=%d cursor=%d", g.focus, g.envCursor)
	}
	guidedKeyPress(g, up)
	guidedKeyPress(g, up)
	if g.focus != gMounts {
		t.Fatalf("up past list start: focus=%d", g.focus)
	}
	g.focus = gStop
	guidedKeyPress(g, down)
	if g.focus != gOOM {
		t.Fatalf("down past stop: focus=%d", g.focus)
	}
	guidedKeyPress(g, down)
	if g.focus != gOOM {
		t.Fatalf("down clamp: focus=%d", g.focus)
	}
}

func TestGuidedTabButtons(t *testing.T) {
	g := testGuidedModel(t)
	tab := tea.KeyMsg{Type: tea.KeyTab}
	shiftTab := tea.KeyMsg{Type: tea.KeyShiftTab}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	g.focus = gEnv
	guidedKeyPress(g, tab)
	if g.focus != gSave {
		t.Fatalf("tab: focus=%d", g.focus)
	}
	guidedKeyPress(g, runeKey('l'))
	if g.focus != gCancel {
		t.Fatalf("l on save: focus=%d", g.focus)
	}
	guidedKeyPress(g, runeKey('h'))
	if g.focus != gSave {
		t.Fatalf("h on cancel: focus=%d", g.focus)
	}
	guidedKeyPress(g, tab)
	if g.focus != gEnv {
		t.Fatalf("tab back: focus=%d", g.focus)
	}
	guidedKeyPress(g, shiftTab)
	if g.focus != gCancel {
		t.Fatalf("shift+tab: focus=%d", g.focus)
	}
	guidedKeyPress(g, tea.KeyMsg{Type: tea.KeyUp})
	if g.focus != gEnv {
		t.Fatalf("up from buttons: focus=%d", g.focus)
	}
	guidedKeyPress(g, tab)
	guidedKeyPress(g, enter)
	if !g.Done || !g.Apply {
		t.Fatal("enter on save did not apply")
	}
	c := testGuidedModel(t)
	c.Update(shiftTab)
	c.Update(enter)
	if !c.Done || c.Apply {
		t.Fatal("enter on cancel did not cancel")
	}
}

func TestGuidedFocusMarks(t *testing.T) {
	g := testGuidedModel(t)
	st := theme.Get("grayscale").Styles()
	out := g.View(st, 80, 40)
	if !strings.Contains(out, "▸ Image:") {
		t.Fatal("focused field has no mark")
	}
	if strings.Contains(out, "╭") {
		t.Fatal("unexpected border in guided view")
	}
	if !strings.Contains(out, "k/j move") {
		t.Fatal("movement hint missing")
	}
}

func TestGuidedConstraintSearch(t *testing.T) {
	g := testGuidedModel(t)
	_ = g.openConstraintSearch()
	if g.search == nil {
		t.Fatal("no search modal")
	}
	var got []string
	for _, it := range g.search.Items {
		got = append(got, it.Kind+":"+it.Label)
	}
	want := []string{
		"role:node.role==manager", "role:node.role==worker",
		"node:node.hostname==mgr", "node:node.hostname==wrk",
		"id:node.id==id1", "id:node.id==id2",
		"platform:node.platform.os==linux",
		"platform:node.platform.arch==arm64", "platform:node.platform.arch==x86_64",
		"label:node.labels.disktype==ssd",
		"engine:engine.labels.os==ubuntu",
		"custom:type a custom constraint…",
	}
	if len(got) != len(want) {
		t.Fatalf("items = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("items = %v", got)
		}
	}
	if cmd := g.applyConstraint(SearchItem{Kind: "role", Label: "node.role==worker"}); cmd != nil {
		t.Error("fresh role add should not emit status")
	}
	if !contains(g.constraints, "node.role==worker") {
		t.Fatalf("constraints = %v", g.constraints)
	}
	if cmd := g.applyConstraint(SearchItem{Kind: "role", Label: "node.role==worker"}); cmd == nil {
		t.Error("duplicate role add should emit status")
	}
	if cmd := g.applyConstraint(SearchItem{Kind: "label", Label: "node.labels.disktype==ssd"}); cmd != nil {
		t.Error("fresh label add should not emit status")
	}
	if !contains(g.constraints, "node.labels.disktype==ssd") {
		t.Fatalf("constraints = %v", g.constraints)
	}
	if cmd := g.applyConstraint(SearchItem{Kind: "label", Label: "node.labels.disktype==ssd"}); cmd == nil {
		t.Error("duplicate label add should emit status")
	}
	if cmd := g.applyConstraint(SearchItem{Kind: "id", Label: "node.id==id1"}); cmd != nil {
		t.Error("fresh id add should not emit status")
	}
	if !contains(g.constraints, "node.id==id1") {
		t.Fatalf("constraints = %v", g.constraints)
	}
	if cmd := g.applyConstraint(SearchItem{Kind: "custom", Label: "type a custom constraint…"}); cmd == nil {
		t.Fatal("custom pick should open input")
	}
	if g.input == nil || g.input.Input.Value() != "" {
		t.Fatalf("custom input = %+v", g.input)
	}
}

func TestGuidedRollbackFailureAction(t *testing.T) {
	g := testGuidedModel(t)
	if cmd := g.applyKV(gtRollback, "failure_action=rollback", &g.rollbackCfg); cmd == nil {
		t.Error("rollback failure_action=rollback accepted")
	}
	if cmd := g.applyKV(gtRollback, "failure_action=pause", &g.rollbackCfg); cmd != nil {
		t.Error("rollback failure_action=pause rejected")
	}
	if cmd := g.applyKV(gtUpdate, "failure_action=rollback", &g.updateCfg); cmd != nil {
		t.Error("update failure_action=rollback rejected")
	}
	if len(g.rollbackCfg) != 1 || g.updateCfg[0] != "failure_action=rollback" {
		t.Fatalf("rollback=%v update=%v", g.rollbackCfg, g.updateCfg)
	}
}

func TestGuidedKVKeySearch(t *testing.T) {
	g := testGuidedModel(t)
	g.updateCfg = []string{"parallelism=2"}
	_ = g.openKVKeySearch(gtUpdate)
	if g.search == nil || g.searchKVTarget != gtUpdate {
		t.Fatalf("no key search (target=%d)", g.searchKVTarget)
	}
	var got []string
	var added []string
	for _, it := range g.search.Items {
		got = append(got, it.Kind+":"+it.Label)
		if it.Added {
			added = append(added, it.Label)
		}
		if it.Kind == "key" && it.Detail == "" {
			t.Errorf("key %q has no hint", it.Label)
		}
	}
	want := []string{
		"key:parallelism", "key:delay",
		"value:failure_action=pause", "value:failure_action=continue", "value:failure_action=rollback",
		"key:monitor", "key:max_failure_ratio",
		"value:order=stop-first", "value:order=start-first",
	}
	if len(got) != len(want) {
		t.Fatalf("items = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("items = %v", got)
		}
	}
	if len(added) != 1 || added[0] != "parallelism" {
		t.Fatalf("added = %v", added)
	}
	g.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if g.input == nil || g.input.Input.Value() != "parallelism=2" {
		t.Fatalf("key prefill = %+v", g.input)
	}
	if g.searchKVTarget != -1 {
		t.Fatalf("searchKVTarget = %d after pick", g.searchKVTarget)
	}
}

func TestGuidedValueApply(t *testing.T) {
	g := testGuidedModel(t)
	g.updateCfg = []string{"parallelism=2"}
	_ = g.openKVKeySearch(gtUpdate)
	g.editingIdx = 0    // stale edit must not corrupt the direct apply
	g.search.Cursor = 2 // failure_action=pause
	g.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if g.input != nil {
		t.Fatal("value pick opened an input")
	}
	if len(g.updateCfg) != 2 || g.updateCfg[0] != "parallelism=2" || g.updateCfg[1] != "failure_action=pause" {
		t.Fatalf("update = %v", g.updateCfg)
	}
	if g.searchKVTarget != -1 {
		t.Fatalf("searchKVTarget = %d after pick", g.searchKVTarget)
	}
	_ = g.openKVKeySearch(gtUpdate)
	for _, it := range g.search.Items {
		if it.Label == "failure_action=pause" && !it.Added {
			t.Error("current value not marked added")
		}
	}
}

func TestGuidedLimitsPids(t *testing.T) {
	g := testGuidedModel(t)
	if cmd := g.applyKV(gtLimit, "pids=100", &g.limits); cmd != nil {
		t.Error("valid pids rejected")
	}
	if cmd := g.applyKV(gtLimit, "pids=xx", &g.limits); cmd == nil {
		t.Error("bad pids accepted")
	}
	_ = g.openKVKeySearch(gtLimit)
	var keys []string
	for _, it := range g.search.Items {
		keys = append(keys, it.Label)
	}
	if len(keys) != 3 || keys[2] != "pids" {
		t.Fatalf("limit keys = %v", keys)
	}
}

func TestGuidedRollbackKeys(t *testing.T) {
	g := testGuidedModel(t)
	_ = g.openKVKeySearch(gtRollback)
	if g.search == nil || len(g.search.Items) != 8 {
		t.Fatalf("rollback items = %d", len(g.search.Items))
	}
	for _, it := range g.search.Items {
		if it.Label == "failure_action=rollback" {
			t.Fatal("rollback offers failure_action=rollback")
		}
	}
	_ = g.openKVKeySearch(gtRestart)
	var keys []string
	for _, it := range g.search.Items {
		keys = append(keys, it.Label)
	}
	if len(keys) != 6 || keys[0] != "condition=none" || keys[3] != "delay" {
		t.Fatalf("restart keys = %v", keys)
	}
}

func TestSearchDetailFilter(t *testing.T) {
	m := NewSearchModal("Keys", []SearchItem{
		{Kind: "key", Label: "delay", Detail: "duration"},
		{Kind: "key", Label: "parallelism", Detail: "number"},
	})
	m.Input.SetValue("dur")
	got := m.Filtered()
	if len(got) != 1 || got[0].Label != "delay" {
		t.Fatalf("filtered = %+v", got)
	}
}

func TestGuidedEntrypointCommandOOMLabels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.yaml")
	doc := "services:\n  web:\n    image: x\n    entrypoint: /bin/sh -c\n    command: [echo, hello]\n" +
		"    oom_score_adj: -500\n    labels: {b: '2', a: '1'}\n"
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	g := NewGuidedModel("s", "web", f, nil, nil, nil, nil)
	if g.entrypoint.Value() != "/bin/sh -c" {
		t.Fatalf("entrypoint = %q", g.entrypoint.Value())
	}
	if g.command.Value() != "echo hello" {
		t.Fatalf("command = %q", g.command.Value())
	}
	if g.oom.Value() != "-500" {
		t.Fatalf("oom = %q", g.oom.Value())
	}
	if len(g.labels) != 2 || g.labels[0] != "a=1" || g.labels[1] != "b=2" {
		t.Fatalf("labels = %v", g.labels)
	}
	g.inputTarget = gtLabels
	g.editingIdx = -1
	if cmd := g.applyInput("c=3"); cmd != nil {
		t.Error("valid label rejected")
	}
	if cmd := g.applyInput("nope"); cmd == nil {
		t.Error("bad label accepted")
	}
	if len(g.labels) != 3 {
		t.Fatalf("labels after add = %v", g.labels)
	}
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	f2, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cmd, _ := f2.GetCommand("web"); len(cmd) != 2 || cmd[1] != "-c" {
		t.Fatalf("saved entrypoint = %v", cmd)
	}
	if m, _ := f2.GetMapOrList("web", "labels"); len(m) != 3 || m["c"] != "3" {
		t.Fatalf("saved labels = %+v", m)
	}
	if s, _ := f2.GetScalar("web", "oom_score_adj"); s != "-500" {
		t.Fatalf("saved oom = %q", s)
	}
	g.oom.SetValue("xx")
	if err := g.Save(); err == nil {
		t.Error("bad oom saved without error")
	}
	g.oom.SetValue("5000")
	if err := g.Save(); err == nil {
		t.Error("out-of-range oom saved without error")
	}
	g.oom.SetValue("")
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	f3, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := f3.GetScalar("web", "oom_score_adj"); s != "" {
		t.Fatalf("oom after clear = %q", s)
	}
}

func TestGuidedSearchItems(t *testing.T) {
	g := testGuidedModel(t)
	_ = g.openSearch()
	if g.search == nil {
		t.Fatal("no search modal")
	}
	var kinds []string
	for _, it := range g.search.Items {
		kinds = append(kinds, it.Kind+":"+it.Label)
	}
	want := map[string]bool{"network:front": true, "secret:pw": true, "config:cfg": true}
	for _, k := range kinds {
		delete(want, k)
	}
	if len(want) != 0 {
		t.Fatalf("missing items: %v (got %v)", want, kinds)
	}
}

func TestGuidedSearchAdd(t *testing.T) {
	g := testGuidedModel(t)
	if cmd := g.applySearch(SearchItem{Kind: "secret", Label: "pw"}); cmd != nil {
		t.Error("fresh add should not emit status")
	}
	if len(g.secrets) != 1 || g.secrets[0].Name != "pw" {
		t.Fatalf("secrets = %+v", g.secrets)
	}
	if cmd := g.applySearch(SearchItem{Kind: "secret", Label: "pw"}); cmd == nil {
		t.Error("duplicate add should emit status")
	}
	if len(g.secrets) != 1 {
		t.Fatalf("duplicate added: %+v", g.secrets)
	}
	if cmd := g.applySearch(SearchItem{Kind: "network", Label: "front"}); cmd != nil {
		t.Error("fresh network add should not emit status")
	}
	if !contains(g.networks, "front") {
		t.Fatalf("networks = %v", g.networks)
	}
	if cmd := g.applySearch(SearchItem{Kind: "config", Label: "cfg"}); cmd != nil {
		t.Error("fresh config add should not emit status")
	}
	if len(g.configs) != 1 {
		t.Fatalf("configs = %+v", g.configs)
	}
}
