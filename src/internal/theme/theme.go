// Package theme provides the configurable TUI color themes.
package theme

import "github.com/charmbracelet/lipgloss"

// Node status colors stay semantic in every theme:
// green = available, yellow = paused, blue = drain, red = down/error.
var (
	StatusAvailable = lipgloss.Color("#98C379")
	StatusPaused    = lipgloss.Color("#E5C07B")
	StatusDrain     = lipgloss.Color("#61AFEF")
	StatusDown      = lipgloss.Color("#E06C75")
)

// Theme holds the chrome colors of one color scheme.
type Theme struct {
	Name       string
	Text       lipgloss.Color
	Muted      lipgloss.Color
	Border     lipgloss.Color
	Accent     lipgloss.Color
	SelectedBG lipgloss.Color
}

var themes = map[string]Theme{
	"grayscale": {
		Name: "grayscale", Text: "#E0E0E0", Muted: "#808080",
		Border: "#606060", Accent: "#FFFFFF", SelectedBG: "#404040",
	},
	"blue": {
		Name: "blue", Text: "#D0E0FF", Muted: "#5B7FBF",
		Border: "#2E5AAC", Accent: "#7AA2F7", SelectedBG: "#1E3A5F",
	},
	"green": {
		Name: "green", Text: "#D0F0D8", Muted: "#5FA87A",
		Border: "#2E8B57", Accent: "#98C379", SelectedBG: "#1E4A32",
	},
	"red": {
		Name: "red", Text: "#FFD8D8", Muted: "#BF6B6B",
		Border: "#AC2E2E", Accent: "#F27A7A", SelectedBG: "#5F1E1E",
	},
	"purple": {
		Name: "purple", Text: "#E4D8FF", Muted: "#8F7ABF",
		Border: "#6A4EAC", Accent: "#BB9AF7", SelectedBG: "#3A2A5F",
	},
	"yellow": {
		Name: "yellow", Text: "#FFF3D0", Muted: "#BFA45B",
		Border: "#A8842E", Accent: "#F2CE5F", SelectedBG: "#4A3C1C",
	},
	"orange": {
		Name: "orange", Text: "#FFE4CC", Muted: "#BF8A5B",
		Border: "#AC622E", Accent: "#F2995F", SelectedBG: "#4A2E1C",
	},
}

// Names returns the theme names in stable order.
func Names() []string {
	return []string{"grayscale", "blue", "green", "red", "purple", "yellow", "orange"}
}

// Get returns the named theme, falling back to grayscale for unknown names.
func Get(name string) Theme {
	if t, ok := themes[name]; ok {
		return t
	}
	return themes["grayscale"]
}

// Styles holds the shared lipgloss styles built from a Theme.
type Styles struct {
	Base       lipgloss.Style
	Muted      lipgloss.Style
	Accent     lipgloss.Style
	Error      lipgloss.Style
	Selected   lipgloss.Style
	MenuActive lipgloss.Style
	Box        lipgloss.Style
	Inverse    lipgloss.Style
}

// Styles builds the shared styles for the theme.
func (t Theme) Styles() Styles {
	return Styles{
		Base:     lipgloss.NewStyle().Foreground(t.Text),
		Muted:    lipgloss.NewStyle().Foreground(t.Muted),
		Accent:   lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
		Error:    lipgloss.NewStyle().Foreground(StatusDown).Bold(true),
		Selected: lipgloss.NewStyle().Background(t.SelectedBG).Bold(true),
		MenuActive: lipgloss.NewStyle().
			Background(t.SelectedBG).
			Foreground(t.Accent).
			Bold(true),
		Box: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(t.Border).
			Padding(1, 2),
		// Inverse is a dark-on-light highlight that stays readable even
		// where a colored foreground alone is hard to see.
		Inverse: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#000000")).
			Background(t.Text),
	}
}
