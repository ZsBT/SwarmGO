package dockerx

import (
	"testing"

	"github.com/docker/docker/api/types/network"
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
		Containers: map[string]network.EndpointResource{
			"1": {Name: "web.1", IPv4Address: "10.0.9.2/24"},
			"2": {Name: "db.1", IPv4Address: "10.0.9.3/24"},
		},
	}
	got := NetworkInfoOf(n)
	if got.Name != "demo_net" || got.Stack != "demo" || got.Subnet != "10.0.9.0/24" {
		t.Errorf("got %+v", got)
	}
	if !got.Attachable {
		t.Error("attachable lost")
	}
	if len(got.Containers) != 2 || got.Containers[0].Name != "db.1" {
		t.Errorf("containers = %+v, want sorted by name", got.Containers)
	}
	plain := NetworkInfoOf(network.Inspect{Name: "x"})
	if plain.Stack != "-" || plain.Subnet != "-" {
		t.Errorf("defaults: %+v", plain)
	}
}

func TestFormatAttachable(t *testing.T) {
	if FormatAttachable(true) != "yes" || FormatAttachable(false) != "no" {
		t.Error("attachable format wrong")
	}
}
