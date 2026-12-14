package main

import (
	"regexp"
	"testing"
)

func TestVersionFormat(t *testing.T) {
	if Version == "" {
		t.Fatal("Version is empty")
	}
	matched, _ := regexp.MatchString(`^\d+\.\d+\.\d+$`, Version)
	if !matched {
		t.Errorf("Version %q is not Major.Minor.Build", Version)
	}
}
