//go:build !unix

package web

import (
	"net/http"
	"os/exec"
)

// runWithPTY falls back to CombinedOutput where there is no PTY support:
// the same path the unix implementation takes when PTY allocation fails in
// restricted environments. Terminal sizing does not apply.
func runWithPTY(cmd *exec.Cmd, cols, rows uint16) ([]byte, int, error) {
	out, cErr := cmd.CombinedOutput()
	code := 0
	if cErr != nil {
		code = 1
		if ee, ok := cErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return out, code, cErr
}

// newTerminalWSHandler reports honestly that live terminal sessions need a
// unix host: containerd/console has no Windows PTY to attach one to. The
// refusal happens before the WebSocket upgrade, so the client shows the
// error instead of a dead terminal.
func newTerminalWSHandler(sc ServerConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotImplemented)
		_, _ = w.Write([]byte("interactive terminal sessions require a unix host\n"))
	})
}
