package compose

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"
	"gopkg.in/yaml.v3"
)

// DaemonView is the cluster state a plan is built against.
type DaemonView struct {
	Services map[string]ServiceView // by full service name
	Networks map[string]string      // name -> id
	Secrets  map[string]string      // name -> id
	Configs  map[string]string      // name -> id
}

// ServiceView identifies an existing daemon service.
type ServiceView struct {
	ID      string
	Version swarm.Version
	Spec    swarm.ServiceSpec
}

// NetworkPlan ensures one swarm network exists.
type NetworkPlan struct {
	Name   string
	Exists bool
}

// FileObjectPlan creates one file-based secret/config at deploy time.
type FileObjectPlan struct {
	Kind string // "secrets" or "configs"
	Name string
	Path string
}

// ServicePlan is one service to create or update.
type ServicePlan struct {
	Name     string
	FullName string
	Spec     swarm.ServiceSpec
	Networks []string
	Exists   bool
	Version  swarm.Version
	ID       string
}

// Plan is a full stack deploy plan.
type Plan struct {
	Stack    string
	Services []ServicePlan
	Networks []NetworkPlan
	Objects  []FileObjectPlan
	Warnings []string
}

// stackLabel is set on every deployed service and network.
const stackLabel = "com.docker.stack.namespace"

// BuildPlan builds a deploy plan for the whole file.
func BuildPlan(f *File, stack string, view DaemonView) (*Plan, error) {
	if err := f.ValidateStack(); err != nil {
		return nil, err
	}
	plan := &Plan{Stack: stack}
	nets := map[string]bool{}
	for _, svc := range f.ServiceNames() {
		sp, objects, warnings, err := BuildServicePlan(f, stack, svc, view)
		if err != nil {
			return nil, err
		}
		plan.Services = append(plan.Services, *sp)
		plan.Objects = append(plan.Objects, objects...)
		plan.Warnings = append(plan.Warnings, warnings...)
		for _, n := range sp.Networks {
			nets[n] = true
		}
	}
	for name := range nets {
		plan.Networks = append(plan.Networks, NetworkPlan{
			Name:   name,
			Exists: view.Networks[name] != "",
		})
	}
	return plan, nil
}

// BuildServicePlan builds a plan for one service.
func BuildServicePlan(f *File, stack, svc string, view DaemonView) (*ServicePlan, []FileObjectPlan, []string, error) {
	var warnings []string
	var objects []FileObjectPlan
	warn := func(format string, args ...any) {
		warnings = append(warnings, svc+": "+fmt.Sprintf(format, args...))
	}

	image, err := f.GetImage(svc)
	if err != nil {
		return nil, nil, nil, err
	}
	global, replicas, err := f.GetMode(svc)
	if err != nil {
		return nil, nil, nil, err
	}
	fullName := stack + "_" + svc
	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name: fullName,
			Labels: map[string]string{
				stackLabel:               stack,
				"com.docker.stack.image": image,
			},
		},
	}
	for k, v := range mustMap(f.GetDeployMapOrList(svc, "labels")) {
		spec.Labels[k] = v
	}
	cspec := &swarm.ContainerSpec{Image: image}
	spec.TaskTemplate.ContainerSpec = cspec
	if cmd, err := f.GetCommand(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.Command = cmd
	}
	if args, err := f.GetArgs(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.Args = args
	}
	cspec.Hostname = mustStr(f.GetScalar(svc, "hostname"))
	cspec.Dir = mustStr(f.GetScalar(svc, "working_dir"))
	cspec.User = mustStr(f.GetScalar(svc, "user"))
	if env, err := f.GetEnv(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.Env = env
	}
	if hosts, err := f.GetExtraHosts(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.Hosts = hosts
	}
	if labels, err := f.GetMapOrList(svc, "labels"); err != nil {
		return nil, nil, nil, err
	} else if len(labels) > 0 {
		cspec.Labels = labels
	}
	if mounts, kept, mountWarn, err := f.GetMounts(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.Mounts = append(mounts, kept...)
		warnings = append(warnings, mountWarn...)
	}
	if bools, err := f.getBools(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.TTY = bools["tty"]
		cspec.OpenStdin = bools["stdin_open"]
		cspec.ReadOnly = bools["read_only"]
	}
	if grace, err := f.getDuration(svc, "stop_grace_period"); err != nil {
		return nil, nil, nil, err
	} else if grace != nil {
		cspec.StopGracePeriod = grace
	}
	if sign, err := f.getStopSignal(svc); err != nil {
		return nil, nil, nil, err
	} else if sign != "" {
		cspec.StopSignal = sign
	}
	if s := mustStr(f.GetScalar(svc, "oom_score_adj")); s != "" {
		v, convErr := strconv.ParseInt(s, 10, 64)
		if convErr != nil {
			return nil, nil, nil, fmt.Errorf("service %q: bad oom_score_adj %q", svc, s)
		}
		cspec.OomScoreAdj = v
	}
	if hc, warnText, err := f.getHealthcheck(svc); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.Healthcheck = hc
		if warnText != "" {
			warn("%s", warnText)
		}
	}
	if log, err := f.getLogging(svc); err != nil {
		return nil, nil, nil, err
	} else {
		spec.TaskTemplate.LogDriver = log
	}
	if sysctls, err := f.GetMapOrList(svc, "sysctls"); err != nil {
		return nil, nil, nil, err
	} else if len(sysctls) > 0 {
		cspec.Sysctls = sysctls
	}
	if dns, err := f.getList(svc, "dns"); err != nil {
		return nil, nil, nil, err
	} else if len(dns) > 0 {
		cspec.DNSConfig = &swarm.DNSConfig{Nameservers: dns}
	}
	if caps, err := f.getList(svc, "cap_add"); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.CapabilityAdd = caps
	}
	if caps, err := f.getList(svc, "cap_drop"); err != nil {
		return nil, nil, nil, err
	} else {
		cspec.CapabilityDrop = caps
	}

	// Secrets and configs: validate, resolving IDs or scheduling file-based
	// creation. IDs re-resolve at apply time.
	secretRefs, err := f.resolveRefs(svc, "secrets", view.Secrets, &objects)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, named := range secretRefs {
		r := secretRefOf(named, view.Secrets[named.Name])
		cspec.Secrets = append(cspec.Secrets, &r)
	}
	configRefs, err := f.resolveRefs(svc, "configs", view.Configs, &objects)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, named := range configRefs {
		cspec.Configs = append(cspec.Configs, configRefOf(named, view.Configs[named.Name]))
	}

	// Networks.
	svcNets, err := f.GetNetworks(svc)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(svcNets) == 0 {
		svcNets = []string{"default"}
	}
	topNets := f.GetTopNetworks()
	var attach []string
	for _, n := range svcNets {
		attach = append(attach, swarmNetName(stack, n, topNets[n]))
	}

	// Ports and endpoint mode.
	ports, portWarn, err := f.GetPorts(svc)
	if err != nil {
		return nil, nil, nil, err
	}
	warnings = append(warnings, portWarn...)
	mode, err := f.GetEndpointMode(svc)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(ports) > 0 || mode != "" {
		spec.EndpointSpec = &swarm.EndpointSpec{Ports: ports}
		if mode != "" {
			if mode != "vip" && mode != "dnsrr" {
				warn("unsupported endpoint_mode %q, using vip", mode)
			} else {
				spec.EndpointSpec.Mode = swarm.ResolutionMode(mode)
			}
		}
	}

	// Mode, placement, resources, policies.
	if global {
		spec.Mode = swarm.ServiceMode{Global: &swarm.GlobalService{}}
	} else {
		spec.Mode = swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}}
	}
	if constraints, err := f.GetConstraints(svc); err != nil {
		return nil, nil, nil, err
	} else if len(constraints) > 0 {
		spec.TaskTemplate.Placement = &swarm.Placement{Constraints: constraints}
	}
	if res, err := f.getResources(svc); err != nil {
		return nil, nil, nil, err
	} else {
		spec.TaskTemplate.Resources = res
	}
	if rp, err := f.getRestartPolicy(svc); err != nil {
		return nil, nil, nil, err
	} else {
		spec.TaskTemplate.RestartPolicy = rp
	}
	if uc, err := f.getUpdateConfig(svc, "update_config"); err != nil {
		return nil, nil, nil, err
	} else {
		spec.UpdateConfig = uc
	}
	if rc, err := f.getUpdateConfig(svc, "rollback_config"); err != nil {
		return nil, nil, nil, err
	} else {
		spec.RollbackConfig = rc
	}

	for _, w := range unhandledKeys(f, svc) {
		warn("ignoring unsupported key %q", w)
	}

	sp := &ServicePlan{Name: svc, FullName: fullName, Spec: spec, Networks: attach}
	if existing, ok := view.Services[fullName]; ok {
		sp.Exists = true
		sp.ID = existing.ID
		sp.Version = existing.Version
	}
	return sp, objects, warnings, nil
}

// swarmNetName maps a compose network to its swarm name.
func swarmNetName(stack, name string, top TopEntry) string {
	if top.External {
		if top.ExternalName != "" {
			return top.ExternalName
		}
		return name
	}
	return stack + "_" + name
}

// resolveRefs validates secret/config references, scheduling file-based
// creation for entries with a file: source. IDs resolve at apply time.
func (f *File) resolveRefs(svc, kind string, have map[string]string, objects *[]FileObjectPlan) ([]NamedRef, error) {
	var refs []NamedRef
	var err error
	if kind == "secrets" {
		refs, err = f.GetSecrets(svc)
	} else {
		refs, err = f.GetConfigs(svc)
	}
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if have[r.Name] != "" {
			continue
		}
		top, ok := f.GetTopEntry(kind, r.Name)
		if !ok || top.File == "" {
			return nil, fmt.Errorf("service %q: %s %q not found (add a file: entry or create it)", svc, singular(kind), r.Name)
		}
		path := top.File
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(f.Path), path)
		}
		if _, statErr := os.Stat(path); statErr != nil {
			return nil, fmt.Errorf("service %q: %s %q file %s: %v", svc, singular(kind), r.Name, path, statErr)
		}
		*objects = append(*objects, FileObjectPlan{Kind: kind, Name: r.Name, Path: path})
	}
	return refs, nil
}

func singular(kind string) string {
	return strings.TrimSuffix(kind, "s")
}

func secretRefOf(r NamedRef, id string) swarm.SecretReference {
	target := r.Target
	if target == "" {
		target = r.Name
	}
	uid, gid, mode := refDefaults(r)
	return swarm.SecretReference{
		SecretID:   id,
		SecretName: r.Name,
		File: &swarm.SecretReferenceFileTarget{
			Name: target, UID: uid, GID: gid, Mode: mode,
		},
	}
}

func configRefOf(r NamedRef, id string) *swarm.ConfigReference {
	target := r.Target
	if target == "" {
		target = r.Name
	}
	uid, gid, mode := refDefaults(r)
	return &swarm.ConfigReference{
		ConfigID:   id,
		ConfigName: r.Name,
		File: &swarm.ConfigReferenceFileTarget{
			Name: target, UID: uid, GID: gid, Mode: mode,
		},
	}
}

// refDefaults applies docker stack deploy defaults: uid/gid "0", mode 0444.
// The daemon parses uid/gid as integers at container start, so empty strings
// fail every task with strconv.Atoi: parsing "".
func refDefaults(r NamedRef) (uid, gid string, mode os.FileMode) {
	uid, gid, mode = r.UID, r.GID, os.FileMode(r.Mode)
	if uid == "" {
		uid = "0"
	}
	if gid == "" {
		gid = "0"
	}
	if mode == 0 {
		mode = 0444
	}
	return uid, gid, mode
}

func mustMap(m map[string]string, err error) map[string]string {
	if err != nil {
		return nil
	}
	return m
}

func mustStr(s string, err error) string {
	if err != nil {
		return ""
	}
	return s
}

func (f *File) getList(svc, key string) ([]string, error) {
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
	var out []string
	for _, e := range list.Content {
		out = append(out, scalarOf(e))
	}
	return out, nil
}

func (f *File) getBools(svc string) (map[string]bool, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, k := range []string{"tty", "stdin_open", "read_only"} {
		v := scalarOf(mapValue(n, k))
		out[k] = v == "true" || v == "True"
	}
	return out, nil
}

func (f *File) getDuration(svc, key string) (*time.Duration, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	s := scalarOf(mapValue(n, key))
	if s == "" {
		return nil, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return nil, fmt.Errorf("service %q: bad %s %q", svc, key, s)
	}
	return &d, nil
}

func (f *File) getStopSignal(svc string) (string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return "", err
	}
	return scalarOf(mapValue(n, "stop_signal")), nil
}

func (f *File) getHealthcheck(svc string) (*container.HealthConfig, string, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, "", err
	}
	hc := mapValue(n, "healthcheck")
	if hc == nil || hc.Kind != yaml.MappingNode {
		return nil, "", nil
	}
	out := &container.HealthConfig{}
	test := mapValue(hc, "test")
	if test != nil {
		if test.Kind == yaml.SequenceNode {
			for _, e := range test.Content {
				out.Test = append(out.Test, scalarOf(e))
			}
		} else if s := scalarOf(test); s == "NONE" {
			out.Test = []string{"NONE"}
		} else if s := scalarOf(test); s != "" {
			out.Test = []string{"CMD-SHELL", s}
		}
	}
	if test != nil && mapValue(hc, "disable") != nil && scalarOf(mapValue(hc, "disable")) == "true" {
		out.Test = []string{"NONE"}
	}
	for _, k := range []string{"interval", "timeout", "start_period"} {
		s := scalarOf(mapValue(hc, k))
		if s == "" {
			continue
		}
		d, convErr := time.ParseDuration(s)
		if convErr != nil {
			return nil, "", fmt.Errorf("service %q: bad healthcheck %s %q", svc, k, s)
		}
		switch k {
		case "interval":
			out.Interval = d
		case "timeout":
			out.Timeout = d
		case "start_period":
			out.StartPeriod = d
		}
	}
	if r := mapValue(hc, "retries"); r != nil {
		v, convErr := strconv.Atoi(r.Value)
		if convErr != nil {
			return nil, "", fmt.Errorf("service %q: bad healthcheck retries %q", svc, r.Value)
		}
		out.Retries = v
	}
	return out, "", nil
}

func (f *File) getLogging(svc string) (*swarm.Driver, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	log := mapValue(n, "logging")
	if log == nil || log.Kind != yaml.MappingNode {
		return nil, nil
	}
	out := &swarm.Driver{Name: scalarOf(mapValue(log, "driver"))}
	opts := mapValue(log, "options")
	if opts != nil && opts.Kind == yaml.MappingNode {
		out.Options = map[string]string{}
		for i := 0; i+1 < len(opts.Content); i += 2 {
			out.Options[opts.Content[i].Value] = scalarOf(opts.Content[i+1])
		}
	}
	return out, nil
}

func (f *File) getResources(svc string) (*swarm.ResourceRequirements, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil {
		return nil, nil
	}
	res := mapValue(deploy, "resources")
	if res == nil || res.Kind != yaml.MappingNode {
		return nil, nil
	}
	var out swarm.ResourceRequirements
	present := false
	for _, part := range []string{"limits", "reservations"} {
		m := mapValue(res, part)
		if m == nil || m.Kind != yaml.MappingNode {
			continue
		}
		cpus, cerr := ParseCPUs(scalarOf(mapValue(m, "cpus")))
		if cerr != nil {
			return nil, fmt.Errorf("service %q: bad cpus: %v", svc, cerr)
		}
		mem, merr := ParseMemory(scalarOf(mapValue(m, "memory")))
		if merr != nil {
			return nil, fmt.Errorf("service %q: bad memory: %v", svc, merr)
		}
		var pids int64
		if part == "limits" {
			if s := scalarOf(mapValue(m, "pids")); s != "" {
				v, perr := strconv.ParseUint(s, 10, 64)
				if perr != nil {
					return nil, fmt.Errorf("service %q: bad pids %q", svc, s)
				}
				pids = int64(v)
			}
		}
		if cpus == 0 && mem == 0 && pids == 0 {
			continue
		}
		present = true
		if part == "limits" {
			out.Limits = &swarm.Limit{NanoCPUs: cpus, MemoryBytes: mem, Pids: pids}
		} else {
			out.Reservations = &swarm.Resources{NanoCPUs: cpus, MemoryBytes: mem}
		}
	}
	if !present {
		return nil, nil
	}
	return &out, nil
}

func (f *File) getRestartPolicy(svc string) (*swarm.RestartPolicy, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil {
		return nil, nil
	}
	rp := mapValue(deploy, "restart_policy")
	if rp == nil || rp.Kind != yaml.MappingNode {
		return nil, nil
	}
	out := &swarm.RestartPolicy{Condition: swarm.RestartPolicyCondition("any")}
	if c := scalarOf(mapValue(rp, "condition")); c != "" {
		out.Condition = swarm.RestartPolicyCondition(c)
	}
	if s := scalarOf(mapValue(rp, "delay")); s != "" {
		d, convErr := time.ParseDuration(s)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad restart delay %q", svc, s)
		}
		out.Delay = &d
	}
	if s := scalarOf(mapValue(rp, "window")); s != "" {
		d, convErr := time.ParseDuration(s)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad restart window %q", svc, s)
		}
		out.Window = &d
	}
	if m := mapValue(rp, "max_attempts"); m != nil {
		v, convErr := strconv.ParseUint(m.Value, 10, 64)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad max_attempts %q", svc, m.Value)
		}
		out.MaxAttempts = &v
	}
	return out, nil
}

func (f *File) getUpdateConfig(svc, key string) (*swarm.UpdateConfig, error) {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil, err
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil {
		return nil, nil
	}
	uc := mapValue(deploy, key)
	if uc == nil || uc.Kind != yaml.MappingNode {
		return nil, nil
	}
	var out swarm.UpdateConfig
	if p := mapValue(uc, "parallelism"); p != nil {
		v, convErr := strconv.ParseUint(p.Value, 10, 64)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad %s parallelism %q", svc, key, p.Value)
		}
		out.Parallelism = v
	}
	if s := scalarOf(mapValue(uc, "delay")); s != "" {
		d, convErr := time.ParseDuration(s)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad %s delay %q", svc, key, s)
		}
		out.Delay = d
	}
	out.FailureAction = scalarOf(mapValue(uc, "failure_action"))
	if s := scalarOf(mapValue(uc, "monitor")); s != "" {
		d, convErr := time.ParseDuration(s)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad %s monitor %q", svc, key, s)
		}
		out.Monitor = d
	}
	if r := mapValue(uc, "max_failure_ratio"); r != nil {
		v, convErr := strconv.ParseFloat(r.Value, 32)
		if convErr != nil {
			return nil, fmt.Errorf("service %q: bad %s max_failure_ratio %q", svc, key, r.Value)
		}
		out.MaxFailureRatio = float32(v)
	}
	if order := scalarOf(mapValue(uc, "order")); order != "" {
		out.Order = order
	}
	return &out, nil
}

// unhandledKeys lists service and deploy keys the planner ignores.
func unhandledKeys(f *File, svc string) []string {
	handledService := map[string]bool{
		"image": true, "entrypoint": true, "command": true, "hostname": true,
		"environment": true, "working_dir": true, "user": true, "labels": true,
		"volumes": true, "ports": true, "networks": true, "secrets": true,
		"configs": true, "extra_hosts": true, "deploy": true, "tty": true,
		"stdin_open": true, "read_only": true, "stop_grace_period": true, "stop_signal": true,
		"healthcheck": true, "logging": true, "sysctls": true, "dns": true,
		"cap_add": true, "cap_drop": true, "oom_score_adj": true,
	}
	handledDeploy := map[string]bool{
		"mode": true, "replicas": true, "labels": true, "placement": true,
		"resources": true, "restart_policy": true, "update_config": true,
		"rollback_config": true, "endpoint_mode": true,
	}
	var out []string
	for _, k := range f.ServiceKeys(svc) {
		if !handledService[k] {
			out = append(out, k)
		}
	}
	for _, k := range f.DeployKeys(svc) {
		if !handledDeploy[k] {
			out = append(out, "deploy."+k)
		}
	}
	return out
}

// Shellwords splits a command line honoring single/double quotes.
func Shellwords(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	hasCur := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
			hasCur = true
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
			hasCur = true
		case quote == 0 && (r == ' ' || r == '\t'):
			if hasCur {
				out = append(out, cur.String())
				cur.Reset()
				hasCur = false
			}
		default:
			cur.WriteRune(r)
			hasCur = true
		}
	}
	if escaped {
		cur.WriteRune('\\')
		hasCur = true
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in %q", s)
	}
	if hasCur {
		out = append(out, cur.String())
	}
	return out, nil
}

// ParseMemory parses compose memory sizes like 300M or 1G into bytes.
func ParseMemory(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "b"), "B")
	// Drop the "i" of Ki/Mi/Gi forms.
	if l := strings.ToLower(s); strings.HasSuffix(l, "ki") || strings.HasSuffix(l, "mi") || strings.HasSuffix(l, "gi") {
		s = s[:len(s)-1]
	}
	mult := int64(1)
	rest := s
	lower := strings.ToLower(s)
	for _, suf := range []struct {
		suffix string
		mult   int64
	}{{"k", 1024}, {"m", 1024 * 1024}, {"g", 1024 * 1024 * 1024}} {
		if strings.HasSuffix(lower, suf.suffix) {
			mult = suf.mult
			rest = s[:len(s)-1]
			break
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
	if err != nil {
		return 0, fmt.Errorf("bad memory size %q", s)
	}
	return int64(v * float64(mult)), nil
}

// ParseCPUs parses a cpus value into NanoCPUs.
func ParseCPUs(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("bad cpus value %q", s)
	}
	return int64(v * 1e9), nil
}
