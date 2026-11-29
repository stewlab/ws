package cli

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/config"
	"ws/internal/qemu"
	"ws/internal/template"
)

func setupTestTemplates(t *testing.T) {
	t.Helper()
	serverCfg, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "config.toml"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/config.toml: %v", err)
	}
	serverLua, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "ws.lua"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/ws.lua: %v", err)
	}
	siteHtml, err := os.ReadFile(filepath.Join("..", "..", "templates", "sites", "index.html"))
	if err != nil {
		t.Fatalf("reading templates/sites/index.html: %v", err)
	}

	mock := fstest.MapFS{
		"templates/profiles/server/config.toml": &fstest.MapFile{Data: serverCfg},
		"templates/profiles/server/ws.lua":      &fstest.MapFile{Data: serverLua},
		"templates/sites/index.html":            &fstest.MapFile{Data: siteHtml},
	}
	// OS module definitions, runtime module definitions, and every profile
	// template ride along: config validation discovers the shipped OS and
	// runtime sets through the same embedded FS, and `--template <name>`
	// reads profiles/<name>/config.toml from it.
	for _, root := range []string{
		filepath.Join("..", "..", "templates", "images", "os"),
		filepath.Join("..", "..", "templates", "runtimes"),
		filepath.Join("..", "..", "templates", "profiles"),
	} {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			rel, err := filepath.Rel(filepath.Join("..", "..", "templates"), path)
			if err != nil {
				return nil
			}
			if data, err := os.ReadFile(path); err == nil {
				mock["templates/"+rel] = &fstest.MapFile{Data: data}
			}
			return nil
		})
	}
	prevFS := template.TemplateFS
	template.SetFS(mock)
	t.Cleanup(func() { template.SetFS(prevFS) })
}

func TestInit_NameFlagAppliedWithTemplate(t *testing.T) {
	setupTestTemplates(t)
	tmpDir := t.TempDir()

	cmd := newInitCommand(tmpDir)
	cmd.SetArgs([]string{"--dir", tmpDir, "--template", "server", "--name", "my-homelab-appliance", "--yes"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("ws init failed: %v", err)
	}

	cfgPath := filepath.Join(tmpDir, ".ws", "config.toml")
	cfg, err := config.Load(cfgPath, tmpDir)
	if err != nil {
		t.Fatalf("failed to load saved config: %v", err)
	}

	if cfg.Defaults.ContainerName != "my-homelab-appliance" {
		t.Fatalf("expected container_name 'my-homelab-appliance', got %q", cfg.Defaults.ContainerName)
	}
	if cfg.Defaults.Arch != "native" {
		t.Fatalf("expected arch 'native' to be preserved on save, got %q", cfg.Defaults.Arch)
	}

	// Without --site, index.html must not be created
	indexPath := filepath.Join(tmpDir, "index.html")
	if _, err := os.Stat(indexPath); err == nil {
		t.Fatalf("expected index.html NOT to exist when --site is omitted, but it was created")
	}
}

func TestInit_SiteFlagCreatesIndexHtml(t *testing.T) {
	setupTestTemplates(t)
	tmpDir := t.TempDir()

	cmd := newInitCommand(tmpDir)
	cmd.SetArgs([]string{"--dir", tmpDir, "--template", "server", "--name", "site-test", "--site", "--yes"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("ws init with --site failed: %v", err)
	}

	wsSitePath := filepath.Join(tmpDir, ".ws", "site", "index.html")
	if _, err := os.Stat(wsSitePath); err != nil {
		t.Fatalf("expected .ws/site/index.html to exist when --site is passed, but got err: %v", err)
	}

	rootIndexPath := filepath.Join(tmpDir, "index.html")
	if _, err := os.Stat(rootIndexPath); err == nil {
		t.Fatalf("expected root index.html NOT to exist when --site is passed, but it was found at %s", rootIndexPath)
	}
}

// TestInit_YesDoesNotOverwriteExistingConfig locks the --yes/--force split:
// --yes only answers prompts, it must never discard an existing .ws/config.toml
// on its own — a scripted init in the wrong directory would otherwise
// silently replace a workspace's configuration.
func TestInit_YesDoesNotOverwriteExistingConfig(t *testing.T) {
	setupTestTemplates(t)
	tmpDir := t.TempDir()
	wsDir := filepath.Join(tmpDir, ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(wsDir, "config.toml")
	original := "version = '1'\ndefault_profile = 'default'\n"
	if err := os.WriteFile(cfgPath, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newInitCommand(tmpDir)
	cmd.SetArgs([]string{"--dir", tmpDir, "--template", "minimal", "--yes"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("init --yes must refuse to overwrite an existing config without --force")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Fatalf("refusal must name --force, got: %v", err)
	}
	saved, rErr := os.ReadFile(cfgPath)
	if rErr != nil {
		t.Fatal(rErr)
	}
	if string(saved) != original {
		t.Fatalf("existing config was modified:\n%s", saved)
	}

	// --force remains the explicit override, and works with --yes.
	forced := newInitCommand(tmpDir)
	forced.SetArgs([]string{"--dir", tmpDir, "--template", "minimal", "--yes", "--force"})
	if err := forced.Execute(); err != nil {
		t.Fatalf("init --yes --force failed: %v", err)
	}
	cfg, err := config.Load(cfgPath, tmpDir)
	if err != nil {
		t.Fatalf("loading the forced config: %v", err)
	}
	if cfg.Defaults.OS != "ubuntu" {
		t.Fatalf("--force must write the requested template, got os=%q", cfg.Defaults.OS)
	}
}

// TestInit_TemplateNetworkFollowsRuntime locks the fresh-configuration
// network default: template configs are runtime-neutral, and init resolves
// and writes the mode the chosen runtime needs (host for the embedded
// engine, private for external runtimes) — an explicit --network wins.
func TestInit_TemplateNetworkFollowsRuntime(t *testing.T) {
	setupTestTemplates(t)

	autoWant := "private"
	if goruntime.GOOS == "linux" {
		autoWant = "host" // auto resolves to the embedded engine where it can run
	}
	for _, tc := range []struct {
		name, runtime, network, want string
	}{
		{"no runtime flag follows auto", "", "", autoWant},
		{"external runtime defaults private", "podman", "", "private"},
		{"embedded engine requires host", "spod", "", "host"},
		{"explicit network wins", "podman", "host", "host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			cmd := newInitCommand(tmpDir)
			args := []string{"--dir", tmpDir, "--template", "server"}
			if tc.runtime != "" {
				args = append(args, "--runtime", tc.runtime)
			}
			if tc.network != "" {
				args = append(args, "--network", tc.network)
			}
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("ws init failed: %v", err)
			}
			cfg, err := config.Load(filepath.Join(tmpDir, ".ws", "config.toml"), tmpDir)
			if err != nil {
				t.Fatalf("loading the generated config: %v", err)
			}
			if cfg.Defaults.NetworkMode != tc.want {
				t.Fatalf("network_mode = %q, want %q", cfg.Defaults.NetworkMode, tc.want)
			}
		})
	}
}

// TestInit_TemplateKeepsComments locks the textual flag application: the
// template is the user's starting document, so its comments survive flag
// application instead of being reformatted away by a load+save round-trip.
func TestInit_TemplateKeepsComments(t *testing.T) {
	setupTestTemplates(t)
	tmpDir := t.TempDir()
	cmd := newInitCommand(tmpDir)
	cmd.SetArgs([]string{"--dir", tmpDir, "--template", "server", "--name", "renamed-appliance", "--yes"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("ws init failed: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(tmpDir, ".ws", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	if !strings.Contains(text, "# ws Server Container Configuration") {
		t.Fatalf("template header comment lost:\n%s", text)
	}
	if !strings.Contains(text, "# Ubuntu LTS: multi-arch (native arm64 on Apple Silicon), 5-year support,") {
		t.Fatalf("[defaults] comment block lost:\n%s", text)
	}
	if !strings.Contains(text, `container_name = "renamed-appliance"`) {
		t.Fatalf("container_name was not applied:\n%s", text)
	}
	if strings.Contains(text, `container_name = "ws-server"`) {
		t.Fatalf("template's container_name was not replaced:\n%s", text)
	}
}

func TestApplyTOMLSets(t *testing.T) {
	doc := `# leading comment
version = "1"

[defaults]
os = "ubuntu"
network_mode = "host"

[hardware]
gpu = true       # bind devices
`
	out := string(applyTOMLSets([]byte(doc), map[string]map[string]any{
		"defaults": {"os": "arch", "share_runtime": "minimal"},
		"hardware": {"audio": false},
		"envs":     {"COLORTERM": "truecolor"}, // table absent → appended
	}))

	if !strings.Contains(out, `os = "arch"`) {
		t.Fatalf("os was not replaced:\n%s", out)
	}
	if !strings.Contains(out, `network_mode = "host"`) {
		t.Fatalf("unlisted key was modified:\n%s", out)
	}
	// An inserted key lands right after its table's header.
	if !strings.Contains(out, "[defaults]\nshare_runtime = \"minimal\"\n") {
		t.Fatalf("share_runtime was not inserted after [defaults]:\n%s", out)
	}
	// Replacement preserves the trailing comment and its alignment.
	if !strings.Contains(out, "gpu = true       # bind devices") {
		t.Fatalf("gpu line comment or alignment lost:\n%s", out)
	}
	if !strings.Contains(out, "[hardware]\naudio = false\n") {
		t.Fatalf("audio was not inserted into [hardware]:\n%s", out)
	}
	if !strings.Contains(out, "[envs]\nCOLORTERM = \"truecolor\"") {
		t.Fatalf("missing table was not appended:\n%s", out)
	}
	if !strings.Contains(out, "# leading comment") {
		t.Fatalf("leading comment lost:\n%s", out)
	}

	// Applying the same sets again is a no-op: nothing is duplicated.
	once := applyTOMLSets([]byte(doc), map[string]map[string]any{
		"defaults": {"share_runtime": "minimal"},
	})
	twice := string(applyTOMLSets(once, map[string]map[string]any{
		"defaults": {"share_runtime": "minimal"},
	}))
	if strings.Count(twice, "share_runtime") != 1 {
		t.Fatalf("repeated application duplicated the key:\n%s", twice)
	}
}

func TestTOMLTableValue(t *testing.T) {
	doc := []byte(`version = "1"

[defaults]
runtime = "auto"
pids_limit = 8192

[hardware]
gpu = true
`)
	if v, ok := tomlTableValue(doc, "defaults", "runtime"); !ok || v != "auto" {
		t.Fatalf("runtime = %q, %v; want \"auto\", true", v, ok)
	}
	if v, ok := tomlTableValue(doc, "defaults", "pids_limit"); !ok || v != "8192" {
		t.Fatalf("pids_limit = %q, %v; want \"8192\", true", v, ok)
	}
	if _, ok := tomlTableValue(doc, "hardware", "runtime"); ok {
		t.Fatal("runtime must not be found in [hardware]")
	}
	if _, ok := tomlTableValue(doc, "defaults", "missing"); ok {
		t.Fatal("absent key reported as present")
	}
}

// TestInit_TemplateProfiles runs every shipped profile template
// end-to-end: init must write a config that loads and validates, carry the
// values the template advertises, and copy companion files (package lists)
// next to the config — that is what makes packages_file templates
// self-contained.
func TestInit_TemplateProfiles(t *testing.T) {
	setupTestTemplates(t)

	for _, tc := range []struct {
		template string
		wantOS   string
		wantGui  string
		wantPkgs bool // template ships a companion packages.txt
	}{
		{"minimal", "ubuntu", "none", true},
		{"dev", "ubuntu", "none", true},
		{"rust", "ubuntu", "none", true},
		{"python", "ubuntu", "none", true},
		{"desktop", "ubuntu", "labwc", false},
	} {
		t.Run(tc.template, func(t *testing.T) {
			tmpDir := t.TempDir()
			cmd := newInitCommand(tmpDir)
			cmd.SetArgs([]string{"--dir", tmpDir, "--template", tc.template, "--yes"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("ws init --template %s failed: %v", tc.template, err)
			}

			cfg, err := config.Load(filepath.Join(tmpDir, ".ws", "config.toml"), tmpDir)
			if err != nil {
				t.Fatalf("loading the generated config: %v", err)
			}
			if cfg.Defaults.OS != tc.wantOS {
				t.Errorf("os = %q, want %q", tc.wantOS, cfg.Defaults.OS)
			}
			if cfg.Defaults.GuiMode != tc.wantGui {
				t.Errorf("gui_mode = %q, want %q", tc.wantGui, cfg.Defaults.GuiMode)
			}
			// arch = "native" stays "native" in the saved config and resolves to
			// the host architecture when resolving a profile.
			if cfg.Defaults.Arch != "native" {
				t.Errorf("saved Defaults.Arch = %q, want %q", cfg.Defaults.Arch, "native")
			}
			prof, err := cfg.Resolve("default")
			if err != nil {
				t.Fatalf("resolving default profile: %v", err)
			}
			if want := qemu.HostArch(); prof.Arch != want {
				t.Errorf("resolved arch = %q, want %q (the host architecture)", prof.Arch, want)
			}
			// Companion package lists must land next to the config exactly
			// where the template's packages_file points.
			pkgs := filepath.Join(tmpDir, ".ws", "packages.txt")
			if _, err := os.Stat(pkgs); (err == nil) != tc.wantPkgs {
				t.Fatalf("companion %s present=%v, want %v (%v)", pkgs, err == nil, tc.wantPkgs, err)
			}
		})
	}
}

// TestInit_TemplateRejectsInvalidFlags pins the post-write validation: a
// flag value no runtime accepts fails at init with the validator's message,
// instead of writing a config that only breaks at the next `ws run`.
func TestInit_TemplateRejectsInvalidFlags(t *testing.T) {
	setupTestTemplates(t)
	tmpDir := t.TempDir()
	cmd := newInitCommand(tmpDir)
	cmd.SetArgs([]string{"--dir", tmpDir, "--template", "minimal", "--network", "bogus", "--yes"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("init must reject an invalid --network value")
	}
	if !strings.Contains(err.Error(), "network_mode") {
		t.Fatalf("the error must name the offending key, got: %v", err)
	}
}
