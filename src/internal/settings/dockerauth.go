package settings

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// dockerConfigEntry is one value of a docker config.json "auths" map.
// Docker stores base64(user:password) in Auth; some tools write the
// Username/Password fields instead.
type dockerConfigEntry struct {
	Auth     string `json:"auth"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// ParseDockerConfigAuths decodes the "auths" section of a docker
// config.json file into registry entries. Results are sorted by server.
// Entries without usable credentials are not returned; one warning per
// skipped entry explains why.
func ParseDockerConfigAuths(data []byte) (imported []RegistryAuth, skipped []string, err error) {
	var cfg struct {
		Auths map[string]dockerConfigEntry `json:"auths"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, nil, fmt.Errorf("invalid docker config: %w", err)
	}
	keys := make([]string, 0, len(cfg.Auths))
	for k := range cfg.Auths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		server := CanonicalRegistryServer(k)
		if server == "" {
			skipped = append(skipped, fmt.Sprintf("%q: empty server name", k))
			continue
		}
		e := cfg.Auths[k]
		var user, pass string
		if strings.TrimSpace(e.Auth) != "" {
			user, pass, err = DecodeDockerAuth(e.Auth)
			if err != nil {
				skipped = append(skipped, fmt.Sprintf("%s: %v", server, err))
				continue
			}
		} else if e.Username != "" {
			user, pass = e.Username, e.Password
		} else {
			skipped = append(skipped, fmt.Sprintf("%s: no credentials (need \"auth\" or username/password)", server))
			continue
		}
		imported = append(imported, RegistryAuth{Server: server, Username: user, Password: pass})
	}
	return imported, skipped, nil
}

// MergeRegistryAuths merges imported entries into existing ones, matching
// by canonical server name (scheme, path, and case insensitive). Matches
// update credentials in place and canonicalize the stored server string so
// auth lookup matches; new servers append. It returns the merged slice
// plus added/updated counts. Neither input slice is modified.
func MergeRegistryAuths(existing, imported []RegistryAuth) (merged []RegistryAuth, added, updated int) {
	merged = append([]RegistryAuth(nil), existing...)
	index := make(map[string]int, len(merged))
	for i, r := range merged {
		if c := CanonicalRegistryServer(r.Server); c != "" {
			if _, dup := index[c]; !dup {
				index[c] = i
			}
		}
	}
	for _, r := range imported {
		c := CanonicalRegistryServer(r.Server)
		if c == "" {
			continue
		}
		next := RegistryAuth{Server: c, Username: r.Username, Password: r.Password}
		if i, ok := index[c]; ok {
			merged[i] = next
			updated++
		} else {
			index[c] = len(merged)
			merged = append(merged, next)
			added++
		}
	}
	return merged, added, updated
}

// DecodeDockerAuth decodes a base64 "username:password" auth token. The
// password may itself contain colons; only the first one separates.
func DecodeDockerAuth(token string) (username, password string, err error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(token))
		if err != nil {
			return "", "", fmt.Errorf("invalid auth token: %w", err)
		}
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	if !ok || user == "" {
		return "", "", fmt.Errorf("invalid auth token: want base64(username:password)")
	}
	return user, pass, nil
}

// CanonicalRegistryServer reduces a registry key to its host form so auth
// lookup matches: "https://index.docker.io/v1/" becomes "index.docker.io".
func CanonicalRegistryServer(server string) string {
	s := strings.TrimSpace(server)
	lower := strings.ToLower(s)
	for _, scheme := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, scheme) {
			s = s[len(scheme):]
			break
		}
	}
	if i := strings.Index(s, "/"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(strings.TrimSpace(s))
}
