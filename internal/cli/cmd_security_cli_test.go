package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecurityCommand_Audit(t *testing.T) {
	wsDir := setupTestWorkspace(t)
	cmd := newSecurityCommand(wsDir)

	// Plain text audit
	out, err := executeCommand(cmd, "audit")
	if err != nil {
		t.Fatalf("ws security audit failed: %v", err)
	}
	if !strings.Contains(out, "ws Security & Data Integrity Audit") {
		t.Errorf("expected header in audit output, got:\n%s", out)
	}
	if !strings.Contains(out, "Profile:") {
		t.Errorf("expected 'Profile:' in audit output, got:\n%s", out)
	}

	// JSON format audit
	cmd = newSecurityCommand(wsDir)
	out, err = executeCommand(cmd, "audit", "--format", "json")
	if err != nil {
		t.Fatalf("ws security audit --format json failed: %v", err)
	}
	var auditRep map[string]any
	if err := json.Unmarshal([]byte(out), &auditRep); err != nil {
		t.Fatalf("failed to parse JSON from ws security audit: %v\nOutput: %s", err, out)
	}
	if auditRep["profile"] == nil {
		t.Errorf("expected 'profile' field in JSON audit report")
	}
	if auditRep["findings"] == nil {
		t.Errorf("expected 'findings' field in JSON audit report")
	}
}

func TestExposeCommand(t *testing.T) {
	wsDir := setupTestWorkspace(t)

	// 1. Expose single module to lan
	cmd := newExposeCommand(wsDir)
	out, err := executeCommand(cmd, "forgejo", "lan")
	if err != nil {
		t.Fatalf("ws expose forgejo lan failed: %v", err)
	}
	if !strings.Contains(out, "Set exposure of module \"forgejo\" to \"lan\"") {
		t.Errorf("expected expose confirmation, got:\n%s", out)
	}

	// Verify .ws/config.toml
	cfgBytes, err := os.ReadFile(filepath.Join(wsDir, ".ws", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgBytes), `exposure = 'lan'`) && !strings.Contains(string(cfgBytes), `exposure = "lan"`) {
		t.Errorf("expected lan exposure in config.toml, got:\n%s", string(cfgBytes))
	}

	// 2. Expose all to localhost
	cmd = newExposeCommand(wsDir)
	out, err = executeCommand(cmd, "all", "localhost")
	if err != nil {
		t.Fatalf("ws expose all localhost failed: %v", err)
	}
	if !strings.Contains(out, "Set default_exposure to \"localhost\"") {
		t.Errorf("expected set all confirmation, got:\n%s", out)
	}

	// 3. Invalid exposure
	cmd = newExposeCommand(wsDir)
	_, err = executeCommand(cmd, "forgejo", "internet")
	if err == nil {
		t.Errorf("expected error for invalid exposure 'internet', got nil")
	}

	// 4. Invalid module
	cmd = newExposeCommand(wsDir)
	_, err = executeCommand(cmd, "non-existent-module-xyz", "lan")
	if err == nil {
		t.Errorf("expected error for non-existent module, got nil")
	}
}
