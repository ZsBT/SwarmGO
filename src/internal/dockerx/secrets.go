package dockerx

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types/swarm"
)

// ObjectInfo is one secret or config in display form.
type ObjectInfo struct {
	ID      string
	Name    string
	Updated string
}

// ListSecrets returns all secrets ordered by name.
func (c *Client) ListSecrets() ([]ObjectInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	list, err := c.cli.SecretList(ctx, swarm.SecretListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]ObjectInfo, 0, len(list))
	for _, s := range list {
		out = append(out, ObjectInfo{
			ID: s.ID, Name: s.Spec.Name,
			Updated: s.Meta.UpdatedAt.Local().Format("2006-01-02 15:04"),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ListConfigs returns all configs ordered by name.
func (c *Client) ListConfigs() ([]ObjectInfo, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	list, err := c.cli.ConfigList(ctx, swarm.ConfigListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]ObjectInfo, 0, len(list))
	for _, cfg := range list {
		if cfg.Spec.Name == SettingsConfigName {
			continue
		}
		out = append(out, ObjectInfo{
			ID: cfg.ID, Name: cfg.Spec.Name,
			Updated: cfg.Meta.UpdatedAt.Local().Format("2006-01-02 15:04"),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// CreateSecret creates a secret, returning its ID.
func (c *Client) CreateSecret(name string, data []byte) (string, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	resp, err := c.cli.SecretCreate(ctx, swarm.SecretSpec{
		Annotations: swarm.Annotations{Name: name},
		Data:        data,
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// CreateConfig creates a config, returning its ID.
func (c *Client) CreateConfig(name string, data []byte) (string, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	resp, err := c.cli.ConfigCreate(ctx, swarm.ConfigSpec{
		Annotations: swarm.Annotations{Name: name},
		Data:        data,
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// RemoveSecret deletes a secret.
func (c *Client) RemoveSecret(id string) error {
	ctx, cancel := c.ctx()
	defer cancel()
	return c.cli.SecretRemove(ctx, id)
}

// RemoveConfig deletes a config.
func (c *Client) RemoveConfig(id string) error {
	ctx, cancel := c.ctx()
	defer cancel()
	return c.cli.ConfigRemove(ctx, id)
}

// ServicesUsingSecret returns services referencing a secret.
func (c *Client) ServicesUsingSecret(name string) ([]swarm.Service, error) {
	return c.servicesUsing(func(svc swarm.Service) bool {
		return ServiceUsesSecret(svc, name)
	})
}

// ServicesUsingConfig returns services referencing a config.
func (c *Client) ServicesUsingConfig(name string) ([]swarm.Service, error) {
	return c.servicesUsing(func(svc swarm.Service) bool {
		return ServiceUsesConfig(svc, name)
	})
}

func (c *Client) servicesUsing(match func(swarm.Service) bool) ([]swarm.Service, error) {
	ctx, cancel := c.ctx()
	defer cancel()
	list, err := c.cli.ServiceList(ctx, swarm.ServiceListOptions{})
	if err != nil {
		return nil, err
	}
	var out []swarm.Service
	for _, s := range list {
		if match(s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// ServiceUsesSecret reports whether a service references a secret.
func ServiceUsesSecret(svc swarm.Service, name string) bool {
	cs := svc.Spec.TaskTemplate.ContainerSpec
	if cs == nil {
		return false
	}
	for _, r := range cs.Secrets {
		if r != nil && r.SecretName == name {
			return true
		}
	}
	return false
}

// ServiceUsesConfig reports whether a service references a config.
func ServiceUsesConfig(svc swarm.Service, name string) bool {
	cs := svc.Spec.TaskTemplate.ContainerSpec
	if cs == nil {
		return false
	}
	for _, r := range cs.Configs {
		if r != nil && r.ConfigName == name {
			return true
		}
	}
	return false
}

// RetargetSecret rewrites secret references old->new in one service.
func (c *Client) RetargetSecret(id, oldName, newName, newID string) error {
	return c.UpdateService(id, "", func(spec *swarm.ServiceSpec) error {
		cs, err := containerSpecOf(spec)
		if err != nil {
			return err
		}
		for _, r := range cs.Secrets {
			if r != nil && r.SecretName == oldName {
				r.SecretName = newName
				r.SecretID = newID
			}
		}
		return nil
	})
}

// RetargetConfig rewrites config references old->new in one service.
func (c *Client) RetargetConfig(id, oldName, newName, newID string) error {
	return c.UpdateService(id, "", func(spec *swarm.ServiceSpec) error {
		cs, err := containerSpecOf(spec)
		if err != nil {
			return err
		}
		for _, r := range cs.Configs {
			if r != nil && r.ConfigName == oldName {
				r.ConfigName = newName
				r.ConfigID = newID
			}
		}
		return nil
	})
}

// NextVersionedName derives base_vN from existing names.
func NextVersionedName(existing []string, name string) string {
	base := name
	if i := strings.LastIndex(name, "_v"); i > 0 {
		if _, err := strconv.Atoi(name[i+2:]); err == nil {
			base = name[:i]
		}
	}
	max := 1
	for _, e := range existing {
		if e == base {
			continue
		}
		if strings.HasPrefix(e, base+"_v") {
			if n, err := strconv.Atoi(strings.TrimPrefix(e, base+"_v")); err == nil && n > max {
				max = n
			}
		}
	}
	return fmt.Sprintf("%s_v%d", base, max+1)
}
