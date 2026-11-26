package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/template"
)

func TestTomlConfigFeaturesAndLocalOverrides(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	mainToml := `
version = "1"
default_profile = "default"

[defaults]
os = "arch"
runtime = "spod"
update_on_create = true
update_command = ["custom-updater", "--all"]

[backup]
repo = "ssh://backup-host/srv/borg"
sources = ["/data"]
keep_daily = 7
keep_weekly = 4

[tasks.hello]
command = ["echo", "hello world"]
target = "host"
description = "Echo hello"

[services.my-service]
command = ["service-daemon", "--port", "8080"]
port = "8080"
description = "Custom daemon"
auto_start = true

[bootstrap]
title = "My App Setup"

[[bootstrap.prompts]]
id = "api_key"
type = "input"
title = "Enter API Key"
default = "test-key"
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(mainToml), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Verify Load correctly populates all new TOML fields
	cfg, err := config.Load(filepath.Join(dotWS, "config.toml"), wsDir)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if cfg.Backup == nil || cfg.Backup.Repo != "ssh://backup-host/srv/borg" {
		t.Fatalf("unexpected backup config: %+v", cfg.Backup)
	}
	if cfg.Backup.KeepDaily != 7 {
		t.Fatalf("expected keep_daily = 7, got %d", cfg.Backup.KeepDaily)
	}
	if len(cfg.Tasks) != 1 || cfg.Tasks["hello"].Description != "Echo hello" {
		t.Fatalf("unexpected tasks config: %+v", cfg.Tasks)
	}
	if len(cfg.Services) != 1 || cfg.Services["my-service"].Port != "8080" {
		t.Fatalf("unexpected services config: %+v", cfg.Services)
	}
	if cfg.Bootstrap == nil || len(cfg.Bootstrap.Prompts) != 1 || cfg.Bootstrap.Prompts[0].ID != "api_key" {
		t.Fatalf("unexpected bootstrap config: %+v", cfg.Bootstrap)
	}

	// 2. Verify ResolvedProfile receives update_on_create and update_command
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatalf("cfg.Resolve failed: %v", err)
	}
	if !prof.UpdateOnCreate {
		t.Fatal("expected prof.UpdateOnCreate to be true")
	}
	if len(prof.UpdateCommand) != 2 || prof.UpdateCommand[0] != "custom-updater" {
		t.Fatalf("unexpected prof.UpdateCommand: %v", prof.UpdateCommand)
	}

	// 3. Test local override via .ws/local.toml
	localToml := `
[backup]
repo = "ssh://override-host/srv/borg"
keep_daily = 14

[services.my-service]
port = "9090"
`
	if err := os.WriteFile(filepath.Join(dotWS, "local.toml"), []byte(localToml), 0644); err != nil {
		t.Fatal(err)
	}

	cfgLocal, err := config.Load(filepath.Join(dotWS, "config.toml"), wsDir)
	if err != nil {
		t.Fatalf("config.Load with local.toml failed: %v", err)
	}
	if cfgLocal.Backup.Repo != "ssh://override-host/srv/borg" {
		t.Fatalf("expected override repo ssh://override-host/srv/borg, got %s", cfgLocal.Backup.Repo)
	}
	if cfgLocal.Backup.KeepDaily != 14 {
		t.Fatalf("expected keep_daily = 14 from local.toml, got %d", cfgLocal.Backup.KeepDaily)
	}
	if cfgLocal.Services["my-service"].Port != "9090" {
		t.Fatalf("expected my-service port = 9090 from local.toml, got %s", cfgLocal.Services["my-service"].Port)
	}
}

func TestDistroUpgradeCommands(t *testing.T) {
	distros := []struct {
		id   string
		want string
	}{
		{"arch", "pacman -Syu --noconfirm"},
		{"ubuntu", "apt-get upgrade -y"},
		{"fedora", "dnf upgrade -y"},
		{"alpine", "apk upgrade"},
		{"freebsd", "pkg upgrade -y"},
	}

	for _, d := range distros {
		distro, err := osinfo.Get(d.id)
		if err != nil {
			t.Fatalf("osinfo.Get(%s) failed: %v", d.id, err)
		}
		cmd := distro.UpgradeCommand()
		if len(cmd) == 0 {
			t.Errorf("distro %s returned empty UpgradeCommand()", d.id)
			continue
		}
		joined := strings.Join(cmd, " ")
		if !strings.Contains(joined, d.want) {
			t.Errorf("distro %s upgrade command = %q, want containing %q", d.id, joined, d.want)
		}
	}
}

func TestResolveWorkspaceServicesAndStatePortOverrides(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[services.ollama]
command = ["ollama", "serve"]
port = "11434"
description = "Ollama local LLM server"
auto_start = true

[services.borg-sshd]
command = ["/usr/sbin/sshd", "-D", "-e", "-p", "2222"]
port = "2222"
description = "SSH server for Borg"
auto_start = true

[services.registry]
command = ["registry", "serve", "/etc/docker/registry/config.yml"]
port = "5000"
description = "Local container registry"
auto_start = false
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	// Dynamic state with custom port for borg and selected services
	stateJSON := `{
  "services": ["ollama", "borg"],
  "service_borg_port": "22222"
}`
	if err := os.WriteFile(filepath.Join(dotWS, "state.json"), []byte(stateJSON), 0644); err != nil {
		t.Fatal(err)
	}

	services, err := resolveWorkspaceServices(wsDir)
	if err != nil {
		t.Fatalf("resolveWorkspaceServices failed: %v", err)
	}

	byName := make(map[string]ResolvedService)
	for _, s := range services {
		byName[s.Name] = s
	}

	// 1. ollama was in selected services -> enabled
	if !byName["ollama"].Enabled {
		t.Errorf("expected ollama to be enabled")
	}
	if byName["ollama"].Port != "11434" {
		t.Errorf("expected ollama port 11434, got %s", byName["ollama"].Port)
	}

	// 2. borg was in selected services ("borg" -> "borg-sshd") -> enabled, and port overridden to 22222
	if !byName["borg-sshd"].Enabled {
		t.Errorf("expected borg-sshd to be enabled")
	}
	if byName["borg-sshd"].Port != "22222" {
		t.Errorf("expected borg-sshd port overridden to 22222, got %s", byName["borg-sshd"].Port)
	}

	// 3. registry was NOT in selected services -> disabled
	if byName["registry"].Enabled {
		t.Errorf("expected registry to be disabled")
	}
}

func TestProfileScopedServices(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	cfgTOML := `
version = "1"
default_profile = "default"

[defaults]
container_name = "ws-server"

[services.global_svc]
description = "Global background service"
command = ["sleep", "100"]

[profiles.forgejo]
container_name = "ws-forgejo"
ports = ["3000:3000"]

[profiles.forgejo.services.forgejo]
description = "Forgejo web server"
command = ["forgejo", "web", "--port", "3000"]
port = "3000"

[profiles.ollama]
container_name = "ws-ollama"
ports = ["11434:11434"]

[profiles.ollama.services.ollama]
description = "Ollama inference server"
command = ["ollama", "serve"]
port = "11434"
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(cfgTOML), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Resolve for profile "forgejo": should only have "forgejo" service
	fSvcs, err := resolveWorkspaceServices(wsDir, "forgejo")
	if err != nil {
		t.Fatalf("resolveWorkspaceServices(forgejo) failed: %v", err)
	}
	if len(fSvcs) != 1 || fSvcs[0].Name != "forgejo" {
		t.Fatalf("expected 1 forgejo service, got %v", fSvcs)
	}

	// 2. Resolve for profile "ollama": should only have "ollama" service
	oSvcs, err := resolveWorkspaceServices(wsDir, "ollama")
	if err != nil {
		t.Fatalf("resolveWorkspaceServices(ollama) failed: %v", err)
	}
	if len(oSvcs) != 1 || oSvcs[0].Name != "ollama" {
		t.Fatalf("expected 1 ollama service, got %v", oSvcs)
	}

	// 3. Resolve for an unspecialized profile: falls back to global services
	gSvcs, err := resolveWorkspaceServices(wsDir, "default")
	if err != nil {
		t.Fatalf("resolveWorkspaceServices(default) failed: %v", err)
	}
	if len(gSvcs) != 1 || gSvcs[0].Name != "global_svc" {
		t.Fatalf("expected global_svc for default, got %v", gSvcs)
	}
}

func TestInitTemplateOverwriteGuard(t *testing.T) {
	template.SetFS(fstest.MapFS{
		"templates/profiles/server/config.toml": &fstest.MapFile{Data: []byte(`container_name = "ws-server"`)},
		"templates/profiles/server/ws.lua":      &fstest.MapFile{Data: []byte(`-- lua`)},
	})
	t.Cleanup(func() { template.SetFS(nil) })

	targetDir := t.TempDir()
	dotWS := filepath.Join(targetDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}
	existingCfg := filepath.Join(dotWS, "config.toml")
	if err := os.WriteFile(existingCfg, []byte(`container_name = "original"`), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Without --force and non-interactive, init must fail if file already exists
	initCmd := newInitCommand(targetDir)
	initCmd.SetArgs([]string{"--template", "server", "--dir", targetDir})
	err := initCmd.Execute()
	if err == nil {
		t.Fatal("expected error when initializing over existing config without --force")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected 'already exists' error message, got: %v", err)
	}

	// 2. With --force, init must succeed and overwrite
	initCmdForce := newInitCommand(targetDir)
	initCmdForce.SetArgs([]string{"--template", "server", "--dir", targetDir, "--force"})
	if err := initCmdForce.Execute(); err != nil {
		t.Fatalf("expected --force to succeed, got: %v", err)
	}

	content, err := os.ReadFile(existingCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "ws-server") {
		t.Fatalf("expected overwritten content with 'ws-server', got: %s", content)
	}
}
