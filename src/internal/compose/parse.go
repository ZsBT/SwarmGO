package compose

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"gopkg.in/yaml.v3"
)

// GetImage returns the service image.
func (f *File) GetImage(svc string) (string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return "", err
	}
	img := scalarOf(mapValue(n, "image"))
	if img == "" {
		return "", fmt.Errorf("service %q has no image", svc)
	}
	return img, nil
}

// GetMode returns the deploy mode: global flag and replica count (default 1).
func (f *File) GetMode(svc string) (global bool, replicas uint64, err error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return false, 0, err
	}
	replicas = 1
	deploy := mapValue(n, "deploy")
	if deploy == nil || deploy.Kind != yaml.MappingNode {
		return false, replicas, nil
	}
	if scalarOf(mapValue(deploy, "mode")) == "global" {
		return true, 0, nil
	}
	if r := mapValue(deploy, "replicas"); r != nil {
		v, convErr := strconv.ParseUint(r.Value, 10, 64)
		if convErr != nil {
			return false, 0, fmt.Errorf("service %q: bad replicas %q", svc, r.Value)
		}
		replicas = v
	}
	return false, replicas, nil
}

// GetPorts parses the service ports. Entries that cannot be deployed are
// skipped with a warning; SetPorts preserves them verbatim.
func (f *File) GetPorts(svc string) ([]swarm.PortConfig, []string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, nil, err
	}
	ports := mapValue(n, "ports")
	if ports == nil {
		return nil, nil, nil
	}
	if ports.Kind != yaml.SequenceNode {
		return nil, nil, fmt.Errorf("service %q: ports is not a list", svc)
	}
	var out []swarm.PortConfig
	var warnings []string
	for _, e := range ports.Content {
		pc, managed, warn := parsePortEntry(e)
		if warn != "" {
			warnings = append(warnings, svc+": ports: "+warn)
		}
		if managed {
			out = append(out, pc)
		}
	}
	return out, warnings, nil
}

// parsePortEntry parses one compose ports entry.
// managed=false means the entry is kept in the file but not deployed.
func parsePortEntry(e *yaml.Node) (swarm.PortConfig, bool, string) {
	if e.Kind == yaml.MappingNode {
		return parseLongPort(e)
	}
	raw := scalarOf(e)
	if raw == "" {
		return swarm.PortConfig{}, false, ""
	}
	parts := strings.SplitN(raw, "/", 2)
	proto := swarm.PortConfigProtocol("tcp")
	if len(parts) == 2 {
		switch strings.ToLower(parts[1]) {
		case "tcp", "udp", "sctp":
			proto = swarm.PortConfigProtocol(strings.ToLower(parts[1]))
		default:
			return swarm.PortConfig{}, false, fmt.Sprintf("unsupported protocol in %q", raw)
		}
	}
	segs := strings.Split(parts[0], ":")
	var pub, tgt uint64
	var err error
	switch len(segs) {
	case 1:
		tgt, err = strconv.ParseUint(segs[0], 10, 32)
	case 2:
		pub, err = strconv.ParseUint(segs[0], 10, 32)
		if err == nil {
			tgt, err = strconv.ParseUint(segs[1], 10, 32)
		}
	default:
		return swarm.PortConfig{}, false, fmt.Sprintf("IP-bound port %q is not supported in swarm, kept in file", raw)
	}
	if err != nil || tgt == 0 {
		return swarm.PortConfig{}, false, fmt.Sprintf("cannot parse port %q", raw)
	}
	return swarm.PortConfig{
		Protocol: proto, TargetPort: uint32(tgt), PublishedPort: uint32(pub),
		PublishMode: swarm.PortConfigPublishMode("ingress"),
	}, true, ""
}

func parseLongPort(m *yaml.Node) (swarm.PortConfig, bool, string) {
	var pc swarm.PortConfig
	pc.Protocol = "tcp"
	pc.PublishMode = "ingress"
	tgt := mapValue(m, "target")
	if tgt == nil {
		return pc, false, "long port without target"
	}
	v, err := strconv.ParseUint(tgt.Value, 10, 32)
	if err != nil || v == 0 {
		return pc, false, fmt.Sprintf("bad port target %q", tgt.Value)
	}
	pc.TargetPort = uint32(v)
	if pub := mapValue(m, "published"); pub != nil {
		v, err := strconv.ParseUint(pub.Value, 10, 32)
		if err != nil {
			return pc, false, fmt.Sprintf("bad published port %q", pub.Value)
		}
		pc.PublishedPort = uint32(v)
	}
	if p := scalarOf(mapValue(m, "protocol")); p != "" {
		pc.Protocol = swarm.PortConfigProtocol(strings.ToLower(p))
	}
	var warn string
	if mode := scalarOf(mapValue(m, "mode")); mode != "" {
		if mode != "ingress" && mode != "host" {
			return pc, false, fmt.Sprintf("unsupported port mode %q", mode)
		}
		pc.PublishMode = swarm.PortConfigPublishMode(mode)
	}
	for _, k := range mapKeys(m) {
		switch k {
		case "target", "published", "protocol", "mode":
		default:
			warn = fmt.Sprintf("ignoring port option %q", k)
		}
	}
	return pc, true, warn
}

// GetMounts parses the service volumes. Managed bind/volume mounts are
// returned first; kept holds tmpfs/npipe entries deployed as-is.
func (f *File) GetMounts(svc string) (managed, kept []mount.Mount, warnings []string, err error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, nil, nil, err
	}
	vols := mapValue(n, "volumes")
	if vols == nil {
		return nil, nil, nil, nil
	}
	if vols.Kind != yaml.SequenceNode {
		return nil, nil, nil, fmt.Errorf("service %q: volumes is not a list", svc)
	}
	for _, e := range vols.Content {
		m, kind, warn := parseMountEntry(e)
		if warn != "" {
			warnings = append(warnings, svc+": volumes: "+warn)
		}
		switch kind {
		case mountKindManaged:
			managed = append(managed, m)
		case mountKindKept:
			kept = append(kept, m)
		}
	}
	return managed, kept, warnings, nil
}

const (
	mountKindSkip = iota
	mountKindManaged
	mountKindKept
)

// parseMountEntry parses one compose volumes entry.
func parseMountEntry(e *yaml.Node) (mount.Mount, int, string) {
	if e.Kind == yaml.MappingNode {
		return parseLongMount(e)
	}
	raw := scalarOf(e)
	if raw == "" {
		return mount.Mount{}, mountKindSkip, ""
	}
	segs := strings.Split(raw, ":")
	if len(segs) < 2 {
		return mount.Mount{}, mountKindSkip, fmt.Sprintf("anonymous volume %q is not supported in swarm, kept in file", raw)
	}
	src, dst := segs[0], segs[1]
	if dst == "" {
		return mount.Mount{}, mountKindSkip, fmt.Sprintf("cannot parse volume %q", raw)
	}
	m := mount.Mount{Target: dst}
	if strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".") || strings.HasPrefix(src, "~") {
		m.Type = mount.Type("bind")
	} else {
		m.Type = mount.Type("volume")
	}
	m.Source = src
	for _, opt := range segs[2:] {
		for _, o := range strings.Split(opt, ",") {
			switch strings.ToLower(o) {
			case "ro":
				m.ReadOnly = true
			case "rw":
			case "":
			default:
				return m, mountKindSkip, fmt.Sprintf("unsupported volume option %q in %q, kept in file", o, raw)
			}
		}
	}
	return m, mountKindManaged, ""
}

func parseLongMount(m *yaml.Node) (mount.Mount, int, string) {
	var out mount.Mount
	typ := scalarOf(mapValue(m, "type"))
	out.Type = mount.Type(typ)
	out.Source = scalarOf(mapValue(m, "source"))
	out.Target = scalarOf(mapValue(m, "target"))
	if b := scalarOf(mapValue(m, "readonly")); b == "true" || b == "True" {
		out.ReadOnly = true
	}
	if out.Target == "" {
		return out, mountKindSkip, "long volume without target"
	}
	switch typ {
	case "bind", "volume":
		for _, k := range mapKeys(m) {
			switch k {
			case "type", "source", "target", "readonly", "consistency":
			default:
				return out, mountKindSkip, fmt.Sprintf("volume option %q is not supported, kept in file", k)
			}
		}
		return out, mountKindManaged, ""
	case "tmpfs", "npipe":
		return out, mountKindKept, ""
	default:
		return out, mountKindSkip, fmt.Sprintf("volume type %q is not supported, kept in file", typ)
	}
}

// GetEnv returns the service environment as KEY=V strings.
func (f *File) GetEnv(svc string) ([]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	env := mapValue(n, "environment")
	if env == nil {
		return nil, nil
	}
	var out []string
	switch env.Kind {
	case yaml.MappingNode:
		// Sorted for deterministic plans (map form has no order).
		keys := make([]string, 0, len(env.Content)/2)
		vals := map[string]*yaml.Node{}
		for i := 0; i+1 < len(env.Content); i += 2 {
			keys = append(keys, env.Content[i].Value)
			vals[env.Content[i].Value] = env.Content[i+1]
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := vals[k]
			if v.Kind == yaml.ScalarNode && v.Tag != "!!null" {
				out = append(out, k+"="+v.Value)
			} else {
				out = append(out, k)
			}
		}
	case yaml.SequenceNode:
		for _, e := range env.Content {
			if s := scalarOf(e); s != "" {
				out = append(out, s)
			}
		}
	default:
		return nil, fmt.Errorf("service %q: bad environment", svc)
	}
	return out, nil
}

// GetNetworks returns the service network names. Empty means the default net.
func (f *File) GetNetworks(svc string) ([]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	nets := mapValue(n, "networks")
	if nets == nil {
		return nil, nil
	}
	switch nets.Kind {
	case yaml.SequenceNode:
		var out []string
		for _, e := range nets.Content {
			if s := scalarOf(e); s != "" {
				out = append(out, s)
			}
		}
		return out, nil
	case yaml.MappingNode:
		return mapKeys(nets), nil
	default:
		return nil, fmt.Errorf("service %q: bad networks", svc)
	}
}

// NamedRef is one service secrets/configs reference.
type NamedRef struct {
	Name   string
	Target string
	UID    string
	GID    string
	Mode   uint32
}

// IsDefault reports whether the ref needs no long syntax.
func (r NamedRef) IsDefault() bool {
	return (r.Target == "" || r.Target == r.Name) && r.UID == "" && r.GID == "" && r.Mode == 0
}

// GetSecrets returns the service secret references.
func (f *File) GetSecrets(svc string) ([]NamedRef, error) {
	return f.getRefs(svc, "secrets")
}

// GetConfigs returns the service config references.
func (f *File) GetConfigs(svc string) ([]NamedRef, error) {
	return f.getRefs(svc, "configs")
}

func (f *File) getRefs(svc, key string) ([]NamedRef, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	list := mapValue(n, key)
	if list == nil {
		return nil, nil
	}
	if list.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("service %q: %s is not a list", svc, key)
	}
	var out []NamedRef
	for _, e := range list.Content {
		if e.Kind != yaml.MappingNode {
			if s := scalarOf(e); s != "" {
				out = append(out, NamedRef{Name: s})
			}
			continue
		}
		src := scalarOf(mapValue(e, "source"))
		if src == "" {
			return nil, fmt.Errorf("service %q: %s entry without source", svc, key)
		}
		ref := NamedRef{Name: src, Target: scalarOf(mapValue(e, "target"))}
		ref.UID = scalarOf(mapValue(e, "uid"))
		ref.GID = scalarOf(mapValue(e, "gid"))
		if mode := mapValue(e, "mode"); mode != nil && mode.Kind == yaml.ScalarNode && mode.Value != "" {
			v, convErr := strconv.ParseUint(mode.Value, 0, 32)
			if convErr != nil {
				return nil, fmt.Errorf("service %q: bad %s mode %q", svc, key, mode.Value)
			}
			ref.Mode = uint32(v)
		}
		out = append(out, ref)
	}
	return out, nil
}

// GetConstraints returns the deploy placement constraints.
func (f *File) GetConstraints(svc string) ([]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil {
		return nil, nil
	}
	place := mapValue(deploy, "placement")
	if place == nil {
		return nil, nil
	}
	list := mapValue(place, "constraints")
	if list == nil {
		return nil, nil
	}
	if list.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("service %q: constraints is not a list", svc)
	}
	var out []string
	for _, e := range list.Content {
		if s := scalarOf(e); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// GetLimits returns the deploy.resources.limits entries as written.
func (f *File) GetLimits(svc string) (map[string]string, error) {
	return f.getDeploySection(svc, []string{"resources", "limits"})
}

// GetUpdateConfig returns the deploy.update_config entries as written.
func (f *File) GetUpdateConfig(svc string) (map[string]string, error) {
	return f.getDeploySection(svc, []string{"update_config"})
}

// GetRollbackConfig returns the deploy.rollback_config entries as written.
func (f *File) GetRollbackConfig(svc string) (map[string]string, error) {
	return f.getDeploySection(svc, []string{"rollback_config"})
}

// GetRestartPolicy returns the deploy.restart_policy entries as written.
func (f *File) GetRestartPolicy(svc string) (map[string]string, error) {
	return f.getDeploySection(svc, []string{"restart_policy"})
}

// getDeploySection reads stringified scalars under deploy.<path>.
func (f *File) getDeploySection(svc string, path []string) (map[string]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	m := mapValue(n, "deploy")
	for _, p := range path {
		if m == nil {
			return nil, nil
		}
		m = mapValue(m, p)
	}
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	out := map[string]string{}
	for _, k := range mapKeys(m) {
		out[k] = scalarOf(mapValue(m, k))
	}
	return out, nil
}

// GetHealthcheck returns the healthcheck entries as written. A sequence
// test normalizes to scalar form when round-tripped through the setter.
func (f *File) GetHealthcheck(svc string) (map[string]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	hc := mapValue(n, "healthcheck")
	if hc == nil || hc.Kind != yaml.MappingNode {
		return nil, nil
	}
	out := map[string]string{}
	for _, k := range mapKeys(hc) {
		v := mapValue(hc, k)
		if k == "test" && v != nil && v.Kind == yaml.SequenceNode {
			var parts []string
			for _, e := range v.Content {
				parts = append(parts, scalarOf(e))
			}
			switch {
			case len(parts) == 2 && parts[0] == "CMD-SHELL":
				out[k] = parts[1]
			case len(parts) == 1 && parts[0] == "NONE":
				out[k] = "NONE"
			default:
				out[k] = strings.Join(parts, " ")
			}
			continue
		}
		out[k] = scalarOf(v)
	}
	return out, nil
}

// GetStopConfig returns stop_signal/stop_grace_period as written (present keys only).
func (f *File) GetStopConfig(svc string) (map[string]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, k := range []string{"stop_signal", "stop_grace_period"} {
		if s := scalarOf(mapValue(n, k)); s != "" {
			out[k] = s
		}
	}
	return out, nil
}

// GetMapOrList parses a labels-style map-or-list section into a map.
func (f *File) GetMapOrList(svc, key string) (map[string]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	return parseMapOrList(mapValue(n, key))
}

// GetDeployMapOrList parses a deploy-level map-or-list section.
func (f *File) GetDeployMapOrList(svc, key string) (map[string]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil {
		return nil, nil
	}
	return parseMapOrList(mapValue(deploy, key))
}

func parseMapOrList(n *yaml.Node) (map[string]string, error) {
	if n == nil {
		return nil, nil
	}
	out := map[string]string{}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			out[n.Content[i].Value] = scalarOf(n.Content[i+1])
		}
	case yaml.SequenceNode:
		for _, e := range n.Content {
			s := scalarOf(e)
			if s == "" {
				continue
			}
			k, v, _ := strings.Cut(s, "=")
			out[k] = v
		}
	default:
		return nil, fmt.Errorf("expected map or list")
	}
	return out, nil
}

// GetExtraHosts returns swarm-style "IP host" entries.
func (f *File) GetExtraHosts(svc string) ([]string, error) {
	hosts, err := f.GetMapOrList(svc, "extra_hosts")
	if err != nil {
		return nil, err
	}
	// List form is "host:ip"; map form is {host: ip}. Both parse into
	// {host: ip} via GetMapOrList except list entries without "=".
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	raw := mapValue(n, "extra_hosts")
	if raw != nil && raw.Kind == yaml.SequenceNode {
		hosts = map[string]string{}
		for _, e := range raw.Content {
			s := scalarOf(e)
			h, ip, ok := strings.Cut(s, ":")
			if !ok || h == "" || ip == "" {
				return nil, fmt.Errorf("service %q: bad extra_hosts entry %q", svc, s)
			}
			hosts[h] = ip
		}
	}
	var out []string
	for h, ip := range hosts {
		out = append(out, ip+" "+h)
	}
	sort.Strings(out)
	return out, nil
}

// GetCommand returns the entrypoint words (swarm Command).
func (f *File) GetCommand(svc string) ([]string, error) {
	return f.getWords(svc, "entrypoint")
}

// GetArgs returns the command words (swarm Args).
func (f *File) GetArgs(svc string) ([]string, error) {
	return f.getWords(svc, "command")
}

func (f *File) getWords(svc, key string) ([]string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	v := mapValue(n, key)
	if v == nil {
		return nil, nil
	}
	if v.Kind == yaml.SequenceNode {
		var out []string
		for _, e := range v.Content {
			out = append(out, scalarOf(e))
		}
		return out, nil
	}
	s := scalarOf(v)
	if s == "" {
		return nil, nil
	}
	return Shellwords(s)
}

// GetScalar returns one scalar service value (working_dir, user, hostname).
func (f *File) GetScalar(svc, key string) (string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return "", err
	}
	return scalarOf(mapValue(n, key)), nil
}

// GetEndpointMode returns vip, dnsrr or "" for default.
func (f *File) GetEndpointMode(svc string) (string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return "", err
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil {
		return "", nil
	}
	return scalarOf(mapValue(deploy, "endpoint_mode")), nil
}
