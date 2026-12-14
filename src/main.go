package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/settings"
	"swarmgo/internal/tui"
)

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("swarmgo " + Version)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "swarmgo:", err)
		os.Exit(1)
	}
}

func run() error {
	dockerCli, dockerErr := dockerx.New()
	if dockerCli != nil {
		defer dockerCli.Close()
	}
	initial, loaded := settings.Default(), false
	if dockerCli != nil {
		if s, ok := loadSavedSettings(dockerCli); ok {
			initial, loaded = s, true
		}
	}
	p := tea.NewProgram(tui.New(dockerCli, dockerErr, initial, loaded), tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// loadSavedSettings reads the persisted settings; ok is false when there are
// none yet or they cannot be used.
func loadSavedSettings(d *dockerx.Client) (settings.Settings, bool) {
	raw, err := d.LoadSettings()
	if err != nil {
		return settings.Settings{}, false
	}
	s, err := settings.Unmarshal(raw)
	if err != nil {
		return settings.Settings{}, false
	}
	return s, true
}
