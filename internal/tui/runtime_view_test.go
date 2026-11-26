package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"ws/internal/config"
	"ws/internal/runtime"
)

func TestRuntimeModel_NavigationAndSelection(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "ws-tui-runtime-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpDir)
	}()

	cfg := config.DefaultConfig()
	cfg.LoadedPath = filepath.Join(tmpDir, "config.toml")
	_ = cfg.Save(cfg.LoadedPath)

	host := &runtime.HostInfo{
		RuntimeName: "podman",
		RuntimeBin:  "/usr/bin/podman",
	}

	model := NewRuntimeModel(tmpDir, cfg, host)
	model = model.SetSize(100, 30)

	if len(model.options) == 0 {
		t.Fatal("expected runtime options to be populated")
	}

	// Initial cursor should match "auto"
	if model.options[model.cursor].ID != "auto" {
		t.Errorf("expected initial cursor at 'auto', got %s", model.options[model.cursor].ID)
	}

	// Move cursor down
	model, _ = model.Update(tea.KeyMsg{Type: tea.KeyDown})
	if model.cursor != 1 {
		t.Errorf("expected cursor 1 after KeyDown, got %d", model.cursor)
	}

	// Select current option
	selectedID := model.options[model.cursor].ID
	model, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Check if config updated
	if model.cfg.Defaults.Runtime != selectedID {
		t.Errorf("expected config runtime %s, got %s", selectedID, model.cfg.Defaults.Runtime)
	}

	// Render view and check that it contains key information
	viewOutput := model.View()
	if viewOutput == "" {
		t.Error("expected non-empty view output")
	}
	if !containsStr(viewOutput, "Container Runtime Selector") {
		t.Error("view output does not contain title")
	}
	if !containsStr(viewOutput, "What happens when") {
		t.Error("view output does not contain 'What happens when' section")
	}

	// Test 80x24 standard terminal dimension fits within 24 rows
	model24 := model.SetSize(80, 24)
	v24 := model24.View()
	lines := strings.Split(v24, "\n")
	if len(lines) > 24 {
		t.Errorf("expected view for 80x24 terminal to fit in <= 24 rows, got %d lines", len(lines))
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || (len(s) > 0 && containsAnywhere(s, sub)))
}

func TestUnavailableRuntimeSelectionDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("WS_RUNTIME", "")
	t.Setenv("WS_RUNTIME_BIN", "")
	cfg := config.DefaultConfig()
	cfg.Defaults.RuntimeBin = "/old/custom-engine"
	cfg.LoadedPath = filepath.Join(dir, "config.toml")
	model := RuntimeModel{
		wsRoot: dir, cfg: cfg, host: &runtime.HostInfo{RuntimeName: "spod", RuntimeBin: "ws"},
		options: []RuntimeOption{{ID: "podman"}},
	}
	model, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if model.host != nil || !strings.Contains(model.message, "unavailable") {
		t.Fatalf("unavailable selection must not retain an embedded fallback: host=%+v message=%s", model.host, model.message)
	}
	if cfg.Defaults.Runtime != "podman" || cfg.Defaults.RuntimeBin != "" {
		t.Fatalf("selected dialect must replace stale binary overrides: %+v", cfg.Defaults)
	}
	cfg.Defaults.Runtime = "spod"
	app := AppModel{cfg: cfg, wsRoot: dir}
	app.cycleRuntime()
	if app.host != nil || !strings.Contains(app.homeView.statusMessage, "unavailable") {
		t.Fatalf("cycling to unavailable podman must report failure without panic: host=%+v message=%s", app.host, app.homeView.statusMessage)
	}
}

func containsAnywhere(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
