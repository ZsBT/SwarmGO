package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Column is one table column; Width <= 0 sizes to the content.
type Column struct {
	Title string
	Width int
}

// Row is one table row with its own base style (e.g. the node status color).
type Row struct {
	Cells []string
	Style lipgloss.Style
}

// Table is a minimal focusable table with a scrolling viewport.
type Table struct {
	Columns []Column
	Rows    []Row
	Cursor  int
	Offset  int
	Height  int

	HeaderStyle   lipgloss.Style
	SelectedStyle lipgloss.Style

	// CursorCellStyle optionally overrides the style of one cursor-row cell.
	CursorCellStyle func(col int) (lipgloss.Style, bool)
}

// SetRows replaces the rows and clamps the cursor into range.
func (t *Table) SetRows(rows []Row) {
	t.Rows = rows
	t.Clamp()
}

// Clamp keeps the cursor and viewport offset in range.
func (t *Table) Clamp() {
	if t.Height <= 0 {
		t.Height = 1
	}
	if len(t.Rows) == 0 {
		t.Cursor = 0
		t.Offset = 0
		return
	}
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	if t.Cursor > len(t.Rows)-1 {
		t.Cursor = len(t.Rows) - 1
	}
	if t.Cursor < t.Offset {
		t.Offset = t.Cursor
	}
	if t.Cursor > t.Offset+t.Height-1 {
		t.Offset = t.Cursor - t.Height + 1
	}
}

// Move shifts the cursor by d rows.
func (t *Table) Move(d int) {
	t.Cursor += d
	t.Clamp()
}

// Page shifts the cursor by d pages.
func (t *Table) Page(d int) {
	t.Cursor += d * t.Height
	t.Clamp()
}

// Top moves the cursor to the first row.
func (t *Table) Top() {
	t.Cursor = 0
	t.Clamp()
}

// Bottom moves the cursor to the last row.
func (t *Table) Bottom() {
	t.Cursor = len(t.Rows) - 1
	t.Clamp()
}

// Selected returns the row under the cursor.
func (t *Table) Selected() (Row, bool) {
	if t.Cursor < 0 || t.Cursor >= len(t.Rows) {
		return Row{}, false
	}
	return t.Rows[t.Cursor], true
}

// Fit cuts or pads s to exactly w runes.
func Fit(s string, w int) string {
	r := []rune(s)
	if len(r) > w {
		if w > 1 {
			return string(r[:w-1]) + "…"
		}
		return string(r[:w])
	}
	return s + strings.Repeat(" ", w-len(r))
}

// hasBackground reports whether the style carries its own background
// (an unset background reports as lipgloss.NoColor, not nil).
func hasBackground(s lipgloss.Style) bool {
	bg := s.GetBackground()
	if bg == nil {
		return false
	}
	_, noColor := bg.(lipgloss.NoColor)
	return !noColor
}

// mergeSelected combines the selected background with the row's own
// foreground, so the selected line keeps its status color. Rows with
// their own background (inverse highlight) keep it; bold marks the cursor.
func mergeSelected(selected, row lipgloss.Style) lipgloss.Style {
	if hasBackground(row) {
		return row.Bold(true)
	}
	if fg := row.GetForeground(); fg != nil {
		return selected.Foreground(fg)
	}
	return selected
}

// maxAutoWidth caps auto-sized columns so pathological cells cannot blow
// up the layout.
const maxAutoWidth = 64

// colWidths resolves each column width: fixed when Width > 0, otherwise the
// widest of title and cells, capped.
func (t Table) colWidths() []int {
	widths := make([]int, len(t.Columns))
	for i, c := range t.Columns {
		if c.Width > 0 {
			widths[i] = c.Width
			continue
		}
		w := len([]rune(c.Title))
		for _, r := range t.Rows {
			if i < len(r.Cells) {
				if cw := len([]rune(r.Cells[i])); cw > w {
					w = cw
				}
			}
		}
		if w > maxAutoWidth {
			w = maxAutoWidth
		}
		if w < 1 {
			w = 1
		}
		widths[i] = w
	}
	return widths
}

// View renders the header and the visible rows.
func (t Table) View() string {
	widths := t.colWidths()
	var b strings.Builder
	for i, c := range t.Columns {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(t.HeaderStyle.Render(Fit(c.Title, widths[i])))
	}
	b.WriteString("\n")
	end := t.Offset + t.Height
	if end > len(t.Rows) {
		end = len(t.Rows)
	}
	for i := t.Offset; i < end; i++ {
		base := t.Rows[i].Style
		if i == t.Cursor {
			base = mergeSelected(t.SelectedStyle, t.Rows[i].Style)
		}
		parts := make([]string, 0, len(t.Columns))
		for j := range t.Columns {
			cell := ""
			if j < len(t.Rows[i].Cells) {
				cell = t.Rows[i].Cells[j]
			}
			st := base
			if i == t.Cursor && t.CursorCellStyle != nil {
				if cs, ok := t.CursorCellStyle(j); ok {
					st = cs
				}
			}
			parts = append(parts, st.Render(Fit(cell, widths[j])))
		}
		b.WriteString(strings.Join(parts, base.Render("  ")) + "\n")
	}
	return b.String()
}
