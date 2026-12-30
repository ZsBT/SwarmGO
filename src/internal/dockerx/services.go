package dockerx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/api/types/swarm"
)

// ingressHint tells how to recreate a missing ingress network by hand.
const ingressHint = "ingress network missing; recreate it with: docker network create --driver overlay --ingress ingress"

// isIngressMissing reports whether err is the daemon refusing a service
// with published ports because the ingress network is gone.
func isIngressMissing(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no ingress network is present")
}

// ensureIngressNetwork creates the default ingress network. A concurrent
// creation winning the race counts as success.
func (c *Client) ensureIngressNetwork(ctx context.Context) error {
	_, err := c.cli.NetworkCreate(ctx, "ingress", network.CreateOptions{
		Driver:  "overlay",
		Scope:   "swarm",
		Ingress: true,
	})
	if err != nil && strings.Contains(err.Error(), "already exists") {
		return nil
	}
	return err
}

// createService creates a service, recreating a missing ingress network
// and retrying once before giving up.
func (c *Client) createService(ctx context.Context, spec swarm.ServiceSpec, auth string) error {
	_, err := c.cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{EncodedRegistryAuth: auth})
	if !isIngressMissing(err) {
		return err
	}
	if ierr := c.ensureIngressNetwork(ctx); ierr != nil {
		return fmt.Errorf("%w (%s)", err, ingressHint)
	}
	_, err = c.cli.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{EncodedRegistryAuth: auth})
	return err
}

// updateService updates a service, recreating a missing ingress network
// and retrying once before giving up.
func (c *Client) updateService(ctx context.Context, id string, version swarm.Version, spec swarm.ServiceSpec, auth string) error {
	_, err := c.cli.ServiceUpdate(ctx, id, version, spec, swarm.ServiceUpdateOptions{EncodedRegistryAuth: auth})
	if !isIngressMissing(err) {
		return err
	}
	if ierr := c.ensureIngressNetwork(ctx); ierr != nil {
		return fmt.Errorf("%w (%s)", err, ingressHint)
	}
	_, err = c.cli.ServiceUpdate(ctx, id, version, spec, swarm.ServiceUpdateOptions{EncodedRegistryAuth: auth})
	return err
}

// ServiceInfo is one service in display form.
type ServiceInfo struct {
	ID        string
	Name      string
	ShortName string
	Stack     string
	Image     string // display form without digest
	FullImage string // spec image as stored
	Digest    string // first 8 digest chars or "-"
	Expected  uint64
	Actual    int
	Global    bool
	Scalable  bool
	Nodes     string
}

// TaskInfo is one service task in display form.
type TaskInfo struct {
	Time  string
	Node  string
	State string
	Err   string
}

// ListServices returns all services with replica counts and node names.
func (c *Client) ListServices() ([]ServiceInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	services, err := c.cli.ServiceList(ctx, swarm.ServiceListOptions{})
	if err != nil {
		return nil, err
	}
	tasks, err := c.cli.TaskList(ctx, swarm.TaskListOptions{})
	if err != nil {
		return nil, err
	}
	nodes, err := c.ListNodes()
	if err != nil {
		return nil, err
	}
	hostnames := make(map[string]string, len(nodes))
	for _, n := range nodes {
		hostnames[n.ID] = n.Hostname
	}
	byService := map[string][]swarm.Task{}
	for _, t := range tasks {
		byService[t.ServiceID] = append(byService[t.ServiceID], t)
	}
	sort.Slice(services, func(i, j int) bool { return services[i].Spec.Name < services[j].Spec.Name })
	out := make([]ServiceInfo, 0, len(services))
	for _, s := range services {
		out = append(out, ServiceInfoOf(s, byService[s.ID], hostnames))
	}
	return out, nil
}

// ServiceInfoOf maps a service plus its tasks to display form.
func ServiceInfoOf(svc swarm.Service, tasks []swarm.Task, hostnames map[string]string) ServiceInfo {
	name := svc.Spec.Name
	stack := svc.Spec.Labels[StackNamespaceLabel]
	short := name
	if stack == "" {
		stack = "-"
	} else {
		short = strings.TrimPrefix(name, stack+"_")
	}
	running := 0
	desired := 0
	nodeSet := map[string]bool{}
	for _, t := range tasks {
		if t.DesiredState == "running" {
			desired++
		}
		if t.Status.State == "running" {
			running++
			nodeSet[t.NodeID] = true
		}
	}
	var hostList []string
	for id := range nodeSet {
		if h, ok := hostnames[id]; ok {
			hostList = append(hostList, h)
		} else if id != "" {
			hostList = append(hostList, id[:min(8, len(id))])
		}
	}
	sort.Strings(hostList)
	nodes := strings.Join(hostList, ", ")
	if nodes == "" {
		nodes = "-"
	}
	info := ServiceInfo{
		ID: svc.ID, Name: name, ShortName: short, Stack: stack,
		Image:     DisplayImage(containerImage(svc.Spec)),
		FullImage: containerImage(svc.Spec),
		Digest:    ShortDigest(containerImage(svc.Spec)),
		Actual:    running, Nodes: nodes,
	}
	switch {
	case svc.Spec.Mode.Replicated != nil:
		info.Scalable = true
		info.Expected = 1
		if svc.Spec.Mode.Replicated.Replicas != nil {
			info.Expected = *svc.Spec.Mode.Replicated.Replicas
		}
	case svc.Spec.Mode.Global != nil:
		info.Global = true
		info.Expected = uint64(desired)
	default: // jobs and exotic modes: read-only counts
		info.Global = true
		info.Expected = uint64(desired)
	}
	return info
}

// containerImage returns the container image or "" for exotic services.
func containerImage(spec swarm.ServiceSpec) string {
	if spec.TaskTemplate.ContainerSpec == nil {
		return ""
	}
	return spec.TaskTemplate.ContainerSpec.Image
}

// InspectService returns the full service record.
func (c *Client) InspectService(id string) (swarm.Service, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	svc, _, err := c.cli.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{})
	return svc, err
}

// ServiceTasks returns the tasks of one service, newest first.
func (c *Client) ServiceTasks(id string) ([]TaskInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	tasks, err := c.cli.TaskList(ctx, swarm.TaskListOptions{
		Filters: filters.NewArgs(filters.Arg("service", id)),
	})
	if err != nil {
		return nil, err
	}
	nodes, err := c.ListNodes()
	if err != nil {
		return nil, err
	}
	hostnames := make(map[string]string, len(nodes))
	for _, n := range nodes {
		hostnames[n.ID] = n.Hostname
	}
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].Status.Timestamp.After(tasks[j].Status.Timestamp)
	})
	out := make([]TaskInfo, 0, len(tasks))
	for _, t := range tasks {
		node := hostnames[t.NodeID]
		if node == "" {
			node = "-"
		}
		out = append(out, TaskInfo{
			Time:  t.Status.Timestamp.Local().Format("2006-01-02 15:04:05"),
			Node:  node,
			State: string(t.Status.State),
			Err:   t.Status.Err,
		})
	}
	return out, nil
}

// UpdateService inspects the service, applies mutate and writes it back.
func (c *Client) UpdateService(id, encodedAuth string, mutate func(*swarm.ServiceSpec) error) error {
	ctx, cancel := c.ctx()
	defer cancel()
	svc, _, err := c.cli.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{})
	if err != nil {
		return err
	}
	spec := svc.Spec
	if err := mutate(&spec); err != nil {
		return err
	}
	return c.updateService(ctx, id, svc.Version, spec, encodedAuth)
}

// containerSpecOf returns the container spec or an error for exotic services.
func containerSpecOf(spec *swarm.ServiceSpec) (*swarm.ContainerSpec, error) {
	if spec.TaskTemplate.ContainerSpec == nil {
		return nil, fmt.Errorf("service has no container spec")
	}
	return spec.TaskTemplate.ContainerSpec, nil
}

// ScaleService sets the replica count of a replicated service.
func (c *Client) ScaleService(id string, replicas uint64) error {
	return c.UpdateService(id, "", func(spec *swarm.ServiceSpec) error {
		if spec.Mode.Replicated == nil {
			return fmt.Errorf("global services cannot be scaled")
		}
		if spec.Mode.Replicated.Replicas == nil {
			spec.Mode.Replicated.Replicas = new(uint64)
		}
		*spec.Mode.Replicated.Replicas = replicas
		return nil
	})
}

// forceUpdateSpec bumps the ForceUpdate counter so the daemon rolls the
// service tasks even though no other spec field changes.
func forceUpdateSpec(spec *swarm.ServiceSpec) error {
	spec.TaskTemplate.ForceUpdate++
	return nil
}

// ForceUpdateService forces a service rollout without changing its spec,
// like `docker service update --force`.
func (c *Client) ForceUpdateService(id string) error {
	return c.UpdateService(id, "", forceUpdateSpec)
}

// SetServiceImage changes the service image.
func (c *Client) SetServiceImage(id, image, encodedAuth string) error {
	return c.UpdateService(id, encodedAuth, func(spec *swarm.ServiceSpec) error {
		cs, err := containerSpecOf(spec)
		if err != nil {
			return err
		}
		cs.Image = image
		return nil
	})
}

// RemoveService deletes a service.
func (c *Client) RemoveService(id string) error {
	ctx, cancel := c.ctx()
	defer cancel()
	return c.cli.ServiceRemove(ctx, id)
}

// ServiceLogStream opens a following log stream with tail lines of history.
func (c *Client) ServiceLogStream(ctx context.Context, id string, tail int) (io.ReadCloser, error) {
	return c.cli.ServiceLogs(ctx, id, container.LogsOptions{
		ShowStdout: true, ShowStderr: true, Follow: true, Tail: strconv.Itoa(tail),
	})
}

// digestCheckTimeout is the generous bound for interactive update checks;
// registry lookups through the daemon can be slow.
const digestCheckTimeout = 60 * time.Second

// distAPI is the distribution lookup subset used for digest resolution.
type distAPI interface {
	DistributionInspect(ctx context.Context, image, encodedAuth string) (registry.DistributionInspect, error)
}

// LatestDigest returns the registry digest (sha256:...) of an image tag,
// failing fast on the default client timeout (used by deploy restore).
func (c *Client) LatestDigest(image, encodedAuth string) (string, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	return resolveDigest(ctx, c.cli, image, encodedAuth, 10*time.Second)
}

// LatestDigestCheck resolves like LatestDigest but waits longer, for the
// interactive update check.
func (c *Client) LatestDigestCheck(image, encodedAuth string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), digestCheckTimeout)
	defer cancel()
	return resolveDigest(ctx, c.cli, image, encodedAuth, digestCheckTimeout)
}

// resolveDigest runs the lookup, translating timeouts into a hinted error.
func resolveDigest(ctx context.Context, api distAPI, image, encodedAuth string, timeout time.Duration) (string, error) {
	inspect, err := api.DistributionInspect(ctx, image, encodedAuth)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("registry lookup for %q timed out after %s (daemon cannot reach the registry or is slow): %w", image, timeout, err)
		}
		return "", err
	}
	return inspect.Descriptor.Digest.String(), nil
}

// DisplayImage strips the @sha256:... suffix from an image reference.
func DisplayImage(spec string) string {
	if i := strings.Index(spec, "@"); i >= 0 {
		return spec[:i]
	}
	return spec
}

// ShortDigest returns the first 8 digest chars, or "-" when unpinned.
func ShortDigest(spec string) string {
	i := strings.Index(spec, "@")
	if i < 0 {
		return "-"
	}
	digest := strings.TrimPrefix(spec[i+1:], "sha256:")
	if len(digest) < 8 {
		return "-"
	}
	return digest[:8]
}

// ParsePortInput parses "PUB:TGT[/proto][/mode]".
func ParsePortInput(s string) (swarm.PortConfig, error) {
	var pc swarm.PortConfig
	segs := strings.Split(s, "/")
	if len(segs) > 3 {
		return pc, fmt.Errorf("expected PUB:TGT[/proto][/mode], got %q", s)
	}
	ports := strings.Split(segs[0], ":")
	if len(ports) != 2 {
		return pc, fmt.Errorf("expected PUB:TGT[/proto][/mode], got %q", s)
	}
	pub, err := strconv.ParseUint(strings.TrimSpace(ports[0]), 10, 32)
	if err != nil || pub == 0 || pub > 65535 {
		return pc, fmt.Errorf("bad published port in %q", s)
	}
	tgt, err := strconv.ParseUint(strings.TrimSpace(ports[1]), 10, 32)
	if err != nil || tgt == 0 || tgt > 65535 {
		return pc, fmt.Errorf("bad target port in %q", s)
	}
	pc.TargetPort = uint32(tgt)
	pc.PublishedPort = uint32(pub)
	pc.Protocol = "tcp"
	pc.PublishMode = "ingress"
	if len(segs) >= 2 && segs[1] != "" {
		switch strings.ToLower(segs[1]) {
		case "tcp", "udp", "sctp":
			pc.Protocol = swarm.PortConfigProtocol(strings.ToLower(segs[1]))
		default:
			return pc, fmt.Errorf("bad protocol in %q", s)
		}
	}
	if len(segs) == 3 && segs[2] != "" {
		switch strings.ToLower(segs[2]) {
		case "ingress", "host":
			pc.PublishMode = swarm.PortConfigPublishMode(strings.ToLower(segs[2]))
		default:
			return pc, fmt.Errorf("bad mode in %q", s)
		}
	}
	return pc, nil
}

// FormatPortInput renders a port in input form.
func FormatPortInput(p swarm.PortConfig) string {
	s := strconv.FormatUint(uint64(p.PublishedPort), 10) + ":" +
		strconv.FormatUint(uint64(p.TargetPort), 10)
	if p.Protocol != "" && p.Protocol != "tcp" {
		s += "/" + string(p.Protocol)
	}
	if p.PublishMode != "" && p.PublishMode != "ingress" {
		if p.Protocol == "" || p.Protocol == "tcp" {
			s += "/tcp"
		}
		s += "/" + string(p.PublishMode)
	}
	return s
}

// ParseMountInput parses "type:src:dst[:ro]".
func ParseMountInput(s string) (mount.Mount, error) {
	var m mount.Mount
	segs := strings.Split(s, ":")
	if len(segs) < 3 || len(segs) > 4 {
		return m, fmt.Errorf("expected type:src:dst[:ro], got %q", s)
	}
	switch segs[0] {
	case "bind", "volume":
		m.Type = mount.Type(segs[0])
	default:
		return m, fmt.Errorf("mount type must be bind or volume, got %q", s)
	}
	m.Source = segs[1]
	m.Target = segs[2]
	if m.Source == "" || m.Target == "" {
		return m, fmt.Errorf("expected type:src:dst[:ro], got %q", s)
	}
	if len(segs) == 4 {
		switch strings.ToLower(segs[3]) {
		case "ro":
			m.ReadOnly = true
		case "rw":
		default:
			return m, fmt.Errorf("bad mount option in %q", s)
		}
	}
	return m, nil
}

// FormatMountInput renders a mount in input form.
func FormatMountInput(m mount.Mount) string {
	s := string(m.Type) + ":" + m.Source + ":" + m.Target
	if m.ReadOnly {
		s += ":ro"
	}
	return s
}
