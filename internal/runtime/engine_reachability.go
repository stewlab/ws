package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"ws/internal/ui"
)

// EnsureEngineReachable turns "engine VM/daemon is down" from a confusing
// mid-run dial error into an explicit, handled step. After a reboot the
// podman machine is stopped: without this gate, image inspect failed
// (engine down), ws misread that as "image missing" and started a build
// that died with a raw "dial tcp: connection refused" (user-reported,
// 2026-11-17).
//
// The policy comes from the runtime module's [connection] reachability
// field — engine names never appear here (see the runtimemod name gate):
//
//   - "machine": a managed VM — inspect its state, and START it when it is
//     not running, streaming progress. A container manager should survive a
//     reboot without a manual `<bin> machine start`.
//   - "daemon": a long-lived daemon — probe it; on failure name the fix
//     (start the daemon/desktop app). ws does not launch GUI apps on the
//     user's behalf.
//   - anything else: no special handling; the engine's own errors speak.
func EnsureEngineReachable(h *HostInfo) error {
	if h.Def == nil {
		return nil
	}
	switch h.Def.Connection.Reachability {
	case "machine":
		state, err := machineState(h.RuntimeBin)
		if err != nil {
			return nil // no machine / probe inconclusive: let later steps report
		}
		if state == "running" {
			return nil
		}
		fmt.Println(ui.Hint.Render(fmt.Sprintf("[ws] engine machine is %s — starting it (one-time, takes a few seconds)...", state)))
		start := exec.Command(h.RuntimeBin, "machine", "start")
		start.Stdout = os.Stdout
		start.Stderr = os.Stderr
		start.Stdin = os.Stdin
		if err := start.Run(); err != nil {
			return fmt.Errorf("starting the engine machine failed: %w (run '<runtime> machine start' manually for details)", err)
		}
		state, _ = machineState(h.RuntimeBin)
		if state != "running" {
			return fmt.Errorf("engine machine did not reach running state (state: %s) — check '<runtime> machine inspect'", state)
		}
		return nil
	case "daemon":
		if err := exec.Command(h.RuntimeBin, "info", "--format", "{{.ServerVersion}}").Run(); err != nil {
			return fmt.Errorf("the %s daemon is not reachable — start it (e.g. Docker Desktop), then re-run", h.RuntimeName)
		}
	}
	return nil
}

// machineState returns the managed machine's state ("running", "stopped",
// ...) or an error when there is no machine to inspect.
func machineState(runtimeBin string) (string, error) {
	out, err := exec.Command(runtimeBin, "machine", "inspect", "--format", "{{.State}}").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
