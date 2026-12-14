package tui

import (
	"strings"
	"testing"

	"swarmgo/internal/theme"
)

func TestSaveRefreshValidation(t *testing.T) {
	m := NewSettingsModel(theme.Get("grayscale"))
	m.refresh.SetValue("abc")
	msg := m.save()()
	st, ok := msg.(StatusMsg)
	if !ok {
		t.Fatalf("got %T", msg)
	}
	if !strings.Contains(st.Text, "0-3600") {
		t.Errorf("text = %q", st.Text)
	}
	m.refresh.SetValue("30")
	msg = m.save()()
	st, ok = msg.(StatusMsg)
	if !ok {
		t.Fatalf("got %T", msg)
	}
	if !strings.Contains(st.Text, "unreachable") {
		t.Errorf("want docker error after valid input, got %q", st.Text)
	}
	if m.working.RefreshSecs != 30 {
		t.Errorf("working = %d, want 30", m.working.RefreshSecs)
	}
}
