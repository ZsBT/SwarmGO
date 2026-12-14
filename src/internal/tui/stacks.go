package tui

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"swarmgo/internal/compose"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/settings"
	"swarmgo/internal/theme"
)

// stacksLoadedMsg carries a refreshed stack list.
type stacksLoadedMsg struct {
	stacks []dockerx.StackInfo
	err    error
}

// stackPlanMsg carries a deploy plan plus services to prune.
type stackPlanMsg struct {
	plan      *compose.Plan
	prune     []string
	unchanged []string
	err       error
}

// stackDeployedMsg reports a deploy result.
type stackDeployedMsg struct {
	result   dockerx.ApplyResult
	warnings []string
	err      error
}

// stackRemovedMsg reports a stack stop.
type stackRemovedMsg struct {
	names []string
	err   error
}

// editorDoneMsg reports the end of a manual edit session.
type editorDoneMsg struct {
	path string
	err  error
}

const (
	confirmNone = iota
	confirmDeploy
	confirmStop
)

// StacksModel is the Stack window.
type StacksModel struct {
	docker     *dockerx.Client
	theme      theme.Theme
	st         theme.Styles
	table      Table
	stacks     []dockerx.StackInfo
	loading    bool
	err        error
	stacksDir  string
	registries []settings.RegistryAuth

	picker    *OptionModal
	svcPicker *OptionModal
	confirm   *OptionModal
	info      *OptionModal
	guided    *GuidedModel

	confirmAction int
	pendingPlan   *compose.Plan
	pendingPrune  []string
	pendingStack  string
}

// NewStacksModel creates the Stack window.
func NewStacksModel(th theme.Theme) *StacksModel {
	m := &StacksModel{}
	m.SetTheme(th)
	m.table = Table{
		Columns: []Column{{"STACK", 0}, {"SERVICES", 0}, {"STATE", 0}},
		Height:  10, HeaderStyle: m.st.Accent, SelectedStyle: m.st.Selected,
	}
	m.refreshRows()
	return m
}

// SetDocker attaches the docker client (nil when unreachable).
func (m *StacksModel) SetDocker(d *dockerx.Client) {
	m.docker = d
}

// SetTheme applies a new theme, keeping state.
func (m *StacksModel) SetTheme(th theme.Theme) {
	m.theme = th
	m.st = th.Styles()
	m.table.HeaderStyle = m.st.Accent
	m.table.SelectedStyle = m.st.Selected
	m.refreshRows()
}

// FocusCount returns the number of focusable fields (the table).
func (m *StacksModel) FocusCount() int {
	return 1
}

// SetSize adapts the table height to the content area.
func (m *StacksModel) SetSize(h int) {
	m.table.Height = max(h-6, 3)
	m.table.Clamp()
}

// SetStacksDir sets the compose file directory.
func (m *StacksModel) SetStacksDir(dir string) {
	m.stacksDir = dir
}

// SetRegistries sets the repository credentials for pulls.
func (m *StacksModel) SetRegistries(regs []settings.RegistryAuth) {
	m.registries = regs
}

// ModalOpen reports whether a modal or sub-mode captures keys.
func (m *StacksModel) ModalOpen() bool {
	return m.picker != nil || m.svcPicker != nil || m.confirm != nil || m.info != nil || m.guided != nil
}

// Load fetches the stack list (files only when docker is unreachable).
func (m *StacksModel) Load() tea.Cmd {
	if m.docker == nil {
		dir := m.stacksDir
		return func() tea.Msg {
			files, err := compose.ListStackFiles(dir)
			if err != nil {
				return stacksLoadedMsg{err: err}
			}
			var stacks []dockerx.StackInfo
			for _, sf := range files {
				info := dockerx.StackInfo{Name: sf.Name, Path: sf.Path, Actual: -1}
				if f, err := compose.Load(sf.Path); err != nil {
					info.Expected = -1
					info.LoadErr = err
				} else {
					info.Expected = len(f.ServiceNames())
				}
				stacks = append(stacks, info)
			}
			return stacksLoadedMsg{stacks: stacks}
		}
	}
	m.loading = true
	m.err = nil
	return func() tea.Msg {
		stacks, err := m.docker.ListStacks(m.stacksDir)
		return stacksLoadedMsg{stacks: stacks, err: err}
	}
}

func (m *StacksModel) refreshRows() {
	rows := make([]Row, 0, len(m.stacks))
	for _, s := range m.stacks {
		services := fmt.Sprintf("%d/%d", s.Actual, s.Expected)
		if s.Actual < 0 {
			services = fmt.Sprintf("-/%d", s.Expected)
		}
		if s.Expected < 0 {
			services = "-"
		}
		state := dockerx.ClassifyStack(s)
		rows = append(rows, Row{
			Cells: []string{s.Name, services, dockerx.StackStateText(state)},
			Style: stackStyle(m.st, state),
		})
	}
	m.table.SetRows(rows)
}

func stackStyle(st theme.Styles, state dockerx.StackState) lipgloss.Style {
	switch state {
	case dockerx.StackOK:
		return lipgloss.NewStyle().Foreground(theme.StatusAvailable)
	case dockerx.StackPartial:
		return lipgloss.NewStyle().Foreground(theme.StatusPaused)
	case dockerx.StackUnknown:
		return st.Muted
	default:
		return lipgloss.NewStyle().Foreground(theme.StatusDown)
	}
}

func (m *StacksModel) selected() (dockerx.StackInfo, bool) {
	if m.table.Cursor < 0 || m.table.Cursor >= len(m.stacks) {
		return dockerx.StackInfo{}, false
	}
	return m.stacks[m.table.Cursor], true
}

// Update handles messages for the Stack window.
func (m *StacksModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case stacksLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			m.stacks = nil
		} else {
			m.err = nil
			m.stacks = msg.stacks
		}
		m.refreshRows()
		return nil
	case stackPlanMsg:
		return m.applyPlan(msg)
	case stackDeployedMsg:
		if msg.err != nil {
			return emitStatus("deploy: " + msg.err.Error())
		}
		all := append(append([]string{}, msg.warnings...), msg.result.Warnings...)
		status := fmt.Sprintf("deployed: %d created, %d updated, %d unchanged",
			len(msg.result.Created), len(msg.result.Updated), len(msg.result.Skipped))
		if len(all) > 0 {
			m.info = &OptionModal{Title: "Deploy warnings", Options: all}
		}
		return tea.Batch(m.Load(), emitStatus(status+" ✓"))
	case stackRemovedMsg:
		if msg.err != nil {
			return emitStatus("stop: " + msg.err.Error())
		}
		return tea.Batch(m.Load(), emitStatus(fmt.Sprintf("stopped, %d services removed ✓", len(msg.names))))
	case editorDoneMsg:
		return m.afterEdit(msg)
	case guidedLoadedMsg:
		if msg.err != nil {
			return emitStatus("guided edit: " + msg.err.Error())
		}
		m.guided = NewGuidedModel(msg.stack, msg.svc, msg.file, msg.nets, msg.secrets, msg.configs)
		return nil
	}

	if m.guided != nil {
		cmd := m.guided.Update(msg)
		if m.guided.Done {
			g := m.guided
			m.guided = nil
			if g.Apply {
				return m.applyGuided(g)
			}
		}
		return cmd
	}

	if keyMsg, ok := msg.(tea.KeyMsg); ok {
		if r, isAlt := AltRune(keyMsg); isAlt {
			return m.handleAlt(r)
		}
		return m.handleKey(strings.ToLower(keyMsg.String()))
	}
	return nil
}

func (m *StacksModel) handleKey(key string) tea.Cmd {
	if m.picker != nil {
		idx, done := m.picker.Handle(key)
		if done {
			m.picker = nil
			if idx >= 0 && idx < len(m.stacks) {
				return m.startStack(m.stacks[idx].Name)
			}
		}
		return nil
	}
	if m.svcPicker != nil {
		idx, done := m.svcPicker.Handle(key)
		if done {
			options := m.svcPicker.Options
			stack := m.pendingStack
			m.svcPicker = nil
			m.pendingStack = ""
			if idx >= 0 && idx < len(options) {
				return m.openGuidedSvc(stack, options[idx])
			}
		}
		return nil
	}
	if m.info != nil {
		if _, done := m.info.Handle(key); done {
			m.info = nil
		}
		return nil
	}
	if m.confirm != nil {
		idx, done := m.confirm.Handle(key)
		if done {
			action := m.confirmAction
			m.confirm = nil
			m.confirmAction = confirmNone
			if idx == 1 {
				if action == confirmDeploy {
					return m.deployPending()
				}
				return m.stopSelected()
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
		if s, ok := m.selected(); ok {
			return func() tea.Msg { return showServicesMsg{stack: s.Name} }
		}
		return emitStatus("no stack selected")
	}
	return nil
}

func (m *StacksModel) handleAlt(r rune) tea.Cmd {
	s, ok := m.selected()
	if !ok {
		return emitStatus("no stack selected")
	}
	switch r {
	case 's':
		if len(m.stacks) == 0 {
			return emitStatus("no stacks to start")
		}
		options := make([]string, 0, len(m.stacks))
		for _, st := range m.stacks {
			options = append(options, st.Name)
		}
		m.picker = &OptionModal{Title: "Start stack", Options: options}
		m.picker.Cursor = m.table.Cursor
		return nil
	case 'p':
		if m.docker == nil {
			return emitStatus("cannot stop: " + errNoDocker.Error())
		}
		m.confirmAction = confirmStop
		m.confirm = &OptionModal{
			Title:   fmt.Sprintf("Stop stack %s? removes its services", s.Name),
			Options: []string{"Cancel", "Stop"},
		}
		return nil
	case 'd':
		return m.manualEdit(s)
	case 'u':
		return m.openGuided(s)
	}
	return nil
}

// startStack builds a deploy plan for a stack file.
func (m *StacksModel) startStack(name string) tea.Cmd {
	if m.docker == nil {
		return emitStatus("cannot deploy: " + errNoDocker.Error())
	}
	return func() tea.Msg {
		path, err := compose.FindStackFile(m.stacksDir, name)
		if err != nil {
			return stackPlanMsg{err: err}
		}
		f, err := compose.Load(path)
		if err != nil {
			return stackPlanMsg{err: err}
		}
		view, err := m.docker.PlanView()
		if err != nil {
			return stackPlanMsg{err: err}
		}
		plan, err := compose.BuildPlan(f, name, view)
		if err != nil {
			return stackPlanMsg{err: err}
		}
		var unchanged []string
		for i := range plan.Services {
			sp := &plan.Services[i]
			if !sp.Exists {
				continue
			}
			if dv, ok := view.Services[sp.FullName]; ok &&
				dockerx.PlanSkipsDaemon(sp, dv.Spec, view.Networks) {
				unchanged = append(unchanged, sp.Name)
			}
		}
		daemon, err := m.docker.ListStackServices(name)
		if err != nil {
			return stackPlanMsg{err: err}
		}
		want := map[string]bool{}
		for _, sp := range plan.Services {
			want[sp.FullName] = true
		}
		var prune []string
		for _, s := range daemon {
			if !want[s.Spec.Name] {
				prune = append(prune, strings.TrimPrefix(s.Spec.Name, name+"_"))
			}
		}
		sort.Strings(prune)
		return stackPlanMsg{plan: plan, prune: prune, unchanged: unchanged}
	}
}

func (m *StacksModel) applyPlan(msg stackPlanMsg) tea.Cmd {
	if msg.err != nil {
		return emitStatus("plan: " + msg.err.Error())
	}
	m.pendingPlan = msg.plan
	m.pendingPrune = msg.prune
	same := map[string]bool{}
	for _, n := range msg.unchanged {
		same[n] = true
	}
	var created, updated int
	for _, sp := range msg.plan.Services {
		switch {
		case !sp.Exists:
			created++
		case !same[sp.Name]:
			updated++
		}
	}
	title := fmt.Sprintf("Deploy %s? %d create, %d update, %d unchanged, %d remove",
		msg.plan.Stack, created, updated, len(msg.unchanged), len(msg.prune))
	if diff := diffSummary(msg.plan, msg.prune, same); diff != "" {
		title += "  " + diff
	}
	m.confirmAction = confirmDeploy
	m.confirm = &OptionModal{Title: trunc(title, 100), Options: []string{"Cancel", "Deploy"}}
	return nil
}

func diffSummary(plan *compose.Plan, prune []string, same map[string]bool) string {
	var parts []string
	for _, sp := range plan.Services {
		switch {
		case !sp.Exists:
			parts = append(parts, "+"+sp.Name)
		case same[sp.Name]:
			parts = append(parts, "="+sp.Name)
		default:
			parts = append(parts, "~"+sp.Name)
		}
	}
	for _, p := range prune {
		parts = append(parts, "-"+p)
	}
	return strings.Join(parts, " ")
}

func (m *StacksModel) deployPending() tea.Cmd {
	plan, prune := m.pendingPlan, m.pendingPrune
	m.pendingPlan, m.pendingPrune = nil, nil
	if plan == nil || m.docker == nil {
		return nil
	}
	auths := m.registries
	return func() tea.Msg {
		result, err := m.docker.ApplyPlan(plan, func(image string) string {
			return dockerx.AuthForImage(auths, image)
		})
		if err != nil {
			return stackDeployedMsg{err: err}
		}
		if len(prune) > 0 {
			daemon, err := m.docker.ListStackServices(plan.Stack)
			if err != nil {
				return stackDeployedMsg{err: err}
			}
			want := map[string]bool{}
			for _, sp := range plan.Services {
				want[sp.FullName] = true
			}
			for _, s := range daemon {
				if !want[s.Spec.Name] {
					_ = m.docker.RemoveService(s.ID)
				}
			}
		}
		return stackDeployedMsg{result: result, warnings: plan.Warnings}
	}
}

func (m *StacksModel) stopSelected() tea.Cmd {
	s, ok := m.selected()
	if !ok || m.docker == nil {
		return nil
	}
	return func() tea.Msg {
		names, err := m.docker.RemoveStackServices(s.Name)
		return stackRemovedMsg{names: names, err: err}
	}
}

func (m *StacksModel) manualEdit(s dockerx.StackInfo) tea.Cmd {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	path := s.Path
	return tea.ExecProcess(exec.Command(editor, path), func(err error) tea.Msg {
		return editorDoneMsg{path: path, err: err}
	})
}

func (m *StacksModel) afterEdit(msg editorDoneMsg) tea.Cmd {
	if msg.err != nil {
		return emitStatus("editor: " + msg.err.Error())
	}
	f, err := compose.Load(msg.path)
	if err != nil {
		return emitStatus("validation: " + err.Error())
	}
	if err := f.ValidateStack(); err != nil {
		return emitStatus("validation: " + err.Error())
	}
	base := strings.TrimSuffix(strings.TrimSuffix(msg.path, ".yaml"), ".yml")
	name := base[strings.LastIndex(base, "/")+1:]
	return tea.Batch(
		emitStatus("saved and valid, planning deploy…"),
		m.startStack(name),
	)
}

func (m *StacksModel) openGuided(s dockerx.StackInfo) tea.Cmd {
	if m.docker == nil {
		return emitStatus("cannot guided-edit: " + errNoDocker.Error())
	}
	if s.LoadErr != nil {
		return emitStatus("cannot guided-edit: " + s.LoadErr.Error())
	}
	f, err := compose.Load(s.Path)
	if err != nil {
		return emitStatus("guided edit: " + err.Error())
	}
	names := f.ServiceNames()
	if len(names) == 0 {
		return emitStatus("no services in " + s.Name)
	}
	m.pendingStack = s.Name
	m.svcPicker = &OptionModal{Title: "Guided edit service", Options: names}
	return nil
}

func (m *StacksModel) openGuidedSvc(stack, svc string) tea.Cmd {
	return func() tea.Msg {
		path, err := compose.FindStackFile(m.stacksDir, stack)
		if err != nil {
			return guidedLoadedMsg{err: err}
		}
		f, err := compose.Load(path)
		if err != nil {
			return guidedLoadedMsg{err: err}
		}
		view, err := m.docker.PlanView()
		if err != nil {
			return guidedLoadedMsg{err: err}
		}
		return guidedLoadedMsg{
			stack: stack, svc: svc, file: f,
			nets:    sortedKeys(view.Networks),
			secrets: sortedKeys(view.Secrets),
			configs: sortedKeys(view.Configs),
		}
	}
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *StacksModel) applyGuided(g *GuidedModel) tea.Cmd {
	if m.docker == nil {
		return nil
	}
	auths := m.registries
	return func() tea.Msg {
		if err := g.Save(); err != nil {
			return stackDeployedMsg{err: err}
		}
		result, warnings, err := m.docker.DeployStack(m.stacksDir, g.Stack(), func(image string) string {
			return dockerx.AuthForImage(auths, image)
		})
		if err != nil {
			return stackDeployedMsg{err: err}
		}
		return stackDeployedMsg{result: result, warnings: warnings}
	}
}

// View renders the Stack window in a w*h area.
func (m *StacksModel) View(w, h int) string {
	if m.guided != nil {
		return m.guided.View(m.st, w, h)
	}
	if m.picker != nil {
		return m.picker.View(m.st, w, h)
	}
	if m.svcPicker != nil {
		return m.svcPicker.View(m.st, w, h)
	}
	if m.confirm != nil {
		return m.confirm.View(m.st, w, h)
	}
	if m.info != nil {
		return m.info.View(m.st, w, h)
	}
	if m.loading {
		return "\n  " + m.st.Muted.Render("loading stacks…")
	}
	if m.err != nil {
		return "\n  " + m.st.Error.Render("stacks: "+m.err.Error())
	}
	if len(m.stacks) == 0 {
		return "\n  " + m.st.Muted.Render("no stack files in "+m.stacksDir)
	}
	return m.st.Accent.Render("Stacks") + "\n\n" + m.table.View() + "\n\n" +
		m.st.Muted.Render("ENTER services • Alt+S start • Alt+P stop • Alt+D edit • Alt+U guided edit")
}
