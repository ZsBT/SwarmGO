package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/compose"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

// guidedLoadedMsg carries the data for a guided session.
type guidedLoadedMsg struct {
	stack   string
	svc     string
	file    *compose.File
	nets    []string
	secrets []string
	configs []string
	err     error
}

// Guided form fields in TAB order.
const (
	gImage = iota
	gReplicas
	gMode
	gPorts
	gMounts
	gEnv
	gNetworks
	gSecrets
	gConfigs
	gConstraints
	gSave
	gCancel
	gFieldCount
)

// Guided input targets.
const (
	gtPort = iota
	gtMount
	gtEnv
	gtConstraint
)

// Guided checklist targets.
const (
	gcNetworks = iota
	gcSecrets
	gcConfigs
)

// GuidedModel is the guided stack editor for one service.
type GuidedModel struct {
	stack string
	svc   string
	file  *compose.File

	allNets    []string
	allSecrets []string
	allConfigs []string

	image       textinput.Model
	replicas    uint64
	mode        string
	ports       []swarm.PortConfig
	mounts      []mount.Mount
	env         []string
	networks    []string
	secrets     []compose.NamedRef
	configs     []compose.NamedRef
	constraints []string
	warnings    []string

	focus                                            int
	portCursor, mountCursor, envCursor, constrCursor int

	input       *InputModal
	inputTarget int
	editingIdx  int
	checklist   *CheckListModal
	checkTarget int
	search      *SearchModal

	Done  bool
	Apply bool
}

// NewGuidedModel creates the guided editor, loading values from the file.
func NewGuidedModel(stack, svc string, file *compose.File, nets, secrets, configs []string) *GuidedModel {
	g := &GuidedModel{
		stack: stack, svc: svc, file: file,
		allNets: nets, allSecrets: secrets, allConfigs: configs,
		mode: "replicated", replicas: 1, editingIdx: -1,
	}
	g.image = textinput.New()
	if img, err := file.GetImage(svc); err == nil {
		g.image.SetValue(img)
	}
	g.image.CharLimit = 512
	g.image.Width = 50
	if global, rep, err := file.GetMode(svc); err == nil {
		if global {
			g.mode = "global"
		}
		g.replicas = rep
	}
	if ports, warn, err := file.GetPorts(svc); err == nil {
		g.ports = ports
		g.warnings = append(g.warnings, warn...)
	}
	if mounts, _, warn, err := file.GetMounts(svc); err == nil {
		g.mounts = mounts
		g.warnings = append(g.warnings, warn...)
	}
	if env, err := file.GetEnv(svc); err == nil {
		g.env = env
	}
	if netList, err := file.GetNetworks(svc); err == nil {
		g.networks = netList
	}
	if len(g.networks) == 0 {
		g.networks = []string{"default"}
	}
	if refs, err := file.GetSecrets(svc); err == nil {
		g.secrets = refs
	}
	if refs, err := file.GetConfigs(svc); err == nil {
		g.configs = refs
	}
	if constraints, err := file.GetConstraints(svc); err == nil {
		g.constraints = constraints
	}
	return g
}

// File returns the edited compose file.
func (g *GuidedModel) File() *compose.File { return g.file }

// Stack returns the stack name.
func (g *GuidedModel) Stack() string { return g.stack }

// Service returns the edited service name.
func (g *GuidedModel) Service() string { return g.svc }

// SetTheme refreshes nothing stateful (styles come from the caller).
func (g *GuidedModel) SetTheme() {}

// Update handles messages for the guided editor.
func (g *GuidedModel) Update(msg tea.Msg) tea.Cmd {
	if g.input != nil {
		val, cmd, done, cancelled := g.input.Handle(msg)
		if !done {
			return cmd
		}
		g.input = nil
		if !cancelled {
			return g.applyInput(val)
		}
		return cmd
	}
	if g.search != nil {
		item, cmd, done, cancelled := g.search.Handle(msg)
		if !done {
			return cmd
		}
		g.search = nil
		if !cancelled {
			return g.applySearch(item)
		}
		return cmd
	}
	if g.checklist != nil {
		if keyMsg, ok := msg.(tea.KeyMsg); ok {
			done, confirmed := g.checklist.Handle(strings.ToLower(keyMsg.String()))
			if done {
				picked := g.checklist.Selected()
				target := g.checkTarget
				g.checklist = nil
				if confirmed {
					g.applyChecklist(target, picked)
				}
			}
		}
		return nil
	}
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		if g.focus == gImage {
			updated, cmd := g.image.Update(msg)
			g.image = updated
			return cmd
		}
		return nil
	}
	key := strings.ToLower(keyMsg.String())
	switch key {
	case "tab":
		g.focus = (g.focus + 1) % gFieldCount
		return g.refocus()
	case "shift+tab":
		g.focus = (g.focus - 1 + gFieldCount) % gFieldCount
		return g.refocus()
	case "esc":
		g.Done = true
		return nil
	}
	return g.handleKey(keyMsg, key)
}

func (g *GuidedModel) refocus() tea.Cmd {
	g.image.Blur()
	if g.focus == gImage {
		return g.image.Focus()
	}
	return nil
}

func (g *GuidedModel) handleKey(msg tea.KeyMsg, key string) tea.Cmd {
	switch g.focus {
	case gImage:
		if key == "enter" {
			return nil
		}
		updated, cmd := g.image.Update(msg)
		g.image = updated
		return cmd
	case gReplicas:
		if g.mode == "global" {
			return emitStatus("replicas do not apply to global mode")
		}
		switch key {
		case "+", "=", "up":
			g.replicas++
		case "-", "down":
			if g.replicas > 0 {
				g.replicas--
			}
		}
	case gMode:
		switch key {
		case "left", "right", "h", "l", "enter":
			if g.mode == "global" {
				g.mode = "replicated"
			} else {
				g.mode = "global"
			}
		}
	case gPorts:
		return g.handleListKey(key, gtPort, len(g.ports), &g.portCursor)
	case gMounts:
		return g.handleListKey(key, gtMount, len(g.mounts), &g.mountCursor)
	case gEnv:
		return g.handleListKey(key, gtEnv, len(g.env), &g.envCursor)
	case gConstraints:
		return g.handleListKey(key, gtConstraint, len(g.constraints), &g.constrCursor)
	case gNetworks:
		switch key {
		case "enter":
			g.checklist = NewCheckListModal("Networks", union(g.allNets, g.networks))
			g.checklist.SetChecked(g.networks)
			g.checkTarget = gcNetworks
		case "insert":
			return g.openSearch()
		}
	case gSecrets:
		switch key {
		case "enter":
			g.checklist = NewCheckListModal("Secrets", union(g.allSecrets, refNames(g.secrets)))
			g.checklist.SetChecked(refNames(g.secrets))
			g.checkTarget = gcSecrets
		case "insert":
			return g.openSearch()
		}
	case gConfigs:
		switch key {
		case "enter":
			g.checklist = NewCheckListModal("Configs", union(g.allConfigs, refNames(g.configs)))
			g.checklist.SetChecked(refNames(g.configs))
			g.checkTarget = gcConfigs
		case "insert":
			return g.openSearch()
		}
	case gSave:
		if key == "enter" {
			g.Done = true
			g.Apply = true
		}
	case gCancel:
		if key == "enter" {
			g.Done = true
		}
	}
	return nil
}

func (g *GuidedModel) handleListKey(key string, target, n int, cursor *int) tea.Cmd {
	switch key {
	case "up", "k", "h":
		*cursor = clampCursor(*cursor-1, n)
	case "down", "j", "l":
		*cursor = clampCursor(*cursor+1, n)
	case "home":
		*cursor = 0
	case "end":
		*cursor = clampCursor(n-1, n)
	case "insert":
		return g.openInput(target, -1)
	case "delete":
		return g.deleteAt(target, cursor)
	case "enter":
		if n == 0 {
			return g.openInput(target, -1)
		}
		return g.openInput(target, *cursor)
	}
	return nil
}

var guidedPlaceholders = map[int]string{
	gtPort:       "PUB:TGT[/proto][/mode]",
	gtMount:      "type:src:dst[:ro]",
	gtEnv:        "KEY=value",
	gtConstraint: "node.role==worker",
}

var guidedTitles = map[int]string{gtPort: "Port", gtMount: "Mount", gtEnv: "Variable", gtConstraint: "Constraint"}

func (g *GuidedModel) openInput(target, idx int) tea.Cmd {
	g.inputTarget = target
	g.editingIdx = idx
	title := guidedTitles[target]
	if idx < 0 {
		title = "Add " + title
	} else {
		title = "Edit " + title
	}
	g.input = NewInputModal(title, guidedPlaceholders[target], "ENTER apply • ESC cancel", 0)
	if idx >= 0 {
		g.input.SetValue(g.itemAt(target, idx))
	}
	return g.input.Focus()
}

func (g *GuidedModel) itemAt(target, idx int) string {
	switch target {
	case gtPort:
		return dockerx.FormatPortInput(g.ports[idx])
	case gtMount:
		return dockerx.FormatMountInput(g.mounts[idx])
	case gtEnv:
		return g.env[idx]
	default:
		return g.constraints[idx]
	}
}

func (g *GuidedModel) deleteAt(target int, cursor *int) tea.Cmd {
	switch target {
	case gtPort:
		if len(g.ports) == 0 {
			return emitStatus("no ports to remove")
		}
		g.ports = append(g.ports[:*cursor], g.ports[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.ports))
	case gtMount:
		if len(g.mounts) == 0 {
			return emitStatus("no mounts to remove")
		}
		g.mounts = append(g.mounts[:*cursor], g.mounts[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.mounts))
	case gtEnv:
		if len(g.env) == 0 {
			return emitStatus("no variables to remove")
		}
		g.env = append(g.env[:*cursor], g.env[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.env))
	case gtConstraint:
		if len(g.constraints) == 0 {
			return emitStatus("no constraints to remove")
		}
		g.constraints = append(g.constraints[:*cursor], g.constraints[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.constraints))
	}
	return nil
}

func (g *GuidedModel) applyInput(val string) tea.Cmd {
	val = strings.TrimSpace(val)
	switch g.inputTarget {
	case gtPort:
		p, err := dockerx.ParsePortInput(val)
		if err != nil {
			return emitStatus(err.Error())
		}
		if g.editingIdx >= 0 {
			g.ports[g.editingIdx] = p
		} else {
			g.ports = append(g.ports, p)
		}
	case gtMount:
		m, err := dockerx.ParseMountInput(val)
		if err != nil {
			return emitStatus(err.Error())
		}
		if g.editingIdx >= 0 {
			g.mounts[g.editingIdx] = m
		} else {
			g.mounts = append(g.mounts, m)
		}
	case gtEnv:
		if !validEnv(val) {
			return emitStatus("expected KEY=value")
		}
		if g.editingIdx >= 0 {
			g.env[g.editingIdx] = val
		} else {
			g.env = append(g.env, val)
		}
	case gtConstraint:
		if val == "" {
			return emitStatus("constraint is required")
		}
		if g.editingIdx >= 0 {
			g.constraints[g.editingIdx] = val
		} else {
			g.constraints = append(g.constraints, val)
		}
	}
	return nil
}

func validEnv(s string) bool {
	key, _, ok := strings.Cut(s, "=")
	if !ok || key == "" {
		return false
	}
	for i, r := range key {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func (g *GuidedModel) applyChecklist(target int, picked []string) {
	switch target {
	case gcNetworks:
		g.networks = picked
	case gcSecrets:
		g.secrets = mergeRefs(g.secrets, picked)
	case gcConfigs:
		g.configs = mergeRefs(g.configs, picked)
	}
}

// openSearch opens the unified add modal over all available entries.
func (g *GuidedModel) openSearch() tea.Cmd {
	var items []SearchItem
	for _, n := range union(g.allNets, g.networks) {
		items = append(items, SearchItem{Kind: "network", Label: n, Added: contains(g.networks, n)})
	}
	current := refNames(g.secrets)
	for _, n := range union(g.allSecrets, current) {
		items = append(items, SearchItem{Kind: "secret", Label: n, Added: contains(current, n)})
	}
	current = refNames(g.configs)
	for _, n := range union(g.allConfigs, current) {
		items = append(items, SearchItem{Kind: "config", Label: n, Added: contains(current, n)})
	}
	g.search = NewSearchModal("Add to service", items)
	return g.search.Focus()
}

func (g *GuidedModel) applySearch(item SearchItem) tea.Cmd {
	switch item.Kind {
	case "network":
		if contains(g.networks, item.Label) {
			return emitStatus(item.Label + " already added")
		}
		g.networks = append(g.networks, item.Label)
	case "secret":
		if contains(refNames(g.secrets), item.Label) {
			return emitStatus(item.Label + " already added")
		}
		g.secrets = append(g.secrets, compose.NamedRef{Name: item.Label})
	case "config":
		if contains(refNames(g.configs), item.Label) {
			return emitStatus(item.Label + " already added")
		}
		g.configs = append(g.configs, compose.NamedRef{Name: item.Label})
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// mergeRefs keeps customizations of retained refs and adds plain new ones.
func mergeRefs(existing []compose.NamedRef, picked []string) []compose.NamedRef {
	byName := map[string]compose.NamedRef{}
	for _, r := range existing {
		byName[r.Name] = r
	}
	var out []compose.NamedRef
	for _, name := range picked {
		if r, ok := byName[name]; ok {
			out = append(out, r)
		} else {
			out = append(out, compose.NamedRef{Name: name})
		}
	}
	return out
}

func refNames(refs []compose.NamedRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Save writes the edited values back to the compose file.
func (g *GuidedModel) Save() error {
	image := strings.TrimSpace(g.image.Value())
	if image == "" {
		return errEmptyImage
	}
	f, svc := g.file, g.svc
	if err := f.SetImage(svc, image); err != nil {
		return err
	}
	if err := f.SetMode(svc, g.mode); err != nil {
		return err
	}
	if err := f.SetReplicas(svc, g.replicas); err != nil {
		return err
	}
	if err := f.SetPorts(svc, g.ports); err != nil {
		return err
	}
	if err := f.SetMounts(svc, g.mounts); err != nil {
		return err
	}
	if err := f.SetEnv(svc, g.env); err != nil {
		return err
	}
	if err := f.SetNetworks(svc, g.networks); err != nil {
		return err
	}
	if err := f.SetSecrets(svc, g.secrets); err != nil {
		return err
	}
	for _, r := range g.secrets {
		f.EnsureTopEntry("secrets", r.Name)
	}
	if err := f.SetConfigs(svc, g.configs); err != nil {
		return err
	}
	for _, r := range g.configs {
		f.EnsureTopEntry("configs", r.Name)
	}
	if err := f.SetConstraints(svc, g.constraints); err != nil {
		return err
	}
	return f.Save()
}

var errEmptyImage = errString("image is required")

type errString string

func (e errString) Error() string { return string(e) }

// View renders the guided editor.
func (g *GuidedModel) View(st theme.Styles, w, h int) string {
	if g.input != nil {
		return g.input.View(st, w, h)
	}
	if g.search != nil {
		return g.search.View(st, w, h)
	}
	if g.checklist != nil {
		return g.checklist.View(st, w, h)
	}
	var b strings.Builder
	b.WriteString(st.Accent.Render("Guided: "+g.stack+"/"+g.svc) + "\n\n")
	b.WriteString(g.mark(gImage) + "Image:\n    " + g.image.View() + "\n")
	repLine := g.mark(gReplicas) + "Replicas: " + itoa(g.replicas)
	if g.mode == "global" {
		repLine += "  (n/a in global mode)"
	}
	b.WriteString(g.focusLine(st, gReplicas, repLine) + "\n")
	b.WriteString(g.focusLine(st, gMode, g.mark(gMode)+"Mode: "+g.mode+"  (←/→)") + "\n")
	b.WriteString(g.listBlock(st, w, gPorts, "Ports", portStrings(g.ports), g.portCursor))
	b.WriteString(g.listBlock(st, w, gMounts, "Mounts", mountStrings(g.mounts), g.mountCursor))
	b.WriteString(g.listBlock(st, w, gEnv, "Environment", g.env, g.envCursor))
	b.WriteString(g.pickLine(st, w, gNetworks, "Networks", g.networks) + "\n")
	b.WriteString(g.pickLine(st, w, gSecrets, "Secrets", refNames(g.secrets)) + "\n")
	b.WriteString(g.pickLine(st, w, gConfigs, "Configs", refNames(g.configs)) + "\n")
	b.WriteString(g.listBlock(st, w, gConstraints, "Constraints", g.constraints, g.constrCursor))
	save, cancel := "[ Save ]", "[ Cancel ]"
	if g.focus == gSave {
		save = st.Selected.Render(save)
	}
	if g.focus == gCancel {
		cancel = st.Selected.Render(cancel)
	}
	b.WriteString("  " + save + "  " + cancel + "\n")
	if len(g.warnings) > 0 {
		b.WriteString(st.Muted.Render(trunc(strings.Join(g.warnings, "; "), max(w-4, 20))) + "\n")
	}
	return b.String()
}

func (g *GuidedModel) mark(f int) string {
	if g.focus == f {
		return "▸ "
	}
	return "  "
}

func (g *GuidedModel) focusLine(st theme.Styles, f int, line string) string {
	if g.focus == f {
		return st.Selected.Render(line)
	}
	return line
}

// listBlock renders an editable list: expanded when focused, one line else.
func (g *GuidedModel) listBlock(st theme.Styles, w, f int, label string, items []string, cursor int) string {
	var b strings.Builder
	b.WriteString(g.mark(f) + label + ":\n")
	if g.focus != f {
		summary := "- none -"
		if len(items) > 0 {
			summary = strings.Join(items, ", ")
		}
		b.WriteString("    " + st.Muted.Render(trunc(summary, max(w-8, 10))) + "\n")
		return b.String()
	}
	if len(items) == 0 {
		b.WriteString("    " + st.Muted.Render("- none -") + "\n")
	}
	for i, item := range items {
		line := "    " + item
		if i == cursor {
			line = st.Selected.Render("  ▸ " + item)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func (g *GuidedModel) pickLine(st theme.Styles, w, f int, label string, picked []string) string {
	summary := "- none -"
	if len(picked) > 0 {
		summary = strings.Join(picked, ", ")
	}
	line := g.mark(f) + label + ": " + trunc(summary, max(w-14-len(label), 10))
	if g.focus == f {
		line += "  (ENTER list • INSERT search)"
	}
	return g.focusLine(st, f, line)
}

func portStrings(ports []swarm.PortConfig) []string {
	out := make([]string, 0, len(ports))
	for _, p := range ports {
		out = append(out, dockerx.FormatPortInput(p))
	}
	return out
}

func mountStrings(mounts []mount.Mount) []string {
	out := make([]string, 0, len(mounts))
	for _, m := range mounts {
		out = append(out, dockerx.FormatMountInput(m))
	}
	return out
}

func itoa(v uint64) string {
	return strconv.FormatUint(v, 10)
}
