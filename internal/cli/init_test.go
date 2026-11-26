package cli

import (
	"os"
	"path/filepath"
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
	// OS module definitions and every profile template ride along: config
	// validation discovers the shipped OS set through the same embedded FS,
	// and `--template <name>` reads profiles/<name>/config.toml from it.
	for _, root := range []string{
		filepath.Join("..", "..", "templates", "images", "os"),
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
