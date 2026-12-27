package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

// networksLoadedMsg carries a refreshed overlay network list.
type networksLoadedMsg struct {
	networks []dockerx.NetworkInfo
	err      error
}

// networksOpMsg reports the result of a network change.
type networksOpMsg struct {
	what string
	err  error
}

// NetworksModel is the Networks window: overlay networks and their services.
type NetworksModel struct {
	docker *dockerx.Client
	theme  theme.Theme
	st     theme.Styles
	table  Table

	networks []dockerx.NetworkInfo
	loading  bool
	err      error

	modal   *OptionModal
	confirm *OptionModal
	input   *InputModal
}

// NewNetworksModel creates the Networks window.
func NewNetworksModel(th theme.Theme) *NetworksModel {
	m := &NetworksModel{}
	m.SetTheme(th)
	m.table = Table{
		Columns: []Column{
			{"NAME", 0}, {"STACK", 0}, {"DRIVER", 0},
			{"ATTACHABLE", 0}, {"SUBNET", 0},
		},
		Height:        10,
		HeaderStyle:   m.st.Accent,
		SelectedStyle: m.st.Selected,
	}
	m.refreshRows()
	return m
}

// SetDocker attaches the docker client (nil when unreachable).
func (m *NetworksModel) SetDocker(d *dockerx.Client) {
	m.docker = d
}

// SetTheme applies a new theme, keeping state.
func (m *NetworksModel) SetTheme(th theme.Theme) {
	m.theme = th
	m.st = th.Styles()
	m.table.HeaderStyle = m.st.Accent
	m.table.SelectedStyle = m.st.Selected
	m.refreshRows()
}

// FocusCount returns the number of focusable fields (the table).
func (m *NetworksModel) FocusCount() int {
	return 1
}

// ModalOpen reports whether a modal captures keys.
func (m *NetworksModel) ModalOpen() bool {
	return m.modal != nil || m.confirm != nil || m.input != nil
}

// SetSize adapts the table height to the content area.
func (m *NetworksModel) SetSize(h int) {
	m.table.Height = max(h-6, 3)
	m.table.Clamp()
}

// Load fetches the overlay network list.
func (m *NetworksModel) Load() tea.Cmd {
	if m.docker == nil {
		return func() tea.Msg { return networksLoadedMsg{err: errNoDocker} }
	}
	m.loading = true
	m.err = nil
	return func() tea.Msg {
		networks, err := m.docker.ListOverlayNetworks()
		return networksLoadedMsg{networks: networks, err: err}
	}
}

func (m *NetworksModel) refreshRows() {
	rows := make([]Row, 0, len(m.networks))
	for _, n := range m.networks {
		rows = append(rows, Row{
			Cells: []string{
				n.Name, n.Stack, n.Driver,
				dockerx.FormatAttachable(n.Attachable), n.Subnet,
			},
			Style: m.st.Base,
		})
	}
	m.table.SetRows(rows)
}

// Update handles messages for the Networks window.
func (m *NetworksModel) Update(msg tea.Msg) tea.Cmd {
	if op, ok := msg.(networksOpMsg); ok {
		if op.err != nil {
			return emitStatus(op.what + ": " + op.err.Error())
		}
		return tea.Batch(m.Load(), emitStatus(op.what+" ✓"))
	}
	if loaded, ok := msg.(networksLoadedMsg); ok {
		m.loading = false
		if loaded.err != nil {
			m.err = loaded.err
			m.networks = nil
		} else {
			m.err = nil
			m.networks = loaded.networks
		}
		m.refreshRows()
		return nil
	}
	if m.input != nil {
		val, cmd, done, cancelled := m.input.Handle(msg)
		if !done {
			return cmd
		}
		m.input = nil
		if !cancelled {
			return m.addNetwork(val)
		}
		return cmd
	}
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	key := strings.ToLower(keyMsg.String())
	if m.modal != nil {
		if _, done := m.modal.Handle(key); done {
			m.modal = nil
		}
		return nil
	}
	if m.confirm != nil {
		idx, done := m.confirm.Handle(key)
		if done {
			m.confirm = nil
			if idx == 1 {
				return m.doDelete()
			}
		}
		return nil
	}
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
		return m.openServicesModal()
	case "insert":
		return m.openAdd()
	case "delete":
		return m.openDelete()
	}
	return nil
}

func (m *NetworksModel) openAdd() tea.Cmd {
	if m.docker == nil {
		return emitStatus("cannot add network: " + errNoDocker.Error())
	}
	m.input = NewInputModal("Add overlay network", "network name", "ENTER create • ESC cancel", 0)
	return m.input.Focus()
}

func (m *NetworksModel) addNetwork(val string) tea.Cmd {
	name := strings.TrimSpace(val)
	if name == "" {
		return emitStatus("name is required")
	}
	if m.docker == nil {
		return nil
	}
	return func() tea.Msg {
		err := m.docker.CreateNetwork(name)
		return networksOpMsg{what: "network " + name + " created", err: err}
	}
}

func (m *NetworksModel) openServicesModal() tea.Cmd {
	if m.table.Cursor < 0 || m.table.Cursor >= len(m.networks) {
		return emitStatus("no network selected")
	}
	n := m.networks[m.table.Cursor]
	if len(n.Services) == 0 {
		return emitStatus("no attached services")
	}
	m.modal = &OptionModal{Title: "Attached to " + n.Name, Options: n.Services}
	return nil
}

func (m *NetworksModel) openDelete() tea.Cmd {
	if m.table.Cursor < 0 || m.table.Cursor >= len(m.networks) {
		return emitStatus("no network selected")
	}
	if m.docker == nil {
		return emitStatus("cannot delete: " + errNoDocker.Error())
	}
	m.confirm = &OptionModal{
		Title:   "Delete network " + m.networks[m.table.Cursor].Name + "?",
		Options: []string{"Cancel", "Delete"},
	}
	return nil
}

func (m *NetworksModel) doDelete() tea.Cmd {
	if m.table.Cursor < 0 || m.table.Cursor >= len(m.networks) || m.docker == nil {
		return nil
	}
	n := m.networks[m.table.Cursor]
	return func() tea.Msg {
		if err := m.docker.RemoveNetwork(n.ID); err != nil {
			return networksOpMsg{what: "delete", err: err}
		}
		return networksOpMsg{what: "network " + n.Name + " deleted"}
	}
}

// View renders the Networks window in a w*h area.
func (m *NetworksModel) View(w, h int) string {
	if m.input != nil {
		return m.input.View(m.st, w, h)
	}
	if m.confirm != nil {
		return m.confirm.View(m.st, w, h)
	}
	if m.modal != nil {
		return m.modal.View(m.st, w, h)
	}
	if m.loading {
		return "\n  " + m.st.Muted.Render("loading networks…")
	}
	if m.err != nil {
		return "\n  " + m.st.Error.Render("networks: "+m.err.Error())
	}
	if len(m.networks) == 0 {
		return "\n  " + m.st.Muted.Render("no overlay networks found")
	}
	return m.st.Accent.Render("Networks") + "\n\n" + m.table.View() + "\n\n" +
		m.st.Muted.Render("ENTER attached services • INS add • DEL remove")
}
