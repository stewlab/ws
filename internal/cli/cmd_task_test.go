package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskCommand_ListAndRun(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	// 1. When no tasks registered
	cmd := newTaskCommand(wsDir)
	out, err := executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws task list failed: %v", err)
	}
	if !strings.Contains(out, "No tasks registered") {
		t.Errorf("expected 'No tasks registered', got:\n%s", out)
	}

	// 2. Configure a TOML task and a Lua task
	configToml := `
version = "1"
default_profile = "default"

[tasks.echo-test]
description = "Echoes a greeting"
command = ["echo", "hello-from-task"]
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	wsLua := `
ws.task("lua-test", {
	description = "A custom Lua task",
	run = function(ctx)
		print("hello-from-lua-task")
	end,
})
`
	if err := os.WriteFile(filepath.Join(dotWS, "ws.lua"), []byte(wsLua), 0644); err != nil {
		t.Fatal(err)
	}

	// Test ws task list
	cmd = newTaskCommand(wsDir)
	out, err = executeCommand(cmd, "list")
	if err != nil {
		t.Fatalf("ws task list with tasks failed: %v", err)
	}
	if !strings.Contains(out, "echo-test") || !strings.Contains(out, "Echoes a greeting") {
		t.Errorf("expected echo-test in task list, got:\n%s", out)
	}
	if !strings.Contains(out, "lua-test") || !strings.Contains(out, "A custom Lua task") {
		t.Errorf("expected lua-test in task list, got:\n%s", out)
	}

	// Test ws task echo-test
	cmd = newTaskCommand(wsDir)
	out, err = executeCommand(cmd, "echo-test")
	if err != nil {
		t.Fatalf("ws task echo-test failed: %v", err)
	}
	if !strings.Contains(out, "hello-from-task") {
		t.Errorf("expected 'hello-from-task' in output, got:\n%s", out)
	}

	// Test ws task lua-test
	cmd = newTaskCommand(wsDir)
	out, err = executeCommand(cmd, "lua-test")
	if err != nil {
		t.Fatalf("ws task lua-test failed: %v", err)
	}
	if !strings.Contains(out, "hello-from-lua-task") {
		t.Errorf("expected 'hello-from-lua-task' in output, got:\n%s", out)
	}

	// Test unknown task
	cmd = newTaskCommand(wsDir)
	_, err = executeCommand(cmd, "non-existent-task-xyz")
	if err == nil {
		t.Errorf("expected error running non-existent task, got nil")
	}
}
