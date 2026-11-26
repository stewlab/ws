package module

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pelletier/go-toml/v2"

	"ws/internal/config"
	"ws/internal/template"
)

func TestDiscoverEmbeddedModules(t *testing.T) {
	// Setup embedded filesystem fixture with all 7 modules
	mockFS := fstest.MapFS{
		"templates/modules/borg-sshd/module.toml": &fstest.MapFile{Data: []byte(`name = "borg-sshd"
description = "Borg SSH"
default_port = "2284"
default_exposure = "localhost"
[services.borg-sshd]
port = "2284"
`)},
		"templates/modules/forgejo/module.toml": &fstest.MapFile{Data: []byte(`name = "forgejo"
description = "Forgejo"
default_port = "3084"
default_exposure = "localhost"
[services.forgejo]
port = "3084"
`)},
		"templates/modules/sccache/module.toml": &fstest.MapFile{Data: []byte(`name = "sccache"
description = "sccache"
default_port = "4284"
default_exposure = "localhost"
[services.sccache]
port = "4284"
`)},
		"templates/modules/registry/module.toml": &fstest.MapFile{Data: []byte(`name = "registry"
description = "registry"
default_port = "5084"
default_exposure = "localhost"
[services.registry]
port = "5084"
`)},
		"templates/modules/sites/module.toml": &fstest.MapFile{Data: []byte(`name = "sites"
description = "sites"
default_port = "8084"
default_exposure = "localhost"
[services.sites]
port = "8084"
`)},
		"templates/modules/web/module.toml": &fstest.MapFile{Data: []byte(`name = "web"
description = "web"
default_port = "8484"
default_exposure = "localhost"
[services.web]
port = "8484"
`)},
		"templates/modules/ollama/module.toml": &fstest.MapFile{Data: []byte(`name = "ollama"
description = "ollama"
default_port = "11484"
default_exposure = "localhost"
[services.ollama]
port = "11484"
`)},
	}
	template.SetFS(mockFS)
	t.Cleanup(func() { template.SetFS(nil) })

	mods, err := List("")
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}

	expectedPorts := map[string]string{
		"borg-sshd": "2284",
		"forgejo":   "3084",
		"sccache":   "4284",
		"registry":  "5084",
		"sites":     "8084",
		"web":       "8484",
		"ollama":    "11484",
	}

	if len(mods) != len(expectedPorts) {
		t.Fatalf("expected %d modules, got %d", len(expectedPorts), len(mods))
	}

	for _, m := range mods {
		wantPort, ok := expectedPorts[m.Name]
		if !ok {
			t.Errorf("unexpected module discovered: %s", m.Name)
			continue
		}
		if m.DefaultPort != wantPort {
			t.Errorf("module %s: expected default_port %s, got %s", m.Name, wantPort, m.DefaultPort)
		}
		if m.DefaultExposure != "localhost" {
			t.Errorf("module %s: expected default_exposure localhost, got %s", m.Name, m.DefaultExposure)
		}
	}
}

func TestApplyToConfigAndOverrides(t *testing.T) {
	mockFS := fstest.MapFS{
		"templates/modules/forgejo/module.toml": &fstest.MapFile{Data: []byte(`name = "forgejo"
description = "Forgejo Git server"
packages = ["forgejo", "git-lfs"]
default_port = "3084"
default_exposure = "localhost"
data_paths = ["~/.forgejo"]

[params]
port = "3084"
exposure = "localhost"

[services.forgejo]
description = "Forgejo server"
port = "{{port}}"
exposure = "{{exposure}}"
command = ["forgejo", "web", "--port", "{{port}}", "--bind", "{{bind_addr}}"]
data_paths = ["~/.forgejo"]

[tasks.dump]
command = ["echo", "backup"]
`)},
	}
	template.SetFS(mockFS)
	t.Cleanup(func() { template.SetFS(nil) })

	cfg := config.DefaultConfig()
	cfg.Modules = map[string]config.ModuleConfig{
		"forgejo": {
			Port:     "3184",
			Exposure: "lan",
		},
	}

	if err := ApplyToConfig("", cfg); err != nil {
		t.Fatalf("ApplyToConfig failed: %v", err)
	}

	svc, ok := cfg.Services["forgejo"]
	if !ok {
		t.Fatal("expected forgejo service in cfg.Services")
	}
	if svc.Port != "3184" {
		t.Errorf("expected overridden port 3184, got %s", svc.Port)
	}
	if svc.Exposure != "lan" {
		t.Errorf("expected overridden exposure lan, got %s", svc.Exposure)
	}
	cmdSlice := config.CommandSlice(svc.Command)
	joined := ""
	for _, c := range cmdSlice {
		joined += c + " "
	}
	// {{port}} and {{bind_addr}} stay as placeholders in the merged command:
	// the service engine substitutes them per network mode at start time and
	// remaps {{port}} to the auth proxy's ephemeral upstream — a concrete
	// port here collided with the proxy's own listener (regression behind
	// the e3ede93 VM-engine proxy wrap).
	if !contains(cmdSlice, "{{port}}") {
		t.Errorf("expected {{port}} placeholder kept in command, got %v", cmdSlice)
	}
	if !contains(cmdSlice, "{{bind_addr}}") {
		t.Errorf("expected {{bind_addr}} placeholder kept in command, got %v", cmdSlice)
	}
	if svc.Port != "3184" {
		t.Errorf("port field must still be concrete, got %v", svc.Port)
	}

	if _, ok := cfg.Tasks["dump"]; !ok {
		t.Error("expected module tasks to be merged into config")
	}

	uStr, _ := cfg.Defaults.UpdateCommand.(string)
	if !strings.Contains(uStr, "forgejo") || !strings.Contains(uStr, "git-lfs") {
		t.Errorf("expected module packages [forgejo, git-lfs] in UpdateCommand, got %v", cfg.Defaults.UpdateCommand)
	}
}

func TestWorkspaceModuleOverridePrecedence(t *testing.T) {
	mockFS := fstest.MapFS{
		"templates/modules/testmod/module.toml": &fstest.MapFile{Data: []byte(`name = "testmod"
description = "Builtin"
default_port = "5000"
[services.testmod]
port = "5000"
`)},
	}
	template.SetFS(mockFS)
	t.Cleanup(func() { template.SetFS(nil) })

	wsDir := t.TempDir()
	modDir := filepath.Join(wsDir, ".ws", "modules", "testmod")
	if err := os.MkdirAll(modDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Custom workspace module definition overrides builtin
	overrideContent := `name = "testmod"
description = "Workspace Override"
default_port = "6084"
[services.testmod]
port = "6084"
`
	if err := os.WriteFile(filepath.Join(modDir, "module.toml"), []byte(overrideContent), 0644); err != nil {
		t.Fatal(err)
	}

	defs, err := Discover(wsDir)
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	def := defs["testmod"]
	if def.Description != "Workspace Override" {
		t.Errorf("expected workspace override description, got %s", def.Description)
	}
	if def.DefaultPort != "6084" {
		t.Errorf("expected workspace override default_port 6084, got %s", def.DefaultPort)
	}
	if def.Source != "workspace" {
		t.Errorf("expected source 'workspace', got %s", def.Source)
	}
}

func TestGlobalLANExposureOverridesModuleDefaultLocalhost(t *testing.T) {
	mockFS := fstest.MapFS{
		"templates/modules/testmod/module.toml": &fstest.MapFile{Data: []byte(`name = "testmod"
description = "Test Module"
default_port = "5000"
default_exposure = "localhost"
[services.testmod]
port = "{{port}}"
exposure = "{{exposure}}"
command = ["testmod", "--bind", "{{bind_addr}}"]
`)},
	}
	template.SetFS(mockFS)
	t.Cleanup(func() { template.SetFS(nil) })

	// Case A: Global security has lan -> module service gets lan and 0.0.0.0
	cfgA := config.DefaultConfig()
	cfgA.Security.DefaultExposure = "lan"
	cfgA.Modules = map[string]config.ModuleConfig{
		"testmod": {}, // Enabled without explicit exposure override
	}
	if err := ApplyToConfig("", cfgA); err != nil {
		t.Fatalf("ApplyToConfig failed: %v", err)
	}
	svcA, ok := cfgA.Services["testmod"]
	if !ok {
		t.Fatal("expected testmod service")
	}
	if svcA.Exposure != "lan" {
		t.Errorf("expected global LAN exposure to override definition localhost, got %q", svcA.Exposure)
	}
	cmdA := config.CommandSlice(svcA.Command)
	// The command keeps the {{bind_addr}} placeholder; the exposure field
	// (here "lan") is what the service engine uses to resolve it to
	// 0.0.0.0 at start time.
	if !contains(cmdA, "{{bind_addr}}") {
		t.Errorf("expected {{bind_addr}} placeholder kept in command, got %v", cmdA)
	}

	// Case B: Explicit module exposure = "localhost" overrides global LAN
	cfgB := config.DefaultConfig()
	cfgB.Security.DefaultExposure = "lan"
	cfgB.Modules = map[string]config.ModuleConfig{
		"testmod": {
			Exposure: "localhost",
		},
	}
	if err := ApplyToConfig("", cfgB); err != nil {
		t.Fatalf("ApplyToConfig failed: %v", err)
	}
	svcB, ok := cfgB.Services["testmod"]
	if !ok {
		t.Fatal("expected testmod service")
	}
	if svcB.Exposure != "localhost" {
		t.Errorf("expected explicit module exposure 'localhost' to win, got %q", svcB.Exposure)
	}
	cmdB := config.CommandSlice(svcB.Command)
	if !contains(cmdB, "{{bind_addr}}") {
		t.Errorf("expected {{bind_addr}} placeholder kept in command, got %v", cmdB)
	}
}

func contains(slice []string, val string) bool {
	for _, s := range slice {
		if s == val {
			return true
		}
	}
	return false
}

func TestModuleExtendedFieldsParse(t *testing.T) {
	data := []byte(`name = "probe"
description = "Extended field fixture"
packages = ["probe"]
platforms = ["linux"]
requires_features = ["kvm"]

[packages_overrides]
apt = ["probe-deb"]

[remote]
port = "9999"

[remote.env]
PROBE_HOST = "http://{{host}}:{{port}}"
`)
	var d Definition
	if err := toml.Unmarshal(data, &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(d.Platforms) != 1 || d.Platforms[0] != "linux" {
		t.Errorf("platforms = %v", d.Platforms)
	}
	if len(d.RequiresFeatures) != 1 || d.RequiresFeatures[0] != "kvm" {
		t.Errorf("requires_features = %v", d.RequiresFeatures)
	}
	if got := d.PackagesOverrides["apt"]; len(got) != 1 || got[0] != "probe-deb" {
		t.Errorf("packages_overrides.apt = %v", got)
	}
	if d.Remote == nil || d.Remote.Port != "9999" || d.Remote.Env["PROBE_HOST"] != "http://{{host}}:{{port}}" {
		t.Errorf("remote = %+v", d.Remote)
	}
}

func TestModuleNilRemoteTolerated(t *testing.T) {
	var d Definition
	if err := toml.Unmarshal([]byte("name = \"plain\"\n"), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if d.Remote != nil {
		t.Errorf("remote should be nil, got %+v", d.Remote)
	}
}

// Regression behind the VM-engine auth proxy (e3ede93): a module service's
// command and env must keep {{port}}/{{bind_addr}} as placeholders for the
// service engine's proxy remap, while every other param still interpolates
// at merge time.
func TestApplyToConfigKeepsEnginePlaceholders(t *testing.T) {
	mockFS := fstest.MapFS{
		"templates/modules/probe/module.toml": &fstest.MapFile{Data: []byte(`name = "probe"
description = "fixture"

[params]
port = "9090"
data_dir = "~/.probe"

[services.probe]
port = "{{port}}"
command = ["probe", "--port", "{{port}}", "--bind", "{{bind_addr}}", "--data", "{{data_dir}}"]
env = { PROBE_URL = "http://{{bind_addr}}:{{port}}/", PROBE_DATA = "{{data_dir}}" }
`)},
	}
	template.SetFS(mockFS)
	t.Cleanup(func() { template.SetFS(nil) })

	cfg := config.DefaultConfig()
	cfg.Modules = map[string]config.ModuleConfig{"probe": {}}
	if err := ApplyToConfig("", cfg); err != nil {
		t.Fatalf("ApplyToConfig failed: %v", err)
	}
	svc := cfg.Services["probe"]

	cmdSlice := config.CommandSlice(svc.Command)
	if !contains(cmdSlice, "{{port}}") || !contains(cmdSlice, "{{bind_addr}}") {
		t.Errorf("command must keep {{port}}/{{bind_addr}} placeholders, got %v", cmdSlice)
	}
	if !contains(cmdSlice, "~/.probe") {
		t.Errorf("non-port params must interpolate, got %v", cmdSlice)
	}
	if svc.Env["PROBE_URL"] != "http://{{bind_addr}}:{{port}}/" {
		t.Errorf("env must keep placeholders for the engine remap, got %v", svc.Env)
	}
	if svc.Env["PROBE_DATA"] != "~/.probe" {
		t.Errorf("env non-port params must interpolate, got %v", svc.Env)
	}
	if svc.Port != "9090" {
		t.Errorf("port field must be concrete, got %q", svc.Port)
	}
}
