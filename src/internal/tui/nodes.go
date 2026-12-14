package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

// nodesLoadedMsg carries a refreshed node list.
type nodesLoadedMsg struct {
	nodes []dockerx.NodeInfo
	err   error
}

// nodeOpMsg reports the result of a node change.
type nodeOpMsg struct {
	what string
	err  error
}

// availOptions are the selectable node availabilities.
var availOptions = []string{"active", "pause", "drain"}

// NodesModel is the Nodes window: a node table with availability and labels.
type NodesModel struct {
	docker *dockerx.Client
	theme  theme.Theme
	st     theme.Styles
	table  Table

	nodes   []dockerx.NodeInfo
	loading bool
	err     error

	availModal *OptionModal
	labelModal *OptionModal
	labelInput *InputModal
}

// NewNodesModel creates the Nodes window.
func NewNodesModel(th theme.Theme) *NodesModel {
	m := &NodesModel{}
	m.SetTheme(th)
	m.table = Table{
		Columns: []Column{
			{"HOSTNAME", 0}, {"STATUS", 0}, {"AVAILABILITY", 0},
			{"MANAGER", 0}, {"ENGINE", 0}, {"LABELS", 0},
		},
		Height:        10,
		HeaderStyle:   m.st.Accent,
		SelectedStyle: m.st.Selected,
	}
	m.refreshRows()
	return m
}

// SetDocker attaches the docker client (nil when unreachable).
func (m *NodesModel) SetDocker(d *dockerx.Client) {
	m.docker = d
}

// SetTheme applies a new theme, keeping state.
func (m *NodesModel) SetTheme(th theme.Theme) {
	m.theme = th
	m.st = th.Styles()
	m.table.HeaderStyle = m.st.Accent
	m.table.SelectedStyle = m.st.Selected
	m.refreshRows()
}

// FocusCount returns the number of focusable fields (the table).
func (m *NodesModel) FocusCount() int {
	return 1
}

// ModalOpen reports whether a modal captures keys.
func (m *NodesModel) ModalOpen() bool {
	return m.availModal != nil || m.labelModal != nil || m.labelInput != nil
}

// SetSize adapts the table height to the content area.
func (m *NodesModel) SetSize(h int) {
	m.table.Height = max(h-6, 3)
	m.table.Clamp()
}

// Load fetches the node list.
func (m *NodesModel) Load() tea.Cmd {
	if m.docker == nil {
		return func() tea.Msg { return nodesLoadedMsg{err: errNoDocker} }
	}
	m.loading = true
	m.err = nil
	return func() tea.Msg {
		nodes, err := m.docker.ListNodes()
		return nodesLoadedMsg{nodes: nodes, err: err}
	}
}

func (m *NodesModel) refreshRows() {
	rows := make([]Row, 0, len(m.nodes))
	for _, n := range m.nodes {
		rows = append(rows, Row{
			Cells: []string{
				n.Hostname, n.State, n.Availability,
				n.Manager, n.Engine, dockerx.FormatLabels(n.Labels),
			},
			Style: lipgloss.NewStyle().Foreground(nodeColor(n)),
		})
	}
	m.table.SetRows(rows)
}

func nodeColor(n dockerx.NodeInfo) lipgloss.Color {
	switch dockerx.ClassifyNode(n.State, n.Availability) {
	case dockerx.KindPaused:
		return theme.StatusPaused
	case dockerx.KindDrain:
		return theme.StatusDrain
	case dockerx.KindDown:
		return theme.StatusDown
	default:
		return theme.StatusAvailable
	}
}

// selectedNode returns the node under the cursor.
func (m *NodesModel) selectedNode() (dockerx.NodeInfo, bool) {
	if m.table.Cursor < 0 || m.table.Cursor >= len(m.nodes) {
		return dockerx.NodeInfo{}, false
	}
	return m.nodes[m.table.Cursor], true
}

// Update handles messages for the Nodes window.
func (m *NodesModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case nodesLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			m.nodes = nil
		} else {
			m.err = nil
			m.nodes = msg.nodes
		}
		m.refreshRows()
		return nil
	case nodeOpMsg:
		if msg.err != nil {
			return emitStatus(msg.what + ": " + msg.err.Error())
		}
		return tea.Batch(m.Load(), emitStatus(msg.what+" ✓"))
	}

	if m.labelInput != nil {
		val, cmd, done, cancelled := m.labelInput.Handle(msg)
		if !done {
			return cmd
		}
		m.labelInput = nil
		if !cancelled {
			return m.addLabel(val)
		}
		return cmd
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	key := strings.ToLower(keyMsg.String())

	if m.availModal != nil {
		idx, done := m.availModal.Handle(key)
		if done {
			m.availModal = nil
			if idx >= 0 {
				return m.setAvailability(availOptions[idx])
			}
		}
		return nil
	}
	if m.labelModal != nil {
		idx, done := m.labelModal.Handle(key)
		if done {
			m.labelModal = nil
			if idx >= 0 {
				return m.removeLabel(idx)
			}
		}
		return nil
	}
	if r, isAlt := AltRune(keyMsg); isAlt {
		return m.handleNodeAlt(r)
	}
	return m.handleKey(key)
}

// handleNodeAlt runs a promote/demote shortcut on the selected node.
func (m *NodesModel) handleNodeAlt(r rune) tea.Cmd {
	n, ok := m.selectedNode()
	if !ok {
		return emitStatus("no node selected")
	}
	switch r {
	case 'm':
		if n.Manager != "-" {
			return emitStatus(n.Hostname + " is already a manager")
		}
		if m.docker == nil {
			return emitStatus("cannot promote: " + errNoDocker.Error())
		}
		return m.setRole(n, swarm.NodeRole("manager"), "promoted to manager")
	case 'w':
		if n.Manager == "-" {
			return emitStatus(n.Hostname + " is already a worker")
		}
		if m.docker == nil {
			return emitStatus("cannot demote: " + errNoDocker.Error())
		}
		return m.setRole(n, swarm.NodeRole("worker"), "demoted to worker")
	}
	return nil
}

func (m *NodesModel) setRole(n dockerx.NodeInfo, role swarm.NodeRole, what string) tea.Cmd {
	return func() tea.Msg {
		err := m.docker.SetRole(n.ID, role)
		return nodeOpMsg{what: n.Hostname + " " + what, err: err}
	}
}

func (m *NodesModel) handleKey(key string) tea.Cmd {
	switch key {
	case "up", "k", "h":
		m.table.Move(-1)
	case "down", "j", "l":
		m.table.Move(1)
	case "pgup":
		m.table.Page(-1)
	case "pgdown":
		m.table.Page(1)
	case "home":
		m.table.Top()
	case "end":
		m.table.Bottom()
	case "enter":
		return m.openAvailModal()
	case "insert":
		return m.openLabelInput()
	case "delete":
		return m.openLabelModal()
	}
	return nil
}

func (m *NodesModel) openAvailModal() tea.Cmd {
	n, ok := m.selectedNode()
	if !ok {
		return emitStatus("no node selected")
	}
	if m.docker == nil {
		return emitStatus("cannot change availability: " + errNoDocker.Error())
	}
	modal := &OptionModal{Title: "Availability of " + n.Hostname, Options: availOptions}
	for i, o := range availOptions {
		if o == n.Availability {
			modal.Cursor = i
		}
	}
	m.availModal = modal
	return nil
}

func (m *NodesModel) setAvailability(avail string) tea.Cmd {
	n, ok := m.selectedNode()
	if !ok || m.docker == nil {
		return nil
	}
	var target swarm.NodeAvailability
	switch avail {
	case "pause":
		target = swarm.NodeAvailabilityPause
	case "drain":
		target = swarm.NodeAvailabilityDrain
	default:
		target = swarm.NodeAvailabilityActive
	}
	return func() tea.Msg {
		err := m.docker.SetAvailability(n.ID, target)
		return nodeOpMsg{what: "availability set to " + avail, err: err}
	}
}

func (m *NodesModel) openLabelInput() tea.Cmd {
	n, ok := m.selectedNode()
	if !ok {
		return emitStatus("no node selected")
	}
	if m.docker == nil {
		return emitStatus("cannot add label: " + errNoDocker.Error())
	}
	m.labelInput = NewInputModal("Add label to "+n.Hostname, "key=value",
		"ENTER apply • ESC cancel", 0)
	return m.labelInput.Focus()
}

func (m *NodesModel) addLabel(val string) tea.Cmd {
	n, ok := m.selectedNode()
	if !ok || m.docker == nil {
		return nil
	}
	key, value, err := dockerx.ParseLabelKV(val)
	if err != nil {
		return emitStatus("label: " + err.Error())
	}
	return func() tea.Msg {
		err := m.docker.SetLabel(n.ID, key, value)
		return nodeOpMsg{what: "label " + key + " set", err: err}
	}
}

func (m *NodesModel) openLabelModal() tea.Cmd {
	n, ok := m.selectedNode()
	if !ok {
		return emitStatus("no node selected")
	}
	if m.docker == nil {
		return emitStatus("cannot remove label: " + errNoDocker.Error())
	}
	keys := dockerx.SortedLabelKeys(n.Labels)
	if len(keys) == 0 {
		return emitStatus("node has no labels")
	}
	options := make([]string, 0, len(keys))
	for _, k := range keys {
		options = append(options, k+"="+n.Labels[k])
	}
	m.labelModal = &OptionModal{Title: "Remove label from " + n.Hostname, Options: options}
	return nil
}

func (m *NodesModel) removeLabel(idx int) tea.Cmd {
	n, ok := m.selectedNode()
	if !ok || m.docker == nil {
		return nil
	}
	keys := dockerx.SortedLabelKeys(n.Labels)
	if idx < 0 || idx >= len(keys) {
		return nil
	}
	key := keys[idx]
	return func() tea.Msg {
		err := m.docker.RemoveLabel(n.ID, key)
		return nodeOpMsg{what: "label " + key + " removed", err: err}
	}
}

// View renders the Nodes window in a w*h area.
func (m *NodesModel) View(w, h int) string {
	if m.availModal != nil {
		return m.availModal.View(m.st, w, h)
	}
	if m.labelModal != nil {
		return m.labelModal.View(m.st, w, h)
	}
	if m.labelInput != nil {
		return m.labelInput.View(m.st, w, h)
	}
	if m.loading {
		return "\n  " + m.st.Muted.Render("loading nodes…")
	}
	if m.err != nil {
		return "\n  " + m.st.Error.Render("nodes: "+m.err.Error())
	}
	if len(m.nodes) == 0 {
		return "\n  " + m.st.Muted.Render("no nodes found")
	}
	return m.st.Accent.Render("Nodes") + "\n\n" + m.table.View() + "\n\n" +
		m.st.Muted.Render("ENTER availability • INS/DEL labels • Alt+M promote • Alt+W demote")
}
