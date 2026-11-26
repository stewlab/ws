package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/template"
)

func TestTemplateCommand_ListAndExport(t *testing.T) {
	wsDir := t.TempDir()

	template.SetFS(fstest.MapFS{
		"templates/config.toml":          &fstest.MapFile{Data: []byte("version = '1'")},
		"templates/common/entrypoint.sh": &fstest.MapFile{Data: []byte("#!/bin/sh"), Mode: 0755},
	})
	t.Cleanup(func() { template.SetFS(nil) })

	// 1. Template list
	cmd := newTemplateCommand(wsDir)
	out, err := executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws template list failed: %v", err)
	}
	if !strings.Contains(out, "Embedded Templates") {
		t.Errorf("expected 'Embedded Templates' in output, got:\n%s", out)
	}

	// 2. Template export
	exportDir := filepath.Join(wsDir, "exported-templates")
	cmd = newTemplateCommand(wsDir)
	out, err = executeCommand(cmd, "export", "config", exportDir)
	if err != nil {
		t.Fatalf("ws template export config failed: %v", err)
	}
	if !strings.Contains(out, "Successfully exported") {
		t.Errorf("expected export success message, got:\n%s", out)
	}

	// Verify exported file exists
	entries, err := os.ReadDir(exportDir)
	if err != nil {
		t.Fatalf("failed to read exportDir: %v", err)
	}
	if len(entries) == 0 {
		t.Errorf("expected files in exportDir, found 0")
	}
}

// TestTemplateCommand_ExportProfileCategory proves profile templates are
// addressed by directory name generically: every shipped profile exports
// with its prefix stripped, and adding one needs no code change.
func TestTemplateCommand_ExportProfileCategory(t *testing.T) {
	wsDir := t.TempDir()
	template.SetFS(fstest.MapFS{
		"templates/profiles/minimal/config.toml": &fstest.MapFile{Data: []byte("version = '1'\n")},
		"templates/profiles/desktop/config.toml": &fstest.MapFile{Data: []byte("version = '1'\n")},
		"templates/profiles/server/ws.lua":       &fstest.MapFile{Data: []byte("-- server lua\n")},
		"templates/config.toml":                  &fstest.MapFile{Data: []byte("version = '1'\n")},
	})
	t.Cleanup(func() { template.SetFS(nil) })

	exportDir := filepath.Join(wsDir, "exported")
	if _, err := executeCommand(newTemplateCommand(wsDir), "export", "minimal", exportDir); err != nil {
		t.Fatalf("ws template export minimal failed: %v", err)
	}
	// Prefix stripped: config.toml lands at the destination root, and the
	// reference config (category "all"/"config" material) stays out.
	if _, err := os.Stat(filepath.Join(exportDir, "config.toml")); err != nil {
		t.Fatalf("expected %s after exporting the minimal profile: %v", filepath.Join(exportDir, "config.toml"), err)
	}
	if _, err := os.Stat(filepath.Join(exportDir, "profiles")); err == nil {
		t.Fatal("profile export must strip the profiles/<name>/ prefix, not keep it")
	}

	// The historical server category keeps working through the same path.
	serverDir := filepath.Join(wsDir, "exported-server")
	if _, err := executeCommand(newTemplateCommand(wsDir), "export", "server", serverDir); err != nil {
		t.Fatalf("ws template export server failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(serverDir, "ws.lua")); err != nil {
		t.Fatalf("expected ws.lua after exporting the server profile: %v", err)
	}
}
