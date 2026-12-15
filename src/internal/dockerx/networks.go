package dockerx

import (
	"sort"
	"strings"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/swarm"
)

// StackNamespaceLabel marks resources created by a stack deploy.
const StackNamespaceLabel = "com.docker.stack.namespace"

// NetworkInfo is one overlay network in display form.
type NetworkInfo struct {
	ID         string
	Name       string
	Stack      string
	Driver     string
	Attachable bool
	Subnet     string
	Services   []string
}

// ListOverlayNetworks returns all overlay networks ordered by name,
// with the names of their attached services.
func (c *Client) ListOverlayNetworks() ([]NetworkInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	list, err := c.cli.NetworkList(ctx, network.ListOptions{
		Filters: filters.NewArgs(filters.Arg("driver", "overlay")),
	})
	if err != nil {
		return nil, err
	}
	services, err := c.cli.ServiceList(ctx, swarm.ServiceListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]NetworkInfo, 0, len(list))
	for _, n := range list {
		if n.Driver != "overlay" {
			continue
		}
		info := NetworkInfoOf(n)
		info.Services = ServicesOnNetwork(services, n.ID, n.Name)
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ServicesOnNetwork returns the sorted names of the services attached to
// a network, matching attachments by network ID or name.
func ServicesOnNetwork(services []swarm.Service, netID, netName string) []string {
	var out []string
	for _, s := range services {
		for _, att := range s.Spec.TaskTemplate.Networks {
			if att.Target == netID || att.Target == netName {
				out = append(out, s.Spec.Name)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// NetworkInfoOf maps a network inspect document to display form.
func NetworkInfoOf(n network.Inspect) NetworkInfo {
	stack := n.Labels[StackNamespaceLabel]
	if stack == "" {
		stack = "-"
	}
	return NetworkInfo{
		ID:         n.ID,
		Name:       n.Name,
		Stack:      stack,
		Driver:     n.Driver,
		Attachable: n.Attachable,
		Subnet:     IPv4Subnet(n.IPAM),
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
