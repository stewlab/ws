package tui

import (
	"strings"
	"testing"

	"ws/internal/testenv"

	"ws/internal/config"
	"ws/internal/runtime"
)

func TestHomeModel_ProminentTargetFocus(t *testing.T) {
	wsDir := t.TempDir()
	prof := &config.ResolvedProfile{
		Name:          "default",
		ContainerName: "ws-workspace-neo",
		OS:            "arch",
		Arch:          "x86_64",
		HomeMode:      "isolated",
	}
	host := &runtime.HostInfo{
		RuntimeName: "spod",
		RuntimeBin:  "/usr/bin/spod",
	}

	model := NewHomeModel(wsDir, prof, host, "dev-test", "0.3.0")
	model = model.SetSize(120, 40)
	body := model.renderBody()

	if !strings.Contains(body, "FOCUSED CONTAINER:") {
		t.Errorf("expected body to contain 'FOCUSED CONTAINER:', got: %s", body)
	}
	if !strings.Contains(body, "ws-workspace-neo") {
		t.Errorf("expected body to contain container name 'ws-workspace-neo', got: %s", body)
	}
	if !strings.Contains(body, "ACTIVE WORKSPACE:") {
		t.Errorf("expected body to contain 'ACTIVE WORKSPACE:', got: %s", body)
	}
	if !strings.Contains(body, wsDir) {
		t.Errorf("expected body to contain workspace dir %q, got: %s", wsDir, body)
	}

	view := model.View()
	if !strings.Contains(view, "ws-workspace-neo") {
		t.Errorf("expected header to contain 'ws-workspace-neo', got: %s", view)
	}
}

func TestAppModel_TargetBannerAcrossSubviews(t *testing.T) {
	wsDir := t.TempDir()
	// Engine-less hosts (the darwin CI runner) cannot auto-detect; pin a
	// stub via the documented env override, honored for auto resolution.
	t.Setenv("WS_RUNTIME", testenv.StubRuntime(t, ""))
	app, err := NewApp(wsDir, "default", "dev-test", "0.3.0")
	if err != nil {
		t.Fatalf("failed to create App: %v", err)
	}
	app.width = 120
	app.height = 40

	subviews := []ViewType{ViewDistros, ViewTemplates, ViewConfig, ViewRuntime, ViewLogs}
	for _, vt := range subviews {
		app.currentView = vt
		view := app.View()
		if !strings.Contains(view, "Focused Target:") {
			t.Errorf("view %d expected to contain 'Focused Target:', got:\n%s", vt, view)
		}
		if !strings.Contains(view, wsDir) {
			t.Errorf("view %d expected to contain workspace path %s, got:\n%s", vt, wsDir, view)
		}
	}
}
