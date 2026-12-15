package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/settings"
	"swarmgo/internal/tui"
)

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	importAuths := flag.Bool("import-docker-auths", false, "import registries from docker config.json auths and exit")
	dockerConfig := flag.String("docker-config", "", "docker config.json path (default ~/.docker/config.json)")
	flag.Parse()
	if *showVersion {
		fmt.Println("swarmgo " + Version)
		return
	}
	if *importAuths {
		if err := runImportDockerAuths(*dockerConfig); err != nil {
			fmt.Fprintln(os.Stderr, "swarmgo:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "swarmgo:", err)
		os.Exit(1)
	}
}

// runImportDockerAuths merges the auths section of a docker config.json
// file into the stored settings' repositories, matching by server.
func runImportDockerAuths(configFlag string) error {
	path := dockerConfigPath(configFlag)
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	imported, skipped, err := settings.ParseDockerConfigAuths(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, w := range skipped {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	if len(imported) == 0 {
		return fmt.Errorf("no usable credentials in %s (auths section empty or behind a credential helper?)", path)
	}
	dockerCli, err := dockerx.New()
	if err != nil {
		return fmt.Errorf("docker unreachable: %w", err)
	}
	defer dockerCli.Close()
	current := settings.Default()
	if raw, err := dockerCli.LoadSettings(); err == nil {
		if s, err := settings.Unmarshal(raw); err != nil {
			return fmt.Errorf("stored settings corrupt: %w", err)
		} else {
			current = s
		}
	} else if !errors.Is(err, dockerx.ErrNoSettings) {
		return fmt.Errorf("load settings: %w", err)
	}
	merged, added, updated := settings.MergeRegistryAuths(current.Registries, imported)
	current.Registries = merged
	if err := current.Validate(); err != nil {
		return fmt.Errorf("merged settings invalid: %w", err)
	}
	out, err := current.Marshal()
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if err := dockerCli.SaveSettings(out); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	fmt.Printf("imported %d repositories from %s (%d added, %d updated)\n", len(imported), path, added, updated)
	return nil
}

// dockerConfigPath resolves the docker config file: the explicit flag,
// then $DOCKER_CONFIG/config.json, then ~/.docker/config.json. A leading
// ~ in the flag value expands to the home directory.
func dockerConfigPath(flagVal string) string {
	if flagVal != "" {
		if flagVal == "~" || strings.HasPrefix(flagVal, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				return filepath.Join(home, strings.TrimPrefix(flagVal, "~"))
			}
		}
		return flagVal
	}
	if dir := os.Getenv("DOCKER_CONFIG"); dir != "" {
		return filepath.Join(dir, "config.json")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".docker", "config.json")
	}
	return filepath.Join(".docker", "config.json")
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
