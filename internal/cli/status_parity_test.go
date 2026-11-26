package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/services"
)

func TestStatusParityAndServiceResolution(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
os = "arch"
runtime = "spod"
network = "host"
ports = ["3000:3000", "2222:2222"]

[services.forgejo]
command = ["forgejo", "web"]
port = "3000"
description = "Forgejo Git server"
auto_start = true

[services.ollama]
command = ["ollama", "serve"]
port = "11434"
description = "Ollama LLM"
auto_start = false
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	svcs, err := services.ResolveWorkspaceServices(wsDir, "default", "")
	if err != nil {
		t.Fatalf("unexpected error resolving services: %v", err)
	}
	if len(svcs) != 2 {
		t.Fatalf("expected 2 services, got %d", len(svcs))
	}
	if svcs[0].Name != "forgejo" || !svcs[0].Enabled || svcs[0].Port != "3000" {
		t.Errorf("unexpected forgejo service: %+v", svcs[0])
	}
	if svcs[1].Name != "ollama" || svcs[1].Enabled || svcs[1].Port != "11434" {
		t.Errorf("unexpected ollama service: %+v", svcs[1])
	}

	// Test port bound check on invalid or free port
	if services.IsHostPortBound("") {
		t.Errorf("empty port should not be considered bound")
	}
}

func TestStatusFlagsParity(t *testing.T) {
	wsDir := t.TempDir()
	cmd := newStatusCommand(wsDir)

	if cmd.Flags().Lookup("json") == nil {
		t.Errorf("missing --json flag in ws status")
	}
	if cmd.Flags().Lookup("quiet") == nil {
		t.Errorf("missing --quiet flag in ws status")
	}

	// Verify that the JSON structure fields serialize properly
	sampleMap := map[string]any{
		"profile":      "default",
		"os":           "Arch Linux",
		"arch":         "x86_64",
		"runtime":      "spod",
		"container":    "ws-default",
		"network_mode": "host",
		"ports":        []string{"3000:3000"},
		"home_mode":    "isolated",
		"volume_path":  "/tmp/data",
		"host": map[string]any{
			"gpu":     true,
			"wayland": true,
		},
		"services": []services.ResolvedService{
			{Name: "forgejo", Port: "3000", Enabled: true},
		},
	}
	data, err := json.Marshal(sampleMap)
	if err != nil {
		t.Fatalf("failed to marshal sample status map: %v", err)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(data, &roundTrip); err != nil {
		t.Fatalf("failed to unmarshal sample status map: %v", err)
	}
	if roundTrip["network_mode"] != "host" {
		t.Errorf("expected network_mode 'host', got %v", roundTrip["network_mode"])
	}
}

func TestVolumePathCommandRegistration(t *testing.T) {
	wsDir := t.TempDir()
	volCmd := newVolumeCommand(wsDir)

	subcommands := make(map[string]bool)
	for _, c := range volCmd.Commands() {
		subcommands[c.Name()] = true
	}

	for _, expected := range []string{"list", "backup", "restore", "rm", "path"} {
		if !subcommands[expected] {
			t.Errorf("expected subcommand %q not found in ws volume", expected)
		}
	}
}

func TestServiceCommandRegistration(t *testing.T) {
	wsDir := t.TempDir()
	svcCmd := newServiceCommand(wsDir)

	subcommands := make(map[string]bool)
	for _, c := range svcCmd.Commands() {
		subcommands[c.Name()] = true
		for _, a := range c.Aliases {
			subcommands[a] = true
		}
	}

	for _, expected := range []string{"list", "status", "start", "stop", "logs"} {
		if !subcommands[expected] {
			t.Errorf("expected subcommand or alias %q not found in ws service", expected)
		}
	}
}

func TestServerTemplateBackupTasks(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "config.toml"))
	if err != nil {
		t.Fatalf("reading server config template: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), content, 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load("", wsDir)
	if err != nil {
		t.Fatalf("parsing server template config: %v", err)
	}

	if _, ok := cfg.Tasks["backup-forgejo"]; !ok {
		t.Errorf("missing backup-forgejo task in server template")
	} else if cfg.Tasks["backup-forgejo"].Target != "container" {
		t.Errorf("backup-forgejo target should be container, got %q", cfg.Tasks["backup-forgejo"].Target)
	}

	if _, ok := cfg.Tasks["restore-forgejo"]; !ok {
		t.Errorf("missing restore-forgejo task in server template")
	}

	if _, ok := cfg.Tasks["rotate-backups"]; !ok {
		t.Errorf("missing rotate-backups task in server template")
	}

	if cfg.Backup == nil {
		t.Errorf("missing [backup] section in server template")
	} else if cfg.Backup.KeepDaily != 7 {
		t.Errorf("expected keep_daily = 7, got %d", cfg.Backup.KeepDaily)
	}

	if _, ok := cfg.Services["forgejo-backup"]; !ok {
		t.Errorf("missing forgejo-backup service in server template")
	}
}

func TestServiceLogsCommandFlags(t *testing.T) {
	wsDir := t.TempDir()
	svcCmd := newServiceCommand(wsDir)

	var logsCmd *cobra.Command
	for _, c := range svcCmd.Commands() {
		if c.Name() == "logs" {
			logsCmd = c
			break
		}
	}
	if logsCmd == nil {
		t.Fatalf("missing 'logs' subcommand in ws service")
	}

	if logsCmd.Flags().Lookup("tail") == nil {
		t.Errorf("missing --tail flag on ws service logs")
	}
	if logsCmd.Flags().Lookup("follow") == nil {
		t.Errorf("missing -f/--follow flag on ws service logs")
	}

	// Also verify --service flag on root ws logs
	rootLogsCmd := newLogsCommand(wsDir)
	if rootLogsCmd.Flags().Lookup("service") == nil {
		t.Errorf("missing --service flag on root ws logs")
	}
}

func TestServiceLogsArgumentValidation(t *testing.T) {
	wsDir := t.TempDir()
	svcCmd := newServiceCommand(wsDir)

	// Running `ws service logs` with 0 args should fail validation (ExactArgs(1))
	svcCmd.SetArgs([]string{"logs"})
	err := svcCmd.Execute()
	if err == nil {
		t.Errorf("expected error running ws service logs without service name argument")
	}
}
