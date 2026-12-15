package settings

import (
	"encoding/base64"
	"strings"
	"testing"
)

func mustB64(t *testing.T, s string) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func TestDecodeDockerAuth(t *testing.T) {
	user, pass, err := DecodeDockerAuth(mustB64(t, "hubuser:hubpass"))
	if err != nil {
		t.Fatalf("DecodeDockerAuth: %v", err)
	}
	if user != "hubuser" || pass != "hubpass" {
		t.Errorf("got %q/%q, want hubuser/hubpass", user, pass)
	}
}

func TestDecodeDockerAuthPasswordWithColon(t *testing.T) {
	user, pass, err := DecodeDockerAuth(mustB64(t, "u:p:a"))
	if err != nil {
		t.Fatalf("DecodeDockerAuth: %v", err)
	}
	if user != "u" || pass != "p:a" {
		t.Errorf("got %q/%q, want u/\"p:a\"", user, pass)
	}
}

func TestDecodeDockerAuthRejects(t *testing.T) {
	for name, token := range map[string]string{
		"empty":        "",
		"not base64":   "!!!",
		"no colon":     mustB64(t, "nocolon"),
		"empty user":   mustB64(t, ":pass"),
		"blank spaces": "   ",
	} {
		if _, _, err := DecodeDockerAuth(token); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func TestCanonicalRegistryServer(t *testing.T) {
	cases := map[string]string{
		"https://index.docker.io/v1/": "index.docker.io",
		"http://localhost:5000/x":     "localhost:5000",
		"registry.example.com":        "registry.example.com",
		"registry.example.com/":       "registry.example.com",
		"  https://Example.COM/V1/  ": "example.com",
		"":                            "",
	}
	for in, want := range cases {
		if got := CanonicalRegistryServer(in); got != want {
			t.Errorf("CanonicalRegistryServer(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseDockerConfigAuths(t *testing.T) {
	data := `{"auths": {
		"registry.example.com": {"username": "e", "password": "p"},
		"https://index.docker.io/v1/": {"auth": "` + mustB64(t, "hubuser:hubpass") + `"},
		"empty.example.com": {},
		"bad.example.com": {"auth": "!!!"},
		"": {"auth": "` + mustB64(t, "u:p") + `"}
	}}`
	got, skipped, err := ParseDockerConfigAuths([]byte(data))
	if err != nil {
		t.Fatalf("ParseDockerConfigAuths: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("imported %d, want 2 (%+v)", len(got), got)
	}
	// Sorted by server regardless of JSON order.
	if got[0].Server != "index.docker.io" || got[0].Username != "hubuser" || got[0].Password != "hubpass" {
		t.Errorf("got[0] = %+v, want index.docker.io/hubuser", got[0])
	}
	if got[1].Server != "registry.example.com" || got[1].Username != "e" || got[1].Password != "p" {
		t.Errorf("got[1] = %+v, want registry.example.com/e", got[1])
	}
	if len(skipped) != 3 {
		t.Errorf("skipped %d, want 3 (%q)", len(skipped), skipped)
	}
}

func TestParseDockerConfigAuthsEmpty(t *testing.T) {
	for _, data := range []string{`{}`, `{"auths": {}}`, `{"auths": null}`} {
		got, skipped, err := ParseDockerConfigAuths([]byte(data))
		if err != nil {
			t.Errorf("%s: unexpected error %v", data, err)
			continue
		}
		if len(got) != 0 || len(skipped) != 0 {
			t.Errorf("%s: got %d imported %d skipped, want 0/0", data, len(got), len(skipped))
		}
	}
}

func TestParseDockerConfigAuthsBadJSON(t *testing.T) {
	if _, _, err := ParseDockerConfigAuths([]byte(`{oops`)); err == nil {
		t.Error("expected error, got nil")
	}
}

func TestMergeRegistryAuthsAdds(t *testing.T) {
	merged, added, updated := MergeRegistryAuths(nil, []RegistryAuth{
		{Server: "b.example.com", Username: "u1", Password: "p1"},
		{Server: "a.example.com", Username: "u2", Password: "p2"},
	})
	if added != 2 || updated != 0 {
		t.Errorf("added=%d updated=%d, want 2/0", added, updated)
	}
	if len(merged) != 2 || merged[0].Server != "b.example.com" || merged[1].Server != "a.example.com" {
		t.Errorf("order not preserved: %+v", merged)
	}
}

func TestMergeRegistryAuthsUpdates(t *testing.T) {
	existing := []RegistryAuth{
		{Server: "https://index.docker.io/v1/", Username: "old", Password: "old"},
		{Server: "Registry.Example.COM", Username: "keep", Password: "keep"},
	}
	imported := []RegistryAuth{
		{Server: "index.docker.io", Username: "new", Password: "new"},
		{Server: "registry.example.com", Username: "keep", Password: "changed"},
		{Server: "fresh.example.com", Username: "f", Password: "f"},
	}
	merged, added, updated := MergeRegistryAuths(existing, imported)
	if added != 1 || updated != 2 {
		t.Fatalf("added=%d updated=%d, want 1/2", added, updated)
	}
	if len(merged) != 3 {
		t.Fatalf("merged len %d, want 3", len(merged))
	}
	// Update canonicalizes the stored server form so auth lookup matches.
	if merged[0].Server != "index.docker.io" || merged[0].Username != "new" {
		t.Errorf("merged[0] = %+v, want canonical server with new creds", merged[0])
	}
	if merged[1].Server != "registry.example.com" || merged[1].Password != "changed" {
		t.Errorf("merged[1] = %+v, want canonical server with changed password", merged[1])
	}
	if merged[2].Server != "fresh.example.com" {
		t.Errorf("merged[2] = %+v, want appended fresh.example.com", merged[2])
	}
	// Identical credentials still count as an update (entry was matched).
	if _, _, u := MergeRegistryAuths(
		[]RegistryAuth{{Server: "a.example.com", Username: "u", Password: "p"}},
		[]RegistryAuth{{Server: "a.example.com", Username: "u", Password: "p"}},
	); u != 1 {
		t.Errorf("identical match: updated=%d, want 1", u)
	}
}

func TestMergeRegistryAuthsDuplicateImport(t *testing.T) {
	merged, added, updated := MergeRegistryAuths(nil, []RegistryAuth{
		{Server: "a.example.com", Username: "first", Password: "1"},
		{Server: "a.example.com", Username: "second", Password: "2"},
	})
	if added != 1 || updated != 1 {
		t.Fatalf("added=%d updated=%d, want 1/1", added, updated)
	}
	if len(merged) != 1 || merged[0].Username != "second" {
		t.Errorf("merged = %+v, want single entry with second creds", merged)
	}
}

func TestMergeRegistryAuthsSkipsBlankServer(t *testing.T) {
	merged, added, updated := MergeRegistryAuths(nil, []RegistryAuth{
		{Server: "  ", Username: "u", Password: "p"},
	})
	if len(merged) != 0 || added != 0 || updated != 0 {
		t.Errorf("got %+v added=%d updated=%d, want empty/0/0", merged, added, updated)
	}
}

func TestParseSkippedMentionsServer(t *testing.T) {
	_, skipped, err := ParseDockerConfigAuths([]byte(`{"auths": {"gone.example.com": {}}}`))
	if err != nil {
		t.Fatalf("ParseDockerConfigAuths: %v", err)
	}
	if len(skipped) != 1 || !strings.Contains(skipped[0], "gone.example.com") {
		t.Errorf("skipped = %q, want it to name the server", skipped)
	}
}
