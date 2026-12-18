// Command stackexport reads a Portainer-style BoltDB file, iterates over the
// `stacks` bucket, and exports each stack's compose file and env file.
//
// Mapping (from the example row Id=41, Name=ife-cockroach,
// StackFileVersion=27, Env=[{ROACHPORT 26257}]):
//
//	<compose-dir>/41/v27/docker-compose.yml -> <out-dir>/ife-cockroach.yml
//	Env                                     -> <out-dir>/ife-cockroach.env ("ROACHPORT=26257")
//
// Usage:
//
//	stackexport [flags] <bolt-db-file>
//
// Flags:
//
//	-db string          path to the bolt db file (or pass as positional arg)
//	-bucket string      bucket/table to read (default "stacks")
//	-compose-dir string directory holding <id>/v<version>/ files (default "./compose")
//	-out-dir string     directory for exported .yml/.env files (default "/tmp")
//	-id int             export only this stack Id (default all)
//	-name string        export only this stack Name (default all)
//	-list               list stacks and exit without exporting
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	bolt "go.etcd.io/bbolt"
)

// EnvPair is one entry of a stack's Env array: {"name": "...", "value": "..."}.
type EnvPair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Stack is the subset of the Portainer stack row we need.
type Stack struct {
	ID                     int       `json:"Id"`
	Name                   string    `json:"Name"`
	EntryPoint             string    `json:"EntryPoint"`
	Env                    []EnvPair `json:"Env"`
	StackFileVersion       int       `json:"StackFileVersion"`
	PreviousDeploymentInfo struct {
		FileVersion int `json:"FileVersion"`
	} `json:"PreviousDeploymentInfo"`
	ProjectPath string `json:"ProjectPath"`
}

func main() {
	dbPath := flag.String("db", "", "path to the Portainer bolt db file (positional arg also works)")
	bucket := flag.String("bucket", "stacks", "bucket/table to read")
	composeDir := flag.String("compose-dir", "./compose", "directory holding <id>/v<version>/ files")
	outDir := flag.String("out-dir", "/tmp", "directory for exported .yml/.env files")
	onlyID := flag.Int("id", 0, "export only this stack Id (0 = all)")
	onlyName := flag.String("name", "", "export only this stack Name (empty = all)")
	listOnly := flag.Bool("list", false, "list stacks and exit without exporting")
	flag.Parse()

	path := *dbPath
	if path == "" && flag.NArg() > 0 {
		path = flag.Arg(0)
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "usage: stackexport [flags] <bolt-db-file>")
		flag.PrintDefaults()
		os.Exit(2)
	}

	stacks, err := readStacks(path, *bucket)
	if err != nil {
		fmt.Fprintln(os.Stderr, "stackexport:", err)
		os.Exit(1)
	}
	// Optional filters.
	filtered := stacks[:0:0]
	for _, s := range stacks {
		if *onlyID != 0 && s.ID != *onlyID {
			continue
		}
		if *onlyName != "" && s.Name != *onlyName {
			continue
		}
		filtered = append(filtered, s)
	}
	stacks = filtered
	sort.Slice(stacks, func(i, j int) bool { return stacks[i].ID < stacks[j].ID })

	if *listOnly {
		for _, s := range stacks {
			fmt.Printf("Id=%d Name=%q StackFileVersion=%d EntryPoint=%q Env=%d\n",
				s.ID, s.Name, effectiveVersion(s, *composeDir), s.EntryPoint, len(s.Env))
		}
		return
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "stackexport:", err)
		os.Exit(1)
	}

	failed := 0
	for _, s := range stacks {
		if err := exportStack(s, *composeDir, *outDir); err != nil {
			fmt.Fprintf(os.Stderr, "stackexport: Id=%d Name=%q: %v\n", s.ID, s.Name, err)
			failed++
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
}

// readStacks opens the bolt db read-only and decodes every row of bucket.
func readStacks(dbPath, bucket string) ([]Stack, error) {
	db, err := bolt.Open(dbPath, 0o400, &bolt.Options{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("open bolt db %q: %w", dbPath, err)
	}
	defer db.Close()

	var stacks []Stack
	err = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return fmt.Errorf("bucket %q not found (buckets: %s)", bucket, strings.Join(listBuckets(tx), ", "))
		}
		return b.ForEach(func(k, v []byte) error {
			if v == nil {
				return nil // nested bucket, skip
			}
			var s Stack
			dec := json.NewDecoder(strings.NewReader(string(v)))
			dec.UseNumber()
			if err := dec.Decode(&s); err != nil {
				return fmt.Errorf("decode key %q: %w", shortKey(k), err)
			}
			// Fall back to the numeric key when the row has no Id.
			if s.ID == 0 {
				if id, ok := keyToID(k); ok {
					s.ID = id
				}
			}
			// Tolerate Id/StackFileVersion encoded as JSON strings.
			if s.ID == 0 || s.StackFileVersion == 0 {
				fixNumericStrings(v, &s)
			}
			stacks = append(stacks, s)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if len(stacks) == 0 {
		return nil, fmt.Errorf("bucket %q is empty", bucket)
	}
	return stacks, nil
}

// fixNumericStrings retries Id/StackFileVersion when they are JSON strings.
func fixNumericStrings(raw []byte, s *Stack) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return
	}
	if s.ID == 0 {
		if n, ok := toInt(m["Id"]); ok {
			s.ID = n
		}
	}
	if s.StackFileVersion == 0 {
		if n, ok := toInt(m["StackFileVersion"]); ok {
			s.StackFileVersion = n
		}
	}
}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	case float64:
		return int(t), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	}
	return 0, false
}

// keyToID decodes big-endian uint64 keys (Portainer's itob) and decimal keys.
func keyToID(k []byte) (int, bool) {
	if len(k) == 8 {
		var n uint64
		for _, b := range k {
			n = n<<8 | uint64(b)
		}
		return int(n), true
	}
	if n, err := strconv.Atoi(string(k)); err == nil {
		return n, true
	}
	return 0, false
}

func shortKey(k []byte) string {
	if len(k) == 8 {
		if id, ok := keyToID(k); ok {
			return strconv.Itoa(id)
		}
	}
	const max = 32
	if len(k) > max {
		return fmt.Sprintf("%x...", k[:max])
	}
	return fmt.Sprintf("%x", k)
}

func listBuckets(tx *bolt.Tx) []string {
	var names []string
	_ = tx.ForEach(func(name []byte, _ *bolt.Bucket) error {
		names = append(names, string(name))
		return nil
	})
	if len(names) == 0 {
		return []string{"<none>"}
	}
	sort.Strings(names)
	return names
}

// effectiveVersion resolves which v<N> directory to read. It prefers the
// row's StackFileVersion, then PreviousDeploymentInfo.FileVersion+1 (the
// example row has FileVersion=26 and lives under v27), then the highest
// existing v<N> directory for the stack.
func effectiveVersion(s Stack, composeDir string) int {
	if s.StackFileVersion > 0 {
		return s.StackFileVersion
	}
	if s.PreviousDeploymentInfo.FileVersion > 0 {
		return s.PreviousDeploymentInfo.FileVersion + 1
	}
	if v, ok := latestVersionDir(composeDir, s.ID); ok {
		return v
	}
	return 0
}

// latestVersionDir scans <composeDir>/<id>/v<N>/ for the highest N.
func latestVersionDir(composeDir string, id int) (int, bool) {
	entries, err := os.ReadDir(filepath.Join(composeDir, strconv.Itoa(id)))
	if err != nil {
		return 0, false
	}
	best := 0
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "v") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "v"))
		if err != nil || n <= 0 {
			continue
		}
		if n > best {
			best = n
		}
	}
	return best, best > 0
}

// exportStack copies the compose file and writes the env file for one stack.
func exportStack(s Stack, composeDir, outDir string) error {
	if s.ID == 0 {
		return errors.New("missing Id")
	}
	if s.Name == "" {
		return errors.New("missing Name")
	}
	version := effectiveVersion(s, composeDir)
	if version <= 0 {
		return fmt.Errorf("no StackFileVersion and no v<N> directory under %q",
			filepath.Join(composeDir, strconv.Itoa(s.ID)))
	}
	entry := s.EntryPoint
	if entry == "" {
		entry = "docker-compose.yml"
	}
	src := filepath.Join(composeDir, strconv.Itoa(s.ID), "v"+strconv.Itoa(version), entry)
	base := sanitizeName(s.Name)
	dstYML := filepath.Join(outDir, base+".yml")
	dstEnv := filepath.Join(outDir, base+".env")

	if err := copyFile(src, dstYML); err != nil {
		return fmt.Errorf("copy %s -> %s: %w", src, dstYML, err)
	}
	fmt.Printf("copied %s -> %s\n", src, dstYML)

	if err := writeEnvFile(dstEnv, s.Env); err != nil {
		return fmt.Errorf("write %s: %w", dstEnv, err)
	}
	fmt.Printf("wrote %s (%d vars)\n", dstEnv, len(s.Env))
	return nil
}

// sanitizeName keeps the stack name usable as a file name.
func sanitizeName(name string) string {
	r := strings.NewReplacer("/", "_", string(rune(0)), "_")
	return r.Replace(name)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// writeEnvFile writes NAME=VALUE lines. Values containing a newline,
// carriage return, or NUL are rejected; values with spaces, '#', or quotes
// are single-quoted (POSIX shell style) so the file stays parseable.
func writeEnvFile(path string, env []EnvPair) error {
	var b strings.Builder
	for _, e := range env {
		if e.Name == "" {
			continue
		}
		if strings.ContainsAny(e.Value, "\n\r\x00") {
			return fmt.Errorf("env %q: value contains a newline or NUL", e.Name)
		}
		b.WriteString(e.Name)
		b.WriteString("=")
		b.WriteString(quoteValue(e.Value))
		b.WriteString("\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func quoteValue(v string) string {
	if v == "" {
		return ""
	}
	if strings.ContainsAny(v, " \t#'\"\\$`!*?~()[]{};<>|&") {
		return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
	}
	return v
}
