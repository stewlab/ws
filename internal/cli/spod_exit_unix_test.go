//go:build unix

package cli

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"

	spodCLI "github.com/stewlab/spod/pkg/cli"
)

func TestSpodExitCodePassesThroughChildStatus(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 42")
	err := cmd.Run()
	if err == nil {
		t.Fatal("expected child failure")
	}
	if code := spodExitCode(err); code != 42 {
		t.Fatalf("exit code: got %d, want 42", code)
	}

	cmd = exec.Command("sh", "-c", "kill -TERM $$")
	err = cmd.Run()
	if err == nil {
		t.Fatal("expected child signal failure")
	}
	if code := spodExitCode(err); code != 128+int(syscall.SIGTERM) {
		t.Fatalf("signal exit code: got %d, want %d", code, 128+int(syscall.SIGTERM))
	}

	if code := spodExitCode(errors.New("boom")); code != spodCLI.ExitCode(errors.New("boom")) {
		t.Fatalf("non-child error mapping changed: %d", code)
	}
}
