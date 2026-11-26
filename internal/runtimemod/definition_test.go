package runtimemod

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/template"
)

// minimalPodman is a compact definition used where the full exemplar is not
// needed.
const minimalPodman = `
id = "podman"
name = "Podman"
auto_priority = 20
[capabilities]
keep_id = true
[args]
userns_keep_id = ["--userns", "keep-id"]
`

// setBuiltinFS swaps the global embedded-template FS and restores it at
// test cleanup, following the internal/module test pattern.
func setBuiltinFS(t *testing.T, f fs.FS) {
	t.Helper()
	old := template.TemplateFS
	template.SetFS(f)
	t.Cleanup(func() { template.SetFS(old) })
}

func TestParsePodmanExemplar(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "templates", "runtimes", "podman", "runtime.toml"))
	if err != nil {
		t.Fatalf("read shipped exemplar: %v", err)
	}
	d, err := Parse(data, "podman")
	if err != nil {
		t.Fatalf("Parse shipped exemplar: %v", err)
	}
	if d.ID != "podman" || d.Name != "Podman" {
		t.Fatalf("unexpected identity: %+v", d)
	}
	if d.AutoPriority != 20 {
		t.Errorf("auto_priority = %d, want 20", d.AutoPriority)
	}
	if !d.Capabilities.Enabled("keep_id") || !d.Capabilities.Enabled("port_publish") {
		t.Errorf("expected keep_id and port_publish capabilities")
	}
	if got := d.Args["userns_keep_id"]; len(got) != 2 || got[1] != "keep-id" {
		t.Errorf("userns_keep_id fragment = %v", got)
	}
	if _, ok := d.Ops["image_save_oci"]; !ok {
		t.Errorf("podman must declare image_save_oci (bridging enabler)")
	}
	if d.Capabilities.KeepIDFallback != "--user {uid}:{gid}" {
		t.Errorf("keep_id_fallback = %q", d.Capabilities.KeepIDFallback)
	}
	// Double-brace Go template text in ops must not trip the placeholder check.
	if _, ok := d.Ops["inspect_container"]; !ok {
		t.Errorf("inspect_container op missing")
	}
}

func TestParseDefaults(t *testing.T) {
	d, err := Parse([]byte("id = \"myrt\"\n"), "myrt")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if d.AutoPriority != 100 {
		t.Errorf("default auto_priority = %d, want 100", d.AutoPriority)
	}
	if len(d.Binaries) != 1 || d.Binaries[0] != "myrt" {
		t.Errorf("default binaries = %v, want [myrt]", d.Binaries)
	}
	if d.Connection.Mode != "local" {
		t.Errorf("default connection mode = %q, want local", d.Connection.Mode)
	}
	if d.Name != "myrt" {
		t.Errorf("default name = %q, want id", d.Name)
	}
	if !d.SupportsPlatform("linux") || !d.SupportsPlatform("darwin") {
		t.Errorf("default platforms must cover linux and darwin, got %v", d.Platforms)
	}
}

func TestValidateIDDirnameMismatch(t *testing.T) {
	_, err := Parse([]byte("id = \"other\"\n"), "podman")
	if err == nil || !strings.Contains(err.Error(), "must match its directory name") {
		t.Fatalf("expected id/dirname mismatch error, got %v", err)
	}
}

func TestValidateInvalidPlatform(t *testing.T) {
	_, err := Parse([]byte("id = \"x\"\nplatforms = [\"macos\"]\n"), "x")
	if err == nil || !strings.Contains(err.Error(), "invalid platform") || !strings.Contains(err.Error(), "darwin") {
		t.Fatalf("expected invalid-platform error naming darwin, got %v", err)
	}
}

func TestValidateCapabilityMissingFragment(t *testing.T) {
	// keep_id is enabled but the required userns_keep_id fragment is absent.
	missing := strings.Replace(minimalPodman, "userns_keep_id = [\"--userns\", \"keep-id\"]\n", "", 1)
	_, err := Parse([]byte(missing), "podman")
	if err == nil || !strings.Contains(err.Error(), "capability \"keep_id\"") || !strings.Contains(err.Error(), "userns_keep_id") {
		t.Fatalf("expected capability-without-fragment error, got %v", err)
	}
}

func TestValidateUnknownPlaceholder(t *testing.T) {
	data := `
id = "x"
[capabilities]
[args]
name = ["--name", "{uidd}"]
`
	_, err := Parse([]byte(data), "x")
	if err == nil || !strings.Contains(err.Error(), "unknown placeholder {uidd}") {
		t.Fatalf("expected unknown-placeholder error, got %v", err)
	}
}

func TestValidateUnknownOpsKey(t *testing.T) {
	data := `
id = "x"
[args]
name = ["--name", "{name}"]
[ops]
weird_op = ["weird"]
`
	_, err := Parse([]byte(data), "x")
	if err == nil || !strings.Contains(err.Error(), "unknown [ops] key \"weird_op\"") {
		t.Fatalf("expected unknown-ops error, got %v", err)
	}
}

func TestUnknownArgsKeyWarns(t *testing.T) {
	data := `
id = "x"
[args]
name = ["--name", "{name}"]
brand_new_flag = ["--future"]
`
	d, err := Parse([]byte(data), "x")
	if err != nil {
		t.Fatalf("unknown [args] key must warn, not fail: %v", err)
	}
	found := false
	for _, w := range d.Warnings {
		if strings.Contains(w, "brand_new_flag") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a warning about brand_new_flag, got %v", d.Warnings)
	}
}

func TestUnknownTopLevelKeyWarns(t *testing.T) {
	d, err := Parse([]byte("id = \"x\"\nweird_top = 1\n[args]\nname = [\"--name\", \"{name}\"]\n"), "x")
	if err != nil {
		t.Fatalf("unknown top-level key must warn, not fail: %v", err)
	}
	found := false
	for _, w := range d.Warnings {
		if strings.Contains(w, "weird_top") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a warning about weird_top, got %v", d.Warnings)
	}
}

func TestParseTOMLSyntaxError(t *testing.T) {
	_, err := Parse([]byte("id = [broken\n"), "x")
	if err == nil {
		t.Fatal("expected TOML syntax error")
	}
}

func TestDiscoveryPrecedence(t *testing.T) {
	builtin := fstest.MapFS{
		"templates/runtimes/podman/runtime.toml": &fstest.MapFile{Data: []byte(minimalPodman)},
	}
	user := fstest.MapFS{
		"runtimes/podman/runtime.toml": &fstest.MapFile{Data: []byte(strings.Replace(minimalPodman, "name = \"Podman\"", "name = \"UserPodman\"", 1))},
		"runtimes/custom/runtime.toml": &fstest.MapFile{Data: []byte("id = \"custom\"\ndescription = \"user only\"\n[args]\nname = [\"--name\", \"{name}\"]\n")},
	}
	workspace := fstest.MapFS{
		"runtimes/podman/runtime.toml": &fstest.MapFile{Data: []byte(strings.Replace(minimalPodman, "name = \"Podman\"", "name = \"WsPodman\"", 1))},
	}

	setBuiltinFS(t, builtin)
	layers := []layer{
		{fsys: builtin, dir: "templates/runtimes", source: "builtin"},
		{fsys: user, dir: "runtimes", source: "user"},
		{fsys: workspace, dir: "runtimes", source: "workspace"},
	}
	defs, err := discoverFrom(layers)
	if err != nil {
		t.Fatalf("discoverFrom: %v", err)
	}
	pod := defs["podman"]
	if pod.Name != "WsPodman" || pod.Source != "workspace" {
		t.Fatalf("workspace layer must win: name=%q source=%q", pod.Name, pod.Source)
	}
	custom, ok := defs["custom"]
	if !ok || custom.Source != "user" {
		t.Fatalf("user-only module missing: %+v", custom)
	}
}

func TestDiscoverWorkspaceRoundTrip(t *testing.T) {
	// Builtin layer via MapFS; a real workspace directory overrides it.
	builtin := fstest.MapFS{
		"templates/runtimes/podman/runtime.toml": &fstest.MapFile{Data: []byte(strings.Replace(minimalPodman, "name = \"Podman\"", "name = \"Builtin\"", 1))},
	}
	setBuiltinFS(t, builtin)

	wsRoot := t.TempDir()
	dir := filepath.Join(wsRoot, ".ws", "runtimes", "podman")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(minimalPodman, "name = \"Podman\"", "name = \"Edited\"", 1)
	if err := os.WriteFile(filepath.Join(dir, "runtime.toml"), []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	defs, err := Discover(wsRoot)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	pod := defs["podman"]
	if pod.Name != "Edited" || pod.Source != "workspace" {
		t.Fatalf("workspace copy must override builtin: name=%q source=%q", pod.Name, pod.Source)
	}
}

func TestDiscoverErrorNamesFile(t *testing.T) {
	broken := fstest.MapFS{
		"runtimes/broken/runtime.toml": &fstest.MapFile{Data: []byte("id = [broken\n")},
	}
	_, err := discoverFrom([]layer{{fsys: broken, dir: "runtimes", source: "workspace"}})
	if err == nil || !strings.Contains(err.Error(), ".ws/runtimes/broken/runtime.toml") {
		t.Fatalf("expected error naming the file, got %v", err)
	}
}

func TestListSorted(t *testing.T) {
	f := fstest.MapFS{
		"templates/runtimes/zebra/runtime.toml": &fstest.MapFile{Data: []byte("id = \"zebra\"\n[args]\nname = [\"--name\", \"{name}\"]\n")},
		"templates/runtimes/apple/runtime.toml": &fstest.MapFile{Data: []byte("id = \"apple\"\n[args]\nname = [\"--name\", \"{name}\"]\n")},
		"templates/runtimes/mango/runtime.toml": &fstest.MapFile{Data: []byte("id = \"mango\"\n[args]\nname = [\"--name\", \"{name}\"]\n")},
	}
	setBuiltinFS(t, f)
	defs, err := List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(defs) != 3 || defs[0].ID != "apple" || defs[2].ID != "zebra" {
		t.Fatalf("List must sort by id: %v", defs)
	}
}
