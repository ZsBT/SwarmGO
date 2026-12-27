package theme

import (
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	names := Names()
	if len(names) != 7 {
		t.Fatalf("len(Names()) = %d, want 7", len(names))
	}
	if names[0] != "grayscale" {
		t.Errorf("Names()[0] = %q, want grayscale default first", names[0])
	}
}

func TestGet(t *testing.T) {
	for _, n := range Names() {
		if got := Get(n); got.Name != n {
			t.Errorf("Get(%q).Name = %q", n, got.Name)
		}
	}
}

func TestGetUnknownFallsBack(t *testing.T) {
	if got := Get("nope"); got.Name != "grayscale" {
		t.Errorf("Get(nope).Name = %q, want grayscale", got.Name)
	}
}

func TestStatusColorsDistinct(t *testing.T) {
	colors := []string{
		string(StatusAvailable), string(StatusPaused),
		string(StatusDrain), string(StatusDown),
	}
	seen := map[string]bool{}
	for _, c := range colors {
		if c == "" {
			t.Fatal("empty status color")
		}
		if seen[c] {
			t.Errorf("duplicate status color %q", c)
		}
		seen[c] = true
	}
}

func TestStylesRender(t *testing.T) {
	for _, n := range Names() {
		st := Get(n).Styles()
		for name, style := range map[string]struct {
			render func(...string) string
		}{
			"Base":     {st.Base.Render},
			"Muted":    {st.Muted.Render},
			"Accent":   {st.Accent.Render},
			"Error":    {st.Error.Render},
			"Selected": {st.Selected.Render},
			"Inverse":  {st.Inverse.Render},
		} {
			if out := style.render("x"); !strings.Contains(out, "x") {
				t.Errorf("theme %s style %s dropped content: %q", n, name, out)
			}
		}
	}
}
