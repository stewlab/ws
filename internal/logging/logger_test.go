package logging

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogErrorAndGetLastError(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "ws-log-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	testErr := errors.New("simulated runtime startup failure")
	logPath := LogError(tmpDir, "TestContext", testErr, "stderr: crun cannot stat device", "device: /dev/snd/hwC0D0")
	if logPath == "" {
		t.Fatalf("expected non-empty log path")
	}

	content, err := GetLastError(tmpDir)
	if err != nil {
		t.Fatalf("unexpected error reading last error: %v", err)
	}

	if !strings.Contains(content, "simulated runtime startup failure") {
		t.Errorf("expected error message in log content, got: %s", content)
	}
	if !strings.Contains(content, "TestContext") {
		t.Errorf("expected context in log content, got: %s", content)
	}
	if !strings.Contains(content, "crun cannot stat device") {
		t.Errorf("expected extra details in log content, got: %s", content)
	}
}

func TestWriteCrashLog(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "ws-crash-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	stack := []byte("goroutine 1 [running]:\nmain.testCrash()\n\t/test/main.go:42")
	crashFile := writeCrashLog(tmpDir, "nil pointer dereference", stack)
	if crashFile == "" {
		t.Fatalf("expected valid crash log file path")
	}

	data, err := os.ReadFile(crashFile)
	if err != nil {
		t.Fatalf("failed to read written crash log: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "CRASH REPORT") {
		t.Errorf("expected CRASH REPORT header, got: %s", content)
	}
	if !strings.Contains(content, "nil pointer dereference") {
		t.Errorf("expected panic reason, got: %s", content)
	}
	if !strings.Contains(content, "main.testCrash()") {
		t.Errorf("expected stack trace in crash log, got: %s", content)
	}

	// Verify last_error.log was also updated
	lastErrorPath := filepath.Join(tmpDir, ".ws", "logs", "last_error.log")
	if _, err := os.Stat(lastErrorPath); err != nil {
		t.Errorf("expected last_error.log to be created, got: %v", err)
	}
}
