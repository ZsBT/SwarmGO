package dockerx

import (
	"strings"

	"github.com/docker/docker/api/types/registry"
	"swarmgo/internal/settings"
)

// RegistryHostOfImage extracts the registry host from an image reference,
// or "" for Docker Hub images.
func RegistryHostOfImage(image string) string {
	ref := image
	if i := strings.Index(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	parts := strings.SplitN(ref, "/", 2)
	if len(parts) < 2 {
		return ""
	}
	host := parts[0]
	if strings.Contains(host, ".") || strings.Contains(host, ":") || host == "localhost" {
		return host
	}
	return ""
}

// FindRegistryAuth matches settings entries against an image reference.
func FindRegistryAuth(regs []settings.RegistryAuth, image string) (settings.RegistryAuth, bool) {
	host := strings.ToLower(RegistryHostOfImage(image))
	for _, r := range regs {
		srv := normalizeServer(r.Server)
		if host == "" {
			if srv == "" || srv == "docker.io" || srv == "index.docker.io" || srv == "registry-1.docker.io" {
				return r, true
			}
			continue
		}
		if srv == host {
			return r, true
		}
	}
	return settings.RegistryAuth{}, false
}

func normalizeServer(s string) string {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	return strings.ToLower(strings.TrimSuffix(s, "/"))
}

// AuthForImage returns encoded credentials matching an image, or "".
func AuthForImage(regs []settings.RegistryAuth, image string) string {
	auth, ok := FindRegistryAuth(regs, image)
	if !ok {
		return ""
	}
	enc, err := EncodeRegistryAuth(auth)
	if err != nil {
		return ""
	}
	return enc
}

// EncodeRegistryAuth encodes credentials for the X-Registry-Auth header.
func EncodeRegistryAuth(a settings.RegistryAuth) (string, error) {
	return registry.EncodeAuthConfig(registry.AuthConfig{
		Username:      a.Username,
		Password:      a.Password,
		ServerAddress: a.Server,
	})
}
