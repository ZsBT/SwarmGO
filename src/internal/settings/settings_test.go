package settings

import (
	"testing"

	"swarmgo/internal/theme"
)

func TestDefault(t *testing.T) {
	s := Default()
	if s.StacksDir != "." {
		t.Errorf("StacksDir = %q, want %q", s.StacksDir, ".")
	}
	if s.Theme != DefaultTheme {
		t.Errorf("Theme = %q, want %q", s.Theme, DefaultTheme)
	}
	if len(s.Registries) != 0 {
		t.Errorf("Registries len = %d, want 0", len(s.Registries))
	}
	if s.RefreshSecs != DefaultRefreshSecs {
		t.Errorf("RefreshSecs = %d, want %d", s.RefreshSecs, DefaultRefreshSecs)
	}
}

func TestUnmarshalFillsDefaults(t *testing.T) {
	s, err := Unmarshal([]byte(`{}`))
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if s.StacksDir != "." || s.Theme != DefaultTheme {
		t.Errorf("got %+v, want defaults", s)
	}
}

func TestUnmarshalKeepsValues(t *testing.T) {
	s, err := Unmarshal([]byte(`{"stacksDir":"/x","theme":"blue"}`))
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if s.StacksDir != "/x" || s.Theme != "blue" {
		t.Errorf("got %+v", s)
	}
}

func TestUnmarshalBadThemeFallsBack(t *testing.T) {
	s, err := Unmarshal([]byte(`{"theme":"nope"}`))
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if s.Theme != DefaultTheme {
		t.Errorf("Theme = %q, want %q", s.Theme, DefaultTheme)
	}
}

func TestUnmarshalInvalidJSON(t *testing.T) {
	if _, err := Unmarshal([]byte(`{oops`)); err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestRoundtrip(t *testing.T) {
	in := Settings{
		StacksDir: "/stacks",
		Theme:     "red",
		Registries: []RegistryAuth{
			{Server: "reg.example.com", Username: "u", Password: "p"},
		},
	}
	data, err := in.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	out, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if out.StacksDir != in.StacksDir || out.Theme != in.Theme {
		t.Errorf("got %+v, want %+v", out, in)
	}
	if len(out.Registries) != 1 || out.Registries[0] != in.Registries[0] {
		t.Errorf("registries = %+v, want %+v", out.Registries, in.Registries)
	}
}

func TestRefreshSecsPersistence(t *testing.T) {
	s, _ := Unmarshal([]byte(`{}`))
	if s.RefreshSecs != DefaultRefreshSecs {
		t.Errorf("default = %d", s.RefreshSecs)
	}
	s, _ = Unmarshal([]byte(`{"refreshSecs":0}`))
	if s.RefreshSecs != 0 {
		t.Errorf("explicit 0 = %d", s.RefreshSecs)
	}
	s, _ = Unmarshal([]byte(`{"refreshSecs":-3}`))
	if s.RefreshSecs != DefaultRefreshSecs {
		t.Errorf("invalid = %d", s.RefreshSecs)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		s       Settings
		wantErr bool
	}{
		{"valid", Settings{StacksDir: ".", Theme: "green"}, false},
		{"empty dir", Settings{StacksDir: "  ", Theme: "green"}, true},
		{"bad theme", Settings{StacksDir: ".", Theme: "nope"}, true},
		{"refresh 0 disables", Settings{StacksDir: ".", Theme: "blue", RefreshSecs: 0}, false},
		{"bad refresh", Settings{StacksDir: ".", Theme: "blue", RefreshSecs: -1}, true},
		{"refresh too big", Settings{StacksDir: ".", Theme: "blue", RefreshSecs: MaxRefreshSecs + 1}, true},
		{"repo without server", Settings{StacksDir: ".", Theme: "blue",
			Registries: []RegistryAuth{{Username: "u"}}}, true},
	}
	for _, c := range cases {
		err := c.s.Validate()
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", c.name, err, c.wantErr)
		}
	}
}

func TestIsValidTheme(t *testing.T) {
	for _, n := range ValidThemes {
		if !IsValidTheme(n) {
			t.Errorf("IsValidTheme(%q) = false", n)
		}
	}
	if IsValidTheme("nope") {
		t.Error("IsValidTheme(nope) = true")
	}
}

func TestValidThemesMatchThemePackage(t *testing.T) {
	for _, n := range theme.Names() {
		if !IsValidTheme(n) {
			t.Errorf("selectable theme %q rejected by settings validation", n)
		}
	}
}
