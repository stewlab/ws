package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"ws/internal/testenv"
)

func TestDoctorAllPassOnTempWorkspace(t *testing.T) {
	wsRoot := t.TempDir()
	// Doctor needs a resolvable engine: pin a stub via config so the check
	// passes on engine-less runners (the darwin CI host has none).
	wsDir := wsRoot + "/.ws"
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}
	stub := testenv.StubRuntime(t, "")
	cfg := "version = \"1\"\n\n[defaults]\nruntime = \"" + stub + "\"\n"
	if err := os.WriteFile(wsDir+"/config.toml", []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := newDoctorCommand(wsRoot)
	_ = cmd.Flags().Set("json", "true")
	out := captureStdout(t, func() {
		if err := cmd.Execute(); err != nil {
			t.Fatalf("doctor: %v", err)
		}
	})
	var checks []map[string]any
	if err := json.Unmarshal([]byte(out), &checks); err != nil {
		t.Fatalf("json output: %v (%q)", err, out)
	}
	if len(checks) < 4 {
		t.Fatalf("expected at least 4 checks, got %d", len(checks))
	}
	for _, c := range checks {
		if c["status"] == "fail" {
			t.Errorf("unexpected FAIL in %v", c)
		}
	}
}

func TestDoctorFailsOnBrokenConfig(t *testing.T) {
	wsRoot := t.TempDir()
	wsDir := wsRoot + "/.ws"
	if err := mkdirAll(wsDir); err != nil {
		t.Fatal(err)
	}
	if err := osWriteFile(wsDir+"/config.toml", []byte("version = \"9\"\n")); err != nil {
		t.Fatal(err)
	}
	cmd := newDoctorCommand(wsRoot)
	_ = cmd.Flags().Set("json", "true")
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "failure") {
		t.Fatalf("broken config must fail doctor, got %v", err)
	}
}
