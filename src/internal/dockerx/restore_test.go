package dockerx

import (
	"errors"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/swarm"
)

func restoreTestSpec(image string) swarm.ServiceSpec {
	return swarm.ServiceSpec{
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{Image: image},
		},
	}
}

func TestRestoreDigestPinnedPassthrough(t *testing.T) {
	var res ApplyResult
	out := restoreDigest("s", restoreTestSpec("img:1@sha256:aaa"), "auth",
		func(image, auth string) (string, error) {
			t.Error("lookup called for pinned image")
			return "", nil
		}, &res)
	if got := out.TaskTemplate.ContainerSpec.Image; got != "img:1@sha256:aaa" {
		t.Fatalf("image = %q", got)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

func TestRestoreDigestResolves(t *testing.T) {
	var res ApplyResult
	out := restoreDigest("s", restoreTestSpec("img:1"), "AUTH",
		func(image, auth string) (string, error) {
			if image != "img:1" || auth != "AUTH" {
				t.Errorf("lookup(%q, %q)", image, auth)
			}
			return "sha256:deadbeef", nil
		}, &res)
	if got := out.TaskTemplate.ContainerSpec.Image; got != "img:1@sha256:deadbeef" {
		t.Fatalf("image = %q", got)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

func TestRestoreDigestFailureWarns(t *testing.T) {
	var res ApplyResult
	out := restoreDigest("web", restoreTestSpec("img:1"), "",
		func(image, auth string) (string, error) {
			return "", errors.New("offline")
		}, &res)
	if got := out.TaskTemplate.ContainerSpec.Image; got != "img:1" {
		t.Fatalf("image = %q, want unpinned passthrough", got)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "web") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

func TestRestoreDigestEmptySkipped(t *testing.T) {
	var res ApplyResult
	lookup := func(image, auth string) (string, error) {
		t.Error("lookup called for empty image")
		return "", nil
	}
	out := restoreDigest("s", restoreTestSpec(""), "", lookup, &res)
	if got := out.TaskTemplate.ContainerSpec.Image; got != "" {
		t.Fatalf("image = %q", got)
	}
	nilSpec := swarm.ServiceSpec{}
	out = restoreDigest("s", nilSpec, "", lookup, &res)
	if out.TaskTemplate.ContainerSpec != nil {
		t.Fatal("nil container spec not preserved")
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}
