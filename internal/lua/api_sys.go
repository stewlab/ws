package lua

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"
	glua "github.com/yuin/gopher-lua"

	"ws/internal/config"
)

func (e *Engine) registerWSModule() {
	wsTbl := e.L.NewTable()

	// Core functions
	e.L.SetField(wsTbl, "version", e.L.NewFunction(e.luaVersion))
	e.L.SetField(wsTbl, "env", e.L.NewFunction(e.luaEnv))
	e.L.SetField(wsTbl, "setenv", e.L.NewFunction(e.luaSetEnv))
	e.L.SetField(wsTbl, "log", e.L.NewFunction(e.luaLog))
	e.L.SetField(wsTbl, "warn", e.L.NewFunction(e.luaWarn))
	e.L.SetField(wsTbl, "error", e.L.NewFunction(e.luaError))
	e.L.SetField(wsTbl, "local_config", e.L.NewFunction(e.luaLocalConfig))

	// Extensibility registrations
	e.L.SetField(wsTbl, "task", e.L.NewFunction(e.luaRegisterTask(false)))
	e.L.SetField(wsTbl, "command", e.L.NewFunction(e.luaRegisterTask(true)))
	e.L.SetField(wsTbl, "bootstrap", e.L.NewFunction(e.luaRegisterBootstrap))
	e.L.SetField(wsTbl, "service", e.L.NewFunction(e.luaRegisterService))
	e.L.SetField(wsTbl, "hook", e.L.NewFunction(e.luaRegisterHook))

	// Sub-namespaces
	e.L.SetField(wsTbl, "json", e.buildJSONModule())
	e.L.SetField(wsTbl, "toml", e.buildTOMLModule())
	e.L.SetField(wsTbl, "state", e.buildStateModule())
	e.L.SetField(wsTbl, "fs", e.buildFSModule())
	e.L.SetField(wsTbl, "host", e.buildHostModule())
	e.L.SetField(wsTbl, "ui", e.buildUIModule())
	e.L.SetField(wsTbl, "config", e.buildConfigModule())
	e.L.SetField(wsTbl, "runtime", e.buildRuntimeModule())
	e.L.SetField(wsTbl, "container", e.buildContainerModule())
	e.L.SetField(wsTbl, "os", e.buildOSModule())
	e.L.SetField(wsTbl, "volume", e.buildVolumeModule())
	e.L.SetField(wsTbl, "storage", e.buildStorageModule())
	e.L.SetField(wsTbl, "template", e.buildTemplateModule())

	e.L.SetGlobal("ws", wsTbl)
}

func (e *Engine) luaVersion(L *glua.LState) int {
	info := map[string]string{
		"os":   goruntime.GOOS,
		"arch": goruntime.GOARCH,
	}
	if e.Callbacks.Version != nil {
		for k, v := range e.Callbacks.Version() {
			info[k] = v
		}
	}
	L.Push(ToLuaValue(L, info))
	return 1
}

func (e *Engine) luaEnv(L *glua.LState) int {
	key := L.CheckString(1)
	def := L.OptString(2, "")
	val, ok := os.LookupEnv(key)
	if !ok || val == "" {
		if def != "" {
			L.Push(glua.LString(def))
			return 1
		}
		L.Push(glua.LNil)
		return 1
	}
	L.Push(glua.LString(val))
	return 1
}

func (e *Engine) luaSetEnv(L *glua.LState) int {
	key := L.CheckString(1)
	val := L.CheckString(2)
	_ = os.Setenv(key, val)
	return 0
}

func (e *Engine) luaLog(L *glua.LState) int {
	fmt.Printf("[ws] %s\n", L.CheckString(1))
	return 0
}

func (e *Engine) luaWarn(L *glua.LState) int {
	fmt.Fprintf(os.Stderr, "[ws] warning: %s\n", L.CheckString(1))
	return 0
}

func (e *Engine) luaError(L *glua.LState) int {
	L.RaiseError("%s", L.CheckString(1))
	return 0
}

// ws.local_config(defaults_tbl) loads <workspace>/.ws/local.lua if it exists and merges its returned table over defaults_tbl.
func (e *Engine) luaLocalConfig(L *glua.LState) int {
	defaults := L.OptTable(1, L.NewTable())
	out := L.NewTable()
	defaults.ForEach(func(k, v glua.LValue) {
		out.RawSet(k, v)
	})
	if e.WorkspaceDir != "" {
		localPath := filepath.Join(e.WorkspaceDir, ".ws", "local.lua")
		if _, err := os.Stat(localPath); err == nil {
			topBefore := L.GetTop()
			if err := L.DoFile(localPath); err == nil && L.GetTop() > topBefore {
				if retTbl, ok := L.Get(-1).(*glua.LTable); ok {
					retTbl.ForEach(func(k, v glua.LValue) {
						out.RawSet(k, v)
					})
				}
				L.SetTop(topBefore)
			}
		}
	}
	L.Push(out)
	return 1
}

func (e *Engine) luaRegisterTask(isCommand bool) glua.LGFunction {
	return func(L *glua.LState) int {
		name := strings.TrimSpace(L.CheckString(1))
		spec := &TaskSpec{
			Name:      name,
			IsCommand: isCommand,
		}
		second := L.CheckAny(2)
		switch v := second.(type) {
		case *glua.LFunction:
			spec.Fn = v
		case *glua.LTable:
			if desc := v.RawGetString("description"); desc != glua.LNil {
				spec.Description = desc.String()
			}
			if short := v.RawGetString("short"); short != glua.LNil {
				spec.Short = short.String()
			}
			if long := v.RawGetString("long"); long != glua.LNil {
				spec.Long = long.String()
			}
			if spec.Description == "" {
				spec.Description = spec.Short
			}
			if spec.Short == "" {
				spec.Short = spec.Description
			}
			if fn, ok := v.RawGetString("run").(*glua.LFunction); ok {
				spec.Fn = fn
			} else {
				L.ArgError(2, "expected 'run' function in task/command table")
			}
		default:
			L.ArgError(2, "expected table or function")
		}
		e.Tasks[name] = spec
		if isCommand {
			e.Commands[name] = spec
		}
		return 0
	}
}

func (e *Engine) luaRegisterBootstrap(L *glua.LState) int {
	e.BootstrapFn = L.CheckFunction(1)
	return 0
}

func (e *Engine) luaRegisterService(L *glua.LState) int {
	name := strings.TrimSpace(L.CheckString(1))
	tbl := L.CheckTable(2)
	svc := &ServiceSpec{
		Name:        name,
		Description: tbl.RawGetString("description").String(),
		Command:     TableToStringSlice(tbl.RawGetString("command")),
		Env:         TableToStringMap(tbl.RawGetString("env")),
	}
	if svc.Description == "nil" {
		svc.Description = ""
	}
	if wd := tbl.RawGetString("workdir"); wd != glua.LNil {
		svc.WorkDir = wd.String()
	}
	e.Services[name] = svc
	return 0
}

func (e *Engine) luaRegisterHook(L *glua.LState) int {
	event := strings.TrimSpace(L.CheckString(1))
	fn := L.CheckFunction(2)
	e.Hooks[event] = append(e.Hooks[event], fn)
	return 0
}

func (e *Engine) buildJSONModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "encode", e.L.NewFunction(func(L *glua.LState) int {
		val := FromLuaValue(L.CheckAny(1))
		pretty := L.OptBool(2, false)
		var data []byte
		var err error
		if pretty {
			data, err = json.MarshalIndent(val, "", "  ")
		} else {
			data, err = json.Marshal(val)
		}
		if err != nil {
			L.RaiseError("ws.json.encode: %v", err)
			return 0
		}
		L.Push(glua.LString(string(data)))
		return 1
	}))
	e.L.SetField(t, "decode", e.L.NewFunction(func(L *glua.LState) int {
		raw := L.CheckString(1)
		var out any
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			L.RaiseError("ws.json.decode: %v", err)
			return 0
		}
		L.Push(ToLuaValue(L, out))
		return 1
	}))
	return t
}

func (e *Engine) buildTOMLModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "encode", e.L.NewFunction(func(L *glua.LState) int {
		val := FromLuaValue(L.CheckAny(1))
		data, err := toml.Marshal(val)
		if err != nil {
			L.RaiseError("ws.toml.encode: %v", err)
			return 0
		}
		L.Push(glua.LString(string(data)))
		return 1
	}))
	e.L.SetField(t, "decode", e.L.NewFunction(func(L *glua.LState) int {
		raw := L.CheckString(1)
		var out map[string]any
		if err := toml.Unmarshal([]byte(raw), &out); err != nil {
			L.RaiseError("ws.toml.decode: %v", err)
			return 0
		}
		L.Push(ToLuaValue(L, out))
		return 1
	}))
	return t
}

func (e *Engine) buildStateModule() *glua.LTable {
	t := e.L.NewTable()
	statePath := func() string {
		return filepath.Join(e.WorkspaceDir, ".ws", "state.json")
	}
	e.L.SetField(t, "get", e.L.NewFunction(func(L *glua.LState) int {
		data, err := os.ReadFile(statePath())
		if err != nil {
			L.Push(L.NewTable())
			return 1
		}
		var out map[string]any
		if err := json.Unmarshal(data, &out); err != nil {
			L.Push(L.NewTable())
			return 1
		}
		L.Push(ToLuaValue(L, out))
		return 1
	}))
	e.L.SetField(t, "set", e.L.NewFunction(func(L *glua.LState) int {
		tbl := L.CheckTable(1)
		val := FromLuaValue(tbl)
		wsDir := filepath.Join(e.WorkspaceDir, ".ws")
		if err := os.MkdirAll(wsDir, 0755); err != nil {
			L.RaiseError("creating .ws directory: %v", err)
			return 0
		}
		config.EnsureGitignore(wsDir)
		data, err := json.MarshalIndent(val, "", "  ")
		if err != nil {
			L.RaiseError("encoding state: %v", err)
			return 0
		}
		if err := os.WriteFile(statePath(), data, 0644); err != nil {
			L.RaiseError("writing state: %v", err)
			return 0
		}
		return 0
	}))
	return t
}

func (e *Engine) buildFSModule() *glua.LTable {
	t := e.L.NewTable()
	resolve := func(p string) string {
		return config.ResolveFilePath(p, e.WorkspaceDir)
	}
	e.L.SetField(t, "read", e.L.NewFunction(func(L *glua.LState) int {
		data, err := os.ReadFile(resolve(L.CheckString(1)))
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LString(string(data)))
		return 1
	}))
	e.L.SetField(t, "write", e.L.NewFunction(func(L *glua.LState) int {
		target := resolve(L.CheckString(1))
		content := L.CheckString(2)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			L.RaiseError("mkdir %s: %v", filepath.Dir(target), err)
			return 0
		}
		if err := os.WriteFile(target, []byte(content), 0644); err != nil {
			L.RaiseError("write %s: %v", target, err)
			return 0
		}
		L.Push(glua.LTrue)
		return 1
	}))
	e.L.SetField(t, "exists", e.L.NewFunction(func(L *glua.LState) int {
		_, err := os.Stat(resolve(L.CheckString(1)))
		L.Push(glua.LBool(err == nil))
		return 1
	}))
	e.L.SetField(t, "isdir", e.L.NewFunction(func(L *glua.LState) int {
		fi, err := os.Stat(resolve(L.CheckString(1)))
		L.Push(glua.LBool(err == nil && fi.IsDir()))
		return 1
	}))
	e.L.SetField(t, "mkdir", e.L.NewFunction(func(L *glua.LState) int {
		if err := os.MkdirAll(resolve(L.CheckString(1)), 0755); err != nil {
			L.RaiseError("mkdir: %v", err)
			return 0
		}
		L.Push(glua.LTrue)
		return 1
	}))
	e.L.SetField(t, "glob", e.L.NewFunction(func(L *glua.LState) int {
		matches, err := filepath.Glob(resolve(L.CheckString(1)))
		if err != nil {
			L.RaiseError("glob: %v", err)
			return 0
		}
		L.Push(ToLuaValue(L, matches))
		return 1
	}))
	e.L.SetField(t, "listdir", e.L.NewFunction(func(L *glua.LState) int {
		entries, err := os.ReadDir(resolve(L.CheckString(1)))
		if err != nil {
			L.RaiseError("listdir: %v", err)
			return 0
		}
		var names []string
		for _, ent := range entries {
			names = append(names, ent.Name())
		}
		L.Push(ToLuaValue(L, names))
		return 1
	}))
	return t
}

func (e *Engine) buildHostModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "info", e.L.NewFunction(func(L *glua.LState) int {
		hostname, _ := os.Hostname()
		home, _ := os.UserHomeDir()
		L.Push(ToLuaValue(L, map[string]any{
			"os":        goruntime.GOOS,
			"arch":      goruntime.GOARCH,
			"hostname":  hostname,
			"home":      home,
			"workspace": e.WorkspaceDir,
		}))
		return 1
	}))
	e.L.SetField(t, "exec", e.L.NewFunction(func(L *glua.LState) int {
		cmdSlice := TableToStringSlice(L.CheckAny(1))
		if len(cmdSlice) == 0 {
			L.ArgError(1, "expected non-empty command table or string")
			return 0
		}
		opts := L.OptTable(2, L.NewTable())
		extraEnv := TableToStringMap(opts.RawGetString("env"))
		workDir := ""
		if wd := opts.RawGetString("dir"); wd != glua.LNil {
			workDir = config.ResolveFilePath(wd.String(), e.WorkspaceDir)
		}
		capture := false
		if capVal := opts.RawGetString("capture"); capVal == glua.LTrue {
			capture = true
		}
		ignoreError := false
		if ie := opts.RawGetString("ignore_error"); ie == glua.LTrue {
			ignoreError = true
		}

		// CommandContext so Ctrl+C (signal.NotifyContext at the CLI entry)
		// kills in-flight subprocesses instead of orphaning them (campaign M-6).
		cmd := exec.CommandContext(e.ctx(), cmdSlice[0], cmdSlice[1:]...)
		if workDir != "" {
			cmd.Dir = workDir
		} else if e.WorkspaceDir != "" {
			cmd.Dir = e.WorkspaceDir
		}
		cmd.Env = os.Environ()
		for k, v := range extraEnv {
			cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
		}

		var stdoutBuf, stderrBuf bytes.Buffer
		if capture {
			cmd.Stdout = &stdoutBuf
			cmd.Stderr = &stderrBuf
		} else {
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
		}

		err := cmd.Run()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if ok := strings.Contains(err.Error(), "exit status"); ok && cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			} else if errorsAsExit(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				code = 1
			}
			if !capture && !ignoreError {
				L.RaiseError("host command failed (exit %d): %v", code, err)
				return 0
			}
		}

		res := L.NewTable()
		res.RawSetString("code", glua.LNumber(code))
		res.RawSetString("stdout", glua.LString(stdoutBuf.String()))
		res.RawSetString("stderr", glua.LString(stderrBuf.String()))
		L.Push(res)
		return 1
	}))
	return t
}

func errorsAsExit(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}
