package tui

import (
	"sort"
	"strconv"
	"strings"
	"time"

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
	nodes   []dockerx.NodeInfo
	err     error
}

// Guided form fields in vertical order. Up/down moves along them;
// TAB jumps between the fields and the save/cancel row.
const (
	gImage = iota
	gEntrypoint
	gCommand
	gReplicas
	gMode
	gPorts
	gMounts
	gEnv
	gLabels
	gNetworks
	gSecrets
	gConfigs
	gConstraints
	gLimits
	gUpdate
	gRollback
	gRestart
	gHealth
	gStop
	gOOM
	gSave
	gCancel
	gFieldCount
)

// Guided input targets.
const (
	gtPort = iota
	gtMount
	gtEnv
	gtLabels
	gtConstraint
	gtLimit
	gtUpdate
	gtRollback
	gtRestart
	gtHealth
	gtStop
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
	nodes      []dockerx.NodeInfo

	nodeNames []string
	nodeRoles []string
	nodeIDs   []string
	nodeOS    []string
	nodeArch  []string

	image       textinput.Model
	entrypoint  textinput.Model
	command     textinput.Model
	oom         textinput.Model
	replicas    uint64
	mode        string
	ports       []swarm.PortConfig
	mounts      []mount.Mount
	env         []string
	labels      []string
	networks    []string
	secrets     []compose.NamedRef
	configs     []compose.NamedRef
	constraints []string
	limits      []string
	updateCfg   []string
	rollbackCfg []string
	restartPol  []string
	health      []string
	stop        []string
	warnings    []string

	focus                                            int
	lastField                                        int
	portCursor, mountCursor, envCursor, constrCursor int
	labelCursor                                      int
	limitCursor, updateCursor, rollbackCursor        int
	restartCursor, healthCursor, stopCursor          int

	input            *InputModal
	inputTarget      int
	editingIdx       int
	checklist        *CheckListModal
	checkTarget      int
	search           *SearchModal
	searchConstraint bool
	searchKVTarget   int

	Done  bool
	Apply bool
}

// NewGuidedModel creates the guided editor, loading values from the file.
func NewGuidedModel(stack, svc string, file *compose.File, nets, secrets, configs []string, nodes []dockerx.NodeInfo) *GuidedModel {
	g := &GuidedModel{
		stack: stack, svc: svc, file: file,
		allNets: nets, allSecrets: secrets, allConfigs: configs, nodes: nodes,
		mode: "replicated", replicas: 1, editingIdx: -1, searchKVTarget: -1,
	}
	g.nodeNames, g.nodeRoles, g.nodeIDs, g.nodeOS, g.nodeArch = nodeConstraintValues(nodes)
	g.image = textinput.New()
	if img, err := file.GetImage(svc); err == nil {
		g.image.SetValue(img)
	}
	g.image.CharLimit = 512
	g.image.Width = 50
	g.entrypoint = textinput.New()
	if cmd, err := file.GetCommand(svc); err == nil {
		g.entrypoint.SetValue(strings.Join(cmd, " "))
	}
	g.entrypoint.CharLimit = 512
	g.entrypoint.Width = 50
	g.command = textinput.New()
	if args, err := file.GetArgs(svc); err == nil {
		g.command.SetValue(strings.Join(args, " "))
	}
	g.command.CharLimit = 512
	g.command.Width = 50
	g.oom = textinput.New()
	if adj, err := file.GetScalar(svc, "oom_score_adj"); err == nil {
		g.oom.SetValue(adj)
	}
	g.oom.CharLimit = 6
	g.oom.Width = 50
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
	if m, err := file.GetMapOrList(svc, "labels"); err == nil {
		g.labels = sectionPairs(m, nil)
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
	if m, err := file.GetLimits(svc); err == nil {
		g.limits = sectionPairs(m, guidedKVSpecs[gtLimit].order)
	}
	if m, err := file.GetUpdateConfig(svc); err == nil {
		g.updateCfg = sectionPairs(m, guidedKVSpecs[gtUpdate].order)
	}
	if m, err := file.GetRollbackConfig(svc); err == nil {
		g.rollbackCfg = sectionPairs(m, guidedKVSpecs[gtRollback].order)
	}
	if m, err := file.GetRestartPolicy(svc); err == nil {
		g.restartPol = sectionPairs(m, guidedKVSpecs[gtRestart].order)
	}
	if m, err := file.GetHealthcheck(svc); err == nil {
		g.health = sectionPairs(m, guidedKVSpecs[gtHealth].order)
	}
	if m, err := file.GetStopConfig(svc); err == nil {
		g.stop = sectionPairs(m, guidedKVSpecs[gtStop].order)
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
		if g.searchConstraint {
			g.searchConstraint = false
			if !cancelled {
				return g.applyConstraint(item)
			}
			return cmd
		}
		if g.searchKVTarget >= 0 {
			target := g.searchKVTarget
			g.searchKVTarget = -1
			if !cancelled {
				if item.Kind == "value" {
					g.editingIdx = -1
					return g.applyKV(target, item.Label, g.kvList(target))
				}
				cmd := g.openInput(target, -1)
				g.input.SetValue(item.Label + "=" + g.kvCurrent(target, item.Label))
				return cmd
			}
			return cmd
		}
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
		if ti := g.textInput(); ti != nil {
			updated, cmd := ti.Update(msg)
			*ti = updated
			return cmd
		}
		return nil
	}
	key := strings.ToLower(keyMsg.String())
	switch key {
	case "tab":
		if g.focus == gSave || g.focus == gCancel {
			g.focus = g.lastField
		} else {
			g.lastField = g.focus
			g.focus = gSave
		}
		return g.refocus()
	case "shift+tab":
		if g.focus == gSave || g.focus == gCancel {
			g.focus = g.lastField
		} else {
			g.lastField = g.focus
			g.focus = gCancel
		}
		return g.refocus()
	case "esc":
		g.Done = true
		return nil
	}
	return g.handleKey(keyMsg, key)
}

func (g *GuidedModel) refocus() tea.Cmd {
	g.image.Blur()
	g.entrypoint.Blur()
	g.command.Blur()
	g.oom.Blur()
	if ti := g.textInput(); ti != nil {
		return ti.Focus()
	}
	return nil
}

// textInput returns the focused text field, if the focus is one.
func (g *GuidedModel) textInput() *textinput.Model {
	switch g.focus {
	case gImage:
		return &g.image
	case gEntrypoint:
		return &g.entrypoint
	case gCommand:
		return &g.command
	case gOOM:
		return &g.oom
	}
	return nil
}

func (g *GuidedModel) handleKey(msg tea.KeyMsg, key string) tea.Cmd {
	if ti := g.textInput(); ti != nil {
		switch key {
		case "up":
			return g.moveSel(-1)
		case "down":
			return g.moveSel(1)
		case "enter":
			return nil
		}
		updated, cmd := ti.Update(msg)
		*ti = updated
		return cmd
	}
	switch key {
	case "up", "k":
		return g.moveSel(-1)
	case "down", "j":
		return g.moveSel(1)
	}
	if g.cursorPtr() != nil {
		switch key {
		case "h":
			return g.moveSel(-1)
		case "l":
			return g.moveSel(1)
		}
	}
	switch g.focus {
	case gReplicas:
		if g.mode == "global" {
			return emitStatus("replicas do not apply to global mode")
		}
		switch key {
		case "+", "=":
			g.replicas++
		case "-":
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
	case gLabels:
		return g.handleListKey(key, gtLabels, len(g.labels), &g.labelCursor)
	case gConstraints:
		if key == "insert" && len(g.nodes) > 0 {
			return g.openConstraintSearch()
		}
		return g.handleListKey(key, gtConstraint, len(g.constraints), &g.constrCursor)
	case gLimits:
		return g.handleListKey(key, gtLimit, len(g.limits), &g.limitCursor)
	case gUpdate:
		return g.handleListKey(key, gtUpdate, len(g.updateCfg), &g.updateCursor)
	case gRollback:
		return g.handleListKey(key, gtRollback, len(g.rollbackCfg), &g.rollbackCursor)
	case gRestart:
		return g.handleListKey(key, gtRestart, len(g.restartPol), &g.restartCursor)
	case gHealth:
		return g.handleListKey(key, gtHealth, len(g.health), &g.healthCursor)
	case gStop:
		return g.handleListKey(key, gtStop, len(g.stop), &g.stopCursor)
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
		switch key {
		case "enter":
			g.Done = true
			g.Apply = true
		case "left", "right", "h", "l":
			g.focus = gCancel
		}
	case gCancel:
		switch key {
		case "enter":
			g.Done = true
		case "left", "right", "h", "l":
			g.focus = gSave
		}
	}
	return nil
}

// moveSel moves the selection vertically: within the focused list first,
// then to the neighboring field. From the buttons, up returns to the fields.
func (g *GuidedModel) moveSel(dir int) tea.Cmd {
	if g.focus == gSave || g.focus == gCancel {
		if dir > 0 {
			return nil
		}
		g.focus = g.lastField
		return g.refocus()
	}
	if p := g.cursorPtr(); p != nil {
		if dir < 0 && *p > 0 {
			*p--
			return nil
		}
		if dir > 0 && *p < g.listLen()-1 {
			*p++
			return nil
		}
	}
	if dir < 0 {
		if g.focus == gImage {
			return nil
		}
		g.focus--
		if p := g.cursorPtr(); p != nil {
			*p = max(g.listLen()-1, 0)
		}
	} else {
		if g.focus == gOOM {
			return nil
		}
		g.focus++
		if p := g.cursorPtr(); p != nil {
			*p = 0
		}
	}
	return g.refocus()
}

// cursorPtr returns the item cursor for list fields, nil otherwise.
func (g *GuidedModel) cursorPtr() *int {
	switch g.focus {
	case gPorts:
		return &g.portCursor
	case gMounts:
		return &g.mountCursor
	case gEnv:
		return &g.envCursor
	case gLabels:
		return &g.labelCursor
	case gConstraints:
		return &g.constrCursor
	case gLimits:
		return &g.limitCursor
	case gUpdate:
		return &g.updateCursor
	case gRollback:
		return &g.rollbackCursor
	case gRestart:
		return &g.restartCursor
	case gHealth:
		return &g.healthCursor
	case gStop:
		return &g.stopCursor
	}
	return nil
}

// listLen returns the item count of the focused list field.
func (g *GuidedModel) listLen() int {
	switch g.focus {
	case gPorts:
		return len(g.ports)
	case gMounts:
		return len(g.mounts)
	case gEnv:
		return len(g.env)
	case gLabels:
		return len(g.labels)
	case gConstraints:
		return len(g.constraints)
	case gLimits:
		return len(g.limits)
	case gUpdate:
		return len(g.updateCfg)
	case gRollback:
		return len(g.rollbackCfg)
	case gRestart:
		return len(g.restartPol)
	case gHealth:
		return len(g.health)
	case gStop:
		return len(g.stop)
	}
	return 0
}

func (g *GuidedModel) handleListKey(key string, target, n int, cursor *int) tea.Cmd {
	switch key {
	case "home":
		*cursor = 0
	case "end":
		*cursor = clampCursor(n-1, n)
	case "insert":
		if guidedKVSpecs[target] != nil {
			return g.openKVKeySearch(target)
		}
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
	gtLabels:     "key=value",
	gtConstraint: "node.role==worker",
	gtLimit:      "cpus=0.5",
	gtUpdate:     "parallelism=1",
	gtRollback:   "parallelism=1",
	gtRestart:    "condition=any",
	gtHealth:     "test=curl -f http://localhost",
	gtStop:       "stop_signal=SIGTERM",
}

var guidedTitles = map[int]string{
	gtPort: "Port", gtMount: "Mount", gtEnv: "Variable", gtLabels: "Label", gtConstraint: "Constraint",
	gtLimit: "Limit", gtUpdate: "Update policy", gtRollback: "Rollback policy",
	gtRestart: "Restart policy", gtHealth: "Healthcheck", gtStop: "Stop",
}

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
	case gtLabels:
		return g.labels[idx]
	case gtLimit:
		return g.limits[idx]
	case gtUpdate:
		return g.updateCfg[idx]
	case gtRollback:
		return g.rollbackCfg[idx]
	case gtRestart:
		return g.restartPol[idx]
	case gtHealth:
		return g.health[idx]
	case gtStop:
		return g.stop[idx]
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
	case gtLabels:
		if len(g.labels) == 0 {
			return emitStatus("no labels to remove")
		}
		g.labels = append(g.labels[:*cursor], g.labels[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.labels))
	case gtConstraint:
		if len(g.constraints) == 0 {
			return emitStatus("no constraints to remove")
		}
		g.constraints = append(g.constraints[:*cursor], g.constraints[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.constraints))
	case gtLimit:
		if len(g.limits) == 0 {
			return emitStatus("no limits to remove")
		}
		g.limits = append(g.limits[:*cursor], g.limits[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.limits))
	case gtUpdate:
		if len(g.updateCfg) == 0 {
			return emitStatus("no update entries to remove")
		}
		g.updateCfg = append(g.updateCfg[:*cursor], g.updateCfg[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.updateCfg))
	case gtRollback:
		if len(g.rollbackCfg) == 0 {
			return emitStatus("no rollback entries to remove")
		}
		g.rollbackCfg = append(g.rollbackCfg[:*cursor], g.rollbackCfg[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.rollbackCfg))
	case gtRestart:
		if len(g.restartPol) == 0 {
			return emitStatus("no restart entries to remove")
		}
		g.restartPol = append(g.restartPol[:*cursor], g.restartPol[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.restartPol))
	case gtHealth:
		if len(g.health) == 0 {
			return emitStatus("no healthcheck entries to remove")
		}
		g.health = append(g.health[:*cursor], g.health[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.health))
	case gtStop:
		if len(g.stop) == 0 {
			return emitStatus("no stop entries to remove")
		}
		g.stop = append(g.stop[:*cursor], g.stop[*cursor+1:]...)
		*cursor = clampCursor(*cursor, len(g.stop))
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
	case gtLabels:
		if !validEnv(val) {
			return emitStatus("expected KEY=value")
		}
		if g.editingIdx >= 0 {
			g.labels[g.editingIdx] = val
		} else {
			g.labels = append(g.labels, val)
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
	case gtLimit:
		return g.applyKV(gtLimit, val, &g.limits)
	case gtUpdate:
		return g.applyKV(gtUpdate, val, &g.updateCfg)
	case gtRollback:
		return g.applyKV(gtRollback, val, &g.rollbackCfg)
	case gtRestart:
		return g.applyKV(gtRestart, val, &g.restartPol)
	case gtHealth:
		return g.applyKV(gtHealth, val, &g.health)
	case gtStop:
		return g.applyKV(gtStop, val, &g.stop)
	}
	return nil
}

// applyKV validates and upserts a KEY=value section row.
func (g *GuidedModel) applyKV(target int, val string, list *[]string) tea.Cmd {
	spec := guidedKVSpecs[target]
	k, v, ok := strings.Cut(val, "=")
	k, v = strings.TrimSpace(k), strings.TrimSpace(v)
	if !ok || k == "" || v == "" {
		return emitStatus("expected KEY=value (" + strings.Join(spec.order, ", ") + ")")
	}
	f, known := spec.fields[k]
	if !known {
		return emitStatus("unknown key " + k + " (" + strings.Join(spec.order, ", ") + ")")
	}
	if f.validate != nil {
		if err := f.validate(v); err != nil {
			return emitStatus(k + ": " + err.Error())
		}
	}
	if g.editingIdx >= 0 && g.editingIdx < len(*list) {
		if ek, _, _ := strings.Cut((*list)[g.editingIdx], "="); ek != k {
			*list = append((*list)[:g.editingIdx], (*list)[g.editingIdx+1:]...)
		}
	}
	*list = upsertKVPair(*list, k, v)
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

// kvField validates one section key.
type kvField struct {
	validate func(string) error
	hint     string
	options  []string // fixed values, offered separately
}

// enumField builds a key with fixed allowed values.
func enumField(hint string, allowed ...string) kvField {
	return kvField{validate: validEnum(allowed...), hint: hint, options: allowed}
}

// kvSpec describes a KEY=value guided section.
type kvSpec struct {
	order  []string
	fields map[string]kvField
}

func validCPUs(v string) error {
	_, err := compose.ParseCPUs(v)
	return err
}

func validMemory(v string) error {
	_, err := compose.ParseMemory(v)
	return err
}

func validDuration(v string) error {
	_, err := time.ParseDuration(v)
	return err
}

func validUint(v string) error {
	_, err := strconv.ParseUint(v, 10, 64)
	return err
}

func validRatio(v string) error {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return err
	}
	if f < 0 || f > 1 {
		return errString("must be between 0 and 1")
	}
	return nil
}

func validEnum(allowed ...string) func(string) error {
	return func(v string) error {
		for _, a := range allowed {
			if v == a {
				return nil
			}
		}
		return errString("must be one of " + strings.Join(allowed, ", "))
	}
}

var guidedUpdateSpec = &kvSpec{
	order: []string{"parallelism", "delay", "failure_action", "monitor", "max_failure_ratio", "order"},
	fields: map[string]kvField{
		"parallelism":       {validate: validUint, hint: "number, 0 = all at once"},
		"delay":             {validate: validDuration, hint: "duration, e.g. 10s"},
		"failure_action":    enumField("pause|continue|rollback", "pause", "continue", "rollback"),
		"monitor":           {validate: validDuration, hint: "duration"},
		"max_failure_ratio": {validate: validRatio, hint: "0-1"},
		"order":             enumField("stop-first|start-first", "stop-first", "start-first"),
	},
}

// guidedRollbackSpec mirrors the update spec, but a rollback can only
// pause or continue on failure.
var guidedRollbackSpec = &kvSpec{
	order: []string{"parallelism", "delay", "failure_action", "monitor", "max_failure_ratio", "order"},
	fields: map[string]kvField{
		"parallelism":       {validate: validUint, hint: "number, 0 = all at once"},
		"delay":             {validate: validDuration, hint: "duration, e.g. 10s"},
		"failure_action":    enumField("pause|continue", "pause", "continue"),
		"monitor":           {validate: validDuration, hint: "duration"},
		"max_failure_ratio": {validate: validRatio, hint: "0-1"},
		"order":             enumField("stop-first|start-first", "stop-first", "start-first"),
	},
}

var guidedKVSpecs = map[int]*kvSpec{
	gtLimit: {
		order: []string{"cpus", "memory", "pids"},
		fields: map[string]kvField{
			"cpus":   {validate: validCPUs, hint: "number, e.g. 0.5"},
			"memory": {validate: validMemory, hint: "e.g. 500M"},
			"pids":   {validate: validUint, hint: "max processes, 0 = unlimited"},
		},
	},
	gtUpdate:   guidedUpdateSpec,
	gtRollback: guidedRollbackSpec,
	gtRestart: {
		order: []string{"condition", "delay", "max_attempts", "window"},
		fields: map[string]kvField{
			"condition":    enumField("none|on-failure|any", "none", "on-failure", "any"),
			"delay":        {validate: validDuration, hint: "duration"},
			"max_attempts": {validate: validUint, hint: "number"},
			"window":       {validate: validDuration, hint: "duration"},
		},
	},
	gtHealth: {
		order: []string{"test", "interval", "timeout", "retries", "start_period", "disable"},
		fields: map[string]kvField{
			"test":         {hint: "command, or NONE"},
			"interval":     {validate: validDuration, hint: "duration"},
			"timeout":      {validate: validDuration, hint: "duration"},
			"retries":      {validate: validUint, hint: "number"},
			"start_period": {validate: validDuration, hint: "duration"},
			"disable":      enumField("true|false", "true", "false"),
		},
	},
	gtStop: {
		order: []string{"stop_signal", "stop_grace_period"},
		fields: map[string]kvField{
			"stop_signal":       {hint: "e.g. SIGTERM"},
			"stop_grace_period": {validate: validDuration, hint: "duration"},
		},
	},
}

// sectionPairs orders a loaded section: known keys first, unknown sorted.
func sectionPairs(m map[string]string, order []string) []string {
	var out []string
	known := map[string]bool{}
	for _, k := range order {
		known[k] = true
		if v, ok := m[k]; ok {
			out = append(out, k+"="+v)
		}
	}
	var rest []string
	for k, v := range m {
		if !known[k] {
			rest = append(rest, k+"="+v)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// upsertKVPair replaces or appends a KEY=value row.
func upsertKVPair(list []string, key, val string) []string {
	for i, item := range list {
		if k, _, _ := strings.Cut(item, "="); k == key {
			list[i] = key + "=" + val
			return list
		}
	}
	return append(list, key+"="+val)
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

// nodeConstraintValues collects the sorted distinct constraint values
// (roles, hostnames, IDs, platforms) from the node list.
func nodeConstraintValues(nodes []dockerx.NodeInfo) (names, roles, ids, oses, arches []string) {
	roleSet := map[string]bool{}
	osSet := map[string]bool{}
	archSet := map[string]bool{}
	for _, n := range nodes {
		if n.Hostname != "" {
			names = append(names, n.Hostname)
		}
		if n.ID != "" {
			ids = append(ids, n.ID)
		}
		if n.Role != "" {
			roleSet[n.Role] = true
		}
		if n.PlatformOS != "" {
			osSet[n.PlatformOS] = true
		}
		if n.PlatformArch != "" {
			archSet[n.PlatformArch] = true
		}
	}
	for r := range roleSet {
		roles = append(roles, r)
	}
	for s := range osSet {
		oses = append(oses, s)
	}
	for s := range archSet {
		arches = append(arches, s)
	}
	sort.Strings(names)
	sort.Strings(ids)
	sort.Strings(roles)
	sort.Strings(oses)
	sort.Strings(arches)
	return names, roles, ids, oses, arches
}

// labelValuePairs collects sorted distinct "k==v" label pairs from the nodes.
func labelValuePairs(nodes []dockerx.NodeInfo, engine bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range nodes {
		m := n.Labels
		if engine {
			m = n.EngineLabels
		}
		for k, v := range m {
			pair := k + "==" + v
			if !seen[pair] {
				seen[pair] = true
				out = append(out, pair)
			}
		}
	}
	sort.Strings(out)
	return out
}

// openConstraintSearch offers the known node constraint values.
func (g *GuidedModel) openConstraintSearch() tea.Cmd {
	var items []SearchItem
	for _, r := range g.nodeRoles {
		c := "node.role==" + r
		items = append(items, SearchItem{Kind: "role", Label: c, Added: contains(g.constraints, c)})
	}
	for _, n := range g.nodeNames {
		c := "node.hostname==" + n
		items = append(items, SearchItem{Kind: "node", Label: c, Added: contains(g.constraints, c)})
	}
	for _, id := range g.nodeIDs {
		c := "node.id==" + id
		items = append(items, SearchItem{Kind: "id", Label: c, Added: contains(g.constraints, c)})
	}
	for _, osName := range g.nodeOS {
		c := "node.platform.os==" + osName
		items = append(items, SearchItem{Kind: "platform", Label: c, Added: contains(g.constraints, c)})
	}
	for _, arch := range g.nodeArch {
		c := "node.platform.arch==" + arch
		items = append(items, SearchItem{Kind: "platform", Label: c, Added: contains(g.constraints, c)})
	}
	for _, p := range labelValuePairs(g.nodes, false) {
		c := "node.labels." + p
		items = append(items, SearchItem{Kind: "label", Label: c, Added: contains(g.constraints, c)})
	}
	for _, p := range labelValuePairs(g.nodes, true) {
		c := "engine.labels." + p
		items = append(items, SearchItem{Kind: "engine", Label: c, Added: contains(g.constraints, c)})
	}
	items = append(items, SearchItem{Kind: "custom", Label: "type a custom constraint…", Detail: "free text"})
	g.search = NewSearchModal("Constraint", items)
	g.searchConstraint = true
	return g.search.Focus()
}

// openKVKeySearch offers the known keys of a KEY=value section.
// Keys with fixed values are listed as one choice per value.
func (g *GuidedModel) openKVKeySearch(target int) tea.Cmd {
	spec := guidedKVSpecs[target]
	var items []SearchItem
	for _, k := range spec.order {
		f := spec.fields[k]
		if len(f.options) == 0 {
			items = append(items, SearchItem{
				Kind: "key", Label: k,
				Detail: f.hint,
				Added:  g.kvCurrent(target, k) != "",
			})
			continue
		}
		cur := g.kvCurrent(target, k)
		for _, o := range f.options {
			items = append(items, SearchItem{
				Kind: "value", Label: k + "=" + o,
				Added: cur == o,
			})
		}
	}
	g.search = NewSearchModal(guidedTitles[target]+" key", items)
	g.searchKVTarget = target
	return g.search.Focus()
}

// kvList returns the editable list of a KEY=value section.
func (g *GuidedModel) kvList(target int) *[]string {
	switch target {
	case gtLimit:
		return &g.limits
	case gtUpdate:
		return &g.updateCfg
	case gtRollback:
		return &g.rollbackCfg
	case gtRestart:
		return &g.restartPol
	case gtHealth:
		return &g.health
	case gtStop:
		return &g.stop
	}
	return nil
}

// kvCurrent returns the current value of key in a KEY=value section.
func (g *GuidedModel) kvCurrent(target int, key string) string {
	var list []string
	switch target {
	case gtLimit:
		list = g.limits
	case gtUpdate:
		list = g.updateCfg
	case gtRollback:
		list = g.rollbackCfg
	case gtRestart:
		list = g.restartPol
	case gtHealth:
		list = g.health
	case gtStop:
		list = g.stop
	}
	for _, pair := range list {
		if k, v, ok := strings.Cut(pair, "="); ok && k == key {
			return v
		}
	}
	return ""
}

// applyConstraint adds a picked constraint or opens free input for custom ones.
func (g *GuidedModel) applyConstraint(item SearchItem) tea.Cmd {
	if item.Kind == "custom" {
		return g.openInput(gtConstraint, -1)
	}
	if contains(g.constraints, item.Label) {
		return emitStatus(item.Label + " already added")
	}
	g.constraints = append(g.constraints, item.Label)
	return nil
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
	if words, err := compose.Shellwords(strings.TrimSpace(g.entrypoint.Value())); err != nil {
		return err
	} else if err := f.SetEntrypoint(svc, words); err != nil {
		return err
	}
	if words, err := compose.Shellwords(strings.TrimSpace(g.command.Value())); err != nil {
		return err
	} else if err := f.SetCommand(svc, words); err != nil {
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
	if err := f.SetLabels(svc, g.labels); err != nil {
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
	if err := f.SetLimits(svc, g.limits); err != nil {
		return err
	}
	if err := f.SetUpdateConfig(svc, g.updateCfg); err != nil {
		return err
	}
	if err := f.SetRollbackConfig(svc, g.rollbackCfg); err != nil {
		return err
	}
	if err := f.SetRestartPolicy(svc, g.restartPol); err != nil {
		return err
	}
	if err := f.SetHealthcheck(svc, g.health); err != nil {
		return err
	}
	if err := f.SetStopConfig(svc, g.stop); err != nil {
		return err
	}
	if oom := strings.TrimSpace(g.oom.Value()); oom != "" {
		v, err := strconv.Atoi(oom)
		if err != nil || v < -1000 || v > 1000 {
			return errString("oom_score_adj must be between -1000 and 1000")
		}
		if err := f.SetOomScoreAdj(svc, oom); err != nil {
			return err
		}
	} else if err := f.SetOomScoreAdj(svc, ""); err != nil {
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
	b.WriteString(g.mark(gEntrypoint) + "Entrypoint:\n    " + g.entrypoint.View() + "\n")
	b.WriteString(g.mark(gCommand) + "Command:\n    " + g.command.View() + "\n")
	repLine := g.mark(gReplicas) + "Replicas: " + itoa(g.replicas) + "  (+/-)"
	if g.mode == "global" {
		repLine += "  (n/a in global mode)"
	}
	b.WriteString(g.focusLine(st, gReplicas, repLine) + "\n")
	b.WriteString(g.focusLine(st, gMode, g.mark(gMode)+"Mode: "+g.mode+"  (←/→)") + "\n")
	b.WriteString(g.listBlock(st, w, gPorts, "Ports", portStrings(g.ports), g.portCursor))
	b.WriteString(g.listBlock(st, w, gMounts, "Mounts", mountStrings(g.mounts), g.mountCursor))
	b.WriteString(g.listBlock(st, w, gEnv, "Environment", g.env, g.envCursor))
	b.WriteString(g.listBlock(st, w, gLabels, "Labels", g.labels, g.labelCursor))
	b.WriteString(g.pickLine(st, w, gNetworks, "Networks", g.networks) + "\n")
	b.WriteString(g.pickLine(st, w, gSecrets, "Secrets", refNames(g.secrets)) + "\n")
	b.WriteString(g.pickLine(st, w, gConfigs, "Configs", refNames(g.configs)) + "\n")
	b.WriteString(g.listBlock(st, w, gConstraints, "Constraints", g.constraints, g.constrCursor))
	b.WriteString(g.listBlock(st, w, gLimits, "Limits", g.limits, g.limitCursor))
	b.WriteString(g.listBlock(st, w, gUpdate, "Update", g.updateCfg, g.updateCursor))
	b.WriteString(g.listBlock(st, w, gRollback, "Rollback", g.rollbackCfg, g.rollbackCursor))
	b.WriteString(g.listBlock(st, w, gRestart, "Restart", g.restartPol, g.restartCursor))
	b.WriteString(g.listBlock(st, w, gHealth, "Health", g.health, g.healthCursor))
	b.WriteString(g.listBlock(st, w, gStop, "Stop", g.stop, g.stopCursor))
	b.WriteString(g.focusLine(st, gOOM, g.mark(gOOM)+"OOM score: "+g.oom.View()) + "\n")
	save, cancel := "[ Save ]", "[ Cancel ]"
	if g.focus == gSave {
		save = st.Selected.Render(save)
	}
	if g.focus == gCancel {
		cancel = st.Selected.Render(cancel)
	}
	b.WriteString("  " + save + "  " + cancel + "\n")
	b.WriteString(st.Muted.Render(trunc("↑/↓ or k/j move • TAB save row • ENTER edit • INSERT add • DEL remove", max(w-4, 20))) + "\n")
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
