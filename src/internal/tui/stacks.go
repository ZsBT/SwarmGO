package tui

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"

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

// guidedSavedMsg reports a guided edit saved to file without deploying.
type guidedSavedMsg struct {
	stack string
	svc   string
	err   error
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

// bulkItem is one service with a newer digest available.
type bulkItem struct {
	id     string
	name   string
	pinned string
	auth   string
}

// bulkPending holds checked services awaiting confirm.
type bulkPending struct {
	stack    string
	outdated []bulkItem
	current  int
}

// bulkCheckedMsg carries outdated services of one stack.
type bulkCheckedMsg struct {
	stack    string
	outdated []bulkItem
	current  int
	failed   int
	firstErr string
	err      error
}

// bulkAppliedMsg reports a bulk pin run.
type bulkAppliedMsg struct {
	stack    string
	updated  int
	current  int
	failed   int
	firstErr string
}

const (
	confirmNone = iota
	confirmDeploy
	confirmStop
	confirmBulk
	confirmGuided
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

	svcPicker *OptionModal
	confirm   *OptionModal
	info      *OptionModal
	guided    *GuidedModel

	confirmAction int
	pendingPlan   *compose.Plan
	pendingPrune  []string
	pendingStack  string
	pendingBulk   *bulkPending
	pendingGuided *GuidedModel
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
	return m.svcPicker != nil || m.confirm != nil || m.info != nil || m.guided != nil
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
	case bulkCheckedMsg:
		return m.applyBulkCheck(msg)
	case bulkAppliedMsg:
		status := fmt.Sprintf("%s: %d updated, %d current", msg.stack, msg.updated, msg.current)
		if msg.failed > 0 {
			status += fmt.Sprintf(", %d failed (%s)", msg.failed, msg.firstErr)
		}
		return emitStatus(status + " ✓")
	case editorDoneMsg:
		return m.afterEdit(msg)
	case guidedSavedMsg:
		if msg.err != nil {
			return emitStatus("guided save: " + msg.err.Error())
		}
		return tea.Batch(m.Load(), emitStatus(fmt.Sprintf("saved %s/%s (not deployed) ✓", msg.stack, msg.svc)))
	case guidedLoadedMsg:
		if msg.err != nil {
			return emitStatus("guided edit: " + msg.err.Error())
		}
		m.guided = NewGuidedModel(msg.stack, msg.svc, msg.file, msg.nets, msg.secrets, msg.configs, msg.nodes)
		return nil
	}

	if m.guided != nil {
		cmd := m.guided.Update(msg)
		if m.guided.Done {
			g := m.guided
			m.guided = nil
			if g.Apply {
				return m.askGuidedDeploy(g)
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
			if action == confirmGuided {
				g := m.pendingGuided
				m.pendingGuided = nil
				if g == nil {
					return nil
				}
				if idx == 1 && m.docker != nil {
					return m.applyGuided(g)
				}
				return m.saveGuided(g)
			}
			if idx == 1 {
				switch action {
				case confirmDeploy:
					return m.deployPending()
				case confirmBulk:
					return m.applyBulk()
				default:
					return m.stopSelected()
				}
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
		return m.startStack(s.Name)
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
	case 'z':
		return m.openGuided(s)
	case 'u':
		return m.bulkUpdate(s)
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
		var nodes []dockerx.NodeInfo
		if list, err := m.docker.ListNodes(); err == nil {
			nodes = list
		}
		// Only overlay networks can be attached to a swarm service, so
		// the guided picker offers overlay networks only. Networks
		// already attached in the file stay listed via the model union.
		nets, err := m.docker.ListOverlayNetworkNames()
		if err != nil {
			return guidedLoadedMsg{err: err}
		}
		return guidedLoadedMsg{
			stack: stack, svc: svc, file: f,
			nets:    nets,
			secrets: sortedKeys(view.Secrets),
			configs: sortedKeys(view.Configs),
			nodes:   nodes,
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

// askGuidedDeploy asks whether to deploy after a guided edit.
// The edit is written to the compose file either way.
func (m *StacksModel) askGuidedDeploy(g *GuidedModel) tea.Cmd {
	m.pendingGuided = g
	m.confirmAction = confirmGuided
	m.confirm = &OptionModal{
		Title:   fmt.Sprintf("Deploy stack %s now? (guided edit of %s)", g.Stack(), g.Service()),
		Options: []string{"Save only", "Deploy"},
	}
	return nil
}

// saveGuided writes a guided edit to the compose file without deploying.
func (m *StacksModel) saveGuided(g *GuidedModel) tea.Cmd {
	return func() tea.Msg {
		if err := g.Save(); err != nil {
			return guidedSavedMsg{err: err}
		}
		return guidedSavedMsg{stack: g.Stack(), svc: g.Service()}
	}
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

// bulkUpdate checks the selected stack for newer image digests.
func (m *StacksModel) bulkUpdate(s dockerx.StackInfo) tea.Cmd {
	if m.docker == nil {
		return emitStatus("cannot bulk update: " + errNoDocker.Error())
	}
	auths := m.registries
	return func() tea.Msg {
		services, err := m.docker.ListServices()
		if err != nil {
			return bulkCheckedMsg{stack: s.Name, err: err}
		}
		var wanted []dockerx.ServiceInfo
		for _, svc := range services {
			if svc.Stack == s.Name {
				wanted = append(wanted, svc)
			}
		}
		var mu sync.Mutex
		var outdated []bulkItem
		var current, failed int
		var firstErr string
		var wg sync.WaitGroup
		for _, svc := range wanted {
			wg.Add(1)
			go func(svc dockerx.ServiceInfo) {
				defer wg.Done()
				image := dockerx.DisplayImage(svc.FullImage)
				auth := dockerx.AuthForImage(auths, image)
				digest, err := m.docker.LatestDigestCheck(image, auth)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					failed++
					if firstErr == "" {
						firstErr = svc.Name + ": " + err.Error()
					}
					return
				}
				if strings.HasSuffix(svc.FullImage, "@"+digest) {
					current++
					return
				}
				outdated = append(outdated, bulkItem{id: svc.ID, name: svc.Name, pinned: image + "@" + digest, auth: auth})
			}(svc)
		}
		wg.Wait()
		sort.Slice(outdated, func(i, j int) bool { return outdated[i].name < outdated[j].name })
		return bulkCheckedMsg{stack: s.Name, outdated: outdated, current: current, failed: failed, firstErr: firstErr}
	}
}

func (m *StacksModel) applyBulkCheck(msg bulkCheckedMsg) tea.Cmd {
	if msg.err != nil {
		return emitStatus("bulk check: " + msg.err.Error())
	}
	if len(msg.outdated) == 0 {
		if msg.current == 0 && msg.failed == 0 {
			return emitStatus("no services in " + msg.stack)
		}
		status := fmt.Sprintf("%s: all %d current", msg.stack, msg.current)
		if msg.failed > 0 {
			status += fmt.Sprintf(", %d check failed (%s)", msg.failed, msg.firstErr)
		}
		return emitStatus(status)
	}
	m.pendingBulk = &bulkPending{stack: msg.stack, outdated: msg.outdated, current: msg.current}
	m.confirmAction = confirmBulk
	names := make([]string, 0, len(msg.outdated))
	for _, it := range msg.outdated {
		names = append(names, it.name)
	}
	title := fmt.Sprintf("Update %d in %s? %s", len(msg.outdated), msg.stack, trunc(strings.Join(names, ", "), 60))
	m.confirm = &OptionModal{Title: title, Options: []string{"Cancel", "Update"}}
	return nil
}

// applyBulk pins the checked outdated services.
func (m *StacksModel) applyBulk() tea.Cmd {
	pending := m.pendingBulk
	m.pendingBulk = nil
	if m.docker == nil || pending == nil {
		return nil
	}
	return func() tea.Msg {
		var mu sync.Mutex
		var updated, failed int
		var firstErr string
		var wg sync.WaitGroup
		for _, it := range pending.outdated {
			wg.Add(1)
			go func(it bulkItem) {
				defer wg.Done()
				err := m.docker.SetServiceImage(it.id, it.pinned, it.auth)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					failed++
					if firstErr == "" {
						firstErr = it.name + ": " + err.Error()
					}
					return
				}
				updated++
			}(it)
		}
		wg.Wait()
		return bulkAppliedMsg{stack: pending.stack, updated: updated, current: pending.current, failed: failed, firstErr: firstErr}
	}
}

// View renders the Stack window in a w*h area.
func (m *StacksModel) View(w, h int) string {
	if m.guided != nil {
		return m.guided.View(m.st, w, h)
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
		m.st.Muted.Render("ENTER services • Alt+S start • Alt+P stop • Alt+D edit • Alt+Z guided edit • Alt+U bulk update")
}
