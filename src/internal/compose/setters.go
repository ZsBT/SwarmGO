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

// numFields maps section.key to the YAML scalar type for known numeric
// and boolean compose fields, so guided writes validate as numbers.
var numFields = map[string]string{
	"update_config.parallelism": "int", "rollback_config.parallelism": "int",
	"restart_policy.max_attempts": "int", "limits.pids": "int",
	"healthcheck.retries": "int", "oom_score_adj": "int",
	"update_config.max_failure_ratio": "float", "rollback_config.max_failure_ratio": "float",
	"healthcheck.disable": "bool",
}

// typedScalar builds a scalar node with the right YAML type for known
// numeric/bool fields; anything else (or unparseable values) stays a string.
func typedScalar(section, key, val string) *yaml.Node {
	lookup := key
	if section != "" {
		lookup = section + "." + key
	}
	switch numFields[lookup] {
	case "int":
		if _, err := strconv.ParseInt(val, 10, 64); err == nil {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: val}
		}
	case "float":
		if _, err := strconv.ParseFloat(val, 64); err == nil {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: val}
		}
	case "bool":
		if val == "true" || val == "false" {
			return boolNode(val == "true")
		}
	}
	return scalar(val)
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

// SetWords writes an entrypoint/command word list; empty removes the key.
func (f *File) setWords(svc, key string, words []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		delMapValue(n, key)
		return nil
	}
	var items []*yaml.Node
	for _, w := range words {
		items = append(items, scalar(w))
	}
	setMapValue(n, key, seqOf(items...))
	return nil
}

// SetEntrypoint replaces the service entrypoint.
func (f *File) SetEntrypoint(svc string, words []string) error {
	return f.setWords(svc, "entrypoint", words)
}

// SetCommand replaces the service command.
func (f *File) SetCommand(svc string, words []string) error {
	return f.setWords(svc, "command", words)
}

// SetOomScoreAdj replaces oom_score_adj; empty removes it.
func (f *File) SetOomScoreAdj(svc, val string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	if strings.TrimSpace(val) == "" {
		delMapValue(n, "oom_score_adj")
		return nil
	}
	setMapValue(n, "oom_score_adj", typedScalar("", "oom_score_adj", strings.TrimSpace(val)))
	return nil
}

// SetLabels replaces the service labels, keeping the existing map/list style.
func (f *File) SetLabels(svc string, labels []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	if len(labels) == 0 {
		delMapValue(n, "labels")
		return nil
	}
	existing := mapValue(n, "labels")
	if existing != nil && existing.Kind == yaml.SequenceNode {
		var items []*yaml.Node
		for _, e := range labels {
			items = append(items, scalar(e))
		}
		setMapValue(n, "labels", seqOf(items...))
		return nil
	}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, e := range labels {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			setMapValue(m, k, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"})
			continue
		}
		setMapValue(m, k, scalar(v))
	}
	setMapValue(n, "labels", m)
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

// SetLimits replaces deploy.resources.limits; empty removes it.
func (f *File) SetLimits(svc string, pairs []string) error {
	return f.setDeploySection(svc, []string{"resources", "limits"}, pairs)
}

// SetUpdateConfig replaces deploy.update_config; empty removes it.
func (f *File) SetUpdateConfig(svc string, pairs []string) error {
	return f.setDeploySection(svc, []string{"update_config"}, pairs)
}

// SetRollbackConfig replaces deploy.rollback_config; empty removes it.
func (f *File) SetRollbackConfig(svc string, pairs []string) error {
	return f.setDeploySection(svc, []string{"rollback_config"}, pairs)
}

// SetRestartPolicy replaces deploy.restart_policy; empty removes it.
func (f *File) SetRestartPolicy(svc string, pairs []string) error {
	return f.setDeploySection(svc, []string{"restart_policy"}, pairs)
}

// setDeploySection replaces deploy.<path> with k=v pairs, pruning maps
// left empty.
func (f *File) setDeploySection(svc string, path []string, pairs []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	keys := append([]string{"deploy"}, path...)
	if len(pairs) == 0 {
		cur := n
		var chain []*yaml.Node
		for _, k := range keys {
			next := mapValue(cur, k)
			if next == nil {
				return nil
			}
			chain = append(chain, cur)
			cur = next
		}
		delMapValue(chain[len(chain)-1], keys[len(keys)-1])
		for i := len(chain) - 2; i >= 0; i-- {
			if len(chain[i+1].Content) == 0 {
				delMapValue(chain[i], keys[i])
			} else {
				break
			}
		}
		return nil
	}
	m := ensureMap(n, "deploy")
	for _, p := range path {
		m = ensureMap(m, p)
	}
	m.Content = nil
	section := path[len(path)-1]
	for _, pair := range pairs {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		setMapValue(m, k, typedScalar(section, k, v))
	}
	return nil
}

// SetHealthcheck replaces the service healthcheck; empty removes it.
func (f *File) SetHealthcheck(svc string, pairs []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	if len(pairs) == 0 {
		delMapValue(n, "healthcheck")
		return nil
	}
	m := ensureMap(n, "healthcheck")
	m.Content = nil
	for _, pair := range pairs {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		setMapValue(m, k, typedScalar("healthcheck", k, v))
	}
	return nil
}

// SetStopConfig replaces stop_signal/stop_grace_period; empty removes both.
func (f *File) SetStopConfig(svc string, pairs []string) error {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return err
	}
	delMapValue(n, "stop_signal")
	delMapValue(n, "stop_grace_period")
	for _, pair := range pairs {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		setMapValue(n, strings.TrimSpace(k), scalar(strings.TrimSpace(v)))
	}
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
