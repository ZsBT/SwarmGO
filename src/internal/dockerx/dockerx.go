// Package dockerx wraps the Moby SDK for swarmgo's needs:
// node listing and updates plus settings persistence in a swarm config.
package dockerx

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
)

// SettingsConfigName is the swarm config holding the swarmgo settings JSON.
const SettingsConfigName = "swarmgo_settings"

// ErrNoSettings is returned when the settings config does not exist yet.
var ErrNoSettings = errors.New("settings config not found")

// Client wraps the docker API client.
type Client struct {
	cli *client.Client
}

// New connects to the local docker socket.
func New() (*Client, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := cli.Ping(ctx); err != nil {
		_ = cli.Close()
		return nil, err
	}
	return &Client{cli: cli}, nil
}

// Close releases the client connection.
func (c *Client) Close() error {
	if c == nil || c.cli == nil {
		return nil
	}
	return c.cli.Close()
}

func (c *Client) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

// NodeInfo is one swarm node in display form.
type NodeInfo struct {
	ID           string
	Hostname     string
	Role         string // worker, manager
	PlatformOS   string
	PlatformArch string
	EngineLabels map[string]string
	State        string // ready, down, ...
	Availability string // active, pause, drain
	Manager      string
	Engine       string
	Labels       map[string]string
}

// ListNodes returns all swarm nodes ordered by hostname.
func (c *Client) ListNodes() ([]NodeInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	nodes, err := c.cli.NodeList(ctx, swarm.NodeListOptions{})
	if err != nil {
		return nil, err
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Description.Hostname < nodes[j].Description.Hostname
	})
	out := make([]NodeInfo, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, nodeInfoOf(n))
	}
	return out, nil
}

func nodeInfoOf(n swarm.Node) NodeInfo {
	labels := make(map[string]string, len(n.Spec.Annotations.Labels))
	for k, v := range n.Spec.Annotations.Labels {
		labels[k] = v
	}
	engineLabels := make(map[string]string, len(n.Description.Engine.Labels))
	for k, v := range n.Description.Engine.Labels {
		engineLabels[k] = v
	}
	return NodeInfo{
		ID:           n.ID,
		Hostname:     n.Description.Hostname,
		Role:         string(n.Spec.Role),
		PlatformOS:   n.Description.Platform.OS,
		PlatformArch: n.Description.Platform.Architecture,
		EngineLabels: engineLabels,
		State:        string(n.Status.State),
		Availability: string(n.Spec.Availability),
		Manager:      FormatManager(n),
		Engine:       n.Description.Engine.EngineVersion,
		Labels:       labels,
	}
}

// updateNode loads the node, applies mutate to its spec and writes it back.
func (c *Client) updateNode(id string, mutate func(*swarm.NodeSpec) error) error {
	ctx, cancel := c.ctx()
	defer cancel()
	nodes, err := c.cli.NodeList(ctx, swarm.NodeListOptions{})
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if n.ID != id {
			continue
		}
		spec := n.Spec
		if err := mutate(&spec); err != nil {
			return err
		}
		return c.cli.NodeUpdate(ctx, id, n.Version, spec)
	}
	return fmt.Errorf("node %q not found", id)
}

// SetAvailability changes the node availability (active, pause or drain).
func (c *Client) SetAvailability(id string, avail swarm.NodeAvailability) error {
	return c.updateNode(id, func(s *swarm.NodeSpec) error {
		s.Availability = avail
		return nil
	})
}

// SetLabel adds or changes one node label.
func (c *Client) SetLabel(id, key, value string) error {
	return c.updateNode(id, func(s *swarm.NodeSpec) error {
		if s.Labels == nil {
			s.Labels = map[string]string{}
		}
		s.Labels[key] = value
		return nil
	})
}

// RemoveLabel deletes one node label.
func (c *Client) RemoveLabel(id, key string) error {
	return c.updateNode(id, func(s *swarm.NodeSpec) error {
		delete(s.Labels, key)
		return nil
	})
}

// SetRole changes the node role (manager or worker).
func (c *Client) SetRole(id string, role swarm.NodeRole) error {
	return c.updateNode(id, func(s *swarm.NodeSpec) error {
		s.Role = role
		return nil
	})
}

// configAPI is the subset of the docker client used by the settings store.
type configAPI interface {
	ConfigList(ctx context.Context, options swarm.ConfigListOptions) ([]swarm.Config, error)
	ConfigInspectWithRaw(ctx context.Context, id string) (swarm.Config, []byte, error)
	ConfigCreate(ctx context.Context, config swarm.ConfigSpec) (swarm.ConfigCreateResponse, error)
	ConfigRemove(ctx context.Context, id string) error
}

var _ configAPI = (*client.Client)(nil)

// LoadSettings reads the settings JSON from the swarm config.
func (c *Client) LoadSettings() ([]byte, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	return loadSettingsData(ctx, c.cli)
}

// loadSettingsData implements LoadSettings against the config API.
func loadSettingsData(ctx context.Context, api configAPI) ([]byte, error) {
	list, err := api.ConfigList(ctx, swarm.ConfigListOptions{
		Filters: filters.NewArgs(filters.Arg("name", SettingsConfigName)),
	})
	if err != nil {
		return nil, err
	}
	for _, cfg := range list {
		if cfg.Spec.Name != SettingsConfigName {
			continue
		}
		// NOTE: the raw body is the whole inspect document; the payload is
		// the already base64-decoded Spec.Data.
		found, _, err := api.ConfigInspectWithRaw(ctx, cfg.ID)
		if err != nil {
			return nil, err
		}
		return found.Spec.Data, nil
	}
	return nil, ErrNoSettings
}

// SaveSettings writes the settings JSON to the swarm config,
// replacing the previous config of the same name.
func (c *Client) SaveSettings(data []byte) error {
	ctx, cancel := c.ctx()
	defer cancel()
	return saveSettingsData(ctx, c.cli, data)
}

// saveSettingsData implements SaveSettings against the config API.
func saveSettingsData(ctx context.Context, api configAPI, data []byte) error {
	_ = api.ConfigRemove(ctx, SettingsConfigName) // ignored: may not exist yet
	_, err := api.ConfigCreate(ctx, swarm.ConfigSpec{
		Annotations: swarm.Annotations{Name: SettingsConfigName},
		Data:        data,
	})
	return err
}

// StatusKind classifies a node for coloring.
type StatusKind int

const (
	// KindAvailable is a ready node with active availability (green).
	KindAvailable StatusKind = iota
	// KindPaused is a ready node with paused availability (yellow).
	KindPaused
	// KindDrain is a ready node with drain availability (blue).
	KindDrain
	// KindDown is a node that is not ready (red).
	KindDown
)

// ClassifyNode maps docker state and availability to a display kind.
func ClassifyNode(state, availability string) StatusKind {
	if !strings.EqualFold(state, "ready") {
		return KindDown
	}
	switch swarm.NodeAvailability(strings.ToLower(availability)) {
	case swarm.NodeAvailabilityPause:
		return KindPaused
	case swarm.NodeAvailabilityDrain:
		return KindDrain
	default:
		return KindAvailable
	}
}

// FormatManager renders the manager status cell: leader, reachability or "-".
func FormatManager(n swarm.Node) string {
	if n.ManagerStatus == nil {
		return "-"
	}
	if n.ManagerStatus.Leader {
		return "leader"
	}
	if r := string(n.ManagerStatus.Reachability); r != "" {
		return r
	}
	return "manager"
}

// SortedLabelKeys returns the label keys in alphabetical order.
func SortedLabelKeys(labels map[string]string) []string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// FormatLabels renders labels as "k=v, k2=v2" or "-" when empty.
func FormatLabels(labels map[string]string) string {
	keys := SortedLabelKeys(labels)
	if len(keys) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+labels[k])
	}
	return strings.Join(parts, ", ")
}

// ParseLabelKV parses a "key=value" label definition.
func ParseLabelKV(s string) (string, string, error) {
	key, value, ok := strings.Cut(s, "=")
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if !ok || key == "" || value == "" {
		return "", "", fmt.Errorf("expected key=value, got %q", s)
	}
	return key, value, nil
}
