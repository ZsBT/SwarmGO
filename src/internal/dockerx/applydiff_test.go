package dockerx

import (
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"swarmgo/internal/compose"
)

func testBaseSpec() swarm.ServiceSpec {
	replicas := uint64(2)
	return swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   "st_web",
			Labels: map[string]string{StackNamespaceLabel: "st"},
		},
		Mode: swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{Image: "nginx:1.25"},
			Networks:      []swarm.NetworkAttachmentConfig{{Target: "netid1"}},
		},
	}
}

func testBasePlan() *compose.ServicePlan {
	spec := testBaseSpec()
	spec.TaskTemplate.Networks = nil
	return &compose.ServicePlan{Name: "st_web", Spec: spec, Networks: []string{"net1"}}
}

var testNetIDs = map[string]string{"net1": "netid1", "net2": "netid2"}

func TestPlanMatchesIdentical(t *testing.T) {
	if !PlanMatchesDaemon(testBasePlan(), testBaseSpec(), testNetIDs) {
		t.Fatal("identical plan reported as changed")
	}
}

func TestPlanMatchesReplicasChange(t *testing.T) {
	daemon := testBaseSpec()
	replicas := uint64(3)
	daemon.Mode.Replicated.Replicas = &replicas
	if PlanMatchesDaemon(testBasePlan(), daemon, testNetIDs) {
		t.Fatal("replica change reported as unchanged")
	}
}

func TestPlanMatchesReplicasNilDefault(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.Mode.Replicated.Replicas = nil
	daemon := testBaseSpec()
	one := uint64(1)
	daemon.Mode.Replicated.Replicas = &one
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("nil replicas vs 1 reported as changed")
	}
}

func TestPlanMatchesUnpinnedDigest(t *testing.T) {
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	if !PlanMatchesDaemon(testBasePlan(), daemon, testNetIDs) {
		t.Fatal("resolved digest of same tag reported as changed")
	}
}

func TestPlanMatchesTagChange(t *testing.T) {
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.26"
	if PlanMatchesDaemon(testBasePlan(), daemon, testNetIDs) {
		t.Fatal("tag change reported as unchanged")
	}
}

func TestPlanMatchesPinnedMismatch(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:aaa"
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:bbb"
	if PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("digest mismatch reported as unchanged")
	}
}

func TestPlanMatchesCarriesInexpressibleMount(t *testing.T) {
	plan := testBasePlan()
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Mounts = []mount.Mount{{
		Type: "bind", Source: "/host", Target: "/c",
		BindOptions: &mount.BindOptions{},
	}}
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("inexpressible daemon mount not carried")
	}
	if n := len(plan.Spec.TaskTemplate.ContainerSpec.Mounts); n != 0 {
		t.Fatalf("plan mutated: %d mounts", n)
	}
}

func TestPlanMatchesNetworkOrder(t *testing.T) {
	plan := testBasePlan()
	plan.Networks = []string{"net1", "net2"}
	daemon := testBaseSpec()
	daemon.TaskTemplate.Networks = []swarm.NetworkAttachmentConfig{{Target: "netid2"}, {Target: "netid1"}}
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("reordered networks reported as changed")
	}
}

func TestPlanMatchesUnknownNetwork(t *testing.T) {
	plan := testBasePlan()
	plan.Networks = []string{"ghost"}
	if PlanMatchesDaemon(plan, testBaseSpec(), testNetIDs) {
		t.Fatal("unresolvable network reported as unchanged")
	}
}

func TestPlanMatchesHealthDefaults(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.ContainerSpec.Healthcheck = &container.HealthConfig{Test: []string{"CMD", "true"}}
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Healthcheck = &container.HealthConfig{
		Test: []string{"CMD", "true"}, Interval: 30 * time.Second, Timeout: 30 * time.Second, Retries: 3,
	}
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("daemon healthcheck defaults reported as changed")
	}
}

func TestPlanMatchesStopSignal(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.ContainerSpec.StopSignal = "SIGTERM"
	if PlanMatchesDaemon(plan, testBaseSpec(), testNetIDs) {
		t.Fatal("stop signal change reported as unchanged")
	}
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.StopSignal = "SIGTERM"
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("identical stop signal reported as changed")
	}
}

func TestPlanMatchesPidsLimit(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.Resources = &swarm.ResourceRequirements{
		Limits: &swarm.Limit{Pids: 100},
	}
	if PlanMatchesDaemon(plan, testBaseSpec(), testNetIDs) {
		t.Fatal("pids limit change reported as unchanged")
	}
	daemon := testBaseSpec()
	daemon.TaskTemplate.Resources = &swarm.ResourceRequirements{
		Limits: &swarm.Limit{Pids: 100},
	}
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("identical pids limit reported as changed")
	}
}

func TestPlanMatchesPlatformsIgnored(t *testing.T) {
	daemon := testBaseSpec()
	daemon.TaskTemplate.Placement = &swarm.Placement{
		Platforms: []swarm.Platform{{Architecture: "amd64", OS: "linux"}},
	}
	if !PlanMatchesDaemon(testBasePlan(), daemon, testNetIDs) {
		t.Fatal("daemon-filled platforms reported as changed")
	}
}

func TestPlanMatchesEndpointDefault(t *testing.T) {
	daemon := testBaseSpec()
	daemon.EndpointSpec = &swarm.EndpointSpec{Mode: "vip"}
	if !PlanMatchesDaemon(testBasePlan(), daemon, testNetIDs) {
		t.Fatal("default vip endpoint reported as changed")
	}
}

func TestMergeKeepsRunningDigest(t *testing.T) {
	plan := testBasePlan()
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	replicas := uint64(3)
	daemon.Mode.Replicated.Replicas = &replicas
	if PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("replica change reported as unchanged")
	}
	merged := mergeDaemonState(plan.Spec, daemon)
	if got := merged.TaskTemplate.ContainerSpec.Image; got != "nginx:1.25@sha256:deadbeef" {
		t.Fatalf("merged image = %q, want running digest kept", got)
	}
	if got := plan.Spec.TaskTemplate.ContainerSpec.Image; got != "nginx:1.25" {
		t.Fatalf("plan mutated: image = %q", got)
	}
}

func TestMergeKeepsNewTag(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.ContainerSpec.Image = "nginx:1.26"
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	merged := mergeDaemonState(plan.Spec, daemon)
	if got := merged.TaskTemplate.ContainerSpec.Image; got != "nginx:1.26" {
		t.Fatalf("merged image = %q, want new tag sent for fresh resolution", got)
	}
}

func TestMergeKeepsExplicitPin(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:aaa"
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:bbb"
	merged := mergeDaemonState(plan.Spec, daemon)
	if got := merged.TaskTemplate.ContainerSpec.Image; got != "nginx:1.25@sha256:aaa" {
		t.Fatalf("merged image = %q, want explicit pin kept", got)
	}
}

func TestPlanMatchesIdenticalPinned(t *testing.T) {
	plan := testBasePlan()
	plan.Spec.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	if !PlanMatchesDaemon(plan, daemon, testNetIDs) {
		t.Fatal("identical pinned plan reported as changed")
	}
}

func TestPlanSkipsDaemon(t *testing.T) {
	daemon := testBaseSpec()
	daemon.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	if !PlanSkipsDaemon(testBasePlan(), daemon, testNetIDs) {
		t.Fatal("pinned match not skipped")
	}
	if PlanSkipsDaemon(testBasePlan(), testBaseSpec(), testNetIDs) {
		t.Fatal("unpinned match skipped, SHA would never restore")
	}
	changed := testBaseSpec()
	changed.TaskTemplate.ContainerSpec.Image = "nginx:1.25@sha256:deadbeef"
	replicas := uint64(5)
	changed.Mode.Replicated.Replicas = &replicas
	if PlanSkipsDaemon(testBasePlan(), changed, testNetIDs) {
		t.Fatal("changed spec skipped")
	}
}
