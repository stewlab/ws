package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/config"
)

func TestMigrateLegacyFixture(t *testing.T) {
	wsRoot := t.TempDir()
	wsDir := filepath.Join(wsRoot, ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	legacy := `version = "1"

[defaults]
os = "arch"
distro = "arch"
podman_mode = "nested"
runtime = "podman:/usr/local/bin/podman"

[remotes.lanbox]
url = "http://lanbox.local"
forgejo_port = "3084"
ollama_port = "11484"
`
	cfgPath := filepath.Join(wsDir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}

	// Dry-run (default): nothing written.
	cmd := newMigrateCommand(wsRoot)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	data, _ := os.ReadFile(cfgPath)
	if string(data) != legacy {
		t.Fatal("dry run must not write")
	}

	// --write: applied, .bak kept, canonical form validates.
	cmd2 := newMigrateCommand(wsRoot)
	cmd2.SetArgs([]string{"--write"})
	if err := cmd2.Execute(); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := os.Stat(cfgPath + ".bak"); err != nil {
		t.Fatal("expected .bak backup")
	}
	migrated, _ := os.ReadFile(cfgPath)
	text := string(migrated)
	for _, want := range []string{
		"runtime = 'podman'", "runtime_bin = '/usr/local/bin/podman'",
		"[remotes.lanbox.services]", "forgejo = '3084'",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("canonical config missing %q:\n%s", want, text)
		}
	}
	for _, banned := range []string{"distro = ", "podman_mode = ", "forgejo_port"} {
		if strings.Contains(text, banned) {
			t.Errorf("canonical config still carries legacy key %q", banned)
		}
	}

	// Second run: no-op, and the deprecation store was cleared.
	cmd3 := newMigrateCommand(wsRoot)
	cmd3.SetArgs([]string{})
	if err := cmd3.Execute(); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "deprecation-warnings.json")); err == nil {
		t.Error("deprecation store should be cleared after migrate")
	}
}

func TestMigrateNoopOnCanonical(t *testing.T) {
	wsRoot := t.TempDir()
	wsDir := filepath.Join(wsRoot, ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	cmd := newMigrateCommand(wsRoot)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("migrate on defaults-only config: %v", err)
	}
}

func TestDeprecationWarnedOnce(t *testing.T) {
	wsRoot := t.TempDir()
	note := "[ws] config key 'x' is deprecated — test"
	if shown := configWarnOnce(wsRoot, note); len(shown) != 1 {
		t.Fatalf("first show = %d", len(shown))
	}
	if shown := configWarnOnce(wsRoot, note); len(shown) != 0 {
		t.Fatalf("second show = %d, want 0 (dedup)", len(shown))
	}
	config.ClearDeprecationStore(wsRoot)
	if shown := configWarnOnce(wsRoot, note); len(shown) != 1 {
		t.Fatalf("after clear = %d, want 1", len(shown))
	}
}

func configWarnOnce(wsRoot, note string) []string {
	return config.WarnDeprecationsOnce(wsRoot, []string{note})
}
