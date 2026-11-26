package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func executeCommand(cmd interface {
	SetArgs([]string)
	Execute() error
}, args ...string) (string, error) {
	var buf bytes.Buffer
	origStdout := os.Stdout
	origStderr := os.Stderr
	r, w, _ := os.Pipe()
	os.Stdout = w
	os.Stderr = w

	cmd.SetArgs(args)
	err := cmd.Execute()

	_ = w.Close()
	os.Stdout = origStdout
	os.Stderr = origStderr
	_, _ = io.Copy(&buf, r)

	return buf.String(), err
}

func setupTestWorkspace(t *testing.T) string {
	t.Helper()
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
container_name = "test-container"

[security]
default_exposure = "localhost"
sandbox = "standard"

[modules.forgejo]
enabled = true
port = "3084"
exposure = "localhost"

[modules.ollama]
enabled = false
port = "11484"
exposure = "localhost"

[services.forgejo]
command = ["forgejo", "web", "--port", "3084"]
port = "3084"
exposure = "localhost"
description = "Forgejo Git server"
auto_start = true
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}
	return wsDir
}

func TestModuleCommand_List(t *testing.T) {
	wsDir := setupTestWorkspace(t)
	cmd := newModuleCommand(wsDir)

	out, err := executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws module list failed: %v", err)
	}
	if !strings.Contains(out, "Container Modules") {
		t.Errorf("expected 'Container Modules' header, got:\n%s", out)
	}
	if !strings.Contains(out, "forgejo") {
		t.Errorf("expected 'forgejo' in list, got:\n%s", out)
	}
	if !strings.Contains(out, "ollama") {
		t.Errorf("expected 'ollama' in list, got:\n%s", out)
	}

	// JSON format test
	cmd = newModuleCommand(wsDir)
	out, err = executeCommand(cmd, "list", "--format", "json")
	if err != nil {
		t.Fatalf("ws module list --format json failed: %v", err)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("failed to parse JSON from ws module list: %v\nOutput: %s", err, out)
	}
	if res["workspace"] != wsDir {
		t.Errorf("expected workspace %q, got %v", wsDir, res["workspace"])
	}
	mods, ok := res["modules"].([]any)
	if !ok || len(mods) == 0 {
		t.Fatalf("expected non-empty modules list in JSON output")
	}
}

func TestModuleCommand_Info(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// Built-in catalog module info
	cmd := newModuleCommand(wsDir)
	out, err := executeCommand(cmd, "info", "forgejo")
	if err != nil {
		t.Fatalf("ws module info forgejo failed: %v", err)
	}
	if !strings.Contains(out, "Module:") || !strings.Contains(out, "forgejo") {
		t.Errorf("expected Module: forgejo in output, got:\n%s", out)
	}

	// JSON format
	cmd = newModuleCommand(wsDir)
	out, err = executeCommand(cmd, "info", "forgejo", "--json")
	if err != nil {
		t.Fatalf("ws module info forgejo --json failed: %v", err)
	}
	var infoMap map[string]any
	if err := json.Unmarshal([]byte(out), &infoMap); err != nil {
		t.Fatalf("failed to parse JSON: %v\nOutput: %s", err, out)
	}
	if infoMap["name"] != "forgejo" {
		t.Errorf("expected name 'forgejo', got %v", infoMap["name"])
	}

	// Unknown module
	cmd = newModuleCommand(wsDir)
	_, err = executeCommand(cmd, "info", "non-existent-module-xyz")
	if err == nil {
		t.Errorf("expected error for non-existent module, got nil")
	}
}

func TestModuleCommand_EnableDisable(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// Disable forgejo
	cmd := newModuleCommand(wsDir)
	out, err := executeCommand(cmd, "disable", "forgejo")
	if err != nil {
		t.Fatalf("ws module disable forgejo failed: %v", err)
	}
	if !strings.Contains(out, "Disabled module \"forgejo\"") {
		t.Errorf("expected disabled confirmation, got:\n%s", out)
	}

	// Verify .ws/config.toml updated
	cfgBytes, err := os.ReadFile(filepath.Join(wsDir, ".ws", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfgStr := string(cfgBytes)
	if !strings.Contains(cfgStr, "enabled = false") {
		t.Errorf("expected enabled = false in config.toml, got:\n%s", cfgStr)
	}

	// Re-enable forgejo
	cmd = newModuleCommand(wsDir)
	out, err = executeCommand(cmd, "enable", "forgejo")
	if err != nil {
		t.Fatalf("ws module enable forgejo failed: %v", err)
	}
	if !strings.Contains(out, "Enabled module \"forgejo\"") {
		t.Errorf("expected enabled confirmation, got:\n%s", out)
	}

	cfgBytes, err = os.ReadFile(filepath.Join(wsDir, ".ws", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgBytes), "enabled = true") {
		t.Errorf("expected enabled = true in config.toml, got:\n%s", string(cfgBytes))
	}
}

func TestModuleCommand_CheckAndStatus(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// Check command
	cmd := newModuleCommand(wsDir)
	out, err := executeCommand(cmd, "check")
	if err != nil {
		t.Fatalf("ws module check failed: %v", err)
	}
	if !strings.Contains(out, "Module Health Check") {
		t.Errorf("expected 'Module Health Check' in output, got:\n%s", out)
	}

	// Check --format json
	cmd = newModuleCommand(wsDir)
	out, err = executeCommand(cmd, "check", "--format", "json")
	if err != nil {
		t.Fatalf("ws module check --format json failed: %v", err)
	}
	var checkRes []map[string]any
	if err := json.Unmarshal([]byte(out), &checkRes); err != nil {
		t.Fatalf("failed to parse JSON from ws module check: %v\nOutput: %s", err, out)
	}
	if len(checkRes) == 0 {
		t.Fatalf("expected non-empty health check results")
	}

	// Status command
	cmd = newModuleCommand(wsDir)
	out, err = executeCommand(cmd, "status")
	if err != nil {
		t.Fatalf("ws module status failed: %v", err)
	}
	if !strings.Contains(out, "STATUS") && !strings.Contains(out, "MODULE") {
		t.Errorf("expected STATUS/MODULE header in ws module status output, got:\n%s", out)
	}
}

func TestModuleCommand_LifecycleValidation(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// logs with 0 args should fail
	cmd := newModuleCommand(wsDir)
	_, err := executeCommand(cmd, "logs")
	if err == nil {
		t.Errorf("expected error running ws module logs without module name argument")
	}

	// start with unknown module should fail
	cmd = newModuleCommand(wsDir)
	_, err = executeCommand(cmd, "start", "non-existent-module-xyz")
	if err == nil {
		t.Errorf("expected error starting non-existent module")
	}

	// restart with unknown module should fail
	cmd = newModuleCommand(wsDir)
	_, err = executeCommand(cmd, "restart", "non-existent-module-xyz")
	if err == nil {
		t.Errorf("expected error restarting non-existent module")
	}
}

// Module tasks merge into the task command's view: `ws task` lists and runs
// them like config-defined ones (regression: cmd_task used to read cfg.Tasks
// without the module expansion).
func TestTaskCommandSeesModuleTasks(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// The builtin forgejo module carries a backup-forgejo task; it must
	// appear in `ws task` (list form) without any config-side duplication.
	out, err := executeCommand(newTaskCommand(wsDir), "list")
	if err != nil {
		t.Fatalf("ws task list failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "backup-forgejo") {
		t.Fatalf("expected module task backup-forgejo in ws task listing, got:\n%s", out)
	}
}
