package dockerx

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/settings"
)

func TestIsIngressMissing(t *testing.T) {
	daemonErr := errors.New("Error response from daemon: rpc error: code = FailedPrecondition desc = service needs ingress network, but no ingress network is present")
	if !isIngressMissing(daemonErr) {
		t.Error("daemon ingress error not recognized")
	}
	if isIngressMissing(errors.New("Error response from daemon: network not found")) {
		t.Error("other daemon error misclassified")
	}
	if isIngressMissing(nil) {
		t.Error("nil misclassified")
	}
}

func TestDisplayImage(t *testing.T) {
	if got := DisplayImage("nginx:1.25@sha256:abc"); got != "nginx:1.25" {
		t.Errorf("got %q", got)
	}
	if got := DisplayImage("nginx:1.25"); got != "nginx:1.25" {
		t.Errorf("got %q", got)
	}
}

func TestShortDigest(t *testing.T) {
	if got := ShortDigest("x@sha256:1234567890abcdef"); got != "12345678" {
		t.Errorf("got %q", got)
	}
	if got := ShortDigest("nginx:1.25"); got != "-" {
		t.Errorf("unpinned: got %q", got)
	}
	if got := ShortDigest("x@sha256:ab"); got != "-" {
		t.Errorf("short: got %q", got)
	}
}

func TestForceUpdateSpec(t *testing.T) {
	for _, start := range []uint64{0, 7} {
		spec := swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{ForceUpdate: start},
		}
		spec.TaskTemplate.ContainerSpec = &swarm.ContainerSpec{Image: "nginx:1.25@sha256:aaa"}
		if err := forceUpdateSpec(&spec); err != nil {
			t.Fatalf("forceUpdateSpec: %v", err)
		}
		if got := spec.TaskTemplate.ForceUpdate; got != start+1 {
			t.Errorf("ForceUpdate = %d, want %d", got, start+1)
		}
		if img := spec.TaskTemplate.ContainerSpec.Image; img != "nginx:1.25@sha256:aaa" {
			t.Errorf("image changed to %q", img)
		}
	}
}

func TestServiceInfoOf(t *testing.T) {
	replicas := uint64(4)
	svc := swarm.Service{ID: "s1"}
	svc.Spec.Name = "demo_web"
	svc.Spec.Labels = map[string]string{StackNamespaceLabel: "demo"}
	svc.Spec.TaskTemplate.ContainerSpec = &swarm.ContainerSpec{Image: "nginx:1.25@sha256:1234567890"}
	svc.Spec.Mode = swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}}
	tasks := []swarm.Task{
		{ServiceID: "s1", NodeID: "n1", DesiredState: "running", Status: swarm.TaskStatus{State: "running"}},
		{ServiceID: "s1", NodeID: "n2", DesiredState: "running", Status: swarm.TaskStatus{State: "pending"}},
		{ServiceID: "s1", NodeID: "n1", DesiredState: "shutdown", Status: swarm.TaskStatus{State: "shutdown"}},
	}
	got := ServiceInfoOf(svc, tasks, map[string]string{"n1": "alpha", "n2": "beta"})
	if got.ShortName != "web" || got.Stack != "demo" {
		t.Errorf("names: %+v", got)
	}
	if got.Image != "nginx:1.25" || got.Digest != "12345678" {
		t.Errorf("image: %+v", got)
	}
	if got.Expected != 4 || got.Actual != 1 {
		t.Errorf("counts: %+v", got)
	}
	if !got.Scalable || got.Global {
		t.Errorf("flags: %+v", got)
	}
	if got.Nodes != "alpha" {
		t.Errorf("nodes = %q", got.Nodes)
	}
}

func TestServiceInfoOfGlobal(t *testing.T) {
	svc := swarm.Service{ID: "s1"}
	svc.Spec.Name = "agent"
	svc.Spec.Mode = swarm.ServiceMode{Global: &swarm.GlobalService{}}
	got := ServiceInfoOf(svc, nil, nil)
	if !got.Global || got.Scalable || got.Stack != "-" || got.Nodes != "-" {
		t.Errorf("global: %+v", got)
	}
}

func TestParsePortInput(t *testing.T) {
	p, err := ParsePortInput("8080:80")
	if err != nil {
		t.Fatal(err)
	}
	if p.PublishedPort != 8080 || p.TargetPort != 80 || p.Protocol != "tcp" || p.PublishMode != "ingress" {
		t.Errorf("got %+v", p)
	}
	p, err = ParsePortInput("53:53/udp/host")
	if err != nil {
		t.Fatal(err)
	}
	if p.Protocol != "udp" || p.PublishMode != "host" {
		t.Errorf("got %+v", p)
	}
	for _, bad := range []string{"8080", "a:80", "8080:0", "0:80", "1:2:3", "80:80/fish", "80:80/tcp/nope"} {
		if _, err := ParsePortInput(bad); err == nil {
			t.Errorf("ParsePortInput(%q): expected error", bad)
		}
	}
}

func TestFormatPortInputRoundtrip(t *testing.T) {
	cases := []swarm.PortConfig{
		{TargetPort: 80, PublishedPort: 8080, Protocol: "tcp", PublishMode: "ingress"},
		{TargetPort: 53, PublishedPort: 53, Protocol: "udp", PublishMode: "ingress"},
		{TargetPort: 80, PublishedPort: 80, Protocol: "tcp", PublishMode: "host"},
	}
	for _, c := range cases {
		back, err := ParsePortInput(FormatPortInput(c))
		if err != nil {
			t.Fatalf("roundtrip %v: %v", c, err)
		}
		if back != c {
			t.Errorf("roundtrip: got %+v want %+v", back, c)
		}
	}
}

func TestParseMountInput(t *testing.T) {
	m, err := ParseMountInput("volume:data:/var/lib:ro")
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "volume" || m.Source != "data" || m.Target != "/var/lib" || !m.ReadOnly {
		t.Errorf("got %+v", m)
	}
	back, err := ParseMountInput(FormatMountInput(m))
	if err != nil || back != m {
		t.Errorf("roundtrip: %+v %v", back, err)
	}
	for _, bad := range []string{"x", "tmpfs::/tmp", "bind::/dst", "volume:a:", "bind:a:b:xx"} {
		if _, err := ParseMountInput(bad); err == nil {
			t.Errorf("ParseMountInput(%q): expected error", bad)
		}
	}
}

func TestRegistryHostOfImage(t *testing.T) {
	cases := map[string]string{
		"nginx":                       "",
		"library/nginx:1.25":          "",
		"reg.example.com/app:1":       "reg.example.com",
		"reg.example.com:5000/app":    "reg.example.com:5000",
		"localhost:5000/app@sha256:x": "localhost:5000",
		"user/app":                    "",
	}
	for in, want := range cases {
		if got := RegistryHostOfImage(in); got != want {
			t.Errorf("RegistryHostOfImage(%q) = %q want %q", in, got, want)
		}
	}
}

func TestFindRegistryAuth(t *testing.T) {
	regs := []settings.RegistryAuth{
		{Server: "https://reg.example.com/", Username: "u"},
		{Server: "docker.io", Username: "hub"},
	}
	if _, ok := FindRegistryAuth(regs, "reg.example.com/app:1"); !ok {
		t.Error("custom registry not matched")
	}
	if a, ok := FindRegistryAuth(regs, "nginx"); !ok || a.Username != "hub" {
		t.Errorf("hub match = %+v %v", a, ok)
	}
	if _, ok := FindRegistryAuth(regs, "other.io/app"); ok {
		t.Error("unexpected match")
	}
}

func TestEncodeRegistryAuth(t *testing.T) {
	enc, err := EncodeRegistryAuth(settings.RegistryAuth{Server: "s", Username: "u", Password: "p"})
	if err != nil || enc == "" {
		t.Fatalf("encode: %v %q", err, enc)
	}
	raw, err := base64.URLEncoding.DecodeString(enc)
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(enc)
	}
	if err != nil {
		t.Fatalf("not base64: %v", err)
	}
	if !strings.Contains(string(raw), `"username":"u"`) {
		t.Errorf("payload = %s", raw)
	}
}
