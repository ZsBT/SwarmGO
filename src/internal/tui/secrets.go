package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/compose"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

// storeLoadedMsg carries refreshed secrets and configs.
type storeLoadedMsg struct {
	secrets []dockerx.ObjectInfo
	configs []dockerx.ObjectInfo
	err     error
}

// storeOpMsg reports the result of a secrets/configs change.
type storeOpMsg struct {
	what string
	err  error
}

const (
	secSecrets = iota
	secConfigs
	secFieldCount
)

// SecretsModel is the Secrets and Configs window.
type SecretsModel struct {
	docker    *dockerx.Client
	theme     theme.Theme
	st        theme.Styles
	table     Table
	secrets   []dockerx.ObjectInfo
	configs   []dockerx.ObjectInfo
	loading   bool
	err       error
	focus     int
	stacksDir string

	addModal     *ObjectAddModal
	valueInput   *InputModal
	editingName  string
	editingID    string
	confirmModal *OptionModal
}

// NewSecretsModel creates the Secrets and Configs window.
func NewSecretsModel(th theme.Theme) *SecretsModel {
	m := &SecretsModel{}
	m.SetTheme(th)
	m.table = Table{
		Columns:       []Column{{"NAME", 0}, {"UPDATED", 0}},
		Height:        10,
		HeaderStyle:   m.st.Accent,
		SelectedStyle: m.st.Selected,
	}
	m.refreshRows()
	return m
}

// SetDocker attaches the docker client (nil when unreachable).
func (m *SecretsModel) SetDocker(d *dockerx.Client) {
	m.docker = d
}

// SetTheme applies a new theme, keeping state.
func (m *SecretsModel) SetTheme(th theme.Theme) {
	m.theme = th
	m.st = th.Styles()
	m.table.HeaderStyle = m.st.Accent
	m.table.SelectedStyle = m.st.Selected
	m.refreshRows()
}

// FocusCount returns the number of focusable fields (the two lists).
func (m *SecretsModel) FocusCount() int {
	return secFieldCount
}

// SetFocus selects the secrets or configs list.
func (m *SecretsModel) SetFocus(i int) tea.Cmd {
	if i < 0 {
		i = 0
	}
	if i >= secFieldCount {
		i = secFieldCount - 1
	}
	m.focus = i
	m.refreshRows()
	return nil
}

// SetStacksDir sets the compose file directory for write-back.
func (m *SecretsModel) SetStacksDir(dir string) {
	m.stacksDir = dir
}

// SetSize adapts the table height to the content area.
func (m *SecretsModel) SetSize(h int) {
	m.table.Height = max(h-4, 3)
	m.table.Clamp()
}

// ModalOpen reports whether a modal captures keys.
func (m *SecretsModel) ModalOpen() bool {
	return m.addModal != nil || m.valueInput != nil || m.confirmModal != nil
}

func (m *SecretsModel) isSecret() bool {
	return m.focus == secSecrets
}

func (m *SecretsModel) kind() string {
	if m.isSecret() {
		return "secret"
	}
	return "config"
}

func (m *SecretsModel) kindPlural() string {
	if m.isSecret() {
		return "secrets"
	}
	return "configs"
}

func (m *SecretsModel) current() []dockerx.ObjectInfo {
	if m.isSecret() {
		return m.secrets
	}
	return m.configs
}

// Load fetches secrets and configs.
func (m *SecretsModel) Load() tea.Cmd {
	if m.docker == nil {
		return func() tea.Msg { return storeLoadedMsg{err: errNoDocker} }
	}
	m.loading = true
	m.err = nil
	return func() tea.Msg {
		secrets, err := m.docker.ListSecrets()
		if err != nil {
			return storeLoadedMsg{err: err}
		}
		configs, err := m.docker.ListConfigs()
		if err != nil {
			return storeLoadedMsg{err: err}
		}
		return storeLoadedMsg{secrets: secrets, configs: configs}
	}
}

func (m *SecretsModel) refreshRows() {
	rows := make([]Row, 0)
	for _, o := range m.current() {
		rows = append(rows, Row{Cells: []string{o.Name, o.Updated}, Style: m.st.Base})
	}
	m.table.SetRows(rows)
}

func (m *SecretsModel) selected() (dockerx.ObjectInfo, bool) {
	list := m.current()
	if m.table.Cursor < 0 || m.table.Cursor >= len(list) {
		return dockerx.ObjectInfo{}, false
	}
	return list[m.table.Cursor], true
}

// Update handles messages for the Secrets and Configs window.
func (m *SecretsModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case storeLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			m.secrets, m.configs = nil, nil
		} else {
			m.err = nil
			m.secrets, m.configs = msg.secrets, msg.configs
		}
		m.refreshRows()
		return nil
	case storeOpMsg:
		if msg.err != nil {
			return emitStatus(msg.what + ": " + msg.err.Error())
		}
		return tea.Batch(m.Load(), emitStatus(msg.what+" ✓"))
	}

	if m.addModal != nil {
		name, value, cmd, done, cancelled := m.addModal.Handle(msg)
		if !done {
			return cmd
		}
		secret := m.addModal.secret
		m.addModal = nil
		if !cancelled {
			return m.doAdd(secret, name, value)
		}
		return cmd
	}
	if m.valueInput != nil {
		val, cmd, done, cancelled := m.valueInput.Handle(msg)
		if !done {
			return cmd
		}
		name, id, secret := m.editingName, m.editingID, m.isSecret()
		m.valueInput = nil
		m.editingName, m.editingID = "", ""
		if !cancelled {
			return m.doVersionedEdit(secret, name, id, val)
		}
		return cmd
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	key := strings.ToLower(keyMsg.String())
	if m.confirmModal != nil {
		idx, done := m.confirmModal.Handle(key)
		if done {
			m.confirmModal = nil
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
	case "insert":
		return m.openAdd()
	case "delete":
		return m.openDelete()
	case "enter":
		return m.openEdit()
	}
	return nil
}

func (m *SecretsModel) openAdd() tea.Cmd {
	if m.docker == nil {
		return emitStatus("cannot add: " + errNoDocker.Error())
	}
	m.addModal = NewObjectAddModal(m.kind())
	return m.addModal.Focus()
}

func (m *SecretsModel) openDelete() tea.Cmd {
	o, ok := m.selected()
	if !ok {
		return emitStatus("nothing selected")
	}
	if m.docker == nil {
		return emitStatus("cannot delete: " + errNoDocker.Error())
	}
	m.confirmModal = &OptionModal{
		Title:   fmt.Sprintf("Delete %s %s?", m.kind(), o.Name),
		Options: []string{"Cancel", "Delete"},
	}
	return nil
}

func (m *SecretsModel) openEdit() tea.Cmd {
	o, ok := m.selected()
	if !ok {
		return emitStatus("nothing selected")
	}
	if m.docker == nil {
		return emitStatus("cannot edit: " + errNoDocker.Error())
	}
	m.editingName, m.editingID = o.Name, o.ID
	echo := textinput.EchoNormal
	if m.isSecret() {
		echo = textinput.EchoPassword
	}
	m.valueInput = NewInputModal("New value for "+o.Name+" (creates a versioned copy)",
		"value or @path", "ENTER apply • ESC cancel", echo)
	return m.valueInput.Focus()
}

func (m *SecretsModel) doAdd(secret bool, name, value string) tea.Cmd {
	name = strings.TrimSpace(name)
	if name == "" {
		return emitStatus("name is required")
	}
	if m.docker == nil {
		return nil
	}
	kind := "config"
	if secret {
		kind = "secret"
	}
	return func() tea.Msg {
		data, err := resolveValue(value)
		if err != nil {
			return storeOpMsg{what: "add " + kind, err: err}
		}
		if secret {
			_, err = m.docker.CreateSecret(name, data)
		} else {
			_, err = m.docker.CreateConfig(name, data)
		}
		if err != nil {
			return storeOpMsg{what: "add " + kind, err: err}
		}
		return storeOpMsg{what: kind + " " + name + " created"}
	}
}

func (m *SecretsModel) doDelete() tea.Cmd {
	o, ok := m.selected()
	if !ok || m.docker == nil {
		return nil
	}
	secret, kind := m.isSecret(), m.kind()
	return func() tea.Msg {
		var err error
		if secret {
			err = m.docker.RemoveSecret(o.ID)
		} else {
			err = m.docker.RemoveConfig(o.ID)
		}
		if err != nil {
			return storeOpMsg{what: "delete", err: err}
		}
		return storeOpMsg{what: kind + " " + o.Name + " deleted"}
	}
}

// doVersionedEdit creates name_vN with the new value, retargets affected
// services, updates compose files and removes the old object when unused.
func (m *SecretsModel) doVersionedEdit(secret bool, oldName, oldID, value string) tea.Cmd {
	if m.docker == nil {
		return nil
	}
	kind, kindPlural := "config", "configs"
	if secret {
		kind, kindPlural = "secret", "secrets"
	}
	var names []string
	for _, o := range m.current() {
		names = append(names, o.Name)
	}
	newName := dockerx.NextVersionedName(names, oldName)
	stacksDir := m.stacksDir
	return func() tea.Msg {
		data, err := resolveValue(value)
		if err != nil {
			return storeOpMsg{what: "edit " + kind, err: err}
		}
		var newID string
		if secret {
			newID, err = m.docker.CreateSecret(newName, data)
		} else {
			newID, err = m.docker.CreateConfig(newName, data)
		}
		if err != nil {
			return storeOpMsg{what: "edit " + kind, err: err}
		}
		var affected []swarm.Service
		if secret {
			affected, err = m.docker.ServicesUsingSecret(oldName)
		} else {
			affected, err = m.docker.ServicesUsingConfig(oldName)
		}
		if err != nil {
			return storeOpMsg{what: "edit " + kind, err: err}
		}
		var stacked, direct []swarm.Service
		for _, svc := range affected {
			if stack, ok := svc.Spec.Labels[dockerx.StackNamespaceLabel]; ok && stack != "" && stacksDir != "" {
				stacked = append(stacked, svc)
			} else {
				direct = append(direct, svc)
			}
		}
		stacks := map[string]bool{}
		for _, svc := range stacked {
			stack := svc.Spec.Labels[dockerx.StackNamespaceLabel]
			short := strings.TrimPrefix(svc.Spec.Name, stack+"_")
			if note := renameComposeRef(stacksDir, kindPlural, stack, short, oldName, newName); note != "" {
				return storeOpMsg{what: "edit " + kind + " (" + note + ")"}
			}
			stacks[stack] = true
		}
		var summaries []string
		for stack := range stacks {
			res, warns, err := m.docker.DeployStack(stacksDir, stack, nil)
			if err != nil {
				return storeOpMsg{what: "edit " + kind + " (deploy " + stack + " failed: " + err.Error() + ")"}
			}
			summaries = append(summaries, stack+deploySuffix(res, warns))
		}
		sort.Strings(summaries)
		for _, svc := range direct {
			if secret {
				err = m.docker.RetargetSecret(svc.ID, oldName, newName, newID)
			} else {
				err = m.docker.RetargetConfig(svc.ID, oldName, newName, newID)
			}
			if err != nil {
				return storeOpMsg{what: "retarget " + svc.Spec.Name, err: err}
			}
		}
		removed := ""
		var stillUsed []swarm.Service
		if secret {
			stillUsed, err = m.docker.ServicesUsingSecret(oldName)
		} else {
			stillUsed, err = m.docker.ServicesUsingConfig(oldName)
		}
		if err == nil && len(stillUsed) == 0 {
			if secret {
				err = m.docker.RemoveSecret(oldID)
			} else {
				err = m.docker.RemoveConfig(oldID)
			}
			if err == nil {
				removed = ", old removed"
			}
		}
		msg := fmt.Sprintf("%s → %s, %d services%s", oldName, newName, len(affected), removed)
		if len(summaries) > 0 {
			msg += " (" + strings.Join(summaries, "; ") + ")"
		}
		return storeOpMsg{what: msg}
	}
}

func renameComposeRef(dir, kindPlural, stack, short, oldName, newName string) string {
	path, err := compose.FindStackFile(dir, stack)
	if err != nil {
		return err.Error()
	}
	f, err := compose.Load(path)
	if err != nil {
		return err.Error()
	}
	if kindPlural == "secrets" {
		refs, err := f.GetSecrets(short)
		if err != nil {
			return err.Error()
		}
		for i := range refs {
			if refs[i].Name == oldName {
				refs[i].Name = newName
				if refs[i].Target == "" || refs[i].Target == oldName {
					refs[i].Target = ""
				}
			}
		}
		if err := f.SetSecrets(short, refs); err != nil {
			return err.Error()
		}
	} else {
		refs, err := f.GetConfigs(short)
		if err != nil {
			return err.Error()
		}
		for i := range refs {
			if refs[i].Name == oldName {
				refs[i].Name = newName
				if refs[i].Target == "" || refs[i].Target == oldName {
					refs[i].Target = ""
				}
			}
		}
		if err := f.SetConfigs(short, refs); err != nil {
			return err.Error()
		}
	}
	f.EnsureTopEntry(kindPlural, newName)
	f.PruneTopEntryIfUnused(kindPlural, oldName)
	if err := f.Save(); err != nil {
		return err.Error()
	}
	return ""
}

// resolveValue returns raw bytes, reading @path from a file.
func resolveValue(value string) ([]byte, error) {
	if strings.HasPrefix(value, "@") && len(value) > 1 {
		return os.ReadFile(value[1:])
	}
	return []byte(value), nil
}

// View renders the Secrets and Configs window in a w*h area.
func (m *SecretsModel) View(w, h int) string {
	if m.addModal != nil {
		return m.addModal.View(m.st, w, h)
	}
	if m.valueInput != nil {
		return m.valueInput.View(m.st, w, h)
	}
	if m.confirmModal != nil {
		return m.confirmModal.View(m.st, w, h)
	}
	if m.loading {
		return "\n  " + m.st.Muted.Render("loading…")
	}
	if m.err != nil {
		return "\n  " + m.st.Error.Render(m.err.Error())
	}
	var out string
	if len(m.current()) == 0 {
		out += "\n  " + m.st.Muted.Render("no "+m.kindPlural()+" found") + "\n"
	} else {
		out += m.table.View()
	}
	return out + "\n\n" + m.st.Muted.Render("INS add • DEL remove • ENTER edit (versioned) • TAB switch")
}

// ObjectAddModal creates one secret or config: name plus value or @path.
type ObjectAddModal struct {
	secret bool
	inputs [2]textinput.Model
	focus  int // 0 name, 1 value, 2 save, 3 cancel
}

// NewObjectAddModal creates the add dialog for a secret or config kind.
func NewObjectAddModal(kind string) *ObjectAddModal {
	m := &ObjectAddModal{secret: kind == "secret"}
	mk := func(placeholder string, echo textinput.EchoMode) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = placeholder
		ti.EchoMode = echo
		ti.CharLimit = 512
		ti.Width = 40
		return ti
	}
	echo := textinput.EchoNormal
	if m.secret {
		echo = textinput.EchoPassword
	}
	m.inputs[0] = mk("name", textinput.EchoNormal)
	m.inputs[1] = mk("value or @path/to/file", echo)
	return m
}

func (m *ObjectAddModal) setFocus(i int) tea.Cmd {
	m.focus = (i + 4) % 4
	for j := range m.inputs {
		m.inputs[j].Blur()
	}
	if m.focus < 2 {
		return m.inputs[m.focus].Focus()
	}
	return nil
}

// Focus activates the first field.
func (m *ObjectAddModal) Focus() tea.Cmd {
	return m.setFocus(0)
}

// Handle routes a message to the modal.
func (m *ObjectAddModal) Handle(msg tea.Msg) (string, string, tea.Cmd, bool, bool) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch strings.ToLower(key.String()) {
		case "tab", "down":
			return "", "", m.setFocus(m.focus + 1), false, false
		case "shift+tab", "up":
			return "", "", m.setFocus(m.focus - 1), false, false
		case "enter":
			switch m.focus {
			case 2:
				return strings.TrimSpace(m.inputs[0].Value()), m.inputs[1].Value(), nil, true, false
			case 3:
				return "", "", nil, true, true
			default:
				return "", "", m.setFocus(m.focus + 1), false, false
			}
		case "esc":
			return "", "", nil, true, true
		}
	}
	if m.focus < 2 {
		updated, cmd := m.inputs[m.focus].Update(msg)
		m.inputs[m.focus] = updated
		return "", "", cmd, false, false
	}
	return "", "", nil, false, false
}

// View renders the modal centered in a w*h area.
func (m ObjectAddModal) View(st theme.Styles, w, h int) string {
	title := "Add config"
	if m.secret {
		title = "Add secret"
	}
	var b strings.Builder
	b.WriteString(st.Accent.Render(title) + "\n\n")
	labels := []string{"Name", "Value"}
	for i, l := range labels {
		mark := "  "
		if m.focus == i {
			mark = "▸ "
		}
		b.WriteString(mark + l + ":\n    " + m.inputs[i].View() + "\n")
	}
	b.WriteString("\n")
	save, cancel := "[ Save ]", "[ Cancel ]"
	if m.focus == 2 {
		save = st.Selected.Render(save)
	}
	if m.focus == 3 {
		cancel = st.Selected.Render(cancel)
	}
	b.WriteString("  " + save + "  " + cancel + "\n\n")
	b.WriteString(st.Muted.Render("@path reads the value from a file • TAB move • ESC cancel"))
	return centerBox(st, b.String(), w, h)
}
