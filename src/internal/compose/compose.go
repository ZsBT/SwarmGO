// Package compose reads and writes stack compose files, and builds swarm
// service specs from them. Edits preserve the document structure.
package compose

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// StackFile is one compose file in the stacks directory.
type StackFile struct {
	Name string
	Path string
}

// ListStackFiles returns the *.yaml/*.yml files in dir, ordered by name.
func ListStackFiles(dir string) ([]StackFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []StackFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".yaml") && !strings.HasSuffix(lower, ".yml") {
			continue
		}
		out = append(out, StackFile{
			Name: strings.TrimSuffix(name, filepath.Ext(name)),
			Path: filepath.Join(dir, name),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// FindStackFile returns the compose file of a stack.
func FindStackFile(dir, stack string) (string, error) {
	for _, ext := range []string{".yaml", ".yml"} {
		p := filepath.Join(dir, stack+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("no compose file for stack %q in %s", stack, dir)
}

// File is a parsed compose file.
type File struct {
	Path string
	doc  *yaml.Node
}

// Load parses a compose file.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: not a mapping document", path)
	}
	return &File{Path: path, doc: &doc}, nil
}

// Save writes the document back with 2-space indent.
func (f *File) Save() error {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(f.doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(f.Path, []byte(b.String()), 0o644)
}

func (f *File) root() *yaml.Node {
	return f.doc.Content[0]
}

// ServiceNames returns the top-level service names.
func (f *File) ServiceNames() []string {
	services := mapValue(f.root(), "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return nil
	}
	return mapKeys(services)
}

// ValidateStack checks that services exist and each has an image.
func (f *File) ValidateStack() error {
	services := mapValue(f.root(), "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: no services section", f.Path)
	}
	names := mapKeys(services)
	if len(names) == 0 {
		return fmt.Errorf("%s: no services defined", f.Path)
	}
	var missing []string
	for _, n := range names {
		svc := mapValue(services, n)
		if svc == nil || svc.Kind != yaml.MappingNode || scalarOf(mapValue(svc, "image")) == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: services without image: %s", f.Path, strings.Join(missing, ", "))
	}
	return nil
}

// ServiceNode returns the mapping node of one service.
func (f *File) ServiceNode(svc string) (*yaml.Node, error) {
	services := mapValue(f.root(), "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("no services section")
	}
	n := mapValue(services, svc)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("service %q not found", svc)
	}
	return n, nil
}

// ServiceKeys returns the scalar keys of a service (for warnings).
func (f *File) ServiceKeys(svc string) []string {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil
	}
	return mapKeys(n)
}

// DeployKeys returns the keys of a service's deploy section.
func (f *File) DeployKeys(svc string) []string {
	n, err := f.ServiceNode(svc)
	if err != nil {
		return nil
	}
	d := mapValue(n, "deploy")
	if d == nil || d.Kind != yaml.MappingNode {
		return nil
	}
	return mapKeys(d)
}

// mapValue returns the value node for key in a mapping, or nil.
func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// mapKeys returns the keys of a mapping node.
func mapKeys(m *yaml.Node) []string {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	keys := make([]string, 0, len(m.Content)/2)
	for i := 0; i+1 < len(m.Content); i += 2 {
		keys = append(keys, m.Content[i].Value)
	}
	return keys
}

// setMapValue replaces or appends key with value v in a mapping.
func setMapValue(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, scalarKey(key), v)
}

// delMapValue removes key from a mapping.
func delMapValue(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

// ensureMap returns the child mapping for key, creating it when missing.
func ensureMap(m *yaml.Node, key string) *yaml.Node {
	v := mapValue(m, key)
	if v == nil || v.Kind != yaml.MappingNode {
		v = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMapValue(m, key, v)
	}
	return v
}

// scalarOf returns the string value of a scalar node, or "".
func scalarOf(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

// scalar builds a string scalar node.
func scalar(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// scalarKey builds a mapping key node.
func scalarKey(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// seqOf builds a sequence node from items.
func seqOf(items ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items}
}
