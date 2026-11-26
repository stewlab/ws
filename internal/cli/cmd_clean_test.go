package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/testenv"
)

func TestCleanCommand_TrashRequiresForceOnNonTTY(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
container_name = "test-clean-container"
runtime = "STUB_RUNTIME"
`
	configToml = strings.Replace(configToml, "STUB_RUNTIME", testenv.StubRuntime(t, ""), 1)
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	// Isolate SPOD_ROOT to a test directory
	spodRoot := t.TempDir()
	t.Setenv("SPOD_ROOT", spodRoot)

	// Create a trash item in the isolated store
	trashDir := filepath.Join(spodRoot, "trash")
	if err := os.MkdirAll(filepath.Join(trashDir, "1000-dummy-container"), 0755); err != nil {
		t.Fatal(err)
	}

	cmd := newCleanCommand(wsDir)

	// On non-terminal without --force, --trash must return an error
	_, err := executeCommand(cmd, "--trash")
	if err == nil {
		t.Fatal("expected error without --force on non-terminal")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected error mentioning --force, got: %v", err)
	}

	// With --force, trash is purged
	cleanForceCmd := newCleanCommand(wsDir)
	_, err = executeCommand(cleanForceCmd, "--trash", "--force", "--keep-image")
	if err != nil {
		t.Fatalf("unexpected error with --force: %v", err)
	}
	// Verify trash directory item was purged
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty trash dir after --force purge, got %d entries", len(entries))
	}
}
