package compose

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"gopkg.in/yaml.v3"
)

// intNode builds an integer scalar node.
func intNode(v uint64) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatUint(v, 10)}
}

// boolNode builds a boolean scalar node.
func boolNode(v bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}
}

// SetImage sets the service image.
func (f *File) SetImage(svc, image string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	setMapValue(n, "image", scalar(image))
	return nil
}

// SetReplicas sets deploy.replicas.
func (f *File) SetReplicas(svc string, n uint64) error {
	svcNode, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	setMapValue(ensureMap(svcNode, "deploy"), "replicas", intNode(n))
	return nil
}

// SetMode sets deploy.mode (replicated or global).
func (f *File) SetMode(svc, mode string) error {
	svcNode, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	setMapValue(ensureMap(svcNode, "deploy"), "mode", scalar(mode))
	return nil
}

// SetPorts replaces the managed ports, preserving unmanaged entries verbatim.
func (f *File) SetPorts(svc string, ports []swarm.PortConfig) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	var items []*yaml.Node
	if list := mapValue(n, "ports"); list != nil && list.Kind == yaml.SequenceNode {
		for _, e := range list.Content {
			if _, managed, _ := parsePortEntry(e); !managed {
				items = append(items, e)
			}
		}
	}
	for _, pc := range ports {
		items = append(items, renderPort(pc))
	}
	if len(items) == 0 {
		delMapValue(n, "ports")
		return nil
	}
	setMapValue(n, "ports", seqOf(items...))
	return nil
}

func renderPort(pc swarm.PortConfig) *yaml.Node {
	proto := strings.ToLower(string(pc.Protocol))
	if pc.PublishMode != "" && pc.PublishMode != "ingress" {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMapValue(m, "target", intNode(uint64(pc.TargetPort)))
		if pc.PublishedPort != 0 {
			setMapValue(m, "published", intNode(uint64(pc.PublishedPort)))
		}
		if proto != "" && proto != "tcp" {
			setMapValue(m, "protocol", scalar(proto))
		}
		setMapValue(m, "mode", scalar(string(pc.PublishMode)))
		return m
	}
	var s string
	if pc.PublishedPort == 0 {
		s = strconv.FormatUint(uint64(pc.TargetPort), 10)
	} else {
		s = strconv.FormatUint(uint64(pc.PublishedPort), 10) + ":" +
			strconv.FormatUint(uint64(pc.TargetPort), 10)
	}
	if proto != "" && proto != "tcp" {
		s += "/" + proto
	}
	return scalar(s)
}

// SetMounts replaces the managed bind/volume mounts, preserving the rest.
func (f *File) SetMounts(svc string, mounts []mount.Mount) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	var items []*yaml.Node
	if list := mapValue(n, "volumes"); list != nil && list.Kind == yaml.SequenceNode {
		for _, e := range list.Content {
			if _, kind, _ := parseMountEntry(e); kind != mountKindManaged {
				items = append(items, e)
			}
		}
	}
	for _, m := range mounts {
		if m.Source == "" || m.Target == "" {
			continue
		}
		s := m.Source + ":" + m.Target
		if m.ReadOnly {
			s += ":ro"
		}
		items = append(items, scalar(s))
	}
	if len(items) == 0 {
		delMapValue(n, "volumes")
		return nil
	}
	setMapValue(n, "volumes", seqOf(items...))
	return nil
}

// SetEnv replaces the environment, keeping the map-or-list style.
func (f *File) SetEnv(svc string, env []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	if len(env) == 0 {
		delMapValue(n, "environment")
		return nil
	}
	existing := mapValue(n, "environment")
	if existing != nil && existing.Kind == yaml.SequenceNode {
		var items []*yaml.Node
		for _, e := range env {
			items = append(items, scalar(e))
		}
		setMapValue(n, "environment", seqOf(items...))
		return nil
	}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, e := range env {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			setMapValue(m, k, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"})
			continue
		}
		setMapValue(m, k, scalar(v))
	}
	setMapValue(n, "environment", m)
	return nil
}

// SetNetworks replaces the service networks. Map-form entries keep their
// options for networks that stay attached.
func (f *File) SetNetworks(svc string, nets []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	existing := mapValue(n, "networks")
	if existing != nil && existing.Kind == yaml.MappingNode {
		keep := map[string]bool{}
		for _, net := range nets {
			keep[net] = true
		}
		for _, k := range mapKeys(existing) {
			if !keep[k] {
				delMapValue(existing, k)
			}
		}
		for _, net := range nets {
			if mapValue(existing, net) == nil {
				setMapValue(existing, net, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"})
			}
		}
		if len(mapKeys(existing)) == 0 {
			delMapValue(n, "networks")
		}
		return nil
	}
	if len(nets) == 0 {
		delMapValue(n, "networks")
		return nil
	}
	var items []*yaml.Node
	for _, net := range nets {
		items = append(items, scalar(net))
	}
	setMapValue(n, "networks", seqOf(items...))
	return nil
}

// SetSecrets replaces the service secret references.
func (f *File) SetSecrets(svc string, refs []NamedRef) error {
	return f.setRefs(svc, "secrets", refs)
}

// SetConfigs replaces the service config references.
func (f *File) SetConfigs(svc string, refs []NamedRef) error {
	return f.setRefs(svc, "configs", refs)
}

func (f *File) setRefs(svc, key string, refs []NamedRef) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		delMapValue(n, key)
		return nil
	}
	var items []*yaml.Node
	for _, r := range refs {
		if r.IsDefault() {
			items = append(items, scalar(r.Name))
			continue
		}
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMapValue(m, "source", scalar(r.Name))
		if r.Target != "" && r.Target != r.Name {
			setMapValue(m, "target", scalar(r.Target))
		}
		if r.UID != "" {
			setMapValue(m, "uid", scalar(r.UID))
		}
		if r.GID != "" {
			setMapValue(m, "gid", scalar(r.GID))
		}
		if r.Mode != 0 {
			mode := scalar(fmt.Sprintf("%04o", r.Mode))
			mode.Style = yaml.DoubleQuotedStyle
			setMapValue(m, "mode", mode)
		}
		items = append(items, m)
	}
	setMapValue(n, key, seqOf(items...))
	return nil
}

// SetConstraints replaces the deploy placement constraints.
func (f *File) SetConstraints(svc string, constraints []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	deploy := ensureMap(n, "deploy")
	place := ensureMap(deploy, "placement")
	if len(constraints) == 0 {
		delMapValue(place, "constraints")
		if len(place.Content) == 0 {
			delMapValue(deploy, "placement")
		}
		if len(deploy.Content) == 0 {
			delMapValue(n, "deploy")
		}
		return nil
	}
	var items []*yaml.Node
	for _, c := range constraints {
		items = append(items, scalar(c))
	}
	setMapValue(place, "constraints", seqOf(items...))
	return nil
}

// TopEntry is one top-level secrets/configs/networks entry.
type TopEntry struct {
	External     bool
	ExternalName string
	File         string
}

// GetTopEntry reads a top-level secrets/configs entry.
func (f *File) GetTopEntry(kind, name string) (TopEntry, bool) {
	top := mapValue(f.root(), kind)
	if top == nil || top.Kind != yaml.MappingNode {
		return TopEntry{}, false
	}
	v := mapValue(top, name)
	if v == nil {
		return TopEntry{}, false
	}
	var e TopEntry
	if v.Kind != yaml.MappingNode {
		return e, true
	}
	if ext := mapValue(v, "external"); ext != nil {
		if ext.Kind == yaml.MappingNode {
			e.External = true
			e.ExternalName = scalarOf(mapValue(ext, "name"))
		} else if scalarOf(ext) == "true" {
			e.External = true
		}
	}
	e.File = scalarOf(mapValue(v, "file"))
	return e, true
}

// EnsureTopEntry adds a top-level {external: true} entry when missing.
func (f *File) EnsureTopEntry(kind, name string) {
	top := ensureMap(f.root(), kind)
	if mapValue(top, name) != nil {
		return
	}
	e := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	setMapValue(e, "external", boolNode(true))
	setMapValue(top, name, e)
}

// PruneTopEntryIfUnused removes a top-level secrets/configs entry when no
// service references it anymore.
func (f *File) PruneTopEntryIfUnused(kind, name string) {
	for _, svc := range f.ServiceNames() {
		var refs []NamedRef
		var err error
		if kind == "secrets" {
			refs, err = f.GetSecrets(svc)
		} else {
			refs, err = f.GetConfigs(svc)
		}
		if err != nil {
			continue
		}
		for _, r := range refs {
			if r.Name == name {
				return
			}
		}
	}
	if top := mapValue(f.root(), kind); top != nil && top.Kind == yaml.MappingNode {
		delMapValue(top, name)
	}
}

// GetTopNetworks returns the top-level network entries.
func (f *File) GetTopNetworks() map[string]TopEntry {
	out := map[string]TopEntry{}
	top := mapValue(f.root(), "networks")
	if top == nil || top.Kind != yaml.MappingNode {
		return out
	}
	for _, name := range mapKeys(top) {
		if e, ok := f.GetTopEntry("networks", name); ok {
			out[name] = e
		}
	}
	return out
}
