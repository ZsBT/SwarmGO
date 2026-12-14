// Package settings holds the swarmgo configuration model.
// Settings are persisted as JSON in the swarm config "swarmgo_settings".
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"swarmgo/internal/theme"
)

// RegistryAuth holds login data for one external image repository.
type RegistryAuth struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
}

// Settings is the full swarmgo configuration.
type Settings struct {
	StacksDir   string         `json:"stacksDir"`
	Theme       string         `json:"theme"`
	Registries  []RegistryAuth `json:"registries"`
	RefreshSecs int            `json:"refreshSecs"`
}

// DefaultTheme is used when no theme is configured or the name is unknown.
const DefaultTheme = "grayscale"

// DefaultRefreshSecs is the default table refresh interval; 0 disables it.
const DefaultRefreshSecs = 10

// MaxRefreshSecs caps the refresh interval.
const MaxRefreshSecs = 3600

// ValidThemes lists the accepted theme names, derived from the theme
// package so the two can never drift apart again.
var ValidThemes = theme.Names()

// Default returns factory settings.
func Default() Settings {
	return Settings{StacksDir: ".", Theme: DefaultTheme, Registries: nil, RefreshSecs: DefaultRefreshSecs}
}

// IsValidTheme reports whether name is a known theme.
func IsValidTheme(name string) bool {
	for _, t := range ValidThemes {
		if t == name {
			return true
		}
	}
	return false
}

// Validate checks the settings for usable values.
func (s Settings) Validate() error {
	if strings.TrimSpace(s.StacksDir) == "" {
		return errors.New("stacks directory is empty")
	}
	if !IsValidTheme(s.Theme) {
		return fmt.Errorf("unknown theme: %q", s.Theme)
	}
	if s.RefreshSecs < 0 || s.RefreshSecs > MaxRefreshSecs {
		return fmt.Errorf("refresh must be 0-%d seconds", MaxRefreshSecs)
	}
	for i, r := range s.Registries {
		if strings.TrimSpace(r.Server) == "" {
			return fmt.Errorf("repository #%d has no server", i+1)
		}
	}
	return nil
}

// Marshal encodes settings as indented JSON.
func (s Settings) Marshal() ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}

// Unmarshal decodes settings, filling defaults for missing fields.
func Unmarshal(data []byte) (Settings, error) {
	s := Default()
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, err
	}
	if strings.TrimSpace(s.StacksDir) == "" {
		s.StacksDir = "."
	}
	if !IsValidTheme(s.Theme) {
		s.Theme = DefaultTheme
	}
	if s.RefreshSecs < 0 || s.RefreshSecs > MaxRefreshSecs {
		s.RefreshSecs = DefaultRefreshSecs
	}
	return s, nil
}
