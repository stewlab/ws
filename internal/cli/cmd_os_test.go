package cli

import (
	"strings"
	"testing"
)

func TestOSCommand_List(t *testing.T) {
	wsDir := t.TempDir()
	cmd := newOSCommand(wsDir)

	out, err := executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws os list failed: %v", err)
	}
	if !strings.Contains(out, "arch") {
		t.Errorf("expected 'arch' in os list, got:\n%s", out)
	}
	if !strings.Contains(out, "ubuntu") {
		t.Errorf("expected 'ubuntu' in os list, got:\n%s", out)
	}
	if !strings.Contains(out, "Package Mgr:") {
		t.Errorf("expected 'Package Mgr:' in os list, got:\n%s", out)
	}
}
