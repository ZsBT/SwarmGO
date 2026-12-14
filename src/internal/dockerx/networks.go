package dockerx

import (
	"sort"
	"strings"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/network"
)

// StackNamespaceLabel marks resources created by a stack deploy.
const StackNamespaceLabel = "com.docker.stack.namespace"

// EndpointInfo is one container attached to a network.
type EndpointInfo struct {
	Name string
	IPv4 string
}

// NetworkInfo is one overlay network in display form.
type NetworkInfo struct {
	ID         string
	Name       string
	Stack      string
	Driver     string
	Attachable bool
	Subnet     string
	Containers []EndpointInfo
}

// ListOverlayNetworks returns all overlay networks ordered by name.
func (c *Client) ListOverlayNetworks() ([]NetworkInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	list, err := c.cli.NetworkList(ctx, network.ListOptions{
		Filters: filters.NewArgs(filters.Arg("driver", "overlay")),
	})
	if err != nil {
		return nil, err
	}
	out := make([]NetworkInfo, 0, len(list))
	for _, n := range list {
		if n.Driver != "overlay" {
			continue
		}
		out = append(out, NetworkInfoOf(n))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// NetworkInfoOf maps a network inspect document to display form.
func NetworkInfoOf(n network.Inspect) NetworkInfo {
	stack := n.Labels[StackNamespaceLabel]
	if stack == "" {
		stack = "-"
	}
	endpoints := make([]EndpointInfo, 0, len(n.Containers))
	for _, e := range n.Containers {
		endpoints = append(endpoints, EndpointInfo{Name: e.Name, IPv4: e.IPv4Address})
	}
	sort.Slice(endpoints, func(i, j int) bool { return endpoints[i].Name < endpoints[j].Name })
	return NetworkInfo{
		ID:         n.ID,
		Name:       n.Name,
		Stack:      stack,
		Driver:     n.Driver,
		Attachable: n.Attachable,
		Subnet:     IPv4Subnet(n.IPAM),
		Containers: endpoints,
	}
}

// IPv4Subnet returns the first IPv4 subnet of the IPAM config, or "-".
func IPv4Subnet(ipam network.IPAM) string {
	for _, c := range ipam.Config {
		if c.Subnet == "" || strings.Contains(c.Subnet, ":") {
			continue
		}
		return c.Subnet
	}
	return "-"
}

// FormatAttachable renders the attachable flag as yes/no.
func FormatAttachable(attachable bool) string {
	if attachable {
		return "yes"
	}
	return "no"
}

// RemoveNetwork deletes a network.
func (c *Client) RemoveNetwork(id string) error {
	ctx, cancel := c.ctx()
	defer cancel()
	return c.cli.NetworkRemove(ctx, id)
}
