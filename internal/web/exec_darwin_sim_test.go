package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/runtime"
	"ws/internal/testenv"
)

// TestExecEndpointWithoutNativeEngine reproduces the darwin CI conditions
// on any host: no embedded engine (the NativeSpodSupported seam), no
// engines on PATH, and a config that selects a stub runtime by PATH form.
// The exec endpoint must succeed through the documented `.test` local
// branch — this is the regression test for the darwin runner failure where
// resolution fell through to auto with an empty module registry.
func TestExecEndpointWithoutNativeEngine(t *testing.T) {
	testenv.PinNativeSpod(t, false)
	t.Setenv("PATH", t.TempDir()) // no podman/docker/nerdctl anywhere
	t.Setenv("WS_RUNTIME", "")    // no env override shortcuts
	t.Setenv("WS_RUNTIME_BIN", "")

	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}
	stub := testenv.StubRuntime(t, "")
	cfg := "version = \"1\"\ndefault_profile = \"default\"\n\n[defaults]\ncontainer_name = \"ws-sim\"\nruntime = \"" + stub + "\"\n"
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	sc := ServerConfig{
		WorkspaceRoot: wsDir,
		ProfileName:   "default",
		ConfigPath:    filepath.Join(dotWS, "config.toml"),
		Port:          "8484",
		Exposure:      "localhost",
		Version:       "sim-v1",
		SpodVersion:   "0.4.0",
	}
	handler := NewHandler(sc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/exec", bytes.NewBufferString(`{"command":"echo sim-exec-ok"}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("exec failed with code %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "sim-exec-ok") {
		t.Errorf("expected exec output, got: %s", rec.Body.String())
	}
}

// TestResolveWithoutNativeEngineOrEngines pins the resolution contract the
// exec endpoint depends on: with the embedded engine unavailable and no
// engines on PATH, a PATH-form runtime must resolve while auto must fail
// with the module listing (never a silent wrong pick).
func TestResolveWithoutNativeEngineOrEngines(t *testing.T) {
	testenv.PinNativeSpod(t, false)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("WS_RUNTIME", "")
	t.Setenv("WS_RUNTIME_BIN", "")

	stub := testenv.StubRuntime(t, "")
	bin, name, _, err := runtime.Resolve("", stub)
	if err != nil {
		t.Fatalf("path-form resolution must not depend on engines: %v", err)
	}
	if bin != stub || name != "docker" {
		t.Fatalf("got %q %q, want the stub with the synthetic docker dialect", bin, name)
	}

	if _, _, _, err := runtime.Resolve("", "auto"); err == nil {
		t.Fatal("auto with no native engine and no engines installed must fail")
	}
}
