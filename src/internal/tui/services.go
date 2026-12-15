package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/compose"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/settings"
	"swarmgo/internal/theme"
)

// servicesLoadedMsg carries a refreshed service list.
type servicesLoadedMsg struct {
	services []dockerx.ServiceInfo
	err      error
}

// serviceTasksMsg carries the tasks of one service.
type serviceTasksMsg struct {
	svc   string
	tasks []dockerx.TaskInfo
	err   error
}

// serviceOpMsg reports the result of a service change.
type serviceOpMsg struct {
	what string
	err  error
}

// advancedLoadedMsg carries the ports and mounts of one service.
type advancedLoadedMsg struct {
	svc    string
	ports  []swarm.PortConfig
	mounts []mount.Mount
	err    error
}

// showServicesMsg switches to the Services window filtered to a stack.
type showServicesMsg struct {
	stack string
}

const (
	svcTable = iota
	svcActions
	svcFieldCount
)

// Row items in TAB order: image, replicas. The K/A/L/V/F actions run via
// Alt shortcuts only.
const (
	actImage = iota
	actReplicas
	actTasks
	actUpdate
	actDelete
	actAdvanced
	actFollow
	actCount
)

// actCellCount is the TAB-reachable row items (image, replicas).
const actCellCount = actReplicas + 1

// ServicesModel is the Services window.
type ServicesModel struct {
	docker       *dockerx.Client
	theme        theme.Theme
	st           theme.Styles
	table        Table
	services     []dockerx.ServiceInfo
	loading      bool
	err          error
	focus        int
	actionCursor int
	filter       string
	stacksDir    string
	registries   []settings.RegistryAuth

	imageInput    *InputModal
	tasksModal    *OptionModal
	confirmModal  *OptionModal
	advanced      *AdvancedModel
	logViewer     *LogViewer
	replicasInput *InputModal
	search        textinput.Model
	searchOpen    bool
	searchQuery   string
	visible       []dockerx.ServiceInfo
}

// NewServicesModel creates the Services window.
func NewServicesModel(th theme.Theme) *ServicesModel {
	m := &ServicesModel{}
	m.SetTheme(th)
	m.table = Table{
		Columns: []Column{
			{"NAME", 0}, {"IMAGE", 0}, {"SHA", 0},
			{"REPLICAS", 0}, {"NODES", 0},
		},
		Height:        10,
		HeaderStyle:   m.st.Accent,
		SelectedStyle: m.st.Selected,
	}
	m.table.CursorCellStyle = func(col int) (lipgloss.Style, bool) {
		if m.focus != svcActions {
			return lipgloss.Style{}, false
		}
		if col == 1 && m.actionCursor == actImage {
			return focusedCellStyle(m.theme), true
		}
		if col == 3 && m.actionCursor == actReplicas {
			return focusedCellStyle(m.theme), true
		}
		return lipgloss.Style{}, false
	}
	m.search = textinput.New()
	m.search.Placeholder = "filter…"
	m.search.CharLimit = 64
	m.search.Width = 24
	m.refreshRows()
	return m
}

// SetDocker attaches the docker client (nil when unreachable).
func (m *ServicesModel) SetDocker(d *dockerx.Client) {
	m.docker = d
}

// SetTheme applies a new theme, keeping state.
func (m *ServicesModel) SetTheme(th theme.Theme) {
	m.theme = th
	m.st = th.Styles()
	m.table.HeaderStyle = m.st.Accent
	m.table.SelectedStyle = m.st.Selected
	m.refreshRows()
}

// FocusCount returns the number of focusable fields (table + action bar).
func (m *ServicesModel) FocusCount() int {
	return svcFieldCount
}

// SetFocus moves the content focus.
func (m *ServicesModel) SetFocus(i int) tea.Cmd {
	if i < 0 {
		i = 0
	}
	if i >= svcFieldCount {
		i = svcFieldCount - 1
	}
	m.focus = i
	return nil
}

// SetFilter limits the list to one stack ("" clears).
func (m *ServicesModel) SetFilter(stack string) {
	m.filter = stack
}

// SetStacksDir sets the compose file directory for write-back.
func (m *ServicesModel) SetStacksDir(dir string) {
	m.stacksDir = dir
}

// SetRegistries sets the repository credentials for pulls.
func (m *ServicesModel) SetRegistries(regs []settings.RegistryAuth) {
	m.registries = regs
}

// SetSize adapts the table height to the content area.
func (m *ServicesModel) SetSize(h int) {
	m.table.Height = max(h-6, 3)
	m.table.Clamp()
}

// ModalOpen reports whether a modal or sub-mode captures keys.
func (m *ServicesModel) ModalOpen() bool {
	return m.advanced != nil || m.logViewer != nil || m.imageInput != nil || m.replicasInput != nil ||
		m.tasksModal != nil || m.confirmModal != nil || m.searchOpen
}

// Load fetches the service list.
func (m *ServicesModel) Load() tea.Cmd {
	if m.docker == nil {
		return func() tea.Msg { return servicesLoadedMsg{err: errNoDocker} }
	}
	m.loading = true
	m.err = nil
	return func() tea.Msg {
		services, err := m.docker.ListServices()
		return servicesLoadedMsg{services: services, err: err}
	}
}

func (m *ServicesModel) refreshRows() {
	m.visible = m.visible[:0]
	q := strings.ToLower(m.searchQuery)
	for _, s := range m.services {
		if q != "" &&
			!strings.Contains(strings.ToLower(s.Name), q) &&
			!strings.Contains(strings.ToLower(s.Image), q) &&
			!strings.Contains(strings.ToLower(s.Nodes), q) {
			continue
		}
		m.visible = append(m.visible, s)
	}
	rows := make([]Row, 0, len(m.visible))
	for _, s := range m.visible {
		replicas := fmt.Sprintf("%d/%d", s.Actual, s.Expected)
		if s.Global {
			replicas = "glob"
		}
		style := m.st.Base
		if s.Actual < 0 || uint64(s.Actual) != s.Expected {
			style = lipgloss.NewStyle().Foreground(theme.StatusDown)
		}
		rows = append(rows, Row{
			Cells: []string{
				s.Name, s.Image, s.Digest, replicas, s.Nodes,
			},
			Style: style,
		})
	}
	m.table.SetRows(rows)
}

func (m *ServicesModel) selected() (dockerx.ServiceInfo, bool) {
	if m.table.Cursor < 0 || m.table.Cursor >= len(m.visible) {
		return dockerx.ServiceInfo{}, false
	}
	return m.visible[m.table.Cursor], true
}

// openSearch shows the filter box next to the title.
func (m *ServicesModel) openSearch() tea.Cmd {
	m.searchOpen = true
	m.search.SetValue(m.searchQuery)
	return m.search.Focus()
}

// Update handles messages for the Services window.
func (m *ServicesModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case servicesLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			m.services = nil
		} else {
			m.err = nil
			if m.filter == "" {
				m.services = msg.services
			} else {
				m.services = nil
				for _, s := range msg.services {
					if s.Stack == m.filter {
						m.services = append(m.services, s)
					}
				}
			}
		}
		m.refreshRows()
		return nil
	case serviceTasksMsg:
		if msg.err != nil {
			return emitStatus("tasks: " + msg.err.Error())
		}
		if len(msg.tasks) == 0 {
			return emitStatus("no tasks for " + msg.svc)
		}
		options := make([]string, 0, len(msg.tasks))
		for _, t := range msg.tasks {
			line := t.Time + "  " + t.Node + "  " + t.State
			if t.Err != "" {
				line += "  " + t.Err
			}
			options = append(options, trunc(line, 110))
		}
		m.tasksModal = &OptionModal{Title: "Tasks of " + msg.svc, Options: options}
		return nil
	case serviceOpMsg:
		if msg.err != nil {
			return emitStatus(msg.what + ": " + msg.err.Error())
		}
		return tea.Batch(m.Load(), emitStatus(msg.what+" ✓"))
	case advancedLoadedMsg:
		if msg.err != nil {
			return emitStatus("advanced: " + msg.err.Error())
		}
		m.advanced = NewAdvancedModel(msg.svc, msg.ports, msg.mounts)
		return nil
	}

	if m.logViewer != nil {
		cmd := m.logViewer.Update(msg)
		if m.logViewer.Done {
			m.logViewer.Close()
			m.logViewer = nil
		}
		return cmd
	}
	if m.advanced != nil {
		cmd := m.advanced.Update(msg)
		if m.advanced.Done {
			adv := m.advanced
			m.advanced = nil
			if adv.Apply {
				return m.applyAdvanced(adv)
			}
		}
		return cmd
	}
	if m.imageInput != nil {
		val, cmd, done, cancelled := m.imageInput.Handle(msg)
		if !done {
			return cmd
		}
		m.imageInput = nil
		if !cancelled {
			return m.setImage(val)
		}
		return cmd
	}
	if m.replicasInput != nil {
		val, cmd, done, cancelled := m.replicasInput.Handle(msg)
		if !done {
			return cmd
		}
		m.replicasInput = nil
		if !cancelled {
			return m.setReplicas(val)
		}
		return cmd
	}
	if m.searchOpen {
		if key, isKey := msg.(tea.KeyMsg); isKey {
			switch strings.ToLower(key.String()) {
			case "esc":
				m.searchOpen = false
				m.searchQuery = ""
				m.search.SetValue("")
				m.search.Blur()
				m.refreshRows()
				return nil
			case "enter":
				m.searchOpen = false
				m.search.Blur()
				m.refreshRows()
				return nil
			}
		}
		updated, cmd := m.search.Update(msg)
		m.search = updated
		if utf8.RuneCountInString(m.search.Value()) >= 3 {
			m.searchQuery = m.search.Value()
		} else {
			m.searchQuery = ""
		}
		m.refreshRows()
		return cmd
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if r, isAlt := AltRune(keyMsg); isAlt {
		return m.handleServiceAlt(r)
	}
	key := strings.ToLower(keyMsg.String())

	if m.tasksModal != nil {
		if _, done := m.tasksModal.Handle(key); done {
			m.tasksModal = nil
		}
		return nil
	}
	if m.confirmModal != nil {
		idx, done := m.confirmModal.Handle(key)
		if done {
			m.confirmModal = nil
			if idx == 1 {
				return m.deleteService()
			}
		}
		return nil
	}
	if m.focus == svcActions {
		return m.handleActionKey(key)
	}
	return m.handleTableKey(key)
}

func (m *ServicesModel) handleTableKey(key string) tea.Cmd {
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
		return m.runAction(actTasks)
	case "/":
		return m.openSearch()
	case "+", "=":
		return m.scale(1)
	case "-":
		return m.scale(-1)
	}
	return nil
}

func (m *ServicesModel) handleActionKey(key string) tea.Cmd {
	switch key {
	case "left", "h":
		m.actionCursor = (m.actionCursor - 1 + actCellCount) % actCellCount
	case "right", "l":
		m.actionCursor = (m.actionCursor + 1) % actCellCount
	case "up", "k":
		m.table.Move(-1)
	case "down", "j":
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
		return m.runAction(m.actionCursor)
	case "/":
		return m.openSearch()
	}
	return nil
}

// handleServiceAlt runs an action shortcut on the selected service.
func (m *ServicesModel) handleServiceAlt(r rune) tea.Cmd {
	switch r {
	case 'k':
		return m.runAction(actTasks)
	case 'a':
		return m.runAction(actUpdate)
	case 'l':
		return m.runAction(actDelete)
	case 'v':
		return m.runAction(actAdvanced)
	case 'f':
		return m.runAction(actFollow)
	case 'i':
		return m.runAction(actImage)
	}
	return nil
}

func (m *ServicesModel) runAction(idx int) tea.Cmd {
	svc, ok := m.selected()
	if !ok {
		return emitStatus("no service selected")
	}
	if m.docker == nil {
		return emitStatus("docker is unreachable")
	}
	switch idx {
	case actImage:
		return m.openImageInput()
	case actReplicas:
		return m.openReplicasInput()
	case actTasks: // Tasks
		return func() tea.Msg {
			tasks, err := m.docker.ServiceTasks(svc.ID)
			return serviceTasksMsg{svc: svc.Name, tasks: tasks, err: err}
		}
	case actUpdate: // Update
		return m.pinToLatest(svc)
	case actDelete: // Delete
		m.confirmModal = &OptionModal{
			Title: "Delete service " + svc.Name + "?", Options: []string{"Cancel", "Delete"},
		}
		return nil
	case actFollow:
		return m.openLogs()
	case actAdvanced: // Advanced
		return func() tea.Msg {
			full, err := m.docker.InspectService(svc.ID)
			if err != nil {
				return advancedLoadedMsg{err: err}
			}
			var ports []swarm.PortConfig
			if full.Spec.EndpointSpec != nil {
				ports = full.Spec.EndpointSpec.Ports
			}
			var mounts []mount.Mount
			if full.Spec.TaskTemplate.ContainerSpec != nil {
				mounts = full.Spec.TaskTemplate.ContainerSpec.Mounts
			}
			return advancedLoadedMsg{svc: svc.Name, ports: ports, mounts: mounts}
		}
	}
	return nil
}

func (m *ServicesModel) openLogs() tea.Cmd {
	svc, ok := m.selected()
	if !ok {
		return emitStatus("no service selected")
	}
	if m.docker == nil {
		return emitStatus("cannot follow logs: " + errNoDocker.Error())
	}
	v, cmd := NewLogViewer(m.docker, svc.Name, svc.ID)
	m.logViewer = v
	return cmd
}

func (m *ServicesModel) openImageInput() tea.Cmd {
	svc, ok := m.selected()
	if !ok {
		return emitStatus("no service selected")
	}
	if m.docker == nil {
		return emitStatus("cannot change image: " + errNoDocker.Error())
	}
	m.imageInput = NewInputModal("Image of "+svc.Name, "repository:tag",
		"ENTER apply • ESC cancel", 0)
	m.imageInput.SetValue(svc.Image)
	return m.imageInput.Focus()
}

func (m *ServicesModel) setImage(val string) tea.Cmd {
	svc, ok := m.selected()
	if !ok || m.docker == nil {
		return nil
	}
	image := strings.TrimSpace(val)
	if image == "" {
		return emitStatus("image is required")
	}
	auth := m.authFor(image)
	return m.applyChange(svc, "image updated", "image update",
		func(f *compose.File) error { return f.SetImage(svc.ShortName, image) },
		func() error { return m.docker.SetServiceImage(svc.ID, image, auth) })
}

func (m *ServicesModel) scale(d int) tea.Cmd {
	svc, ok := m.selected()
	if !ok {
		return emitStatus("no service selected")
	}
	if m.docker == nil {
		return emitStatus("cannot scale: " + errNoDocker.Error())
	}
	if !svc.Scalable {
		return emitStatus("global services cannot be scaled")
	}
	next := int(svc.Expected) + d
	if next < 0 {
		next = 0
	}
	return m.scaleTo(svc, next)
}

func (m *ServicesModel) scaleTo(svc dockerx.ServiceInfo, next int) tea.Cmd {
	return func() tea.Msg {
		// Direct scale plus file write-back, no stack deploy.
		if err := m.docker.ScaleService(svc.ID, uint64(next)); err != nil {
			return serviceOpMsg{what: "scale", err: err}
		}
		msg := fmt.Sprintf("scaled to %d", next)
		if _, note := m.writeBack(svc, func(f *compose.File) error {
			return f.SetReplicas(svc.ShortName, uint64(next))
		}); note != "" {
			msg += " (" + note + ")"
		}
		return serviceOpMsg{what: msg}
	}
}

func (m *ServicesModel) openReplicasInput() tea.Cmd {
	svc, ok := m.selected()
	if !ok {
		return emitStatus("no service selected")
	}
	if m.docker == nil {
		return emitStatus("cannot scale: " + errNoDocker.Error())
	}
	if !svc.Scalable {
		return emitStatus("global services cannot be scaled")
	}
	m.replicasInput = NewInputModal("Replicas of "+svc.Name, "count",
		"ENTER apply • ESC cancel", 0)
	m.replicasInput.SetValue(itoa(svc.Expected))
	return m.replicasInput.Focus()
}

func (m *ServicesModel) setReplicas(val string) tea.Cmd {
	svc, ok := m.selected()
	if !ok {
		return emitStatus("no service selected")
	}
	if !svc.Scalable {
		return emitStatus("global services cannot be scaled")
	}
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil || n < 0 {
		return emitStatus("expected a non-negative count")
	}
	if m.docker == nil {
		return emitStatus("cannot scale: " + errNoDocker.Error())
	}
	return m.scaleTo(svc, n)
}

func (m *ServicesModel) pinToLatest(svc dockerx.ServiceInfo) tea.Cmd {
	image := dockerx.DisplayImage(svc.FullImage)
	auth := m.authFor(svc.FullImage)
	return func() tea.Msg {
		digest, err := m.docker.LatestDigestCheck(image, auth)
		if err != nil {
			return serviceOpMsg{what: "update check", err: err}
		}
		if strings.HasSuffix(svc.FullImage, "@"+digest) {
			return serviceOpMsg{what: "already up to date (" + dockerx.ShortDigest(svc.FullImage) + ")"}
		}
		pinned := image + "@" + digest
		// Selected service only: direct update, no file write-back and no
		// stack deploy, so nothing else is touched.
		if err := m.docker.SetServiceImage(svc.ID, pinned, auth); err != nil {
			return serviceOpMsg{what: "update", err: err}
		}
		short := digest
		if len(short) > 15 {
			short = short[:15]
		}
		return serviceOpMsg{what: "pinned to " + short}
	}
}

func (m *ServicesModel) deleteService() tea.Cmd {
	svc, ok := m.selected()
	if !ok || m.docker == nil {
		return nil
	}
	return func() tea.Msg {
		if err := m.docker.RemoveService(svc.ID); err != nil {
			return serviceOpMsg{what: "delete", err: err}
		}
		return serviceOpMsg{what: "service deleted (compose kept)"}
	}
}

func (m *ServicesModel) applyAdvanced(adv *AdvancedModel) tea.Cmd {
	svc, ok := m.selected()
	if !ok || m.docker == nil {
		return nil
	}
	ports := append(append([]swarm.PortConfig{}, adv.ports...), adv.keptPorts...)
	mounts := append(append([]mount.Mount{}, adv.mounts...), adv.keptMounts...)
	managedPorts := append([]swarm.PortConfig{}, adv.ports...)
	managedMounts := append([]mount.Mount{}, adv.mounts...)
	return m.applyChange(svc, "ports and mounts updated", "advanced update",
		func(f *compose.File) error {
			if err := f.SetPorts(svc.ShortName, managedPorts); err != nil {
				return err
			}
			return f.SetMounts(svc.ShortName, managedMounts)
		},
		func() error { return m.docker.SetServicePortsMounts(svc.ID, ports, mounts) })
}

// authFor returns the encoded registry auth matching an image, or "".
func (m *ServicesModel) authFor(image string) string {
	auth, ok := dockerx.FindRegistryAuth(m.registries, image)
	if !ok {
		return ""
	}
	enc, err := dockerx.EncodeRegistryAuth(auth)
	if err != nil {
		return ""
	}
	return enc
}

// writeBack applies fn to the stack compose file. It reports whether the
// file was written, plus a note explaining why not.
func (m *ServicesModel) writeBack(svc dockerx.ServiceInfo, fn func(*compose.File) error) (bool, string) {
	if svc.Stack == "-" || svc.Stack == "" {
		return false, "no compose (not stacked)"
	}
	if m.stacksDir == "" {
		return false, "no compose (stacks dir unset)"
	}
	path, err := compose.FindStackFile(m.stacksDir, svc.Stack)
	if err != nil {
		return false, "compose not found"
	}
	f, err := compose.Load(path)
	if err != nil {
		return false, "compose: " + err.Error()
	}
	if err := fn(f); err != nil {
		return false, "compose: " + err.Error()
	}
	if err := f.Save(); err != nil {
		return false, "compose: " + err.Error()
	}
	return true, ""
}

// applyChange writes the file change and deploys the stack; without a
// compose file it runs the direct update instead.
func (m *ServicesModel) applyChange(svc dockerx.ServiceInfo, doneMsg, errWord string, write func(*compose.File) error, direct func() error) tea.Cmd {
	return func() tea.Msg {
		wrote, note := m.writeBack(svc, write)
		if !wrote {
			if err := direct(); err != nil {
				return serviceOpMsg{what: errWord, err: err}
			}
			if note != "" {
				doneMsg += " (" + note + ")"
			}
			return serviceOpMsg{what: doneMsg}
		}
		res, warns, err := m.deployStack(svc.Stack)
		if err != nil {
			return serviceOpMsg{what: doneMsg + " (deploy failed: " + err.Error() + ")"}
		}
		return serviceOpMsg{what: doneMsg + deploySuffix(res, warns)}
	}
}

// deployStack plans and applies a stack without pruning.
func (m *ServicesModel) deployStack(stack string) (dockerx.ApplyResult, []string, error) {
	auths := m.registries
	return m.docker.DeployStack(m.stacksDir, stack, func(image string) string {
		return dockerx.AuthForImage(auths, image)
	})
}

// deploySuffix formats a deploy result for status lines.
func deploySuffix(res dockerx.ApplyResult, warnings []string) string {
	s := fmt.Sprintf(" (deploy: %d created, %d updated, %d unchanged",
		len(res.Created), len(res.Updated), len(res.Skipped))
	if n := len(warnings) + len(res.Warnings); n > 0 {
		s += fmt.Sprintf(", %d warnings", n)
	}
	return s + ")"
}

// View renders the Services window in a w*h area.
func (m *ServicesModel) View(w, h int) string {
	if m.logViewer != nil {
		return m.logViewer.View(m.st, w, h)
	}
	if m.advanced != nil {
		return m.advanced.View(m.st)
	}
	if m.imageInput != nil {
		return m.imageInput.View(m.st, w, h)
	}
	if m.replicasInput != nil {
		return m.replicasInput.View(m.st, w, h)
	}
	if m.tasksModal != nil {
		return m.tasksModal.View(m.st, w, h)
	}
	if m.confirmModal != nil {
		return m.confirmModal.View(m.st, w, h)
	}
	if m.loading {
		return "\n  " + m.st.Muted.Render("loading services…")
	}
	if m.err != nil {
		return "\n  " + m.st.Error.Render("services: "+m.err.Error())
	}
	if len(m.services) == 0 {
		if m.filter != "" {
			return "\n  " + m.st.Muted.Render("no services in stack "+m.filter)
		}
		return "\n  " + m.st.Muted.Render("no services found")
	}
	title := "Services"
	if m.filter != "" {
		title += " (" + m.filter + ")"
	}
	head := m.st.Accent.Render(title)
	if m.searchOpen {
		head += "  " + m.search.View()
	} else if m.searchQuery != "" {
		head += "  " + m.st.Muted.Render("[filter: "+m.searchQuery+"]")
	}
	body := m.table.View()
	if len(m.visible) == 0 {
		body += m.st.Muted.Render("no matches for \""+m.searchQuery+"\"") + "\n"
	}
	return head + "\n\n" + body + "\n" +
		m.st.Muted.Render("ENTER tasks • Alt+I Image • Alt-K Tasks • Alt-A Update • Alt-L Delete • Alt-V Advanced • Alt-F Follow • / search")
}

// focusedCellStyle highlights the selected image/replicas cell.
func focusedCellStyle(th theme.Theme) lipgloss.Style {
	return lipgloss.NewStyle().Background(th.SelectedBG).Foreground(th.Accent).Bold(true).Underline(true)
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// AdvancedModel edits the ports and mounts of one service.
type AdvancedModel struct {
	svcName     string
	ports       []swarm.PortConfig
	keptPorts   []swarm.PortConfig
	mounts      []mount.Mount
	keptMounts  []mount.Mount
	focus       int
	portCursor  int
	mountCursor int
	input       *InputModal
	inputPort   bool
	editingIdx  int
	Done        bool
	Apply       bool
}

const (
	advPorts = iota
	advMounts
	advApply
	advCancel
	advFieldCount
)

// NewAdvancedModel creates the advanced editor, splitting managed entries.
func NewAdvancedModel(svc string, ports []swarm.PortConfig, mounts []mount.Mount) *AdvancedModel {
	a := &AdvancedModel{svcName: svc, editingIdx: -1}
	for _, p := range ports {
		if dockerx.ManagedPort(p) {
			a.ports = append(a.ports, p)
		} else {
			a.keptPorts = append(a.keptPorts, p)
		}
	}
	for _, m := range mounts {
		if dockerx.ManagedMount(m) {
			a.mounts = append(a.mounts, m)
		} else {
			a.keptMounts = append(a.keptMounts, m)
		}
	}
	return a
}

// Update handles messages for the advanced editor.
func (a *AdvancedModel) Update(msg tea.Msg) tea.Cmd {
	if a.input != nil {
		val, cmd, done, cancelled := a.input.Handle(msg)
		if !done {
			return cmd
		}
		a.input = nil
		if !cancelled {
			return a.applyInput(val)
		}
		return cmd
	}
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	switch strings.ToLower(keyMsg.String()) {
	case "tab":
		a.focus = (a.focus + 1) % advFieldCount
	case "shift+tab":
		a.focus = (a.focus - 1 + advFieldCount) % advFieldCount
	case "esc":
		a.Done = true
	case "enter":
		return a.handleEnter()
	case "insert":
		return a.handleInsert()
	case "delete":
		return a.handleDelete()
	case "up", "k", "h":
		a.moveCursor(-1)
	case "down", "j", "l":
		a.moveCursor(1)
	case "home":
		a.setCursor(0)
	case "end":
		a.setCursor(-1)
	}
	return nil
}

func (a *AdvancedModel) moveCursor(d int) {
	switch a.focus {
	case advPorts:
		a.portCursor += d
		a.portCursor = clampCursor(a.portCursor, len(a.ports))
	case advMounts:
		a.mountCursor += d
		a.mountCursor = clampCursor(a.mountCursor, len(a.mounts))
	}
}

func (a *AdvancedModel) setCursor(v int) {
	switch a.focus {
	case advPorts:
		if v < 0 {
			v = len(a.ports) - 1
		}
		a.portCursor = clampCursor(v, len(a.ports))
	case advMounts:
		if v < 0 {
			v = len(a.mounts) - 1
		}
		a.mountCursor = clampCursor(v, len(a.mounts))
	}
}

func clampCursor(v, n int) int {
	if n == 0 {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > n-1 {
		return n - 1
	}
	return v
}

func (a *AdvancedModel) handleEnter() tea.Cmd {
	switch a.focus {
	case advPorts:
		if len(a.ports) == 0 {
			return a.handleInsert()
		}
		a.inputPort = true
		a.editingIdx = a.portCursor
		a.input = NewInputModal("Edit port", "PUB:TGT[/proto][/mode]",
			"ENTER apply • ESC cancel", 0)
		a.input.SetValue(dockerx.FormatPortInput(a.ports[a.portCursor]))
		return a.input.Focus()
	case advMounts:
		if len(a.mounts) == 0 {
			return a.handleInsert()
		}
		a.inputPort = false
		a.editingIdx = a.mountCursor
		a.input = NewInputModal("Edit mount", "type:src:dst[:ro]",
			"ENTER apply • ESC cancel", 0)
		a.input.SetValue(dockerx.FormatMountInput(a.mounts[a.mountCursor]))
		return a.input.Focus()
	case advApply:
		a.Done = true
		a.Apply = true
	case advCancel:
		a.Done = true
	}
	return nil
}

func (a *AdvancedModel) handleInsert() tea.Cmd {
	switch a.focus {
	case advPorts:
		a.inputPort = true
		a.editingIdx = -1
		a.input = NewInputModal("Add port", "PUB:TGT[/proto][/mode]",
			"ENTER apply • ESC cancel", 0)
		return a.input.Focus()
	case advMounts:
		a.inputPort = false
		a.editingIdx = -1
		a.input = NewInputModal("Add mount", "type:src:dst[:ro]",
			"ENTER apply • ESC cancel", 0)
		return a.input.Focus()
	}
	return nil
}

func (a *AdvancedModel) handleDelete() tea.Cmd {
	switch a.focus {
	case advPorts:
		if len(a.ports) == 0 {
			return emitStatus("no ports to remove")
		}
		a.ports = append(a.ports[:a.portCursor], a.ports[a.portCursor+1:]...)
		a.portCursor = clampCursor(a.portCursor, len(a.ports))
	case advMounts:
		if len(a.mounts) == 0 {
			return emitStatus("no mounts to remove")
		}
		a.mounts = append(a.mounts[:a.mountCursor], a.mounts[a.mountCursor+1:]...)
		a.mountCursor = clampCursor(a.mountCursor, len(a.mounts))
	}
	return nil
}

func (a *AdvancedModel) applyInput(val string) tea.Cmd {
	if a.inputPort {
		p, err := dockerx.ParsePortInput(strings.TrimSpace(val))
		if err != nil {
			return emitStatus(err.Error())
		}
		if a.editingIdx >= 0 {
			a.ports[a.editingIdx] = p
		} else {
			a.ports = append(a.ports, p)
		}
		return nil
	}
	m, err := dockerx.ParseMountInput(strings.TrimSpace(val))
	if err != nil {
		return emitStatus(err.Error())
	}
	if a.editingIdx >= 0 {
		a.mounts[a.editingIdx] = m
	} else {
		a.mounts = append(a.mounts, m)
	}
	return nil
}

// View renders the advanced editor.
func (a *AdvancedModel) View(st theme.Styles) string {
	var b strings.Builder
	b.WriteString(st.Accent.Render("Advanced: "+a.svcName) + "\n\n")
	b.WriteString(a.mark(advPorts) + "Published ports:\n")
	if len(a.ports) == 0 && len(a.keptPorts) == 0 {
		b.WriteString("    " + st.Muted.Render("- none -") + "\n")
	}
	for i, p := range a.ports {
		line := "    " + dockerx.FormatPortInput(p)
		if a.focus == advPorts && i == a.portCursor {
			line = st.Selected.Render("  ▸ " + dockerx.FormatPortInput(p))
		}
		b.WriteString(line + "\n")
	}
	for _, p := range a.keptPorts {
		b.WriteString("    " + st.Muted.Render(dockerx.FormatPortInput(p)+"  (kept)") + "\n")
	}
	b.WriteString("\n" + a.mark(advMounts) + "Mounts:\n")
	if len(a.mounts) == 0 && len(a.keptMounts) == 0 {
		b.WriteString("    " + st.Muted.Render("- none -") + "\n")
	}
	for i, m := range a.mounts {
		line := "    " + dockerx.FormatMountInput(m)
		if a.focus == advMounts && i == a.mountCursor {
			line = st.Selected.Render("  ▸ " + dockerx.FormatMountInput(m))
		}
		b.WriteString(line + "\n")
	}
	for _, m := range a.keptMounts {
		b.WriteString("    " + st.Muted.Render(dockerx.FormatMountInput(m)+"  (kept)") + "\n")
	}
	b.WriteString("\n")
	apply, cancel := "[ Apply ]", "[ Cancel ]"
	if a.focus == advApply {
		apply = st.Selected.Render(apply)
	}
	if a.focus == advCancel {
		cancel = st.Selected.Render(cancel)
	}
	b.WriteString("  " + apply + "  " + cancel + "\n\n")
	if a.input != nil {
		return b.String() + "---\n" + a.input.View(st, 80, 12)
	}
	b.WriteString(st.Muted.Render("TAB section • INS/DEL/ENTER edit • ESC back"))
	return b.String()
}

func (a *AdvancedModel) mark(f int) string {
	if a.focus == f {
		return "▸ "
	}
	return "  "
}
