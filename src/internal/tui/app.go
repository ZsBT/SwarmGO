package tui

import (
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/settings"
	"swarmgo/internal/theme"
)

// errNoDocker is used when no docker connection is available.
var errNoDocker = errors.New("docker is unreachable")

// StatusMsg shows a transient message in the message line.
type StatusMsg struct {
	Text string
}

func emitStatus(s string) tea.Cmd {
	return func() tea.Msg { return StatusMsg{Text: s} }
}

// themeChangedMsg applies a new theme app-wide.
type themeChangedMsg struct {
	theme string
}

// refreshTickMsg triggers a table refresh of the active window.
type refreshTickMsg struct {
	gen int
}

// tickCmd arms one refresh tick for the configured interval, or nil when
// refresh is disabled. The generation drops ticks armed before a change.
func (m *Model) tickCmd() tea.Cmd {
	if m.refreshSecs <= 0 {
		return nil
	}
	gen, secs := m.tickGen, m.refreshSecs
	return tea.Tick(time.Duration(secs)*time.Second, func(time.Time) tea.Msg {
		return refreshTickMsg{gen: gen}
	})
}

// settingsAppliedMsg carries freshly loaded or saved settings.
type settingsAppliedMsg struct {
	settings settings.Settings
}

// centerBox renders s boxed and centered in a w*h area.
func centerBox(st theme.Styles, s string, w, h int) string {
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, st.Box.Render(s))
}

// Model is the root application model: menu, active window, message, status.
type Model struct {
	docker   *dockerx.Client
	settings settings.Settings
	theme    theme.Theme
	st       theme.Styles

	active         string
	menuCursor     int
	focus          int // 0 = menu, 1..n = content fields
	width          int
	height         int
	message        string
	ready          bool
	settingsLoaded bool

	nodes       *NodesModel
	networks    *NetworksModel
	services    *ServicesModel
	stacks      *StacksModel
	secrets     *SecretsModel
	settingsWin *SettingsModel

	pendingFilter string

	refreshSecs int
	tickGen     int
}

// New creates the root model. initial carries the settings read at startup
// (defaults when none were saved); loaded reports they came from the store.
// dockerErr (when docker is nil) is shown once.
func New(d *dockerx.Client, dockerErr error, initial settings.Settings, loaded bool) Model {
	th := theme.Get(initial.Theme)
	m := Model{
		docker:         d,
		settings:       initial,
		theme:          th,
		st:             th.Styles(),
		active:         WinNodes,
		focus:          1,
		settingsLoaded: loaded,
		refreshSecs:    initial.RefreshSecs,
	}
	m.nodes = NewNodesModel(th)
	m.nodes.SetDocker(d)
	m.networks = NewNetworksModel(th)
	m.networks.SetDocker(d)
	m.services = NewServicesModel(th)
	m.services.SetDocker(d)
	m.stacks = NewStacksModel(th)
	m.stacks.SetDocker(d)
	m.secrets = NewSecretsModel(th)
	m.secrets.SetDocker(d)
	m.settingsWin = NewSettingsModel(th)
	m.settingsWin.SetDocker(d)
	m.settingsWin.SetWorking(initial)
	m.propagateSettings()
	switch {
	case loaded:
		m.message = "settings loaded"
	case dockerErr != nil:
		m.message = "docker unreachable (" + dockerErr.Error() + ")"
	}
	return m
}

// Init loads the nodes list and, unless startup already did, the settings.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.nodes.Load()}
	if !m.settingsLoaded {
		cmds = append(cmds, m.settingsWin.Load())
	}
	if tick := m.tickCmd(); tick != nil {
		cmds = append(cmds, tick)
	}
	return tea.Batch(cmds...)
}

// focusCount returns the number of focus groups: menu + content fields.
func (m *Model) focusCount() int {
	return 1 + m.contentFocusCount()
}

func (m *Model) contentFocusCount() int {
	switch m.active {
	case WinNodes:
		return m.nodes.FocusCount()
	case WinNetworks:
		return m.networks.FocusCount()
	case WinServices:
		return m.services.FocusCount()
	case WinStacks:
		return m.stacks.FocusCount()
	case WinSecrets, WinConfigs:
		return m.secrets.FocusCount()
	case WinSettings:
		return m.settingsWin.FocusCount()
	default:
		return 0
	}
}

// syncFocus pushes the group focus into the active window.
func (m *Model) syncFocus() tea.Cmd {
	if m.focus < 1 {
		return nil
	}
	switch m.active {
	case WinSettings:
		return m.settingsWin.SetFocus(m.focus - 1)
	case WinServices:
		return m.services.SetFocus(m.focus - 1)
	case WinSecrets, WinConfigs:
		if m.focus == 2 {
			m.active, m.menuCursor = WinConfigs, MenuIndex(WinConfigs)
		} else {
			m.active, m.menuCursor = WinSecrets, MenuIndex(WinSecrets)
		}
		return m.secrets.SetFocus(m.focus - 1)
	}
	return nil
}

// modalOpen reports whether the active window captures TAB in a modal.
func (m *Model) modalOpen() bool {
	switch m.active {
	case WinNodes:
		return m.nodes.ModalOpen()
	case WinNetworks:
		return m.networks.ModalOpen()
	case WinServices:
		return m.services.ModalOpen()
	case WinStacks:
		return m.stacks.ModalOpen()
	case WinSecrets, WinConfigs:
		return m.secrets.ModalOpen()
	case WinSettings:
		return m.settingsWin.ModalOpen()
	default:
		return false
	}
}

// propagateSettings pushes settings into the windows that consume them.
func (m *Model) propagateSettings() {
	m.services.SetStacksDir(m.settings.StacksDir)
	m.services.SetRegistries(m.settings.Registries)
	m.stacks.SetStacksDir(m.settings.StacksDir)
	m.stacks.SetRegistries(m.settings.Registries)
	m.secrets.SetStacksDir(m.settings.StacksDir)
}

// switchTo activates a window.
func (m *Model) switchTo(win string) tea.Cmd {
	m.active = win
	m.menuCursor = MenuIndex(win)
	if m.contentFocusCount() > 0 {
		m.focus = 1
	} else {
		m.focus = 0
	}
	switch win {
	case WinNodes:
		return tea.Batch(m.nodes.Load(), m.syncFocus())
	case WinNetworks:
		return tea.Batch(m.networks.Load(), m.syncFocus())
	case WinServices:
		m.services.SetFilter(m.pendingFilter)
		m.pendingFilter = ""
		return tea.Batch(m.services.Load(), m.syncFocus())
	case WinStacks:
		return tea.Batch(m.stacks.Load(), m.syncFocus())
	case WinSecrets, WinConfigs:
		if win == WinConfigs {
			m.focus = 2
		}
		return tea.Batch(m.secrets.Load(), m.syncFocus())
	}
	return m.syncFocus()
}

// Update handles all application messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.nodes.SetSize(m.contentHeight())
		m.networks.SetSize(m.contentHeight())
		m.services.SetSize(m.contentHeight())
		m.stacks.SetSize(m.contentHeight())
		m.secrets.SetSize(m.contentHeight())
		m.ready = true
		return m, nil
	case StatusMsg:
		m.message = msg.Text
		return m, nil
	case refreshTickMsg:
		if msg.gen != m.tickGen {
			return m, nil
		}
		var cmds []tea.Cmd
		if tick := m.tickCmd(); tick != nil {
			cmds = append(cmds, tick)
		}
		if !m.modalOpen() {
			if cmd := m.refreshActive(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		if len(cmds) == 0 {
			return m, nil
		}
		return m, tea.Batch(cmds...)
	case themeChangedMsg:
		m.theme = theme.Get(msg.theme)
		m.st = m.theme.Styles()
		m.settings.Theme = msg.theme
		m.nodes.SetTheme(m.theme)
		m.networks.SetTheme(m.theme)
		m.services.SetTheme(m.theme)
		m.stacks.SetTheme(m.theme)
		m.secrets.SetTheme(m.theme)
		m.settingsWin.SetTheme(m.theme)
		return m, nil
	case nodesLoadedMsg, nodeOpMsg:
		return m, m.nodes.Update(msg)
	case networksLoadedMsg, networksOpMsg:
		return m, m.networks.Update(msg)
	case servicesLoadedMsg, serviceTasksMsg, serviceOpMsg, advancedLoadedMsg:
		return m, m.services.Update(msg)
	case stacksLoadedMsg, stackPlanMsg, stackDeployedMsg, stackRemovedMsg, editorDoneMsg, guidedLoadedMsg:
		return m, m.stacks.Update(msg)
	case storeLoadedMsg, storeOpMsg:
		return m, m.secrets.Update(msg)
	case settingsAppliedMsg:
		m.settings = msg.settings
		m.refreshSecs = msg.settings.RefreshSecs
		m.tickGen++
		m.propagateSettings()
		return m, m.tickCmd()
	case showServicesMsg:
		m.pendingFilter = msg.stack
		return m, m.switchTo(WinServices)
	case settingsLoadedMsg, settingsSavedMsg:
		return m, m.settingsWin.Update(msg)
	case tea.KeyMsg:
		return m.handleKey(msg)
	default:
		return m, m.updateContent(msg)
	}
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := strings.ToLower(msg.String())
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if r, ok := AltRune(msg); ok {
		if r == QuitKey {
			return m, tea.Quit
		}
		if win, found := MenuWindow(r); found {
			return m, m.switchTo(win)
		}
		// Unknown Alt combos go to the active window (e.g. stack actions).
		return m, m.updateContent(msg)
	}
	switch key {
	case "tab", "shift+tab":
		if m.modalOpen() {
			return m, m.updateContent(msg)
		}
		if key == "tab" {
			m.focus = (m.focus + 1) % m.focusCount()
		} else {
			m.focus = (m.focus - 1 + m.focusCount()) % m.focusCount()
		}
		return m, m.syncFocus()
	}
	if m.focus == 0 {
		return m.handleMenuKey(key)
	}
	return m, m.updateContent(msg)
}

func (m Model) handleMenuKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "left", "h":
		m.menuCursor = (m.menuCursor - 1 + len(Menu)) % len(Menu)
	case "right", "l":
		m.menuCursor = (m.menuCursor + 1) % len(Menu)
	case "enter":
		return m, m.switchTo(Menu[m.menuCursor].Win)
	case "down", "j":
		if m.contentFocusCount() > 0 {
			m.focus = 1
			return m, m.syncFocus()
		}
	}
	return m, nil
}

// refreshActive reloads the active window's table, if it has one.
func (m *Model) refreshActive() tea.Cmd {
	switch m.active {
	case WinNodes:
		return m.nodes.Load()
	case WinNetworks:
		return m.networks.Load()
	case WinServices:
		return m.services.Load()
	case WinStacks:
		return m.stacks.Load()
	case WinSecrets, WinConfigs:
		return m.secrets.Load()
	default:
		return nil
	}
}

func (m *Model) updateContent(msg tea.Msg) tea.Cmd {
	switch m.active {
	case WinNodes:
		return m.nodes.Update(msg)
	case WinNetworks:
		return m.networks.Update(msg)
	case WinServices:
		return m.services.Update(msg)
	case WinStacks:
		return m.stacks.Update(msg)
	case WinSecrets, WinConfigs:
		return m.secrets.Update(msg)
	case WinSettings:
		return m.settingsWin.Update(msg)
	default:
		return nil
	}
}

func (m Model) contentHeight() int {
	h := m.height - 4 // menu, blank, message, status
	if h < 5 {
		h = 5
	}
	return h
}

// View renders menu, content, message and status bar.
func (m Model) View() string {
	if !m.ready {
		return "starting…"
	}
	content := m.contentView()
	msg := m.st.Muted.Render(Fit(m.message, m.width))
	return m.menuView() + "\n\n" + content + "\n" + msg + "\n" + m.statusView()
}

func (m Model) contentView() string {
	w := m.width
	h := m.contentHeight()
	switch m.active {
	case WinNodes:
		return m.nodes.View(w, h)
	case WinNetworks:
		return m.networks.View(w, h)
	case WinServices:
		return m.services.View(w, h)
	case WinStacks:
		return m.stacks.View(w, h)
	case WinSecrets, WinConfigs:
		return m.secrets.View(w, h)
	case WinSettings:
		return m.settingsWin.View(w, h)
	default:
		return ""
	}
}

func (m Model) menuView() string {
	items := make([]string, 0, len(Menu))
	for i, item := range Menu {
		items = append(items, m.renderMenuLabel(item, i == m.menuCursor))
	}
	left := strings.Join(items[:len(items)-1], "  ")
	right := items[len(items)-1]
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + right
}

// renderMenuLabel renders one label, accenting the bracketed shortcut letter.
func (m Model) renderMenuLabel(item MenuItem, active bool) string {
	if active {
		return m.st.MenuActive.Render(" " + item.Label + " ")
	}
	return RenderBracketLabel(item.Label, m.st.Base, m.st.Accent)
}

func (m Model) statusView() string {
	var left string
	if m.docker != nil {
		left = lipgloss.NewStyle().Foreground(theme.StatusAvailable).Render("● docker") +
			m.st.Base.Render(" • "+m.active)
	} else {
		left = lipgloss.NewStyle().Foreground(theme.StatusDown).Render("○ no docker") +
			m.st.Base.Render(" • "+m.active)
	}
	right := m.st.Muted.Render("TAB group • Alt+letter switch • Alt+Q quit")
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}
