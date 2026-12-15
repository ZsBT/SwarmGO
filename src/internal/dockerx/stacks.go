package dockerx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/compose"
)

// StackInfo is one stack in display form.
type StackInfo struct {
	Name     string
	Path     string
	Expected int // -1 on load error
	Actual   int // -1 when unknown (no docker)
	LoadErr  error
}

// StackState classifies a stack for coloring.
type StackState int

const (
	// StackOK has all services created (green).
	StackOK StackState = iota
	// StackPartial misses at least one service (yellow).
	StackPartial
	// StackMissing has no services created (red).
	StackMissing
	// StackError has an unloadable compose file (red).
	StackError
	// StackUnknown cannot reach docker (muted).
	StackUnknown
)

// ClassifyStack maps counts to a display state.
func ClassifyStack(s StackInfo) StackState {
	if s.LoadErr != nil || s.Expected < 0 {
		return StackError
	}
	if s.Actual < 0 {
		return StackUnknown
	}
	if s.Actual == 0 {
		return StackMissing
	}
	if s.Actual < s.Expected {
		return StackPartial
	}
	return StackOK
}

// StackStateText renders the state word.
func StackStateText(st StackState) string {
	switch st {
	case StackOK:
		return "ok"
	case StackPartial:
		return "partial"
	case StackMissing:
		return "missing"
	case StackError:
		return "error"
	default:
		return "unknown"
	}
}

// GroupByStack counts services per stack label.
func GroupByStack(services []swarm.Service) map[string]int {
	out := map[string]int{}
	for _, s := range services {
		if stack, ok := s.Spec.Labels[StackNamespaceLabel]; ok && stack != "" {
			out[stack]++
		}
	}
	return out
}

// ListStacks returns all stacks with expected and actual service counts.
func (c *Client) ListStacks(dir string) ([]StackInfo, error) {
	files, err := compose.ListStackFiles(dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := c.ctx()
	defer cancel()
	services, err := c.cli.ServiceList(ctx, swarm.ServiceListOptions{})
	if err != nil {
		return nil, err
	}
	counts := GroupByStack(services)
	out := make([]StackInfo, 0, len(files))
	for _, sf := range files {
		info := StackInfo{Name: sf.Name, Path: sf.Path, Actual: counts[sf.Name]}
		if f, err := compose.Load(sf.Path); err != nil {
			info.Expected = -1
			info.LoadErr = err
		} else {
			info.Expected = len(f.ServiceNames())
			if verr := f.ValidateStack(); verr != nil {
				info.LoadErr = verr
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// PlanView snapshots the cluster state for deploy planning.
func (c *Client) PlanView() (compose.DaemonView, error) {
	var view compose.DaemonView
	ctx, cancel := c.ctx()
	defer cancel()
	services, err := c.cli.ServiceList(ctx, swarm.ServiceListOptions{})
	if err != nil {
		return view, err
	}
	view.Services = map[string]compose.ServiceView{}
	for _, s := range services {
		view.Services[s.Spec.Name] = compose.ServiceView{ID: s.ID, Version: s.Version, Spec: s.Spec}
	}
	networks, err := c.cli.NetworkList(ctx, network.ListOptions{})
	if err != nil {
		return view, err
	}
	view.Networks = map[string]string{}
	for _, n := range networks {
		view.Networks[n.Name] = n.ID
	}
	secrets, err := c.cli.SecretList(ctx, swarm.SecretListOptions{})
	if err != nil {
		return view, err
	}
	view.Secrets = map[string]string{}
	for _, s := range secrets {
		view.Secrets[s.Spec.Name] = s.ID
	}
	configs, err := c.cli.ConfigList(ctx, swarm.ConfigListOptions{})
	if err != nil {
		return view, err
	}
	view.Configs = map[string]string{}
	for _, cfg := range configs {
		view.Configs[cfg.Spec.Name] = cfg.ID
	}
	return view, nil
}

// ListStackServices returns the daemon services of one stack.
func (c *Client) ListStackServices(stack string) ([]swarm.Service, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	return c.cli.ServiceList(ctx, swarm.ServiceListOptions{
		Filters: filters.NewArgs(filters.Arg("label", StackNamespaceLabel+"="+stack)),
	})
}

// RemoveStackServices removes all services of a stack, returning names.
func (c *Client) RemoveStackServices(stack string) ([]string, error) {
	services, err := c.ListStackServices(stack)
	if err != nil {
		return nil, err
	}
	ctx, cancel := c.ctx()
	defer cancel()
	var removed []string
	for _, s := range services {
		if err := c.cli.ServiceRemove(ctx, s.ID); err != nil {
			return removed, err
		}
		removed = append(removed, s.Spec.Name)
	}
	return removed, nil
}

// ApplyResult summarizes a deploy.
type ApplyResult struct {
	Created  []string
	Updated  []string
	Skipped  []string
	Warnings []string
}

// ApplyPlan creates or updates everything in the plan. authFor maps an
// image to encoded registry credentials ("" for none).
func (c *Client) ApplyPlan(plan *compose.Plan, authFor func(image string) string) (ApplyResult, error) {
	var res ApplyResult
	ctx, cancel := c.ctx()
	defer cancel()

	for _, n := range plan.Networks {
		if n.Exists {
			continue
		}
		_, err := c.cli.NetworkCreate(ctx, n.Name, network.CreateOptions{
			Driver:     "overlay",
			Scope:      "swarm",
			Attachable: true,
			Labels:     map[string]string{StackNamespaceLabel: plan.Stack},
		})
		if err != nil && !strings.Contains(err.Error(), "already exists") {
			return res, fmt.Errorf("network %s: %w", n.Name, err)
		}
	}

	secrets, err := c.secretIDs(ctx)
	if err != nil {
		return res, err
	}
	configs, err := c.configIDs(ctx)
	if err != nil {
		return res, err
	}
	for _, o := range plan.Objects {
		warn, err := c.ensureObject(ctx, o, secrets, configs)
		if err != nil {
			return res, err
		}
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
	}

	networks, err := c.networkIDs(ctx)
	if err != nil {
		return res, err
	}
	for i := range plan.Services {
		sp := &plan.Services[i]
		auth := ""
		if authFor != nil {
			auth = authFor(containerImage(sp.Spec))
		}
		if !sp.Exists {
			spec, err := c.resolveMerged(sp.Name, sp.Spec, sp.Networks, secrets, configs, networks)
			if err != nil {
				return res, err
			}
			spec = restoreDigest(sp.Name, spec, auth, c.LatestDigest, &res)
			if _, err := c.cli.ServiceCreate(ctx, spec,
				swarm.ServiceCreateOptions{EncodedRegistryAuth: auth}); err != nil {
				return res, fmt.Errorf("%s: %w", sp.Name, err)
			}
			res.Created = append(res.Created, sp.Name)
			continue
		}
		current, err := c.InspectService(sp.ID)
		if err != nil {
			return res, fmt.Errorf("%s: %w", sp.Name, err)
		}
		merged := mergeDaemonState(sp.Spec, current.Spec)
		merged = restoreDigest(sp.Name, merged, auth, c.LatestDigest, &res)
		if networksMatch(sp.Networks, current.Spec.TaskTemplate.Networks, networks) &&
			specsEqual(merged, current.Spec) {
			res.Skipped = append(res.Skipped, sp.Name)
			continue
		}
		spec, err := c.resolveMerged(sp.Name, merged, sp.Networks, secrets, configs, networks)
		if err != nil {
			return res, err
		}
		if _, err := c.cli.ServiceUpdate(ctx, sp.ID, current.Version, spec,
			swarm.ServiceUpdateOptions{EncodedRegistryAuth: auth}); err != nil {
			return res, fmt.Errorf("%s: %w", sp.Name, err)
		}
		res.Updated = append(res.Updated, sp.Name)
	}
	return res, nil
}

// restoreDigest pins a tag-only image to its registry digest so SHAs kept
// in the daemon survive file-based deploys. Already-pinned images pass
// through; lookup failures warn and proceed unpinned.
func restoreDigest(name string, spec swarm.ServiceSpec, auth string, lookup func(image, auth string) (string, error), res *ApplyResult) swarm.ServiceSpec {
	cs := spec.TaskTemplate.ContainerSpec
	if cs == nil || strings.Contains(cs.Image, "@") || DisplayImage(cs.Image) == "" {
		return spec
	}
	digest, err := lookup(DisplayImage(cs.Image), auth)
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s: digest lookup failed (%v), deploying unpinned", name, err))
		return spec
	}
	cp := *cs
	cp.Image = DisplayImage(cs.Image) + "@" + digest
	spec.TaskTemplate.ContainerSpec = &cp
	return spec
}

// DeployStack plans and applies a stack without pruning removed services.
func (c *Client) DeployStack(dir, stack string, authFor func(image string) string) (ApplyResult, []string, error) {
	var res ApplyResult
	path, err := compose.FindStackFile(dir, stack)
	if err != nil {
		return res, nil, err
	}
	f, err := compose.Load(path)
	if err != nil {
		return res, nil, err
	}
	view, err := c.PlanView()
	if err != nil {
		return res, nil, err
	}
	plan, err := compose.BuildPlan(f, stack, view)
	if err != nil {
		return res, nil, err
	}
	res, err = c.ApplyPlan(plan, authFor)
	return res, plan.Warnings, err
}

func (c *Client) secretIDs(ctx context.Context) (map[string]string, error) {
	list, err := c.cli.SecretList(ctx, swarm.SecretListOptions{})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, s := range list {
		out[s.Spec.Name] = s.ID
	}
	return out, nil
}

func (c *Client) configIDs(ctx context.Context) (map[string]string, error) {
	list, err := c.cli.ConfigList(ctx, swarm.ConfigListOptions{})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, cfg := range list {
		out[cfg.Spec.Name] = cfg.ID
	}
	return out, nil
}

func (c *Client) networkIDs(ctx context.Context) (map[string]string, error) {
	list, err := c.cli.NetworkList(ctx, network.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, n := range list {
		out[n.Name] = n.ID
	}
	return out, nil
}

// ensureObject creates a file-based secret/config, skipping existing ones.
// Secrets cannot be read back, so an existing secret is kept with a warning;
// configs are compared and conflict on differing content.
func (c *Client) ensureObject(ctx context.Context, o compose.FileObjectPlan, secrets, configs map[string]string) (string, error) {
	data, err := os.ReadFile(o.Path)
	if err != nil {
		return "", fmt.Errorf("%s %q: %w", o.Kind[:len(o.Kind)-1], o.Name, err)
	}
	if o.Kind == "configs" {
		if id, ok := configs[o.Name]; ok {
			existing, _, err := c.cli.ConfigInspectWithRaw(ctx, id)
			if err != nil {
				return "", err
			}
			if !bytes.Equal(existing.Spec.Data, data) {
				return "", fmt.Errorf("config %q exists with different content", o.Name)
			}
			return "", nil
		}
		resp, err := c.cli.ConfigCreate(ctx, swarm.ConfigSpec{
			Annotations: swarm.Annotations{Name: o.Name},
			Data:        data,
		})
		if err != nil {
			return "", fmt.Errorf("config %q: %w", o.Name, err)
		}
		configs[o.Name] = resp.ID
		return "", nil
	}
	if _, ok := secrets[o.Name]; ok {
		return fmt.Sprintf("secret %q exists, kept", o.Name), nil
	}
	resp, err := c.cli.SecretCreate(ctx, swarm.SecretSpec{
		Annotations: swarm.Annotations{Name: o.Name},
		Data:        data,
	})
	if err != nil {
		return "", fmt.Errorf("secret %q: %w", o.Name, err)
	}
	secrets[o.Name] = resp.ID
	return "", nil
}

// resolveMerged rebuilds secret/config references and network attachments
// with fresh daemon IDs. The input spec is never mutated.
func (c *Client) resolveMerged(name string, spec swarm.ServiceSpec, networks []string, secrets, configs, netIDs map[string]string) (swarm.ServiceSpec, error) {
	cs := spec.TaskTemplate.ContainerSpec
	if cs == nil {
		return spec, fmt.Errorf("%s: plan has no container spec", name)
	}
	csCopy := *cs
	secretsOut := make([]*swarm.SecretReference, 0, len(cs.Secrets))
	for _, r := range cs.Secrets {
		if r == nil {
			continue
		}
		id, ok := secrets[r.SecretName]
		if !ok {
			return spec, fmt.Errorf("%s: secret %q not found", name, r.SecretName)
		}
		cp := *r
		cp.SecretID = id
		secretsOut = append(secretsOut, &cp)
	}
	csCopy.Secrets = secretsOut
	configsOut := make([]*swarm.ConfigReference, 0, len(cs.Configs))
	for _, r := range cs.Configs {
		if r == nil {
			continue
		}
		id, ok := configs[r.ConfigName]
		if !ok {
			return spec, fmt.Errorf("%s: config %q not found", name, r.ConfigName)
		}
		cp := *r
		cp.ConfigID = id
		configsOut = append(configsOut, &cp)
	}
	csCopy.Configs = configsOut
	spec.TaskTemplate.ContainerSpec = &csCopy
	var attach []swarm.NetworkAttachmentConfig
	for _, netName := range networks {
		id, ok := netIDs[netName]
		if !ok {
			return spec, fmt.Errorf("%s: network %q not found", name, netName)
		}
		attach = append(attach, swarm.NetworkAttachmentConfig{Target: id})
	}
	spec.TaskTemplate.Networks = attach
	return spec, nil
}
