package dockerx

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/compose"
)

// PlanMatchesDaemon reports whether a planned service already matches the
// daemon state. Network names resolve through netIDs. Uncertain cases
// report false (update) so deploys converge.
func PlanMatchesDaemon(sp *compose.ServicePlan, daemon swarm.ServiceSpec, netIDs map[string]string) bool {
	merged := mergeDaemonState(sp.Spec, daemon)
	return networksMatch(sp.Networks, daemon.TaskTemplate.Networks, netIDs) &&
		specsEqual(merged, daemon)
}

// PlanSkipsDaemon reports whether apply would skip this service: the specs
// match and the daemon image already carries a digest. Unpinned matches
// still update at deploy to restore the SHA.
func PlanSkipsDaemon(sp *compose.ServicePlan, daemon swarm.ServiceSpec, netIDs map[string]string) bool {
	if !PlanMatchesDaemon(sp, daemon, netIDs) {
		return false
	}
	cs := daemon.TaskTemplate.ContainerSpec
	return cs != nil && strings.Contains(cs.Image, "@")
}

// networksMatch compares wanted network names against attachments by ID set.
func networksMatch(names []string, attach []swarm.NetworkAttachmentConfig, netIDs map[string]string) bool {
	if len(names) != len(attach) {
		return false
	}
	want := map[string]int{}
	for _, n := range names {
		id, ok := netIDs[n]
		if !ok {
			return false
		}
		want[id]++
	}
	for _, a := range attach {
		want[a.Target]--
		if want[a.Target] < 0 {
			return false
		}
	}
	return true
}

// mergeDaemonState carries daemon-side inexpressible state into a plan copy:
// mounts and ports the file cannot express, runtime config targets, and
// the running image digest. The plan is never mutated.
func mergeDaemonState(plan, daemon swarm.ServiceSpec) swarm.ServiceSpec {
	out := plan
	pcs, dcs := plan.TaskTemplate.ContainerSpec, daemon.TaskTemplate.ContainerSpec
	if pcs == nil || dcs == nil {
		return out
	}
	cs := *pcs
	// A tag-only plan matches any digest of that tag, so keep the running
	// pin instead of unpinning it. A changed tag still goes through so the
	// daemon resolves a fresh digest, and an explicit pin always wins.
	if !strings.Contains(cs.Image, "@") && DisplayImage(dcs.Image) == DisplayImage(cs.Image) {
		cs.Image = dcs.Image
	}
	cs.Mounts = append([]mount.Mount{}, pcs.Mounts...)
	have := map[string]bool{}
	for _, m := range cs.Mounts {
		have[mountTriple(m)] = true
	}
	for _, m := range dcs.Mounts {
		if mountInexpressible(m) && !have[mountTriple(m)] {
			cs.Mounts = append(cs.Mounts, m)
		}
	}
	cs.Configs = append([]*swarm.ConfigReference{}, pcs.Configs...)
	for _, r := range dcs.Configs {
		if r != nil && r.Runtime != nil && !configRefPresent(cs.Configs, r.ConfigName) {
			cs.Configs = append(cs.Configs, r)
		}
	}
	out.TaskTemplate.ContainerSpec = &cs
	var ports []swarm.PortConfig
	mode := swarm.ResolutionMode("")
	if out.EndpointSpec != nil {
		ports = append([]swarm.PortConfig{}, out.EndpointSpec.Ports...)
		mode = out.EndpointSpec.Mode
	}
	for _, p := range daemonPorts(daemon) {
		if p.Name != "" && !portTriplePresent(ports, p) {
			ports = append(ports, p)
		}
	}
	if len(ports) > 0 || out.EndpointSpec != nil {
		out.EndpointSpec = &swarm.EndpointSpec{Mode: mode, Ports: ports}
	}
	return out
}

func mountTriple(m mount.Mount) string {
	return string(m.Type) + "\x00" + m.Source + "\x00" + m.Target
}

// mountInexpressible reports whether a mount cannot come from a compose file.
func mountInexpressible(m mount.Mount) bool {
	switch m.Type {
	case "bind", "volume":
		if m.Source == "" || m.Target == "" {
			return true
		}
		return m.BindOptions != nil || m.VolumeOptions != nil ||
			m.ImageOptions != nil || m.TmpfsOptions != nil ||
			m.ClusterOptions != nil || m.Consistency != ""
	case "tmpfs", "npipe":
		return false
	default:
		return true
	}
}

func configRefPresent(refs []*swarm.ConfigReference, name string) bool {
	for _, r := range refs {
		if r != nil && r.ConfigName == name {
			return true
		}
	}
	return false
}

func daemonPorts(spec swarm.ServiceSpec) []swarm.PortConfig {
	if spec.EndpointSpec == nil {
		return nil
	}
	return spec.EndpointSpec.Ports
}

func portTriplePresent(ports []swarm.PortConfig, p swarm.PortConfig) bool {
	for _, q := range ports {
		if q.TargetPort == p.TargetPort && q.PublishedPort == p.PublishedPort &&
			q.Protocol == p.Protocol && q.PublishMode == p.PublishMode {
			return true
		}
	}
	return false
}

// specsEqual compares two service specs. TaskTemplate.Networks is excluded
// (compared separately by ID set) and ForceUpdate is ignored.
func specsEqual(a, b swarm.ServiceSpec) bool {
	if a.Name != b.Name || !strMapEq(a.Labels, b.Labels) {
		return false
	}
	if !modeEq(a.Mode, b.Mode) {
		return false
	}
	if !containerEq(a.TaskTemplate.ContainerSpec, b.TaskTemplate.ContainerSpec) {
		return false
	}
	if !placementEq(a.TaskTemplate.Placement, b.TaskTemplate.Placement) {
		return false
	}
	if !reflect.DeepEqual(normResources(a.TaskTemplate.Resources), normResources(b.TaskTemplate.Resources)) {
		return false
	}
	if !reflect.DeepEqual(a.TaskTemplate.RestartPolicy, b.TaskTemplate.RestartPolicy) {
		return false
	}
	if !driverEq(a.TaskTemplate.LogDriver, b.TaskTemplate.LogDriver) {
		return false
	}
	if !reflect.DeepEqual(a.UpdateConfig, b.UpdateConfig) {
		return false
	}
	if !reflect.DeepEqual(a.RollbackConfig, b.RollbackConfig) {
		return false
	}
	if !endpointEq(a.EndpointSpec, b.EndpointSpec) {
		return false
	}
	return len(a.Networks) == 0 && len(b.Networks) == 0
}

func repVal(r *uint64) uint64 {
	if r == nil {
		return 1
	}
	return *r
}

func modeEq(a, b swarm.ServiceMode) bool {
	if (a.Replicated == nil) != (b.Replicated == nil) {
		return false
	}
	if a.Replicated != nil && repVal(a.Replicated.Replicas) != repVal(b.Replicated.Replicas) {
		return false
	}
	return (a.Global == nil) == (b.Global == nil) &&
		(a.ReplicatedJob == nil) == (b.ReplicatedJob == nil) &&
		(a.GlobalJob == nil) == (b.GlobalJob == nil)
}

func normResources(r *swarm.ResourceRequirements) swarm.ResourceRequirements {
	if r == nil {
		return swarm.ResourceRequirements{}
	}
	return *r
}

func driverEq(a, b *swarm.Driver) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Name == b.Name && strMapEq(a.Options, b.Options)
}

func endpointEq(a, b *swarm.EndpointSpec) bool {
	var ap, bp []swarm.PortConfig
	am, bm := "vip", "vip"
	if a != nil {
		ap = a.Ports
		if a.Mode != "" {
			am = string(a.Mode)
		}
	}
	if b != nil {
		bp = b.Ports
		if b.Mode != "" {
			bm = string(b.Mode)
		}
	}
	if am != bm {
		return false
	}
	akeys := make([]string, 0, len(ap))
	for _, p := range ap {
		akeys = append(akeys, portFullKey(p))
	}
	bkeys := make([]string, 0, len(bp))
	for _, p := range bp {
		bkeys = append(bkeys, portFullKey(p))
	}
	return multisetEq(akeys, bkeys)
}

func portFullKey(p swarm.PortConfig) string {
	return fmt.Sprintf("%d/%d/%s/%s/%s", p.TargetPort, p.PublishedPort, p.Protocol, p.PublishMode, p.Name)
}

func containerEq(a, b *swarm.ContainerSpec) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !imageEq(a.Image, b.Image) {
		return false
	}
	if !strMapEq(a.Labels, b.Labels) {
		return false
	}
	if !strSliceEq(a.Command, b.Command) || !strSliceEq(a.Args, b.Args) {
		return false
	}
	if a.Hostname != b.Hostname || a.Dir != b.Dir || a.User != b.User {
		return false
	}
	if !strSliceEq(a.Env, b.Env) || !strSliceEq(a.Groups, b.Groups) {
		return false
	}
	if a.TTY != b.TTY || a.OpenStdin != b.OpenStdin || a.ReadOnly != b.ReadOnly {
		return false
	}
	akeys := make([]string, 0, len(a.Mounts))
	for _, m := range a.Mounts {
		akeys = append(akeys, fmt.Sprintf("%#v", m))
	}
	bkeys := make([]string, 0, len(b.Mounts))
	for _, m := range b.Mounts {
		bkeys = append(bkeys, fmt.Sprintf("%#v", m))
	}
	if !multisetEq(akeys, bkeys) {
		return false
	}
	if a.StopSignal != b.StopSignal {
		return false
	}
	if !reflect.DeepEqual(a.StopGracePeriod, b.StopGracePeriod) {
		return false
	}
	if !healthEq(a.Healthcheck, b.Healthcheck) {
		return false
	}
	ahosts := append([]string{}, a.Hosts...)
	bhosts := append([]string{}, b.Hosts...)
	sort.Strings(ahosts)
	sort.Strings(bhosts)
	if !strSliceEq(ahosts, bhosts) {
		return false
	}
	if !dnsEq(a.DNSConfig, b.DNSConfig) {
		return false
	}
	asecrets := make([]string, 0, len(a.Secrets))
	for _, r := range a.Secrets {
		asecrets = append(asecrets, secretRefKey(r))
	}
	bsecrets := make([]string, 0, len(b.Secrets))
	for _, r := range b.Secrets {
		bsecrets = append(bsecrets, secretRefKey(r))
	}
	if !multisetEq(asecrets, bsecrets) {
		return false
	}
	aconfigs := make([]string, 0, len(a.Configs))
	for _, r := range a.Configs {
		aconfigs = append(aconfigs, configRefKey(r))
	}
	bconfigs := make([]string, 0, len(b.Configs))
	for _, r := range b.Configs {
		bconfigs = append(bconfigs, configRefKey(r))
	}
	if !multisetEq(aconfigs, bconfigs) {
		return false
	}
	if a.Isolation != b.Isolation || a.OomScoreAdj != b.OomScoreAdj {
		return false
	}
	if !strMapEq(a.Sysctls, b.Sysctls) {
		return false
	}
	if !strSliceEq(a.CapabilityAdd, b.CapabilityAdd) || !strSliceEq(a.CapabilityDrop, b.CapabilityDrop) {
		return false
	}
	if !reflect.DeepEqual(a.Privileges, b.Privileges) || !reflect.DeepEqual(a.Init, b.Init) {
		return false
	}
	return reflect.DeepEqual(normUlimits(a.Ulimits), normUlimits(b.Ulimits))
}

func normUlimits(u []*container.Ulimit) []*container.Ulimit {
	if len(u) == 0 {
		return nil
	}
	return u
}

// imageEq compares images; pinned references must match exactly while
// unpinned tags match any digest of that tag.
func imageEq(plan, daemon string) bool {
	if strings.Contains(plan, "@") {
		return plan == daemon
	}
	return DisplayImage(plan) == DisplayImage(daemon)
}

func healthEq(a, b *container.HealthConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !strSliceEq(a.Test, b.Test) {
		return false
	}
	return durEq(a.Interval, b.Interval, 30*time.Second) &&
		durEq(a.Timeout, b.Timeout, 30*time.Second) &&
		intEqDefault(a.Retries, b.Retries, 3) &&
		a.StartPeriod == b.StartPeriod
}

func durEq(a, b, def time.Duration) bool {
	return a == b || (a == 0 && b == def) || (a == def && b == 0)
}

func intEqDefault(a, b, def int) bool {
	return a == b || (a == 0 && b == def) || (a == def && b == 0)
}

func dnsEq(a, b *swarm.DNSConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return strSliceEq(a.Nameservers, b.Nameservers) &&
		strSliceEq(a.Search, b.Search) &&
		strSliceEq(a.Options, b.Options)
}

func secretRefKey(r *swarm.SecretReference) string {
	if r == nil {
		return ""
	}
	return r.SecretName + "\x00" + fileTargetKey(r.File)
}

func fileTargetKey(t *swarm.SecretReferenceFileTarget) string {
	if t == nil {
		return ""
	}
	return t.Name + "\x00" + t.UID + "\x00" + t.GID + "\x00" + t.Mode.String()
}

func configRefKey(r *swarm.ConfigReference) string {
	if r == nil {
		return ""
	}
	target := ""
	if r.File != nil {
		target = r.File.Name + "\x00" + r.File.UID + "\x00" + r.File.GID + "\x00" + r.File.Mode.String()
	}
	return r.ConfigName + "\x00" + target + "\x00" + fmt.Sprintf("%#v", r.Runtime)
}

func placementEq(a, b *swarm.Placement) bool {
	return reflect.DeepEqual(normPlacement(a), normPlacement(b))
}

func normPlacement(p *swarm.Placement) swarm.Placement {
	if p == nil {
		return swarm.Placement{}
	}
	out := *p
	out.Platforms = nil // daemon-filled, never authored
	if len(out.Constraints) == 0 {
		out.Constraints = nil
	}
	if len(out.Preferences) == 0 {
		out.Preferences = nil
	}
	return out
}

func strMapEq(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func strSliceEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func multisetEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := map[string]int{}
	for _, s := range a {
		counts[s]++
	}
	for _, s := range b {
		counts[s]--
		if counts[s] < 0 {
			return false
		}
	}
	return true
}
