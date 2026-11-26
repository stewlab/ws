package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	wslua "ws/internal/lua"
	"ws/internal/runtime"
)

func newLuaEngine(wsRoot string) *wslua.Engine {
	return wslua.NewEngine(wsRoot, wslua.ContextCallbacks{
		Version: func() map[string]string {
			vi := collectVersionInfo()
			return map[string]string{
				"version":    vi.Version,
				"go_version": vi.GoVersion,
				"commit":     vi.Commit,
				"built":      vi.Built,
				"os":         vi.GOOS,
				"arch":       vi.GOARCH,
			}
		},
		ContainerRun: func(wsDir, profile string, cmdSlice []string, extraEnvs map[string]string, workDir string, capture bool) (int, string, string, error) {
			return execInWorkspaceContainer(wsDir, profile, cmdSlice, extraEnvs, workDir, capture)
		},
	})
}

// execInWorkspaceContainer ensures the workspace container is running (starting or creating it if needed)
// and executes cmdSlice inside it.
func execInWorkspaceContainer(wsRoot, profile string, cmdSlice []string, extraEnvs map[string]string, workDir string, capture bool) (int, string, string, error) {
	var profArgs []string
	if profile != "" {
		profArgs = []string{profile}
	}
	prof, host, err := resolveContext(wsRoot, profArgs)
	if err != nil {
		return 1, "", "", err
	}
	st, err := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
	if err != nil {
		return 1, "", "", err
	}
	if !st.Running {
		if st.Exists {
			if err := runtime.StartContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName); err != nil {
				return 1, "", "", err
			}
		} else {
			if err := executeRun(wsRoot, nil, profArgs, true); err != nil {
				return 1, "", "", err
			}
		}
	}
	var envList []string
	for k, v := range extraEnvs {
		envList = append(envList, fmt.Sprintf("%s=%s", k, v))
	}
	userSpec := fmt.Sprintf("%s:%s", host.UID, host.GID)
	if prof.HomeMode == "none" {
		userSpec = ""
	}
	targetDir := workDir
	if targetDir == "" {
		targetDir = wsRoot
	}
	tty := stdinIsTerminal() && !capture
	execArgs := runtime.BuildExecArgs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, userSpec, targetDir, tty, envList, cmdSlice)
	c := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, execArgs...)
	var outBuf, errBuf bytes.Buffer
	if capture {
		c.Stdout = &outBuf
		c.Stderr = &errBuf
	} else {
		c.Stdin = os.Stdin
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
	}
	runErr := c.Run()
	code := 0
	if runErr != nil {
		code = 1
		if c.ProcessState != nil {
			code = c.ProcessState.ExitCode()
		}
	}
	return code, outBuf.String(), errBuf.String(), runErr
}

// newLuaCommand builds `ws lua`, the standalone Lua interpreter, script runner, and interactive REPL.
func newLuaCommand(wsRoot string) *cobra.Command {
	var evalCode string
	var interactive bool

	luaCmd := &cobra.Command{
		Use:   "lua [script.lua] [args...]",
		Short: "Run a standalone Lua script, evaluate an expression (-e), or start an interactive Lua REPL",
		Long: `Standalone Lua interpreter with full access to the ws.* extension standard library
(ws.container, ws.runtime, ws.os, ws.volume, ws.storage, ws.config, ws.ui, ws.fs, ws.json, ws.toml).

Supports shebang scripts: #!/usr/bin/env -S ws lua`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Ctrl+C cancels in-flight ws.host.exec subprocesses instead of
			// orphaning them (campaign M-6).
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			eng := newLuaEngine(wsRoot)
			eng.Ctx = ctx
			defer eng.Close()
			_ = eng.LoadExtensions()

			if evalCode != "" {
				if len(args) > 0 {
					eng.SetArgTable("-e", args)
				}
				if err := eng.EvalString(evalCode); err != nil {
					return err
				}
				if interactive {
					return eng.RunREPL(os.Stdin, os.Stdout)
				}
				return nil
			}

			if len(args) > 0 {
				scriptPath := args[0]
				scriptArgs := args[1:]
				if err := eng.EvalFile(scriptPath, scriptArgs); err != nil {
					return err
				}
				if interactive {
					return eng.RunREPL(os.Stdin, os.Stdout)
				}
				return nil
			}

			return eng.RunREPL(os.Stdin, os.Stdout)
		},
	}

	luaCmd.Flags().StringVarP(&evalCode, "eval", "e", "", "Execute inline Lua code string")
	luaCmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Enter interactive REPL after running script or -e")
	luaCmd.Flags().SetInterspersed(false)
	return luaCmd
}
