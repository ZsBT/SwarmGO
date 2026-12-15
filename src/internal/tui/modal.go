package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"swarmgo/internal/theme"
)

// OptionModal is a small selectable list rendered as a centered modal box.
type OptionModal struct {
	Title   string
	Options []string
	Cursor  int
}

// Move shifts the cursor, wrapping around.
func (m *OptionModal) Move(d int) {
	if len(m.Options) == 0 {
		return
	}
	m.Cursor = (m.Cursor + d + len(m.Options)) % len(m.Options)
}

// Handle processes one lowercased key name.
// It returns the selected index and true when the modal closed.
func (m *OptionModal) Handle(key string) (int, bool) {
	switch key {
	case "up", "k", "h":
		m.Move(-1)
	case "down", "j", "l":
		m.Move(1)
	case "home":
		m.Cursor = 0
	case "end":
		m.Cursor = len(m.Options) - 1
	case "enter":
		return m.Cursor, true
	case "esc":
		return -1, true
	}
	return -1, false
}

// View renders the modal centered in a w*h area.
func (m OptionModal) View(st theme.Styles, w, h int) string {
	var b strings.Builder
	b.WriteString(st.Accent.Render(m.Title) + "\n\n")
	for i, o := range m.Options {
		line := "  " + o
		if i == m.Cursor {
			line = st.Selected.Render("▸ " + o)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + st.Muted.Render("ENTER select • ESC cancel"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, st.Box.Render(b.String()))
}

// InputModal is a single text field rendered as a centered modal box.
type InputModal struct {
	Title string
	Hint  string
	Input textinput.Model
}

// NewInputModal creates a modal with one text field.
func NewInputModal(title, placeholder, hint string, echo textinput.EchoMode) *InputModal {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.EchoMode = echo
	ti.CharLimit = 256
	ti.Width = 40
	return &InputModal{Title: title, Hint: hint, Input: ti}
}

// Focus activates the text field cursor.
func (m *InputModal) Focus() tea.Cmd {
	return m.Input.Focus()
}

// SetValue replaces the field content.
func (m *InputModal) SetValue(s string) {
	m.Input.SetValue(s)
	m.Input.CursorEnd()
}

// Handle routes a message to the field.
// It returns the entered value plus done/cancelled flags on ENTER/ESC.
func (m *InputModal) Handle(msg tea.Msg) (string, tea.Cmd, bool, bool) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch strings.ToLower(key.String()) {
		case "enter":
			return m.Input.Value(), nil, true, false
		case "esc":
			return "", nil, true, true
		}
	}
	updated, cmd := m.Input.Update(msg)
	m.Input = updated
	return "", cmd, false, false
}

// View renders the modal centered in a w*h area.
func (m InputModal) View(st theme.Styles, w, h int) string {
	var b strings.Builder
	b.WriteString(st.Accent.Render(m.Title) + "\n\n")
	b.WriteString(m.Input.View() + "\n\n")
	b.WriteString(st.Muted.Render(m.Hint))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, st.Box.Render(b.String()))
}

// CheckListModal is a multi-select list with Done/Cancel buttons.
type CheckListModal struct {
	Title   string
	Options []string
	Checked []bool
	Cursor  int
	Focus   int // 0 list, 1 done, 2 cancel
}

// NewCheckListModal creates a multi-select modal.
func NewCheckListModal(title string, options []string) *CheckListModal {
	return &CheckListModal{Title: title, Options: options, Checked: make([]bool, len(options))}
}

// SetChecked marks the named options.
func (m *CheckListModal) SetChecked(names []string) {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	for i, o := range m.Options {
		m.Checked[i] = want[o]
	}
}

// Selected returns the checked option names.
func (m *CheckListModal) Selected() []string {
	var out []string
	for i, o := range m.Options {
		if i < len(m.Checked) && m.Checked[i] {
			out = append(out, o)
		}
	}
	return out
}

// Handle processes one lowercased key. It returns done and confirmed.
func (m *CheckListModal) Handle(key string) (bool, bool) {
	switch key {
	case "tab":
		m.Focus = (m.Focus + 1) % 3
	case "shift+tab":
		m.Focus = (m.Focus - 1 + 3) % 3
	case "up", "k":
		if m.Focus == 0 && len(m.Options) > 0 {
			m.Cursor = (m.Cursor - 1 + len(m.Options)) % len(m.Options)
		}
	case "down", "j":
		if m.Focus == 0 && len(m.Options) > 0 {
			m.Cursor = (m.Cursor + 1) % len(m.Options)
		}
	case "enter":
		switch m.Focus {
		case 0:
			if m.Cursor >= 0 && m.Cursor < len(m.Checked) {
				m.Checked[m.Cursor] = !m.Checked[m.Cursor]
			}
		case 1:
			return true, true
		case 2:
			return true, false
		}
	case "esc":
		return true, false
	}
	return false, false
}

// View renders the modal centered in a w*h area.
func (m CheckListModal) View(st theme.Styles, w, h int) string {
	var b strings.Builder
	b.WriteString(st.Accent.Render(m.Title) + "\n\n")
	for i, o := range m.Options {
		box := "[ ] "
		if i < len(m.Checked) && m.Checked[i] {
			box = "[x] "
		}
		line := "  " + box + o
		if m.Focus == 0 && i == m.Cursor {
			line = st.Selected.Render("▸ " + box + o)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	done, cancel := "[ Done ]", "[ Cancel ]"
	if m.Focus == 1 {
		done = st.Selected.Render(done)
	}
	if m.Focus == 2 {
		cancel = st.Selected.Render(cancel)
	}
	b.WriteString("  " + done + "  " + cancel + "\n\n")
	b.WriteString(st.Muted.Render("ENTER toggle • TAB move • ESC cancel"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, st.Box.Render(b.String()))
}

// SearchItem is one entry of the search modal.
type SearchItem struct {
	Kind   string // network, secret, config, ...
	Label  string
	Detail string // muted hint shown after the kind
	Added  bool   // already attached
}

// SearchModal is a filter-as-you-type list rendered as a centered modal box.
type SearchModal struct {
	Title  string
	Items  []SearchItem
	Input  textinput.Model
	Cursor int
	Offset int
	query  string
}

// maxSearchRows caps the visible matches.
const maxSearchRows = 10

// NewSearchModal creates a search modal over items.
func NewSearchModal(title string, items []SearchItem) *SearchModal {
	ti := textinput.New()
	ti.Placeholder = "type to filter"
	ti.CharLimit = 128
	ti.Width = 40
	return &SearchModal{Title: title, Items: items, Input: ti}
}

// Focus activates the text field cursor.
func (m *SearchModal) Focus() tea.Cmd {
	return m.Input.Focus()
}

// Filtered returns the items matching the current query.
func (m *SearchModal) Filtered() []SearchItem {
	q := strings.ToLower(m.Input.Value())
	if q == "" {
		return m.Items
	}
	var out []SearchItem
	for _, it := range m.Items {
		if strings.Contains(strings.ToLower(it.Label), q) ||
			strings.Contains(strings.ToLower(it.Detail), q) {
			out = append(out, it)
		}
	}
	return out
}

// Handle routes a message to the field and list.
// ENTER confirms the highlighted item, ESC cancels.
func (m *SearchModal) Handle(msg tea.Msg) (SearchItem, tea.Cmd, bool, bool) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch strings.ToLower(key.String()) {
		case "enter":
			items := m.Filtered()
			if m.Cursor < 0 || m.Cursor >= len(items) {
				return SearchItem{}, nil, false, false
			}
			return items[m.Cursor], nil, true, false
		case "esc":
			return SearchItem{}, nil, true, true
		case "up":
			m.move(-1)
			return SearchItem{}, nil, false, false
		case "down":
			m.move(1)
			return SearchItem{}, nil, false, false
		case "pgup":
			m.move(-maxSearchRows)
			return SearchItem{}, nil, false, false
		case "pgdown":
			m.move(maxSearchRows)
			return SearchItem{}, nil, false, false
		case "home":
			m.Cursor = 0
			m.Offset = 0
			return SearchItem{}, nil, false, false
		case "end":
			m.Cursor = len(m.Filtered()) - 1
			m.clamp()
			return SearchItem{}, nil, false, false
		}
	}
	updated, cmd := m.Input.Update(msg)
	m.Input = updated
	if m.Input.Value() != m.query {
		m.query = m.Input.Value()
		m.Cursor = 0
		m.Offset = 0
	}
	m.clamp()
	return SearchItem{}, cmd, false, false
}

func (m *SearchModal) move(d int) {
	m.Cursor += d
	m.clamp()
}

func (m *SearchModal) clamp() {
	n := len(m.Filtered())
	if n == 0 {
		m.Cursor, m.Offset = 0, 0
		return
	}
	if m.Cursor < 0 {
		m.Cursor = 0
	}
	if m.Cursor > n-1 {
		m.Cursor = n - 1
	}
	if m.Cursor < m.Offset {
		m.Offset = m.Cursor
	}
	if m.Cursor > m.Offset+maxSearchRows-1 {
		m.Offset = m.Cursor - maxSearchRows + 1
	}
}

// View renders the modal centered in a w*h area.
func (m SearchModal) View(st theme.Styles, w, h int) string {
	items := m.Filtered()
	var b strings.Builder
	b.WriteString(st.Accent.Render(m.Title) + "\n\n")
	b.WriteString(m.Input.View() + "\n\n")
	end := m.Offset + maxSearchRows
	if end > len(items) {
		end = len(items)
	}
	if len(items) == 0 {
		b.WriteString(st.Muted.Render("  - no matches -") + "\n")
	}
	for i := m.Offset; i < end; i++ {
		text := items[i].Label + "  [" + items[i].Kind + "]" + addedMark(items[i])
		detail := ""
		if items[i].Detail != "" {
			detail = "  " + st.Muted.Render(items[i].Detail)
		}
		line := "  " + text + detail
		if i == m.Cursor {
			line = st.Selected.Render("▸ "+text) + detail
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + st.Muted.Render("↑/↓ move • ENTER add • ESC cancel"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, st.Box.Render(b.String()))
}

func addedMark(it SearchItem) string {
	if it.Added {
		return " ✓"
	}
	return ""
}

// RenderBracketLabel renders a label with its [x] shortcut letter accented.
func RenderBracketLabel(label string, base, accent lipgloss.Style) string {
	open := strings.Index(label, "[")
	close := strings.Index(label, "]")
	if open < 0 || close < 0 || close < open {
		return base.Render(label)
	}
	before, letter, after := label[:open], label[open+1:close], label[close+1:]
	return base.Render(before+"[") + accent.Render(letter) + base.Render("]"+after)
}

// PlaceholderView renders a stub for windows that are not implemented yet.
func PlaceholderView(name string, st theme.Styles) string {
	return "\n  " + st.Muted.Render(name+" window — not implemented yet")
}
