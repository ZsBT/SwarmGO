package compose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const sampleYAML = `services:
  web:
    image: nginx:1.25
    ports:
      - "8080:80"
      - "127.0.0.1:9000:90"
    volumes:
      - webdata:/usr/share/nginx/html:ro
      - /host/conf:/etc/nginx:ro
    environment:
      FOO: bar
      EMPTY:
    networks:
      - front
    deploy:
      replicas: 3
      placement:
        constraints:
          - node.role==worker
  db:
    image: postgres:16
    environment:
      - POSTGRES_PASSWORD=secret
    networks:
      back:
        aliases:
          - database
    deploy:
      mode: global
networks:
  front: {}
  back: {}
`

func writeSample(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListAndFindStackFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.yaml", "b.yml", "note.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ListStackFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "a" || files[1].Name != "b" {
		t.Fatalf("files = %+v", files)
	}
	p, err := FindStackFile(dir, "b")
	if err != nil || filepath.Base(p) != "b.yml" {
		t.Errorf("find b: %v %q", err, p)
	}
	if _, err := FindStackFile(dir, "missing"); err == nil {
		t.Error("expected error for missing stack")
	}
}

func TestServiceNamesAndValidate(t *testing.T) {
	f, err := Load(writeSample(t, "s.yaml", sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	names := f.ServiceNames()
	if len(names) != 2 || names[0] != "web" || names[1] != "db" {
		t.Fatalf("names = %v", names)
	}
	if err := f.ValidateStack(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	bad, _ := Load(writeSample(t, "bad.yaml", "services:\n  x:\n    ports: [\"80:80\"]\n"))
	if err := bad.ValidateStack(); err == nil {
		t.Error("expected error for missing image")
	}
}

func TestGetPorts(t *testing.T) {
	f, err := Load(writeSample(t, "s.yaml", sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	ports, warnings, err := f.GetPorts("web")
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 1 || ports[0].PublishedPort != 8080 || ports[0].TargetPort != 80 {
		t.Fatalf("ports = %+v", ports)
	}
	if len(warnings) != 1 {
		t.Errorf("warnings = %v, want 1 for the IP-bound port", warnings)
	}
}

func TestSetPortsKeepsUnmanaged(t *testing.T) {
	path := writeSample(t, "s.yaml", sampleYAML)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ports, _, err := f.GetPorts("web")
	if err != nil {
		t.Fatal(err)
	}
	ports[0].PublishedPort = 8081
	if err := f.SetPorts("web", ports); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ports2, _, err := f2.GetPorts("web")
	if err != nil {
		t.Fatal(err)
	}
	if len(ports2) != 1 || ports2[0].PublishedPort != 8081 {
		t.Fatalf("ports = %+v", ports2)
	}
	// The IP-bound entry must survive verbatim.
	n, _ := f2.ServiceNode("web")
	raw := mapValue(n, "ports")
	if raw == nil || len(raw.Content) != 2 {
		t.Fatalf("ports list = %+v, want 2 entries", raw)
	}
}

func TestMounts(t *testing.T) {
	f, err := Load(writeSample(t, "s.yaml", sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	managed, kept, warnings, err := f.GetMounts("web")
	if err != nil {
		t.Fatal(err)
	}
	if len(managed) != 2 || len(kept) != 0 || len(warnings) != 0 {
		t.Fatalf("managed=%+v kept=%+v warnings=%v", managed, kept, warnings)
	}
	if string(managed[0].Type) != "volume" || !managed[0].ReadOnly {
		t.Errorf("first mount = %+v", managed[0])
	}
	if string(managed[1].Type) != "bind" {
		t.Errorf("second mount = %+v", managed[1])
	}
}

func TestEnvStylePreserved(t *testing.T) {
	path := writeSample(t, "s.yaml", sampleYAML)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	env, err := f.GetEnv("web")
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 2 || env[0] != "EMPTY" || env[1] != "FOO=bar" {
		t.Fatalf("env = %v", env)
	}
	if err := f.SetEnv("web", []string{"A=1", "B"}); err != nil {
		t.Fatal(err)
	}
	dbEnv, err := f.GetEnv("db")
	if err != nil || len(dbEnv) != 1 {
		t.Fatalf("db env = %v %v", dbEnv, err)
	}
	if err := f.SetEnv("db", []string{"X=2"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f2, _ := Load(path)
	web, _ := f2.ServiceNode("web")
	if mapValue(web, "environment").Kind != yaml.MappingNode {
		t.Error("web environment style changed")
	}
	db, _ := f2.ServiceNode("db")
	if mapValue(db, "environment").Kind != yaml.SequenceNode {
		t.Error("db environment style changed")
	}
}

func TestNetworksMapMerge(t *testing.T) {
	path := writeSample(t, "s.yaml", sampleYAML)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	nets, err := f.GetNetworks("db")
	if err != nil || len(nets) != 1 || nets[0] != "back" {
		t.Fatalf("nets = %v %v", nets, err)
	}
	if err := f.SetNetworks("db", []string{"back", "front"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f2, _ := Load(path)
	db, _ := f2.ServiceNode("db")
	merged := mapValue(db, "networks")
	if merged.Kind != yaml.MappingNode || mapValue(merged, "back") == nil || mapValue(merged, "front") == nil {
		t.Fatalf("merged = %+v", merged)
	}
	// Aliases of the kept network survive.
	if mapValue(mapValue(merged, "back"), "aliases") == nil {
		t.Error("aliases lost")
	}
}

func TestRefsRoundtrip(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n    secrets:\n      - pw\n      - source: cert\n        target: tls.crt\n        mode: \"0440\"\n"
	path := writeSample(t, "s.yaml", doc)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := f.GetSecrets("app")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs[1].Mode != 0o440 || refs[1].Target != "tls.crt" {
		t.Fatalf("refs = %+v", refs)
	}
	refs = append(refs, NamedRef{Name: "extra"})
	if err := f.SetSecrets("app", refs); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f2, _ := Load(path)
	refs2, err := f2.GetSecrets("app")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs2) != 3 || refs2[1].Mode != 0o440 {
		t.Fatalf("refs2 = %+v", refs2)
	}
}

func TestTopEntries(t *testing.T) {
	doc := "services:\n  app:\n    image: x\nsecrets:\n  pw:\n    external: true\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := f.GetTopEntry("secrets", "pw")
	if !ok || !e.External {
		t.Fatalf("entry = %+v %v", e, ok)
	}
	f.EnsureTopEntry("secrets", "newone")
	e2, ok := f.GetTopEntry("secrets", "newone")
	if !ok || !e2.External {
		t.Fatalf("new entry = %+v %v", e2, ok)
	}
}

func TestPruneTopEntryIfUnused(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n    configs:\n      - kept\nconfigs:\n  kept:\n    external: true\n  stale:\n    external: true\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	f.PruneTopEntryIfUnused("configs", "kept")
	if _, ok := f.GetTopEntry("configs", "kept"); !ok {
		t.Error("referenced entry was pruned")
	}
	f.PruneTopEntryIfUnused("configs", "stale")
	if _, ok := f.GetTopEntry("configs", "stale"); ok {
		t.Error("unreferenced entry was kept")
	}
	f.PruneTopEntryIfUnused("secrets", "missing") // must not crash
}

func TestShellwords(t *testing.T) {
	got, err := Shellwords(`sh -c "echo hi" 'a b'`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sh", "-c", "echo hi", "a b"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	if _, err := Shellwords(`echo "oops`); err == nil {
		t.Error("expected unterminated quote error")
	}
}

func TestParseMemory(t *testing.T) {
	cases := map[string]int64{
		"": 0, "512": 512, "300M": 300 * 1024 * 1024, "1G": 1024 * 1024 * 1024,
		"1.5G": int64(1.5 * 1024 * 1024 * 1024), "64m": 64 * 1024 * 1024,
		"2GB": 2 * 1024 * 1024 * 1024, "256Mi": 256 * 1024 * 1024,
	}
	for in, want := range cases {
		got, err := ParseMemory(in)
		if err != nil || got != want {
			t.Errorf("ParseMemory(%q) = %d,%v want %d", in, got, err, want)
		}
	}
	if _, err := ParseMemory("lots"); err == nil {
		t.Error("expected error for bad size")
	}
}

func TestBuildPlan(t *testing.T) {
	f, err := Load(writeSample(t, "demo.yaml", sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(f, "demo", DaemonView{
		Services: map[string]ServiceView{},
		Networks: map[string]string{},
		Secrets:  map[string]string{},
		Configs:  map[string]string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Services) != 2 {
		t.Fatalf("services = %d", len(plan.Services))
	}
	web := plan.Services[0]
	if web.FullName != "demo_web" {
		t.Errorf("name = %q", web.FullName)
	}
	if web.Spec.TaskTemplate.ContainerSpec.Image != "nginx:1.25" {
		t.Errorf("image = %q", web.Spec.TaskTemplate.ContainerSpec.Image)
	}
	if web.Spec.Mode.Replicated == nil || *web.Spec.Mode.Replicated.Replicas != 3 {
		t.Errorf("mode = %+v", web.Spec.Mode)
	}
	if len(web.Networks) != 1 || web.Networks[0] != "demo_front" {
		t.Errorf("networks = %v", web.Networks)
	}
	if plan.Services[1].Spec.Mode.Global == nil {
		t.Error("db should be global")
	}
	if len(plan.Warnings) == 0 {
		t.Error("expected warnings for the IP-bound port")
	}
}

func TestBuildPlanMissingSecret(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n    secrets:\n      - nosuch\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	_, err = BuildPlan(f, "s", DaemonView{})
	if err == nil {
		t.Error("expected error for missing secret")
	}
}

func TestBuildPlanFileSecret(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pw.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "services:\n  app:\n    image: x\n    secrets:\n      - pw\nsecrets:\n  pw:\n    file: ./pw.txt\n"
	path := filepath.Join(dir, "s.yaml")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(f, "s", DaemonView{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Objects) != 1 || plan.Objects[0].Name != "pw" {
		t.Fatalf("objects = %+v", plan.Objects)
	}
}

func TestBuildPlanRefDefaults(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n" +
		"    secrets:\n      - pw\n" +
		"      - source: tk\n        target: /run/tk\n        uid: \"100\"\n        gid: \"200\"\n        mode: 0400\n" +
		"    configs:\n      - cfg\n" +
		"secrets:\n  pw:\n    external: true\n  tk:\n    external: true\n" +
		"configs:\n  cfg:\n    external: true\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	view := DaemonView{
		Secrets: map[string]string{"pw": "id1", "tk": "id2"},
		Configs: map[string]string{"cfg": "id3"},
	}
	plan, err := BuildPlan(f, "s", view)
	if err != nil {
		t.Fatal(err)
	}
	cs := plan.Services[0].Spec.TaskTemplate.ContainerSpec
	if len(cs.Secrets) != 2 || len(cs.Configs) != 1 {
		t.Fatalf("refs = %d secrets, %d configs", len(cs.Secrets), len(cs.Configs))
	}
	short := cs.Secrets[0].File
	if short.UID != "0" || short.GID != "0" || short.Mode != 0444 {
		t.Errorf("short secret = uid %q gid %q mode %#o", short.UID, short.GID, uint32(short.Mode))
	}
	long := cs.Secrets[1].File
	if long.Name != "/run/tk" || long.UID != "100" || long.GID != "200" || long.Mode != 0400 {
		t.Errorf("long secret = %+v", long)
	}
	cfg := cs.Configs[0].File
	if cfg.UID != "0" || cfg.GID != "0" || cfg.Mode != 0444 {
		t.Errorf("short config = uid %q gid %q mode %#o", cfg.UID, cfg.GID, uint32(cfg.Mode))
	}
}

func TestSettersRemoveEmptiedKeys(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n" +
		"    ports: [\"80:80\"]\n    volumes: [\"v:/data\"]\n" +
		"    environment: {A: b}\n    networks: [front]\n" +
		"    secrets: [pw]\n    configs: [cfg]\n" +
		"    deploy: {mode: replicated, placement: {constraints: [c]}}\n" +
		"  bare:\n    image: x\n    deploy: {placement: {constraints: [c]}}\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetPorts("app", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.SetMounts("app", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.SetEnv("app", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.SetNetworks("app", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.SetSecrets("app", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.SetConfigs("app", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.SetConstraints("app", nil); err != nil {
		t.Fatal(err)
	}
	n, err := f.ServiceNode("app")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ports", "volumes", "environment", "networks", "secrets", "configs"} {
		if mapValue(n, k) != nil {
			t.Errorf("%s key left behind", k)
		}
	}
	deploy := mapValue(n, "deploy")
	if deploy == nil || scalarOf(mapValue(deploy, "mode")) != "replicated" {
		t.Error("deploy mode lost")
	}
	if mapValue(deploy, "placement") != nil {
		t.Error("empty placement left behind")
	}
	if err := f.SetConstraints("bare", nil); err != nil {
		t.Fatal(err)
	}
	bare, err := f.ServiceNode("bare")
	if err != nil {
		t.Fatal(err)
	}
	if mapValue(bare, "deploy") != nil {
		t.Error("emptied deploy left behind")
	}
}

func TestSectionGettersSetters(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n" +
		"    deploy:\n      resources:\n        limits: {cpus: '0.5', memory: 500M}\n" +
		"      update_config: {parallelism: 2, delay: 10s, order: start-first}\n" +
		"      restart_policy: {condition: on-failure, max_attempts: 3}\n" +
		"    healthcheck:\n      test: curl -f http://localhost\n      interval: 30s\n      retries: 3\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	limits, err := f.GetLimits("app")
	if err != nil || limits["cpus"] != "0.5" || limits["memory"] != "500M" {
		t.Fatalf("limits = %+v %v", limits, err)
	}
	uc, err := f.GetUpdateConfig("app")
	if err != nil || uc["parallelism"] != "2" || uc["delay"] != "10s" || uc["order"] != "start-first" {
		t.Fatalf("update = %+v %v", uc, err)
	}
	rp, err := f.GetRestartPolicy("app")
	if err != nil || rp["condition"] != "on-failure" || rp["max_attempts"] != "3" {
		t.Fatalf("restart = %+v %v", rp, err)
	}
	hc, err := f.GetHealthcheck("app")
	if err != nil || hc["test"] != "curl -f http://localhost" || hc["interval"] != "30s" || hc["retries"] != "3" {
		t.Fatalf("health = %+v %v", hc, err)
	}
	if err := f.SetLimits("app", []string{"cpus=1", "memory=1G"}); err != nil {
		t.Fatal(err)
	}
	if limits, _ := f.GetLimits("app"); limits["cpus"] != "1" || limits["memory"] != "1G" {
		t.Fatalf("limits after set = %+v", limits)
	}
	if err := f.SetUpdateConfig("app", nil); err != nil {
		t.Fatal(err)
	}
	if uc, _ := f.GetUpdateConfig("app"); len(uc) != 0 {
		t.Fatalf("update after clear = %+v", uc)
	}
	n, _ := f.ServiceNode("app")
	deploy := mapValue(n, "deploy")
	if deploy == nil || mapValue(deploy, "resources") == nil || mapValue(deploy, "restart_policy") == nil {
		t.Error("siblings pruned with update_config")
	}
	only, err := Load(writeSample(t, "o.yaml", "services:\n  app:\n    image: x\n    deploy: {update_config: {parallelism: 1}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := only.SetUpdateConfig("app", nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := only.ServiceNode("app"); mapValue(n, "deploy") != nil {
		t.Error("emptied deploy left behind")
	}
}

func TestStopConfig(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n    stop_signal: SIGTERM\n    stop_grace_period: 30s\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.GetStopConfig("app")
	if err != nil || got["stop_signal"] != "SIGTERM" || got["stop_grace_period"] != "30s" {
		t.Fatalf("stop = %+v %v", got, err)
	}
	plan, err := BuildPlan(f, "s", DaemonView{})
	if err != nil {
		t.Fatal(err)
	}
	cspec := plan.Services[0].Spec.TaskTemplate.ContainerSpec
	if cspec.StopSignal != "SIGTERM" {
		t.Fatalf("planned signal = %q", cspec.StopSignal)
	}
	if cspec.StopGracePeriod == nil || cspec.StopGracePeriod.String() != "30s" {
		t.Fatalf("planned grace = %v", cspec.StopGracePeriod)
	}
	for _, w := range plan.Warnings {
		if strings.Contains(w, "stop_signal") {
			t.Fatalf("stop_signal warned: %q", w)
		}
	}
	if err := f.SetStopConfig("app", []string{"stop_signal=SIGQUIT"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.GetStopConfig("app"); len(got) != 1 || got["stop_signal"] != "SIGQUIT" {
		t.Fatalf("stop after set = %+v", got)
	}
	if err := f.SetStopConfig("app", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.GetStopConfig("app"); len(got) != 0 {
		t.Fatalf("stop after clear = %+v", got)
	}
	if n, _ := f.ServiceNode("app"); scalarOf(mapValue(n, "image")) != "x" {
		t.Error("SetStopConfig touched siblings")
	}
}

func TestLimitsPids(t *testing.T) {
	f, err := Load(writeSample(t, "s.yaml", "services:\n  app:\n    image: x\n    deploy:\n      resources:\n        limits: {pids: 100}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if limits, _ := f.GetLimits("app"); limits["pids"] != "100" {
		t.Fatalf("limits = %+v", limits)
	}
	plan, err := BuildPlan(f, "s", DaemonView{})
	if err != nil {
		t.Fatal(err)
	}
	limits := plan.Services[0].Spec.TaskTemplate.Resources.Limits
	if limits == nil || limits.Pids != 100 {
		t.Fatalf("planned limits = %+v", limits)
	}
	if len(plan.Warnings) != 0 {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	if err := f.SetLimits("app", []string{"cpus=0.5", "pids=200"}); err != nil {
		t.Fatal(err)
	}
	if limits, _ := f.GetLimits("app"); limits["pids"] != "200" || limits["cpus"] != "0.5" {
		t.Fatalf("limits after set = %+v", limits)
	}
	bad, err := Load(writeSample(t, "b.yaml", "services:\n  app:\n    image: x\n    deploy:\n      resources:\n        limits: {pids: xx}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPlan(bad, "s", DaemonView{}); err == nil {
		t.Fatal("bad pids planned without error")
	}
}

func TestEntrypointCommand(t *testing.T) {
	f, err := Load(writeSample(t, "s.yaml", "services:\n  app:\n    image: x\n    entrypoint: /bin/sh -c\n    command: [echo, hello]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cmd, _ := f.GetCommand("app"); len(cmd) != 2 || cmd[0] != "/bin/sh" || cmd[1] != "-c" {
		t.Fatalf("entrypoint = %v", cmd)
	}
	if args, _ := f.GetArgs("app"); len(args) != 2 || args[0] != "echo" {
		t.Fatalf("command = %v", args)
	}
	plan, err := BuildPlan(f, "s", DaemonView{})
	if err != nil {
		t.Fatal(err)
	}
	cspec := plan.Services[0].Spec.TaskTemplate.ContainerSpec
	if len(cspec.Command) != 2 || len(cspec.Args) != 2 {
		t.Fatalf("planned cmd=%v args=%v", cspec.Command, cspec.Args)
	}
	if err := f.SetEntrypoint("app", []string{"/x", "a b"}); err != nil {
		t.Fatal(err)
	}
	if cmd, _ := f.GetCommand("app"); len(cmd) != 2 || cmd[1] != "a b" {
		t.Fatalf("entrypoint after set = %v", cmd)
	}
	if err := f.SetCommand("app", nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.ServiceNode("app"); mapValue(n, "command") != nil {
		t.Error("emptied command left behind")
	}
}

func TestOomScoreAdj(t *testing.T) {
	f, err := Load(writeSample(t, "s.yaml", "services:\n  app:\n    image: x\n    oom_score_adj: -500\n"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(f, "s", DaemonView{})
	if err != nil {
		t.Fatal(err)
	}
	if adj := plan.Services[0].Spec.TaskTemplate.ContainerSpec.OomScoreAdj; adj != -500 {
		t.Fatalf("planned oom = %d", adj)
	}
	for _, w := range plan.Warnings {
		if strings.Contains(w, "oom_score_adj") {
			t.Fatalf("oom warned: %q", w)
		}
	}
	if err := f.SetOomScoreAdj("app", "100"); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.GetScalar("app", "oom_score_adj"); s != "100" {
		t.Fatalf("oom after set = %q", s)
	}
	if err := f.SetOomScoreAdj("app", ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.ServiceNode("app"); mapValue(n, "oom_score_adj") != nil {
		t.Error("emptied oom left behind")
	}
	bad, err := Load(writeSample(t, "b.yaml", "services:\n  app:\n    image: x\n    oom_score_adj: xx\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPlan(bad, "s", DaemonView{}); err == nil {
		t.Fatal("bad oom planned without error")
	}
}

func TestLabelsStylePreserved(t *testing.T) {
	list, err := Load(writeSample(t, "l.yaml", "services:\n  app:\n    image: x\n    labels: [a=1]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := list.SetLabels("app", []string{"a=1", "b=2"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := list.ServiceNode("app"); mapValue(n, "labels").Kind != yaml.SequenceNode {
		t.Error("list labels rewritten as map")
	}
	m, err := list.GetMapOrList("app", "labels")
	if err != nil || m["b"] != "2" {
		t.Fatalf("labels = %+v %v", m, err)
	}
	mp, err := Load(writeSample(t, "m.yaml", "services:\n  app:\n    image: x\n    labels: {a: '1'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := mp.SetLabels("app", []string{"a=1", "b=2"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := mp.ServiceNode("app"); mapValue(n, "labels").Kind != yaml.MappingNode {
		t.Error("map labels rewritten as list")
	}
	if err := mp.SetLabels("app", nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := mp.ServiceNode("app"); mapValue(n, "labels") != nil {
		t.Error("emptied labels left behind")
	}
}

func TestTypedScalars(t *testing.T) {
	path := writeSample(t, "s.yaml", "services:\n  app:\n    image: x\n")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetUpdateConfig("app", []string{"parallelism=2", "max_failure_ratio=0.5", "delay=10s"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetRestartPolicy("app", []string{"max_attempts=3"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetLimits("app", []string{"pids=100", "memory=500M"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetHealthcheck("app", []string{"retries=3", "disable=true", "interval=30s"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetOomScoreAdj("app", "-500"); err != nil {
		t.Fatal(err)
	}
	n, _ := f.ServiceNode("app")
	deploy := mapValue(n, "deploy")
	tag := func(sec, key string) string {
		return mapValue(mapValue(deploy, sec), key).Tag
	}
	if tag("update_config", "parallelism") != "!!int" {
		t.Error("parallelism not written as int")
	}
	if tag("update_config", "max_failure_ratio") != "!!float" {
		t.Error("max_failure_ratio not written as float")
	}
	if tag("update_config", "delay") != "!!str" {
		t.Error("delay not written as string")
	}
	if tag("restart_policy", "max_attempts") != "!!int" {
		t.Error("max_attempts not written as int")
	}
	limits := mapValue(mapValue(deploy, "resources"), "limits")
	if mapValue(limits, "pids").Tag != "!!int" {
		t.Error("pids not written as int")
	}
	if mapValue(limits, "memory").Tag != "!!str" {
		t.Error("memory not written as string")
	}
	hc := mapValue(n, "healthcheck")
	if mapValue(hc, "retries").Tag != "!!int" {
		t.Error("retries not written as int")
	}
	if mapValue(hc, "disable").Tag != "!!bool" {
		t.Error("disable not written as bool")
	}
	if scalarOf(mapValue(n, "oom_score_adj")) != "-500" || mapValue(n, "oom_score_adj").Tag != "!!int" {
		t.Error("oom_score_adj not written as int")
	}
	if err := f.SetUpdateConfig("app", []string{"parallelism=xx"}); err != nil {
		t.Fatal(err)
	}
	n, _ = f.ServiceNode("app")
	if mapValue(mapValue(mapValue(n, "deploy"), "update_config"), "parallelism").Tag != "!!str" {
		t.Error("garbage parallelism not kept as string")
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"max_attempts: 3", "retries: 3", "oom_score_adj: -500", "pids: 100", "disable: true"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("saved YAML missing %q", want)
		}
	}
	if strings.Contains(string(raw), `"3"`) || strings.Contains(string(raw), `"-500"`) {
		t.Errorf("saved YAML quotes numbers:\n%s", raw)
	}
	// Getters still read typed nodes.
	if uc, _ := f.GetUpdateConfig("app"); uc["parallelism"] != "xx" {
		t.Fatalf("update after garbage = %+v", uc)
	}
}

func TestHealthcheckTestForms(t *testing.T) {
	doc := "services:\n  app:\n    image: x\n    healthcheck: {test: [CMD-SHELL, 'curl x'], interval: 10s}\n"
	f, err := Load(writeSample(t, "s.yaml", doc))
	if err != nil {
		t.Fatal(err)
	}
	if hc, _ := f.GetHealthcheck("app"); hc["test"] != "curl x" {
		t.Fatalf("cmd-shell test = %+v", hc)
	}
	none, err := Load(writeSample(t, "n.yaml", "services:\n  app:\n    image: x\n    healthcheck: {test: [NONE]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if hc, _ := none.GetHealthcheck("app"); hc["test"] != "NONE" {
		t.Fatalf("none test = %+v", hc)
	}
	scalar, err := Load(writeSample(t, "d.yaml", "services:\n  app:\n    image: x\n    healthcheck: {test: NONE}\n"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(scalar, "s", DaemonView{})
	if err != nil {
		t.Fatal(err)
	}
	got := plan.Services[0].Spec.TaskTemplate.ContainerSpec.Healthcheck.Test
	if len(got) != 1 || got[0] != "NONE" {
		t.Fatalf("scalar NONE planned as %v", got)
	}
}
