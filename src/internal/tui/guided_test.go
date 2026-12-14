package tui

import (
	"os"
	"path/filepath"
	"testing"

	"swarmgo/internal/compose"
)

func testGuidedModel(t *testing.T) *GuidedModel {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "s.yaml")
	if err := os.WriteFile(path, []byte("services:\n  web:\n    image: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := compose.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return NewGuidedModel("s", "web", f,
		[]string{"front"}, []string{"pw"}, []string{"cfg"})
}

func TestGuidedSearchItems(t *testing.T) {
	g := testGuidedModel(t)
	_ = g.openSearch()
	if g.search == nil {
		t.Fatal("no search modal")
	}
	var kinds []string
	for _, it := range g.search.Items {
		kinds = append(kinds, it.Kind+":"+it.Label)
	}
	want := map[string]bool{"network:front": true, "secret:pw": true, "config:cfg": true}
	for _, k := range kinds {
		delete(want, k)
	}
	if len(want) != 0 {
		t.Fatalf("missing items: %v (got %v)", want, kinds)
	}
}

func TestGuidedSearchAdd(t *testing.T) {
	g := testGuidedModel(t)
	if cmd := g.applySearch(SearchItem{Kind: "secret", Label: "pw"}); cmd != nil {
		t.Error("fresh add should not emit status")
	}
	if len(g.secrets) != 1 || g.secrets[0].Name != "pw" {
		t.Fatalf("secrets = %+v", g.secrets)
	}
	if cmd := g.applySearch(SearchItem{Kind: "secret", Label: "pw"}); cmd == nil {
		t.Error("duplicate add should emit status")
	}
	if len(g.secrets) != 1 {
		t.Fatalf("duplicate added: %+v", g.secrets)
	}
	if cmd := g.applySearch(SearchItem{Kind: "network", Label: "front"}); cmd != nil {
		t.Error("fresh network add should not emit status")
	}
	if !contains(g.networks, "front") {
		t.Fatalf("networks = %v", g.networks)
	}
	if cmd := g.applySearch(SearchItem{Kind: "config", Label: "cfg"}); cmd != nil {
		t.Error("fresh config add should not emit status")
	}
	if len(g.configs) != 1 {
		t.Fatalf("configs = %+v", g.configs)
	}
}
