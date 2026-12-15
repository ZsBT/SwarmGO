package main

import (
	"path/filepath"
	"testing"
)

func TestDockerConfigPathFlagWins(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", "/env/docker")
	t.Setenv("HOME", "/home/test")
	if got := dockerConfigPath("/flag/config.json"); got != "/flag/config.json" {
		t.Errorf("got %q, want /flag/config.json", got)
	}
}

func TestDockerConfigPathTilde(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", "")
	t.Setenv("HOME", "/home/test")
	want := filepath.Join("/home/test", ".docker", "config.json")
	if got := dockerConfigPath("~/.docker/config.json"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDockerConfigPathEnv(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", "/env/docker")
	want := filepath.Join("/env/docker", "config.json")
	if got := dockerConfigPath(""); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDockerConfigPathDefault(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", "")
	t.Setenv("HOME", "/home/test")
	want := filepath.Join("/home/test", ".docker", "config.json")
	if got := dockerConfigPath(""); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
