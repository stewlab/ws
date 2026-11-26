package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceCommandStructure(t *testing.T) {
	cmd := newServiceCommand(t.TempDir())
	if cmd == nil {
		t.Fatal("expected non-nil service command")
	}

	expectedSubcommands := []string{"list", "start", "stop", "restart", "logs", "info", "check"}
	subMap := make(map[string]bool)
	for _, c := range cmd.Commands() {
		subMap[c.Name()] = true
	}

	for _, exp := range expectedSubcommands {
		if !subMap[exp] {
			t.Errorf("missing expected subcommand %q under ws service", exp)
		}
	}
}

func TestServiceInfoCommand(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
container_name = "test-container"

[services.forgejo]
command = ["forgejo", "web", "--port", "3084"]
port = "3084"
exposure = "localhost"
description = "Forgejo Git server (:3084)"
health_url = "http://127.0.0.1:3084/api/v1/version"
data_paths = ["/workspace/.ws/forgejo"]
auto_start = true
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newServiceCommand(wsDir)

	// Test 1: Plain info output
	var buf bytes.Buffer
	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	cmd.SetArgs([]string{"info", "forgejo"})
	err := cmd.Execute()

	_ = w.Close()
	os.Stdout = origStdout
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Fatalf("ws service info forgejo failed: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Module: forgejo") {
		t.Errorf("expected 'Module: forgejo' in output, got:\n%s", out)
	}
	if !strings.Contains(out, "http://127.0.0.1:3084/") {
		t.Errorf("expected 'http://127.0.0.1:3084/' in output, got:\n%s", out)
	}
	if !strings.Contains(out, "Forgejo Git server") {
		t.Errorf("expected description in output, got:\n%s", out)
	}
	if strings.Contains(out, "(:3084)") {
		t.Errorf("expected redundant port (:3084) to be stripped from description, got:\n%s", out)
	}

	// Test 2: JSON output
	buf.Reset()
	r, w, _ = os.Pipe()
	os.Stdout = w

	cmd = newServiceCommand(wsDir)
	cmd.SetArgs([]string{"info", "forgejo", "--json"})
	err = cmd.Execute()

	_ = w.Close()
	os.Stdout = origStdout
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Fatalf("ws service info forgejo --json failed: %v", err)
	}

	var jsonResult map[string]any
	if err := json.Unmarshal(buf.Bytes(), &jsonResult); err != nil {
		t.Fatalf("failed to parse JSON from ws service info: %v\nOutput was: %s", err, buf.String())
	}
	if jsonResult["name"] != "forgejo" {
		t.Errorf("expected name 'forgejo', got %v", jsonResult["name"])
	}
	if jsonResult["port"] != "3084" {
		t.Errorf("expected port '3084', got %v", jsonResult["port"])
	}
	if jsonResult["access_url"] != "http://127.0.0.1:3084/" {
		t.Errorf("expected access_url 'http://127.0.0.1:3084/', got %v", jsonResult["access_url"])
	}
	if jsonResult["description"] != "Forgejo Git server" {
		t.Errorf("expected description 'Forgejo Git server', got %v", jsonResult["description"])
	}

	// Test 3: ws service list format (ACCESS URL present, PORT column absent)
	buf.Reset()
	r, w, _ = os.Pipe()
	os.Stdout = w

	cmd = newServiceCommand(wsDir)
	cmd.SetArgs([]string{"list"})
	err = cmd.Execute()

	_ = w.Close()
	os.Stdout = origStdout
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Fatalf("ws service list failed: %v", err)
	}
	listOut := buf.String()
	if !strings.Contains(listOut, "ACCESS URL") {
		t.Errorf("expected 'ACCESS URL' column in list output, got:\n%s", listOut)
	}
	if strings.Contains(listOut, "  PORT  ") || strings.Contains(listOut, "PORT") {
		t.Errorf("expected PORT column to be completely removed, got:\n%s", listOut)
	}
	if !strings.Contains(listOut, "http://127.0.0.1:3084/") {
		t.Errorf("expected access URL in list output, got:\n%s", listOut)
	}
	if strings.Contains(listOut, "(:3084)") {
		t.Errorf("expected (:3084) to be stripped from list output, got:\n%s", listOut)
	}

	// Test 4: Unknown service returns error
	cmd = newServiceCommand(wsDir)
	cmd.SetArgs([]string{"info", "nonexistent"})
	err = cmd.Execute()
	if err == nil {
		t.Fatalf("expected error for nonexistent service, got nil")
	}
	if !strings.Contains(err.Error(), "not found in workspace") {
		t.Errorf("expected 'not found in workspace' error, got %v", err)
	}
}

func TestServiceCheckAndRemoteStatusCommands(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
container_name = "test-container"

[services.forgejo]
command = ["forgejo", "web", "--port", "39991"]
port = "39991"
exposure = "localhost"
description = "Forgejo Git server"
auto_start = true

[remotes.ser6]
url = "http://127.0.0.1"
forgejo_port = "39991"
ollama_port = "39992"
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Test ws service check --json
	var buf bytes.Buffer
	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	svcCmd := newServiceCommand(wsDir)
	svcCmd.SetArgs([]string{"check", "--json"})
	err := svcCmd.Execute()

	_ = w.Close()
	os.Stdout = origStdout
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Fatalf("ws service check --json failed: %v", err)
	}
	var checkRes []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &checkRes); err != nil {
		t.Fatalf("failed to parse service check JSON: %v\nOutput: %s", err, buf.String())
	}
	if len(checkRes) != 1 || checkRes[0]["name"] != "forgejo" {
		t.Errorf("expected 1 check result for forgejo, got %+v", checkRes)
	}

	// 2. Test ws remote status --json
	buf.Reset()
	r, w, _ = os.Pipe()
	os.Stdout = w

	remCmd := newRemoteCommand(wsDir)
	remCmd.SetArgs([]string{"status", "--json"})
	err = remCmd.Execute()

	_ = w.Close()
	os.Stdout = origStdout
	_, _ = io.Copy(&buf, r)

	if err != nil {
		t.Fatalf("ws remote status --json failed: %v", err)
	}
	var remRes []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &remRes); err != nil {
		t.Fatalf("failed to parse remote status JSON: %v\nOutput: %s", err, buf.String())
	}
	if len(remRes) != 1 || remRes[0]["name"] != "ser6" {
		t.Errorf("expected 1 remote status result for ser6, got %+v", remRes)
	}
}
