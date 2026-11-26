package services

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestStateEnabledSet_Aliases(t *testing.T) {
	// Empty state
	set, hasSelection := StateEnabledSet(map[string]any{})
	if hasSelection || set != nil {
		t.Errorf("expected false, nil for empty state, got %v, %v", hasSelection, set)
	}

	// State with non-array services
	set, hasSelection = StateEnabledSet(map[string]any{"services": "invalid"})
	if hasSelection || set != nil {
		t.Errorf("expected false, nil for invalid services type, got %v, %v", hasSelection, set)
	}

	// State with aliases
	state := map[string]any{
		"services": []any{"borg", "forgejo"},
	}
	set, hasSelection = StateEnabledSet(state)
	if !hasSelection {
		t.Fatalf("expected hasSelection = true")
	}
	if !set["borg"] || !set["borg-sshd"] {
		t.Errorf("expected both 'borg' and 'borg-sshd' to be enabled, got %v", set)
	}
	if !set["forgejo"] || !set["forgejo-runner"] {
		t.Errorf("expected both 'forgejo' and 'forgejo-runner' to be enabled, got %v", set)
	}
	if set["ollama"] {
		t.Errorf("ollama should not be enabled")
	}
}

func TestIsHostPortBound_LiveSocket(t *testing.T) {
	// 1. Empty port should return false
	if IsHostPortBound("") {
		t.Errorf("empty port should not be considered bound")
	}

	// 2. Bind a real dynamic port on 127.0.0.1
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to open test listener: %v", err)
	}
	defer ln.Close()

	addr := ln.Addr().(*net.TCPAddr)
	portStr := fmt.Sprintf("%d", addr.Port)

	// Port is currently open and listening -> IsHostPortBound must return true
	if !IsHostPortBound(portStr) {
		t.Errorf("expected IsHostPortBound to be true for listening port %s", portStr)
	}

	// Test with leading colon (":port")
	if !IsHostPortBound(":" + portStr) {
		t.Errorf("expected IsHostPortBound to be true for listening port :%s", portStr)
	}

	// 3. Close the listener
	_ = ln.Close()

	// Port is now free -> IsHostPortBound must return false
	if IsHostPortBound(portStr) {
		t.Errorf("expected IsHostPortBound to be false after closing listener on port %s", portStr)
	}
}

func TestResolveWorkspaceServices_StateOverrides(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[services.forgejo]
command = ["forgejo", "web", "--port", "3000"]
port = "3000"
description = "Forgejo Git server"
auto_start = true

[services.sccache]
command = ["sccache", "--start-server"]
port = "4226"
env = { SCCACHE_SERVER_PORT = "{{port}}", BIND = "{{bind_addr}}" }
description = "sccache compilation cache"
auto_start = true

[services.borg-sshd]
command = ["sshd", "-D", "-p", "2222"]
port = "2222"
description = "Borg SSH server"
auto_start = true
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	// Write state.json with dynamic port overrides
	stateJSON := `{
		"forgejo_port": "3099",
		"borg_port": "2299",
		"service_sccache_port": "4299"
	}`
	if err := os.WriteFile(filepath.Join(dotWS, "state.json"), []byte(stateJSON), 0644); err != nil {
		t.Fatal(err)
	}

	svcs, err := ResolveWorkspaceServices(wsDir, "default", "")
	if err != nil {
		t.Fatalf("unexpected error resolving services: %v", err)
	}

	byName := make(map[string]ResolvedService)
	for _, s := range svcs {
		byName[s.Name] = s
	}

	// Verify forgejo port override
	forgejo, ok := byName["forgejo"]
	if !ok {
		t.Fatalf("missing forgejo service")
	}
	if forgejo.Port != "3099" {
		t.Errorf("expected forgejo port 3099, got %s", forgejo.Port)
	}
	if len(forgejo.Command) < 4 || forgejo.Command[3] != "3099" {
		t.Errorf("expected command flag --port 3099, got %v", forgejo.Command)
	}

	// Verify borg-sshd port override
	borg, ok := byName["borg-sshd"]
	if !ok {
		t.Fatalf("missing borg-sshd service")
	}
	if borg.Port != "2299" {
		t.Errorf("expected borg port 2299, got %s", borg.Port)
	}
	if len(borg.Command) < 4 || borg.Command[3] != "2299" {
		t.Errorf("expected command flag -p 2299, got %v", borg.Command)
	}

	// Verify sccache port override and env
	sccache, ok := byName["sccache"]
	if !ok {
		t.Fatalf("missing sccache service")
	}
	if sccache.Port != "4299" {
		t.Errorf("expected sccache port 4299, got %s", sccache.Port)
	}
	if sccache.Env["SCCACHE_SERVER_PORT"] != "4299" {
		t.Errorf("expected SCCACHE_SERVER_PORT=4299, got %s", sccache.Env["SCCACHE_SERVER_PORT"])
	}
}

func TestResolveWorkspaceServices_SubServiceDoesNotInheritModulePort(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[services.forgejo]
command = ["forgejo", "web", "--port", "3000"]
port = "3000"

[services.forgejo-runner]
command = ["forgejo-runner", "daemon"]
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotWS, "state.json"), []byte(`{"forgejo_port": "3084"}`), 0644); err != nil {
		t.Fatal(err)
	}

	svcs, err := ResolveWorkspaceServices(wsDir, "default", "")
	if err != nil {
		t.Fatalf("unexpected error resolving services: %v", err)
	}
	byName := make(map[string]ResolvedService)
	for _, s := range svcs {
		byName[s.Name] = s
	}
	if got := byName["forgejo"].Port; got != "3084" {
		t.Errorf("expected forgejo port 3084, got %q", got)
	}
	if got := byName["forgejo-runner"].Port; got != "" {
		t.Errorf("expected forgejo-runner to have no port, got %q", got)
	}
}

func TestResolveWorkspaceServices_LuaOverlay(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[services.my-service]
command = ["echo", "toml"]
port = "8080"
description = "TOML defined service"
auto_start = true
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	luaScript := `
ws.service("lua-service", {
  description = "Lua defined service",
  command = { "echo", "lua" },
  port = "9090",
})
`
	if err := os.WriteFile(filepath.Join(dotWS, "ws.lua"), []byte(luaScript), 0644); err != nil {
		t.Fatal(err)
	}

	svcs, err := ResolveWorkspaceServices(wsDir, "default", "")
	if err != nil {
		t.Fatalf("unexpected error resolving services: %v", err)
	}

	byName := make(map[string]ResolvedService)
	for _, s := range svcs {
		byName[s.Name] = s
	}

	if _, ok := byName["my-service"]; !ok {
		t.Errorf("expected my-service from TOML")
	}
	if luaSvc, ok := byName["lua-service"]; !ok {
		t.Errorf("expected lua-service from ws.lua")
	} else if luaSvc.Description != "Lua defined service" {
		t.Errorf("expected description 'Lua defined service', got %q", luaSvc.Description)
	}
}

func TestResolvedService_CalcAccessURL(t *testing.T) {
	cases := []struct {
		svc  ResolvedService
		want string
	}{
		{
			svc:  ResolvedService{Name: "web-app", Port: "3084", Exposure: "localhost"},
			want: "http://127.0.0.1:3084/",
		},
		{
			svc:  ResolvedService{Name: "web-app", Port: ":3084", Exposure: "localhost"},
			want: "http://127.0.0.1:3084/",
		},
		{
			svc:  ResolvedService{Name: "custom-api", Port: "5084", Exposure: "lan", AccessURL: "http://{{bind_addr}}:{{port}}/v2/"},
			want: "http://0.0.0.0:5084/v2/",
		},
		{
			svc:  ResolvedService{Name: "ssh-service", Port: "2284", Protocol: "ssh", Exposure: "localhost"},
			want: "ssh://127.0.0.1:2284",
		},
		{
			svc:  ResolvedService{Name: "tcp-service", Port: "4284", Protocol: "tcp", Exposure: "localhost"},
			want: "tcp://127.0.0.1:4284",
		},
		{
			svc:  ResolvedService{Name: "worker-daemon", Port: ""},
			want: "",
		},
	}

	for _, tc := range cases {
		got := tc.svc.CalcAccessURL()
		if got != tc.want {
			t.Errorf("CalcAccessURL(%s) = %q, want %q", tc.svc.Name, got, tc.want)
		}
	}
}

func TestCleanDescription(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"Forgejo Git server (:3084)", "Forgejo Git server"},
		{"SSH server for Borg backup repositories (:2284)", "SSH server for Borg backup repositories"},
		{"Ollama LLM server (:{{port}})", "Ollama LLM server"},
		{"Project website & documentation server (port: 8084)", "Project website & documentation server"},
		{"Forgejo Actions CI runner daemon", "Forgejo Actions CI runner daemon"},
		{"Plain description", "Plain description"},
		{"", ""},
	}

	for _, tc := range cases {
		got := CleanDescription(tc.input)
		if got != tc.want {
			t.Errorf("CleanDescription(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestCheckServiceHealth_OfflineAndProcessProbes(t *testing.T) {
	httpSvc := ResolvedService{
		Name:     "forgejo",
		Port:     "39998",
		Exposure: "localhost",
		Enabled:  true,
		Command:  []string{"forgejo", "web"},
	}
	res := CheckServiceHealth(nil, "", httpSvc)
	if res.Healthy {
		t.Errorf("expected offline forgejo on unused port 39998 to be unhealthy")
	}
	if res.ProbeType != "http" {
		t.Errorf("expected probe_type 'http', got %q", res.ProbeType)
	}

	sshSvc := ResolvedService{
		Name:     "custom-ssh",
		Port:     "39997",
		Protocol: "ssh",
		Exposure: "localhost",
		Enabled:  true,
		Command:  []string{"sshd", "-D"},
	}
	sshRes := CheckServiceHealth(nil, "", sshSvc)
	if sshRes.Healthy {
		t.Errorf("expected offline custom-ssh on unused port 39997 to be unhealthy")
	}
	if sshRes.ProbeType != "ssh" {
		t.Errorf("expected probe_type 'ssh', got %q", sshRes.ProbeType)
	}

	daemonSvc := ResolvedService{
		Name:    "forgejo-runner",
		Port:    "",
		Enabled: false,
		Command: []string{"forgejo-runner", "daemon"},
	}
	daemonRes := CheckServiceHealth(nil, "", daemonSvc)
	if daemonRes.ProbeType != "process" || daemonRes.Detail != "disabled" {
		t.Errorf("expected disabled process check result, got %+v", daemonRes)
	}
}
