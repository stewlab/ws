package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteCommand_AddListRemove(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Initial list when empty
	cmd := newRemoteCommand(wsDir)
	out, err := executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws remote list failed: %v", err)
	}
	if !strings.Contains(out, "No remote endpoints configured") {
		t.Errorf("expected empty notice, got:\n%s", out)
	}

	// 2. Add remote appliance
	cmd = newRemoteCommand(wsDir)
	out, err = executeCommand(cmd, "add", "homelab-server", "http://192.168.1.100")
	if err != nil {
		t.Fatalf("ws remote add failed: %v", err)
	}
	if !strings.Contains(out, "Added remote \"homelab-server\"") {
		t.Errorf("expected added message, got:\n%s", out)
	}

	// 3. List remotes
	cmd = newRemoteCommand(wsDir)
	out, err = executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws remote list failed: %v", err)
	}
	if !strings.Contains(out, "homelab-server") || !strings.Contains(out, "http://192.168.1.100") {
		t.Errorf("expected remote in list output, got:\n%s", out)
	}

	// 4. List remotes JSON
	cmd = newRemoteCommand(wsDir)
	out, err = executeCommand(cmd, "list", "--json")
	if err != nil {
		t.Fatalf("ws remote list --json failed: %v", err)
	}
	var remotesMap map[string]any
	if err := json.Unmarshal([]byte(out), &remotesMap); err != nil {
		t.Fatalf("failed to parse JSON from ws remote list: %v\nOutput: %s", err, out)
	}
	if remotesMap["homelab-server"] == nil {
		t.Errorf("expected 'homelab-server' in JSON remotes")
	}

	// 5. Remove remote
	cmd = newRemoteCommand(wsDir)
	out, err = executeCommand(cmd, "rm", "homelab-server")
	if err != nil {
		t.Fatalf("ws remote rm failed: %v", err)
	}
	if !strings.Contains(out, "Removed remote \"homelab-server\"") {
		t.Errorf("expected removed message, got:\n%s", out)
	}

	// 6. Verify removed
	cmd = newRemoteCommand(wsDir)
	out, err = executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws remote list after rm failed: %v", err)
	}
	if !strings.Contains(out, "No remote endpoints configured") {
		t.Errorf("expected empty list after removal, got:\n%s", out)
	}
}
