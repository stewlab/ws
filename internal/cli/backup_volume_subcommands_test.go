package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupCommandStructure(t *testing.T) {
	cmd := newBackupCommand(t.TempDir())
	if cmd == nil {
		t.Fatal("expected non-nil backup command")
	}

	expectedSubcommands := []string{"create", "list", "verify", "init"}
	subMap := make(map[string]bool)
	for _, c := range cmd.Commands() {
		subMap[c.Name()] = true
	}

	for _, exp := range expectedSubcommands {
		if !subMap[exp] {
			t.Errorf("missing expected subcommand %q under ws backup", exp)
		}
	}
}

func TestVolumeBackupsCommand(t *testing.T) {
	wsRoot := t.TempDir()
	backupsDir := filepath.Join(wsRoot, ".ws", "backups")
	if err := os.MkdirAll(backupsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create dummy backup files
	testFile1 := filepath.Join(wsRoot, "ws-test-home-backup-20261106-120000.tar.gz")
	testFile2 := filepath.Join(backupsDir, "forgejo-dump-20261106-120000.tar.gz")
	if err := os.WriteFile(testFile1, []byte("dummy volume content"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testFile2, []byte("dummy backup content"), 0644); err != nil {
		t.Fatal(err)
	}

	volCmd := newVolumeCommand(wsRoot)
	var backupsCmdFound bool
	for _, c := range volCmd.Commands() {
		if c.Name() == "backups" {
			backupsCmdFound = true
			// Execute the command without arguments
			c.SetArgs([]string{})
			if err := c.Execute(); err != nil {
				t.Fatalf("ws volume backups execution failed: %v", err)
			}
			break
		}
	}
	if !backupsCmdFound {
		t.Error("missing 'backups' subcommand under ws volume")
	}
}
