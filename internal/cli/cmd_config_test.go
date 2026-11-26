package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigCommand_PathAndShow(t *testing.T) {
	wsDir := setupTestWorkspace(t)
	cmd := newConfigCommand(wsDir)

	// Test config path
	out, err := executeCommand(cmd, "path")
	if err != nil {
		t.Fatalf("ws config path failed: %v", err)
	}
	expectedPath := filepath.Join(wsDir, ".ws", "config.toml")
	if !strings.Contains(out, expectedPath) {
		t.Errorf("expected config path %q in output, got:\n%s", expectedPath, out)
	}

	// Test config show
	cmd = newConfigCommand(wsDir)
	out, err = executeCommand(cmd, "show")
	if err != nil {
		t.Fatalf("ws config show failed: %v", err)
	}
	if !strings.Contains(out, "test-container") {
		t.Errorf("expected 'test-container' in config show, got:\n%s", out)
	}
	if !strings.Contains(out, "[security]") {
		t.Errorf("expected '[security]' in config show, got:\n%s", out)
	}
}

func TestConfigCommand_GetAndSet(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// Test config get existing keys
	cmd := newConfigCommand(wsDir)
	out, err := executeCommand(cmd, "get", "defaults.container_name")
	if err != nil {
		t.Fatalf("ws config get defaults.container_name failed: %v", err)
	}
	if strings.TrimSpace(out) != "test-container" {
		t.Errorf("expected 'test-container', got %q", strings.TrimSpace(out))
	}

	cmd = newConfigCommand(wsDir)
	out, err = executeCommand(cmd, "get", "security.default_exposure")
	if err != nil {
		t.Fatalf("ws config get security.default_exposure failed: %v", err)
	}
	if strings.TrimSpace(out) != "localhost" {
		t.Errorf("expected 'localhost', got %q", strings.TrimSpace(out))
	}

	// Test config get non-existent key
	cmd = newConfigCommand(wsDir)
	_, err = executeCommand(cmd, "get", "nonexistent.key.xyz")
	if err == nil {
		t.Errorf("expected error getting nonexistent key, got nil")
	}

	// Test config set
	cmd = newConfigCommand(wsDir)
	out, err = executeCommand(cmd, "set", "security.default_exposure", "lan")
	if err != nil {
		t.Fatalf("ws config set security.default_exposure lan failed: %v", err)
	}
	if !strings.Contains(out, "Set security.default_exposure = lan") {
		t.Errorf("expected set confirmation, got:\n%s", out)
	}

	// Verify change persisted to file and get returns new value
	cmd = newConfigCommand(wsDir)
	out, err = executeCommand(cmd, "get", "security.default_exposure")
	if err != nil {
		t.Fatalf("ws config get after set failed: %v", err)
	}
	if strings.TrimSpace(out) != "lan" {
		t.Errorf("expected 'lan' after set, got %q", strings.TrimSpace(out))
	}

	// Verify file content directly
	cfgBytes, err := os.ReadFile(filepath.Join(wsDir, ".ws", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgBytes), `default_exposure = 'lan'`) && !strings.Contains(string(cfgBytes), `default_exposure = "lan"`) {
		t.Errorf("expected lan in config.toml file, got:\n%s", string(cfgBytes))
	}
}
