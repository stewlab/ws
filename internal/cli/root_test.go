package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/runtime"
)

func TestFindWorkspaceRootIsCurrentDirectory(t *testing.T) {
	parent := t.TempDir()
	for _, marker := range []string{".ws", ".git"} {
		if err := os.Mkdir(filepath.Join(parent, marker), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	child := filepath.Join(parent, "project")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKSPACE", parent)
	t.Chdir(child)

	got := findWorkspaceRoot()
	want, err := filepath.EvalSymlinks(child)
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(got); err != nil || resolved != want {
		t.Fatalf("findWorkspaceRoot() = %q, want current directory %q", got, want)
	}
}

// TestGuiDisplayHints locks the hint contract: a GUI mode the host cannot
// display is named as a config problem (gui_mode + the headless fix) before
// the runtime fails with its own internal error — "no compositor socket" on
// Wayland hosts, "cannot open display" under XQuartz. hintGOOS is overridden
// per case so the whole platform matrix runs on any development OS.
func TestGuiDisplayHints(t *testing.T) {
	t.Setenv("DISPLAY", "")
	oldGOOS := hintGOOS
	t.Cleanup(func() { hintGOOS = oldGOOS })

	mkHost := func(mutate func(*runtime.HostInfo)) *runtime.HostInfo {
		h := &runtime.HostInfo{}
		if mutate != nil {
			mutate(h)
		}
		return h
	}

	for _, tc := range []struct {
		name     string
		goos     string
		mode     string
		host     *runtime.HostInfo
		wantHint bool
		// infoOnly marks actionability reminders (xhost grants are volatile,
		// TCP-only X servers) that work but may still fail downstream; they
		// are exempt from the gui_mode+headless-fix invariant.
		infoOnly bool
		wantSub  []string
	}{
		// Wayland modes: Linux hosts hint headless; macOS is pointed at x11.
		{"labwc-linux-nowayland", "linux", "labwc", mkHost(nil), true, false, nil},
		{"sway-linux-wayland", "linux", "sway", mkHost(func(h *runtime.HostInfo) { h.HasWayland = true }), false, false, nil},
		{"direct-darwin-nowayland", "darwin", "direct", mkHost(nil), true, false, []string{"--gui x11"}},
		{"cage-darwin-nowayland", "darwin", "cage", mkHost(nil), true, false, []string{"--gui x11"}},
		// x11 on macOS: install → dormant (fresh install, logout pending) → running.
		{"x11-darwin-uninstalled", "darwin", "x11", mkHost(nil), true, false, []string{"brew install --cask xquartz"}},
		{"x11-darwin-dormant", "darwin", "x11", mkHost(func(h *runtime.HostInfo) { h.X11Installed = true }), true, false, []string{"logout/login", "xhost + 127.0.0.1"}},
		{"x11-darwin-running", "darwin", "x11", mkHost(func(h *runtime.HostInfo) { h.X11Installed = true; h.HasX11Display = true }), true, true, []string{"xhost + 127.0.0.1"}},
		// x11 on Linux: socket → silent; TCP-only server → xhost note; nothing → hint.
		{"x11-linux-socket", "linux", "x11", mkHost(func(h *runtime.HostInfo) { h.HasX11Socket = true }), false, false, nil},
		{"x11-linux-tcp-only", "linux", "x11", mkHost(func(h *runtime.HostInfo) { h.HasX11Display = true }), true, true, []string{"xhost +SI:localuser"}},
		{"x11-linux-nothing", "linux", "x11", mkHost(nil), true, false, nil},
		// Windows: every GUI mode is refused; none stays silent everywhere.
		{"labwc-windows", "windows", "labwc", mkHost(nil), true, false, []string{"not supported on Windows"}},
		{"none-darwin", "darwin", "none", mkHost(nil), false, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hintGOOS = tc.goos
			hints := guiDisplayHints(tc.mode, tc.host)
			if tc.wantHint && len(hints) == 0 {
				t.Fatalf("expected a hint, got none")
			}
			if !tc.wantHint && len(hints) != 0 {
				t.Fatalf("unexpected hint %v", hints)
			}
			joined := strings.Join(hints, " ")
			for _, sub := range tc.wantSub {
				if !strings.Contains(joined, sub) {
					t.Errorf("hint must contain %q, got %v", sub, hints)
				}
			}
			if tc.wantHint && !tc.infoOnly {
				if !strings.Contains(joined, "gui_mode") || !strings.Contains(joined, "none") {
					t.Errorf("hint must name gui_mode and the headless fix, got %v", hints)
				}
			}
		})
	}
}

func makeSubprocessExitError(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	if err == nil {
		t.Fatalf("expected subprocess exit %d to return error", code)
	}
	return err
}

func assertLastErrorLogExists(t *testing.T, wsRoot string, want bool) {
	t.Helper()
	logPath := filepath.Join(wsRoot, ".ws", "logs", "last_error.log")
	_, err := os.Stat(logPath)
	if want && err != nil {
		t.Fatalf("expected %s to exist, got err: %v", logPath, err)
	}
	if !want && !os.IsNotExist(err) {
		t.Fatalf("expected no %s to be written, got err: %v", logPath, err)
	}
}

func TestHandleSessionExit(t *testing.T) {
	sessionCmd := []string{"/usr/bin/fish", "-l"}

	t.Run("nil error returns nil cleanly", func(t *testing.T) {
		wsRoot := t.TempDir()
		if err := handleSessionExit(wsRoot, "test-c", sessionCmd, nil, true, nil); err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		assertLastErrorLogExists(t, wsRoot, false)
	})

	for _, code := range []int{1, 127, 130, 134} {
		t.Run(fmt.Sprintf("interactive tty exit %d is clean", code), func(t *testing.T) {
			wsRoot := t.TempDir()
			err := handleSessionExit(wsRoot, "test-c", sessionCmd, nil, true, makeSubprocessExitError(t, code))
			if err != nil {
				t.Fatalf("expected nil for interactive shell exit %d, got %v", code, err)
			}
			assertLastErrorLogExists(t, wsRoot, false)
		})
	}

	t.Run("interactive tty exit 125 is attach error", func(t *testing.T) {
		wsRoot := t.TempDir()
		err := handleSessionExit(wsRoot, "test-c", sessionCmd, nil, true, makeSubprocessExitError(t, 125))
		if err == nil || !strings.Contains(err.Error(), "attaching to container") {
			t.Fatalf("expected attach error, got %v", err)
		}
		if got := spodExitCode(err); got != 125 {
			t.Fatalf("spodExitCode = %d, want 125", got)
		}
		assertLastErrorLogExists(t, wsRoot, true)
	})

	t.Run("non-ExitError is attach error", func(t *testing.T) {
		wsRoot := t.TempDir()
		err := handleSessionExit(wsRoot, "test-c", sessionCmd, nil, true, errors.New("binary not executable"))
		if err == nil || !strings.Contains(err.Error(), "attaching to container") {
			t.Fatalf("expected attach error, got %v", err)
		}
		assertLastErrorLogExists(t, wsRoot, true)
	})

	for _, tty := range []bool{true, false} {
		t.Run(fmt.Sprintf("custom command exit 7 tty=%v is silent exit 7", tty), func(t *testing.T) {
			wsRoot := t.TempDir()
			custom := []string{"sh", "-c", "exit 7"}
			err := handleSessionExit(wsRoot, "test-c", custom, custom, tty, makeSubprocessExitError(t, 7))
			var stErr *exitStatusError
			if !errors.As(err, &stErr) || !stErr.silent {
				t.Fatalf("expected silent exitStatusError, got %#v", err)
			}
			if got := spodExitCode(err); got != 7 {
				t.Fatalf("spodExitCode = %d, want 7", got)
			}
			assertLastErrorLogExists(t, wsRoot, false)
		})
	}

	t.Run("non-tty session exit 134 is silent exit 134", func(t *testing.T) {
		wsRoot := t.TempDir()
		err := handleSessionExit(wsRoot, "test-c", sessionCmd, nil, false, makeSubprocessExitError(t, 134))
		var stErr *exitStatusError
		if !errors.As(err, &stErr) || !stErr.silent {
			t.Fatalf("expected silent exitStatusError, got %#v", err)
		}
		if got := spodExitCode(err); got != 134 {
			t.Fatalf("spodExitCode = %d, want 134", got)
		}
		assertLastErrorLogExists(t, wsRoot, false)
	})

	t.Run("custom command exit 127 prints install hint", func(t *testing.T) {
		wsRoot := t.TempDir()
		custom := []string{"missing-tool"}
		err := handleSessionExit(wsRoot, "test-c", custom, custom, true, makeSubprocessExitError(t, 127))
		var stErr *exitStatusError
		if !errors.As(err, &stErr) || stErr.silent {
			t.Fatalf("expected non-silent exitStatusError, got %#v", err)
		}
		if !strings.Contains(err.Error(), "not installed in this container") {
			t.Fatalf("expected install hint error, got %q", err.Error())
		}
		if got := spodExitCode(err); got != 127 {
			t.Fatalf("spodExitCode = %d, want 127", got)
		}
		assertLastErrorLogExists(t, wsRoot, false)
	})

	t.Run("custom command exit 125 is attach error", func(t *testing.T) {
		wsRoot := t.TempDir()
		custom := []string{"echo", "hi"}
		err := handleSessionExit(wsRoot, "test-c", custom, custom, true, makeSubprocessExitError(t, 125))
		if err == nil || !strings.Contains(err.Error(), "attaching to container") {
			t.Fatalf("expected attach error, got %v", err)
		}
		if got := spodExitCode(err); got != 125 {
			t.Fatalf("spodExitCode = %d, want 125", got)
		}
		assertLastErrorLogExists(t, wsRoot, true)
	})
}
