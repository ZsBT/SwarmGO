package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/settings"
	"swarmgo/internal/theme"
)

// settingsLoadedMsg carries the raw settings JSON from the swarm config.
type settingsLoadedMsg struct {
	raw []byte
	err error
}

// settingsSavedMsg reports the result of a settings save.
type settingsSavedMsg struct {
	saved settings.Settings
	err   error
}

// Settings form fields in TAB order.
const (
	fStacksDir = iota
	fTheme
	fRefresh
	fRegistries
	fSave
	fReload
	fCount
)

// RegistryModal edits one repository entry: server, username, password.
type RegistryModal struct {
	Title  string
	inputs [3]textinput.Model
	focus  int // 0..2 inputs, 3 save, 4 cancel
}

// NewRegistryModal creates the repository editor, prefilled when editing.
func NewRegistryModal(existing settings.RegistryAuth) *RegistryModal {
	mk := func(placeholder string, echo textinput.EchoMode) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = placeholder
		ti.EchoMode = echo
		ti.CharLimit = 256
		ti.Width = 40
		return ti
	}
	m := &RegistryModal{Title: "Repository"}
	m.inputs[0] = mk("server, e.g. registry.example.com", textinput.EchoNormal)
	m.inputs[1] = mk("username", textinput.EchoNormal)
	m.inputs[2] = mk("password", textinput.EchoPassword)
	m.inputs[0].SetValue(existing.Server)
	m.inputs[1].SetValue(existing.Username)
	m.inputs[2].SetValue(existing.Password)
	return m
}

// setFocus moves the modal focus, returning the blink command.
func (m *RegistryModal) setFocus(i int) tea.Cmd {
	m.focus = (i + 5) % 5
	for j := range m.inputs {
		m.inputs[j].Blur()
	}
	if m.focus < 3 {
		return m.inputs[m.focus].Focus()
	}
	return nil
}

// Focus activates the first field.
func (m *RegistryModal) Focus() tea.Cmd {
	return m.setFocus(0)
}

// Handle routes a message to the modal.
// It returns the entered values plus done/cancelled flags.
func (m *RegistryModal) Handle(msg tea.Msg) (settings.RegistryAuth, tea.Cmd, bool, bool) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch strings.ToLower(key.String()) {
		case "tab", "down":
			return settings.RegistryAuth{}, m.setFocus(m.focus + 1), false, false
		case "shift+tab", "up":
			return settings.RegistryAuth{}, m.setFocus(m.focus - 1), false, false
		case "enter":
			switch m.focus {
			case 3:
				return m.values(), nil, true, false
			case 4:
				return settings.RegistryAuth{}, nil, true, true
			default:
				return settings.RegistryAuth{}, m.setFocus(m.focus + 1), false, false
			}
		case "esc":
			return settings.RegistryAuth{}, nil, true, true
		}
	}
	if m.focus < 3 {
		updated, cmd := m.inputs[m.focus].Update(msg)
		m.inputs[m.focus] = updated
		return settings.RegistryAuth{}, cmd, false, false
	}
	return settings.RegistryAuth{}, nil, false, false
}

func (m *RegistryModal) values() settings.RegistryAuth {
	return settings.RegistryAuth{
		Server:   strings.TrimSpace(m.inputs[0].Value()),
		Username: strings.TrimSpace(m.inputs[1].Value()),
		Password: m.inputs[2].Value(),
	}
}

// View renders the modal centered in a w*h area.
func (m RegistryModal) View(st theme.Styles, w, h int) string {
	var b strings.Builder
	b.WriteString(st.Accent.Render(m.Title) + "\n\n")
	labels := []string{"Server", "Username", "Password"}
	for i, l := range labels {
		mark := "  "
		if m.focus == i {
			mark = "▸ "
		}
		b.WriteString(mark + l + ":\n    " + m.inputs[i].View() + "\n")
	}
	b.WriteString("\n")
	save, cancel := "[ Save ]", "[ Cancel ]"
	if m.focus == 3 {
		save = st.Selected.Render(save)
	}
	if m.focus == 4 {
		cancel = st.Selected.Render(cancel)
	}
	b.WriteString("  " + save + "  " + cancel + "\n\n")
	b.WriteString(st.Muted.Render("TAB move • ENTER confirm • ESC cancel"))
	return centerBox(st, b.String(), w, h)
}

// SettingsModel is the Settings window: stacks dir, theme, repositories.
type SettingsModel struct {
	docker    *dockerx.Client
	theme     theme.Theme
	st        theme.Styles
	working   settings.Settings
	stacks    textinput.Model
	refresh   textinput.Model
	focus     int
	regCursor int

	themeModal *OptionModal
	regModal   *RegistryModal
	editingIdx int // registry index being edited, -1 for a new one
}

// NewSettingsModel creates the Settings window with default settings.
func NewSettingsModel(th theme.Theme) *SettingsModel {
	m := &SettingsModel{theme: th, st: th.Styles(), working: settings.Default()}
	m.stacks = textinput.New()
	m.stacks.SetValue(m.working.StacksDir)
	m.stacks.CharLimit = 512
	m.stacks.Width = 50
	m.refresh = textinput.New()
	m.refresh.SetValue(strconv.Itoa(m.working.RefreshSecs))
	m.refresh.CharLimit = 4
	m.refresh.Width = 6
	return m
}

// SetDocker attaches the docker client (nil when unreachable).
func (m *SettingsModel) SetDocker(d *dockerx.Client) {
	m.docker = d
}

// SetTheme applies a new theme, keeping the edited state.
func (m *SettingsModel) SetTheme(th theme.Theme) {
	m.theme = th
	m.st = th.Styles()
}

// SetWorking replaces the edited settings (used for the startup prefill).
func (m *SettingsModel) SetWorking(s settings.Settings) {
	m.working = s
	m.stacks.SetValue(s.StacksDir)
	m.refresh.SetValue(strconv.Itoa(s.RefreshSecs))
	m.regCursor = 0
}

// FocusCount returns the number of focusable fields.
func (m *SettingsModel) FocusCount() int {
	return fCount
}

// SetFocus moves the form focus, returning the blink command.
func (m *SettingsModel) SetFocus(i int) tea.Cmd {
	if i < 0 {
		i = 0
	}
	if i >= fCount {
		i = fCount - 1
	}
	m.focus = i
	m.stacks.Blur()
	m.refresh.Blur()
	if m.focus == fStacksDir {
		return m.stacks.Focus()
	}
	if m.focus == fRefresh {
		return m.refresh.Focus()
	}
	return nil
}

// ModalOpen reports whether a modal captures keys.
func (m *SettingsModel) ModalOpen() bool {
	return m.themeModal != nil || m.regModal != nil
}

// Load fetches the settings from the swarm config.
func (m *SettingsModel) Load() tea.Cmd {
	if m.docker == nil {
		return func() tea.Msg { return settingsLoadedMsg{err: errNoDocker} }
	}
	return func() tea.Msg {
		raw, err := m.docker.LoadSettings()
		return settingsLoadedMsg{raw: raw, err: err}
	}
}

// Update handles messages for the Settings window.
func (m *SettingsModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case settingsLoadedMsg:
		return m.applyLoaded(msg)
	case settingsSavedMsg:
		if msg.err != nil {
			return emitStatus("save failed: " + msg.err.Error())
		}
		return tea.Batch(
			emitStatus("settings saved ✓"),
			func() tea.Msg { return settingsAppliedMsg{settings: msg.saved} },
		)
	}

	if m.regModal != nil {
		auth, cmd, done, cancelled := m.regModal.Handle(msg)
		if !done {
			return cmd
		}
		m.regModal = nil
		if cancelled {
			return cmd
		}
		if auth.Server == "" {
			return emitStatus("repository server is required")
		}
		if m.editingIdx >= 0 && m.editingIdx < len(m.working.Registries) {
			m.working.Registries[m.editingIdx] = auth
		} else {
			m.working.Registries = append(m.working.Registries, auth)
		}
		return emitStatus("repository set (ENTER on Save to persist)")
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		if m.focus == fStacksDir {
			updated, cmd := m.stacks.Update(msg)
			m.stacks = updated
			m.working.StacksDir = m.stacks.Value()
			return cmd
		}
		if m.focus == fRefresh {
			updated, cmd := m.refresh.Update(msg)
			m.refresh = updated
			return cmd
		}
		return nil
	}
	key := strings.ToLower(keyMsg.String())

	if m.themeModal != nil {
		idx, done := m.themeModal.Handle(key)
		if done {
			m.themeModal = nil
			if idx >= 0 {
				return m.setThemeByName(theme.Names()[idx])
			}
		}
		return nil
	}
	return m.handleKey(keyMsg, key)
}

func (m *SettingsModel) applyLoaded(msg settingsLoadedMsg) tea.Cmd {
	switch {
	case msg.err == nil:
		s, err := settings.Unmarshal(msg.raw)
		if err != nil {
			return emitStatus("settings corrupt, using defaults: " + err.Error())
		}
		m.working = s
		m.stacks.SetValue(s.StacksDir)
		return tea.Batch(
			emitStatus("settings loaded"),
			func() tea.Msg { return themeChangedMsg{theme: s.Theme} },
			func() tea.Msg { return settingsAppliedMsg{settings: s} },
		)
	case msg.err == errNoDocker:
		return emitStatus("docker unreachable — editing defaults (save disabled)")
	case msg.err == dockerx.ErrNoSettings:
		return emitStatus("no saved settings yet, using defaults")
	default:
		return emitStatus("settings load failed: " + msg.err.Error())
	}
}

func (m *SettingsModel) handleKey(msg tea.KeyMsg, key string) tea.Cmd {
	switch m.focus {
	case fStacksDir:
		if key == "enter" {
			return nil
		}
		updated, cmd := m.stacks.Update(msg)
		m.stacks = updated
		m.working.StacksDir = m.stacks.Value()
		return cmd
	case fRefresh:
		if key == "enter" {
			return nil
		}
		updated, cmd := m.refresh.Update(msg)
		m.refresh = updated
		return cmd
	case fTheme:
		switch key {
		case "left", "h":
			return m.cycleTheme(-1)
		case "right", "l":
			return m.cycleTheme(1)
		case "enter":
			m.themeModal = &OptionModal{Title: "Color theme", Options: theme.Names()}
			for i, n := range theme.Names() {
				if n == m.working.Theme {
					m.themeModal.Cursor = i
				}
			}
		}
	case fRegistries:
		switch key {
		case "up", "k", "h":
			m.moveRegCursor(-1)
		case "down", "j", "l":
			m.moveRegCursor(1)
		case "home":
			m.regCursor = 0
		case "end":
			m.regCursor = len(m.working.Registries) - 1
		case "insert":
			return m.openRegModal(-1)
		case "delete":
			return m.removeRegistry()
		case "enter":
			if len(m.working.Registries) == 0 {
				return m.openRegModal(-1)
			}
			return m.openRegModal(m.regCursor)
		}
	case fSave:
		if key == "enter" {
			return m.save()
		}
	case fReload:
		if key == "enter" {
			return m.Load()
		}
	}
	return nil
}

func (m *SettingsModel) moveRegCursor(d int) {
	m.regCursor += d
	if m.regCursor < 0 {
		m.regCursor = 0
	}
	if m.regCursor > len(m.working.Registries)-1 {
		m.regCursor = len(m.working.Registries) - 1
	}
	if len(m.working.Registries) == 0 {
		m.regCursor = 0
	}
}

func (m *SettingsModel) cycleTheme(d int) tea.Cmd {
	names := theme.Names()
	idx := 0
	for i, n := range names {
		if n == m.working.Theme {
			idx = i
		}
	}
	return m.setThemeByName(names[(idx+d+len(names))%len(names)])
}

func (m *SettingsModel) setThemeByName(name string) tea.Cmd {
	m.working.Theme = name
	return func() tea.Msg { return themeChangedMsg{theme: name} }
}

func (m *SettingsModel) openRegModal(idx int) tea.Cmd {
	var existing settings.RegistryAuth
	if idx >= 0 && idx < len(m.working.Registries) {
		existing = m.working.Registries[idx]
	}
	m.editingIdx = idx
	m.regModal = NewRegistryModal(existing)
	return m.regModal.Focus()
}

func (m *SettingsModel) removeRegistry() tea.Cmd {
	if len(m.working.Registries) == 0 {
		return emitStatus("no repositories to remove")
	}
	m.working.Registries = append(
		m.working.Registries[:m.regCursor],
		m.working.Registries[m.regCursor+1:]...,
	)
	m.moveRegCursor(0)
	return emitStatus("repository removed (ENTER on Save to persist)")
}

func (m *SettingsModel) save() tea.Cmd {
	n, err := strconv.Atoi(strings.TrimSpace(m.refresh.Value()))
	if err != nil || n < 0 || n > settings.MaxRefreshSecs {
		return emitStatus("refresh must be 0-3600 seconds")
	}
	m.working.RefreshSecs = n
	if err := m.working.Validate(); err != nil {
		return emitStatus("cannot save: " + err.Error())
	}
	if m.docker == nil {
		return emitStatus("cannot save: " + errNoDocker.Error())
	}
	data, err := m.working.Marshal()
	if err != nil {
		return emitStatus("cannot save: " + err.Error())
	}
	saved := m.working
	return func() tea.Msg {
		return settingsSavedMsg{saved: saved, err: m.docker.SaveSettings(data)}
	}
}

// View renders the Settings window in a w*h area.
func (m *SettingsModel) View(w, h int) string {
	if m.themeModal != nil {
		return m.themeModal.View(m.st, w, h)
	}
	if m.regModal != nil {
		return m.regModal.View(m.st, w, h)
	}
	var b strings.Builder
	b.WriteString(m.st.Accent.Render("Settings") + "\n\n")
	b.WriteString(m.fieldMark(fStacksDir) + "Stacks directory:\n")
	b.WriteString("    " + m.stacks.View() + "\n\n")
	themeLine := m.fieldMark(fTheme) + "Theme: " + m.st.Accent.Render(m.working.Theme)
	if m.focus == fTheme {
		themeLine = m.st.Selected.Render(themeLine)
	}
	b.WriteString(themeLine + "\n")
	b.WriteString(m.st.Muted.Render("      ←/→ change • ENTER list") + "\n\n")
	b.WriteString(m.fieldMark(fRefresh) + "Refresh every:\n")
	b.WriteString("    " + m.refresh.View() + " seconds (0 disables)\n\n")
	b.WriteString(m.fieldMark(fRegistries) + "Repositories:\n")
	if len(m.working.Registries) == 0 {
		b.WriteString("    " + m.st.Muted.Render("- none -") + "\n")
	}
	for i, r := range m.working.Registries {
		line := "    " + r.Server + "  (" + r.Username + ")"
		if m.focus == fRegistries && i == m.regCursor {
			line = "  ▸ " + r.Server + "  (" + r.Username + ")"
			line = m.st.Selected.Render(line)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(m.st.Muted.Render("      INS add • DEL remove • ENTER edit") + "\n\n")
	save, reload := "[ Save ]", "[ Reload ]"
	if m.focus == fSave {
		save = m.st.Selected.Render(save)
	}
	if m.focus == fReload {
		reload = m.st.Selected.Render(reload)
	}
	b.WriteString("  " + save + "  " + reload + "\n")
	return b.String()
}

func (m *SettingsModel) fieldMark(f int) string {
	if m.focus == f {
		return "▸ "
	}
	return "  "
}
