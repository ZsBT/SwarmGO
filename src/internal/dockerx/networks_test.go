package dockerx

import (
	"testing"

	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/swarm"
)

func TestIPv4Subnet(t *testing.T) {
	ipam := network.IPAM{Config: []network.IPAMConfig{{Subnet: "10.0.1.0/24"}}}
	if got := IPv4Subnet(ipam); got != "10.0.1.0/24" {
		t.Errorf("got %q", got)
	}
	mixed := network.IPAM{Config: []network.IPAMConfig{
		{Subnet: "fd00::/64"},
		{Subnet: "10.0.2.0/24"},
	}}
	if got := IPv4Subnet(mixed); got != "10.0.2.0/24" {
		t.Errorf("mixed: got %q", got)
	}
	if got := IPv4Subnet(network.IPAM{}); got != "-" {
		t.Errorf("empty: got %q", got)
	}
}

func TestNetworkInfoOf(t *testing.T) {
	n := network.Inspect{
		ID:         "abc",
		Name:       "demo_net",
		Driver:     "overlay",
		Attachable: true,
		IPAM:       network.IPAM{Config: []network.IPAMConfig{{Subnet: "10.0.9.0/24"}}},
		Labels:     map[string]string{StackNamespaceLabel: "demo"},
	}
	got := NetworkInfoOf(n)
	if got.Name != "demo_net" || got.Stack != "demo" || got.Subnet != "10.0.9.0/24" {
		t.Errorf("got %+v", got)
	}
	if !got.Attachable {
		t.Error("attachable lost")
	}
	plain := NetworkInfoOf(network.Inspect{Name: "x"})
	if plain.Stack != "-" || plain.Subnet != "-" {
		t.Errorf("defaults: %+v", plain)
	}
}

func TestServicesOnNetwork(t *testing.T) {
	svc := func(name string, targets ...string) swarm.Service {
		s := swarm.Service{}
		s.Spec.Name = name
		for _, target := range targets {
			s.Spec.TaskTemplate.Networks = append(s.Spec.TaskTemplate.Networks,
				swarm.NetworkAttachmentConfig{Target: target})
		}
		return s
	}
	services := []swarm.Service{
		svc("st_web", "netid1"),
		svc("st_db", "other"),
		svc("st_api", "net1"),
	}
	got := ServicesOnNetwork(services, "netid1", "net1")
	if len(got) != 2 || got[0] != "st_api" || got[1] != "st_web" {
		t.Fatalf("services = %v", got)
	}
	if got := ServicesOnNetwork(services, "noid", "noname"); len(got) != 0 {
		t.Fatalf("unattached = %v", got)
	}
}

func TestOverlayCreateOptions(t *testing.T) {
	opts := overlayCreateOptions()
	if opts.Driver != "overlay" || opts.Scope != "swarm" || !opts.Attachable {
		t.Errorf("opts = %+v, want overlay/swarm/attachable", opts)
	}
	if opts.Ingress {
		t.Error("ingress must stay false for a regular attachable network")
	}
}

func TestOverlayNetworkNames(t *testing.T) {
	list := []network.Inspect{
		{Name: "zeta", Driver: "overlay"},
		{Name: "bridge", Driver: "bridge"},
		{Name: "alpha", Driver: "overlay"},
		{Name: "hostnet", Driver: "host"},
		{Name: "nonet", Driver: "null"},
	}
	got := OverlayNetworkNames(list)
	if len(got) != 2 || got[0] != "alpha" || got[1] != "zeta" {
		t.Errorf("names = %v, want [alpha zeta]", got)
	}
	if got := OverlayNetworkNames(nil); len(got) != 0 {
		t.Errorf("empty list: %v", got)
	}
}

func TestCreateNetworkGuards(t *testing.T) {
	c := &Client{} // no daemon client
	if err := c.CreateNetwork("  "); err == nil {
		t.Error("empty name accepted")
	}
	if err := c.CreateNetwork("good_name"); err == nil {
		t.Error("nil client accepted without error")
	}
}

func TestFormatAttachable(t *testing.T) {
	if FormatAttachable(true) != "yes" || FormatAttachable(false) != "no" {
		t.Error("attachable format wrong")
	}
}
