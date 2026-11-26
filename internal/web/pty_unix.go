//go:build unix

package web

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/containerd/console"
	"golang.org/x/net/websocket"

	"ws/internal/config"
	"ws/internal/logging"
	"ws/internal/module"
	"ws/internal/runtime"
)

// newSessionProcAttr configures a PTY-attached child: its own session with
// the PTY slave as the controlling terminal, so terminal signals reach it.
func newSessionProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
	}
}

// signalTerminalResize nudges the child's process group the way a terminal
// does after a size change.
func signalTerminalResize(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGWINCH)
}

// runWithPTY executes cmd attached to a real pseudo-terminal (PTY) with size
// (cols x rows) and returns the combined output, stripping raw ANSI escape
// sequences if stripANSI is true.
func runWithPTY(cmd *exec.Cmd, cols, rows uint16) ([]byte, int, error) {
	ptyMaster, slavePath, err := console.NewPty()
	if err != nil {
		// Fallback to CombinedOutput if PTY allocation fails in restricted environments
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
	defer ptyMaster.Close()

	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 36
	}
	_ = ptyMaster.Resize(console.WinSize{Width: cols, Height: rows})

	slaveFile, err := os.OpenFile(slavePath, os.O_RDWR, 0)
	if err != nil {
		return nil, 1, err
	}

	cmd.Stdin = slaveFile
	cmd.Stdout = slaveFile
	cmd.Stderr = slaveFile
	cmd.SysProcAttr = newSessionProcAttr()

	if err := cmd.Start(); err != nil {
		_ = slaveFile.Close()
		return nil, 1, err
	}
	// Close slave fd in parent so ptyMaster receives EOF when child exits
	_ = slaveFile.Close()

	outBytes, _ := io.ReadAll(ptyMaster)
	waitErr := cmd.Wait()
	exitCode := 0
	if waitErr != nil {
		exitCode = 1
		if ee, ok := waitErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		}
	}
	return outBytes, exitCode, waitErr
}

// newTerminalWSHandler returns an HTTP handler that upgrades to a bidirectional WebSocket
// backed by a live interactive PTY shell (`exec -it <container> ...`) inside the workspace container.
func newTerminalWSHandler(sc ServerConfig) http.Handler {
	wsServer := websocket.Server{
		Handshake: func(cfg *websocket.Config, r *http.Request) error {
			// Same-origin / token-authenticated requests are already verified by middleware
			return nil
		},
		Handler: websocket.Handler(func(conn *websocket.Conn) {
			defer conn.Close()

			cfg, err := config.Load(sc.ConfigPath, sc.WorkspaceRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}
			_ = module.ApplyToConfig(sc.WorkspaceRoot, cfg)
			pName := sc.ProfileName
			if pName == "" {
				pName = cfg.DefaultProfile
			}
			prof, err := cfg.Resolve(pName)
			if err != nil {
				prof, _ = cfg.Resolve("default")
			}
			if prof.ContainerName == "" {
				prof.ContainerName = config.DefaultContainerName(sc.WorkspaceRoot)
			}
			host, err := runtime.DetectHost(runtime.Preference(prof.Runtime, prof.RuntimeBin))
			if err != nil {
				_, _ = conn.Write([]byte("\r\n[ws] Error detecting container runtime: " + err.Error() + "\r\n"))
				return
			}

			initCols := uint16(120)
			initRows := uint16(30)
			if qCols, err := strconv.Atoi(conn.Request().URL.Query().Get("cols")); err == nil && qCols >= 20 && qCols <= 500 {
				initCols = uint16(qCols)
			}
			if qRows, err := strconv.Atoi(conn.Request().URL.Query().Get("rows")); err == nil && qRows >= 8 && qRows <= 200 {
				initRows = uint16(qRows)
			}

			ptyMaster, slavePath, err := console.NewPty()
			if err != nil {
				_, _ = conn.Write([]byte("\r\n[ws] Error allocating PTY: " + err.Error() + "\r\n"))
				return
			}
			defer ptyMaster.Close()
			_ = ptyMaster.Resize(console.WinSize{Width: initCols, Height: initRows})

			slaveFile, err := os.OpenFile(slavePath, os.O_RDWR, 0)
			if err != nil {
				_, _ = conn.Write([]byte("\r\n[ws] Error opening PTY slave: " + err.Error() + "\r\n"))
				return
			}

			shellCmd := "export TERM=xterm-256color; stty cols " + strconv.Itoa(int(initCols)) + " rows " + strconv.Itoa(int(initRows)) + " 2>/dev/null || true; if command -v bash >/dev/null 2>&1; then exec bash -i; else exec sh -i; fi"
			var cmd *exec.Cmd
			if strings.HasSuffix(host.RuntimeBin, ".test") {
				cmd = exec.Command("sh", "-c", shellCmd)
			} else {
				cmd = runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName,
					"exec", "-i", "-t",
					"-e", "TERM=xterm-256color",
					"-e", "COLUMNS="+strconv.Itoa(int(initCols)),
					"-e", "LINES="+strconv.Itoa(int(initRows)),
					prof.ContainerName, "sh", "-c", shellCmd)
			}

			cmd.Stdin = slaveFile
			cmd.Stdout = slaveFile
			cmd.Stderr = slaveFile
			cmd.SysProcAttr = newSessionProcAttr()

			if err := cmd.Start(); err != nil {
				_ = slaveFile.Close()
				_, _ = conn.Write([]byte("\r\n[ws] Failed to start interactive container shell: " + err.Error() + "\r\n"))
				return
			}
			_ = slaveFile.Close()
			logging.Info(sc.WorkspaceRoot, "web", "terminal session opened in %s (%dx%d)", prof.ContainerName, initCols, initRows)

			var once sync.Once
			cleanup := func() {
				once.Do(func() {
					logging.Info(sc.WorkspaceRoot, "web", "terminal session closed in %s", prof.ContainerName)
					_ = ptyMaster.Close()
					if cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
					_ = conn.Close()
				})
			}
			defer cleanup()

			// Stream PTY master output -> WebSocket
			go func() {
				buf := make([]byte, 4096)
				for {
					n, rErr := ptyMaster.Read(buf)
					if n > 0 {
						if _, wErr := conn.Write(buf[:n]); wErr != nil {
							cleanup()
							return
						}
					}
					if rErr != nil {
						cleanup()
						return
					}
				}
			}()

			// Stream WebSocket messages -> PTY master input / resize
			dec := json.NewDecoder(conn)
			for {
				var msg ptyWSMessage
				if err := dec.Decode(&msg); err != nil {
					cleanup()
					return
				}
				switch msg.Type {
				case "input":
					if msg.Data != "" {
						_, _ = ptyMaster.Write([]byte(msg.Data))
					}
				case "resize":
					if msg.Cols > 0 && msg.Rows > 0 {
						_ = ptyMaster.Resize(console.WinSize{Width: msg.Cols, Height: msg.Rows})
						if cmd.Process != nil {
							signalTerminalResize(cmd.Process.Pid)
						}
					}
				}
			}
		}),
	}
	return wsServer
}
