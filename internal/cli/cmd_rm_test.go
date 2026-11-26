package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestRmCommand(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
container_name = "test-ws-rm-container"
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newRmCommand(wsDir)
	// Running ws rm with fake runtime might fail or succeed depending on runtime; test flag structure and command execution
	if cmd == nil {
		t.Fatal("expected non-nil rm command")
	}
	if cmd.Name() != "rm" {
		t.Errorf("expected name 'rm', got %q", cmd.Name())
	}
	hasTrashAlias := false
	for _, a := range cmd.Aliases {
		if a == "trash" {
			hasTrashAlias = true
		}
	}
	if !hasTrashAlias {
		t.Errorf("expected 'trash' alias for ws rm")
	}

	// Test help output
	out, err := executeCommand(cmd, "--help")
	if err != nil {
		t.Fatalf("ws rm --help failed: %v", err)
	}
	if !strings.Contains(out, "retained in storage trash for spod") {
		t.Errorf("expected mention of storage trash for spod in help, got:\n%s", out)
	}

	// Test trash alias rejection for non-spod runtime
	wsDirDocker := t.TempDir()
	dotWSDocker := filepath.Join(wsDirDocker, ".ws")
	if err := os.MkdirAll(dotWSDocker, 0755); err != nil {
		t.Fatal(err)
	}
	fakeDocker := filepath.Join(wsDirDocker, "fake-docker")
	if err := os.WriteFile(fakeDocker, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	cfgDocker := `
version = "1"
default_profile = "default"

[defaults]
runtime = "docker"
runtime_bin = "` + fakeDocker + `"
container_name = "docker-container"
`
	if err := os.WriteFile(filepath.Join(dotWSDocker, "config.toml"), []byte(cfgDocker), 0644); err != nil {
		t.Fatal(err)
	}
	trashCmd := newRmCommand(wsDirDocker)
	// Emulate invoking via the alias 'trash'
	trashCmd.SetArgs([]string{})
	// Set calledAs on command
	trashCmd.CalledAs()
	// Test RunE directly with CalledAs logic
	// cobra's CalledAs reflects the alias used when invoked via parent, or we test RunE
	// If executed as root sub-command:
	root := &cobra.Command{Use: "ws"}
	root.AddCommand(trashCmd)
	_, trashErr := executeCommand(root, "trash")
	if trashErr == nil {
		t.Fatal("expected 'ws trash' on docker runtime to fail")
	}
	if !strings.Contains(trashErr.Error(), "only supported with the 'spod' runtime backend") {
		t.Fatalf("unexpected error message: %v", trashErr)
	}
}
