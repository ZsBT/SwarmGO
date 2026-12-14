package dockerx

import (
	"testing"

	"github.com/docker/docker/api/types/swarm"
)

func TestNextVersionedName(t *testing.T) {
	cases := []struct {
		existing []string
		name     string
		want     string
	}{
		{[]string{"pw"}, "pw", "pw_v2"},
		{[]string{"pw", "pw_v2"}, "pw", "pw_v3"},
		{[]string{"pw", "pw_v2"}, "pw_v2", "pw_v3"},
		{[]string{"other"}, "pw", "pw_v2"},
		{[]string{"my_v2_secret"}, "my_v2_secret", "my_v2_secret_v2"},
		{[]string{"a_v10"}, "a_v10", "a_v11"},
	}
	for _, c := range cases {
		if got := NextVersionedName(c.existing, c.name); got != c.want {
			t.Errorf("NextVersionedName(%v, %q) = %q want %q", c.existing, c.name, got, c.want)
		}
	}
}

func TestServiceUsesObjects(t *testing.T) {
	var svc swarm.Service
	if ServiceUsesSecret(svc, "x") || ServiceUsesConfig(svc, "x") {
		t.Error("empty service should use nothing")
	}
	svc.Spec.TaskTemplate.ContainerSpec = &swarm.ContainerSpec{
		Secrets: []*swarm.SecretReference{{SecretName: "pw"}},
		Configs: []*swarm.ConfigReference{{ConfigName: "cfg"}},
	}
	if !ServiceUsesSecret(svc, "pw") || !ServiceUsesConfig(svc, "cfg") {
		t.Error("expected matches")
	}
	if ServiceUsesSecret(svc, "nope") || ServiceUsesConfig(svc, "nope") {
		t.Error("unexpected matches")
	}
}
