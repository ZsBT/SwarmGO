package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestFit(t *testing.T) {
	if got := Fit("ab", 4); got != "ab  " {
		t.Errorf("pad: %q", got)
	}
	if got := Fit("abcd", 4); got != "abcd" {
		t.Errorf("exact: %q", got)
	}
	if got := Fit("abcde", 4); got != "abc…" {
		t.Errorf("truncate: %q", got)
	}
	if got := Fit("ab", 1); got != "a" {
		t.Errorf("width 1: %q", got)
	}
}

func testTable() *Table {
	tb := &Table{Columns: []Column{{"C", 3}}, Height: 3}
	rows := make([]Row, 0, 10)
	for i := 0; i < 10; i++ {
		rows = append(rows, Row{Cells: []string{"r"}, Style: lipgloss.NewStyle()})
	}
	tb.SetRows(rows)
	return tb
}

func TestTableMoveClamp(t *testing.T) {
	tb := testTable()
	tb.Move(-5)
	if tb.Cursor != 0 {
		t.Errorf("top clamp: %d", tb.Cursor)
	}
	tb.Bottom()
	if tb.Cursor != 9 || tb.Offset != 7 {
		t.Errorf("bottom: cursor=%d offset=%d", tb.Cursor, tb.Offset)
	}
	tb.Move(5)
	if tb.Cursor != 9 {
		t.Errorf("bottom clamp: %d", tb.Cursor)
	}
	tb.Top()
	if tb.Cursor != 0 || tb.Offset != 0 {
		t.Errorf("top: cursor=%d offset=%d", tb.Cursor, tb.Offset)
	}
}

func TestTablePage(t *testing.T) {
	tb := testTable()
	tb.Page(1)
	if tb.Cursor != 3 {
		t.Errorf("page down: %d", tb.Cursor)
	}
	tb.Page(-1)
	if tb.Cursor != 0 {
		t.Errorf("page up: %d", tb.Cursor)
	}
}

func TestTableSelectedEmpty(t *testing.T) {
	tb := &Table{Height: 3}
	if _, ok := tb.Selected(); ok {
		t.Error("empty table reported a selection")
	}
}

func TestMergeSelected(t *testing.T) {
	row := lipgloss.NewStyle().Foreground(lipgloss.Color("#98C379"))
	sel := lipgloss.NewStyle().Background(lipgloss.Color("#404040"))
	merged := mergeSelected(sel, row)
	if merged.GetForeground() != row.GetForeground() {
		t.Error("merged style lost the row foreground")
	}
	if merged.GetBackground() != sel.GetBackground() {
		t.Error("merged style lost the selected background")
	}
	plain := mergeSelected(sel, lipgloss.NewStyle())
	if plain.GetBackground() != sel.GetBackground() {
		t.Error("plain row should keep the selected background")
	}
	inverse := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#000000")).
		Background(lipgloss.Color("#E0E0E0"))
	merged = mergeSelected(sel, inverse)
	if merged.GetBackground() != inverse.GetBackground() {
		t.Error("inverse row lost its background under the cursor")
	}
	if merged.GetForeground() != inverse.GetForeground() {
		t.Error("inverse row lost its foreground under the cursor")
	}
	if !merged.GetBold() {
		t.Error("inverse row under the cursor should be bold")
	}
}

func TestTableCursorCellStyle(t *testing.T) {
	tb := testTable()
	var called []int
	tb.CursorCellStyle = func(col int) (lipgloss.Style, bool) {
		called = append(called, col)
		return lipgloss.NewStyle(), col == 0
	}
	out := tb.View()
	if !strings.Contains(out, "r") {
		t.Error("content lost")
	}
	if len(called) == 0 {
		t.Error("hook not called")
	}
}

func TestTableView(t *testing.T) {
	tb := testTable()
	out := tb.View()
	if !strings.Contains(out, "C") {
		t.Error("header missing from view")
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 4 { // header + 3 visible rows
		t.Errorf("view has %d lines, want 4", len(lines))
	}
}

func TestTableAutoWidth(t *testing.T) {
	tb := Table{
		Columns: []Column{{"A", 0}, {"LONGTITLE", 0}, {"FIXED", 5}},
		Rows: []Row{
			{Cells: []string{"x", "y", "z"}},
			{Cells: []string{"much longer cell", "y", "z"}},
		},
		Height: 10,
	}
	widths := tb.colWidths()
	if widths[0] != len("much longer cell") {
		t.Errorf("content width = %d", widths[0])
	}
	if widths[1] != len("LONGTITLE") {
		t.Errorf("title width = %d", widths[1])
	}
	if widths[2] != 5 {
		t.Errorf("fixed width = %d", widths[2])
	}
	long := Table{
		Columns: []Column{{"C", 0}},
		Rows:    []Row{{Cells: []string{strings.Repeat("x", 200)}}},
	}
	if w := long.colWidths()[0]; w != maxAutoWidth {
		t.Errorf("capped width = %d, want %d", w, maxAutoWidth)
	}
}
