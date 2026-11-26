package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
	"ws/internal/config"
)

// CurrentDir returns the working directory, the workspace root for every
// ws command.
func CurrentDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return cwd
}

func ensureLogDir(wsRoot string) string {
	wsDir := filepath.Join(wsRoot, ".ws")
	_ = os.MkdirAll(wsDir, 0755)
	config.EnsureGitignore(wsDir)
	logDir := filepath.Join(wsDir, "logs")
	_ = os.MkdirAll(logDir, 0755)
	return logDir
}

// HandleCrash recovers from an unhandled panic, restores terminal state, and writes a crash dump.
func HandleCrash(panicVal any) {
	// Restore terminal escape sequences: show cursor, leave alt-screen, reset attributes
	_, _ = os.Stdout.WriteString("\033[?25h\033[?1049l\033[0m\r\n")

	stack := debug.Stack()
	wsRoot := CurrentDir()
	logPath := writeCrashLog(wsRoot, panicVal, stack)

	fmt.Fprintf(os.Stderr, "\n\033[1;31m[ws] A critical unexpected error occurred.\033[0m\n")
	if logPath != "" {
		fmt.Fprintf(os.Stderr, "\033[1;33m[ws] Full crash diagnostics recorded to: %s\033[0m\n", logPath)
	}
	fmt.Fprintf(os.Stderr, "[ws] Your workspace files and persistent home volumes are intact.\n")
	fmt.Fprintf(os.Stderr, "[ws] Run 'ws logs --last-error' or 'ws run' to inspect and re-attach.\n\n")
	os.Exit(1)
}

func writeCrashLog(wsRoot string, panicVal any, stack []byte) string {
	logDir := ensureLogDir(wsRoot)
	ts := time.Now().UTC().Format("2006-01-02T15-04-05")
	fileName := fmt.Sprintf("crash-%s.log", ts)
	filePath := filepath.Join(logDir, fileName)
	lastErrorPath := filepath.Join(logDir, "last_error.log")

	var sb strings.Builder
	sb.WriteString("=== WS CRASH REPORT ===\n")
	sb.WriteString(fmt.Sprintf("Timestamp:    %s\n", time.Now().UTC().Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("Go Version:   %s\n", runtime.Version()))
	sb.WriteString(fmt.Sprintf("Platform:     %s/%s\n", runtime.GOOS, runtime.GOARCH))
	sb.WriteString(fmt.Sprintf("Arguments:    %s\n", strings.Join(os.Args, " ")))
	sb.WriteString(fmt.Sprintf("Workspace:    %s\n", wsRoot))
	sb.WriteString(fmt.Sprintf("Panic Reason: %v\n\n", panicVal))
	sb.WriteString("=== STACK TRACE ===\n")
	sb.Write(stack)
	sb.WriteString("\n=== END REPORT ===\n")

	content := sb.String()
	_ = os.WriteFile(filePath, []byte(content), 0644)
	_ = os.WriteFile(lastErrorPath, []byte(content), 0644)

	return filePath
}

// LogError logs an operational error to .ws/logs/last_error.log and timestamped log.
func LogError(wsRoot, context string, err error, extra ...string) string {
	if err == nil {
		return ""
	}
	logDir := ensureLogDir(wsRoot)
	ts := time.Now().UTC().Format("2006-01-02T15-04-05")
	filePath := filepath.Join(logDir, fmt.Sprintf("error-%s.log", ts))
	lastErrorPath := filepath.Join(logDir, "last_error.log")

	var sb strings.Builder
	sb.WriteString("=== WS ERROR LOG ===\n")
	sb.WriteString(fmt.Sprintf("Timestamp: %s\n", time.Now().UTC().Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("Context:   %s\n", context))
	sb.WriteString(fmt.Sprintf("Error:     %v\n", err))
	sb.WriteString(fmt.Sprintf("Arguments: %s\n", strings.Join(os.Args, " ")))
	sb.WriteString(fmt.Sprintf("Platform:  %s/%s\n", runtime.GOOS, runtime.GOARCH))
	if len(extra) > 0 {
		sb.WriteString("\n--- Diagnostic Details ---\n")
		for _, e := range extra {
			sb.WriteString(e)
			sb.WriteString("\n")
		}
	}
	sb.WriteString("=== END LOG ===\n")

	content := sb.String()
	_ = os.WriteFile(filePath, []byte(content), 0644)
	_ = os.WriteFile(lastErrorPath, []byte(content), 0644)
	Error(wsRoot, "cli", "%s: %v (details: %s)", context, err, filepath.Base(filePath))

	return lastErrorPath
}

// GetLastError returns the contents of the most recent error or crash log.
func GetLastError(wsRoot string) (string, error) {
	lastPath := filepath.Join(wsRoot, ".ws", "logs", "last_error.log")
	data, err := os.ReadFile(lastPath)
	if err != nil {
		return "", fmt.Errorf("no recent error log found at %s", lastPath)
	}
	return string(data), nil
}
