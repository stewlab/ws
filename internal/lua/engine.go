package lua

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	glua "github.com/yuin/gopher-lua"
)

// TaskSpec represents a task or top-level command registered from Lua via ws.task or ws.command.
type TaskSpec struct {
	Name        string
	Description string
	Short       string
	Long        string
	IsCommand   bool
	Fn          *glua.LFunction
}

// ServiceSpec represents a background service registered from Lua via ws.service.
type ServiceSpec struct {
	Name        string
	Description string
	Command     []string
	Env         map[string]string
	WorkDir     string
}

// ContextCallbacks allows the CLI package to wire container execution and version info without circular imports.
type ContextCallbacks struct {
	Version      func() map[string]string
	ContainerRun func(wsRoot, profile string, cmd []string, extraEnvs map[string]string, workDir string, capture bool) (int, string, string, error)
}

// Engine wraps a gopher-lua LState and holds all workspace extensions registered by Lua scripts.
type Engine struct {
	L            *glua.LState
	WorkspaceDir string
	// Ctx cancels long-running operations started from Lua (ws.host.exec)
	// when the CLI is interrupted. Nil means context.Background.
	Ctx         context.Context
	Callbacks   ContextCallbacks
	Tasks       map[string]*TaskSpec
	Commands    map[string]*TaskSpec
	Services    map[string]*ServiceSpec
	BootstrapFn *glua.LFunction
	Hooks       map[string][]*glua.LFunction
}

// ctx returns the engine's cancellation context, defaulting to Background
// for engines created without one (tests, registration-only loads).
func (e *Engine) ctx() context.Context {
	if e.Ctx != nil {
		return e.Ctx
	}
	return context.Background()
}

// NewEngine creates a new Lua VM preloaded with standard libraries and the `ws` global module.
func NewEngine(wsRoot string, cb ContextCallbacks) *Engine {
	L := glua.NewState(glua.Options{IncludeGoStackTrace: true})
	eng := &Engine{
		L:            L,
		WorkspaceDir: wsRoot,
		Callbacks:    cb,
		Tasks:        make(map[string]*TaskSpec),
		Commands:     make(map[string]*TaskSpec),
		Services:     make(map[string]*ServiceSpec),
		Hooks:        make(map[string][]*glua.LFunction),
	}
	eng.registerWSModule()
	return eng
}

// Close releases the underlying Lua VM state.
func (e *Engine) Close() {
	if e.L != nil {
		e.L.Close()
	}
}

// LoadExtensions loads ~/.config/ws/init.lua (if present) and <workspace>/.ws/ws.lua (if present).
func (e *Engine) LoadExtensions() error {
	if home, err := os.UserHomeDir(); err == nil {
		globalInit := filepath.Join(home, ".config", "ws", "init.lua")
		if _, err := os.Stat(globalInit); err == nil {
			if err := e.L.DoFile(globalInit); err != nil {
				return fmt.Errorf("loading %s: %w", globalInit, err)
			}
		}
	}
	if e.WorkspaceDir != "" {
		wsLua := filepath.Join(e.WorkspaceDir, ".ws", "ws.lua")
		if _, err := os.Stat(wsLua); err == nil {
			if err := e.L.DoFile(wsLua); err != nil {
				return fmt.Errorf("loading %s: %w", wsLua, err)
			}
		}
	}
	return nil
}

// HasWorkspaceScript reports whether <workspace>/.ws/ws.lua exists.
func HasWorkspaceScript(wsRoot string) bool {
	if wsRoot == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(wsRoot, ".ws", "ws.lua"))
	return err == nil
}

// SetArgTable populates the standard global `arg` table for standalone scripts.
func (e *Engine) SetArgTable(scriptPath string, args []string) {
	argTbl := e.L.NewTable()
	argTbl.RawSetInt(0, glua.LString(scriptPath))
	for i, a := range args {
		argTbl.RawSetInt(i+1, glua.LString(a))
	}
	e.L.SetGlobal("arg", argTbl)
}

// EvalString executes an inline Lua code string.
func (e *Engine) EvalString(code string) error {
	return e.L.DoString(code)
}

// EvalFile executes a standalone Lua script file, stripping a leading #! shebang line if present.
func (e *Engine) EvalFile(path string, args []string) error {
	e.SetArgTable(path, args)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(data)
	if strings.HasPrefix(content, "#!") {
		if idx := strings.IndexByte(content, '\n'); idx != -1 {
			content = content[idx:] // preserve line numbers by keeping the newline
		} else {
			content = ""
		}
	}
	fn, err := e.L.Load(strings.NewReader(content), path)
	if err != nil {
		return err
	}
	e.L.Push(fn)
	for _, a := range args {
		e.L.Push(glua.LString(a))
	}
	return e.L.PCall(len(args), glua.MultRet, nil)
}

// RunREPL starts an interactive Lua read-eval-print loop on stdin/stdout.
func (e *Engine) RunREPL(in io.Reader, out io.Writer) error {
	fmt.Fprintln(out, "ws Lua REPL (type 'os.exit()' or Ctrl+D to quit)")
	reader := bufio.NewReader(in)
	for {
		fmt.Fprint(out, "ws> ")
		line, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(out)
				return nil
			}
			return err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if trimmed == "exit" || trimmed == "quit" {
			return nil
		}
		// Try evaluating as an expression first (`return <line>`) so bare expressions print their result.
		exprCode := "return " + line
		if strings.HasPrefix(trimmed, "=") {
			exprCode = "return " + strings.TrimPrefix(trimmed, "=")
		}
		topBefore := e.L.GetTop()
		if fn, loadErr := e.L.LoadString(exprCode); loadErr == nil {
			e.L.Push(fn)
			if callErr := e.L.PCall(0, glua.MultRet, nil); callErr == nil {
				topAfter := e.L.GetTop()
				if topAfter > topBefore {
					var parts []string
					for i := topBefore + 1; i <= topAfter; i++ {
						parts = append(parts, e.L.ToStringMeta(e.L.Get(i)).String())
					}
					fmt.Fprintln(out, strings.Join(parts, "\t"))
					e.L.SetTop(topBefore)
				}
				continue
			}
			e.L.SetTop(topBefore)
		}
		if err := e.L.DoString(line); err != nil {
			fmt.Fprintf(out, "error: %v\n", err)
		}
	}
}

// ParseTaskArgs splits raw CLI arguments into positional args and --flag / --key=val flags.
func ParseTaskArgs(raw []string) (pos []string, flags map[string]any) {
	flags = make(map[string]any)
	afterDash := false
	for i := 0; i < len(raw); i++ {
		arg := raw[i]
		if afterDash {
			pos = append(pos, arg)
			continue
		}
		if arg == "--" {
			afterDash = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			trimmed := strings.TrimPrefix(arg, "--")
			if eq := strings.IndexByte(trimmed, '='); eq != -1 {
				k := trimmed[:eq]
				v := trimmed[eq+1:]
				flags[k] = v
				flags[strings.ReplaceAll(k, "-", "_")] = v
			} else if i+1 < len(raw) && !strings.HasPrefix(raw[i+1], "-") {
				// Look ahead: treat `--repo val` as key=val if key is known value-style or keep boolean if next is path
				switch trimmed {
				case "repo", "source", "verbosity", "profile", "dir", "config", "host":
					v := raw[i+1]
					i++
					flags[trimmed] = v
					flags[strings.ReplaceAll(trimmed, "-", "_")] = v
				default:
					flags[trimmed] = true
					flags[strings.ReplaceAll(trimmed, "-", "_")] = true
				}
			} else {
				flags[trimmed] = true
				flags[strings.ReplaceAll(trimmed, "-", "_")] = true
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) == 2 {
			short := arg[1:]
			switch short {
			case "r":
				if i+1 < len(raw) {
					i++
					flags["repo"] = raw[i]
				}
			case "s":
				if i+1 < len(raw) {
					i++
					flags["source"] = raw[i]
				}
			case "v":
				if i+1 < len(raw) {
					i++
					flags["verbosity"] = raw[i]
				}
			case "n":
				flags["dry-run"] = true
				flags["dry_run"] = true
			default:
				flags[short] = true
			}
			continue
		}
		pos = append(pos, arg)
	}
	return pos, flags
}

// RunTask executes a named task or command with parsed args and flags.
func (e *Engine) RunTask(name string, rawArgs []string) error {
	spec, ok := e.Tasks[name]
	if !ok {
		spec, ok = e.Commands[name]
	}
	if !ok {
		return fmt.Errorf("task %q not found in .ws/ws.lua", name)
	}
	pos, flags := ParseTaskArgs(rawArgs)
	ctxTbl := e.L.NewTable()

	argsTbl := e.L.NewTable()
	for i, p := range pos {
		argsTbl.RawSetInt(i+1, glua.LString(p))
	}
	ctxTbl.RawSetString("args", argsTbl)
	ctxTbl.RawSetString("flags", ToLuaValue(e.L, flags))

	return e.L.CallByParam(glua.P{
		Fn:      spec.Fn,
		NRet:    0,
		Protect: true,
	}, ctxTbl)
}

// RunBootstrap executes the registered ws.bootstrap function, if any.
func (e *Engine) RunBootstrap() error {
	if e.BootstrapFn == nil {
		return fmt.Errorf("no ws.bootstrap(...) handler registered in .ws/ws.lua")
	}
	return e.L.CallByParam(glua.P{
		Fn:      e.BootstrapFn,
		NRet:    0,
		Protect: true,
	})
}

// RunHooks triggers all Lua functions registered for the given lifecycle event.
func (e *Engine) RunHooks(event string, payload map[string]any) error {
	fns := e.Hooks[event]
	if len(fns) == 0 {
		return nil
	}
	arg := ToLuaValue(e.L, payload)
	for _, fn := range fns {
		if err := e.L.CallByParam(glua.P{
			Fn:      fn,
			NRet:    0,
			Protect: true,
		}, arg); err != nil {
			return fmt.Errorf("running %s hook: %w", event, err)
		}
	}
	return nil
}

// SortedTaskNames returns all registered task names in alphabetical order.
func (e *Engine) SortedTaskNames() []string {
	var names []string
	for k := range e.Tasks {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// SortedServiceNames returns all registered service names in alphabetical order.
func (e *Engine) SortedServiceNames() []string {
	var names []string
	for k := range e.Services {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// ToLuaValue converts a Go value (primitives, slices, maps) into a glua.LValue.
func ToLuaValue(L *glua.LState, val any) glua.LValue {
	if val == nil {
		return glua.LNil
	}
	switch v := val.(type) {
	case glua.LValue:
		return v
	case bool:
		return glua.LBool(v)
	case string:
		return glua.LString(v)
	case int:
		return glua.LNumber(v)
	case int64:
		return glua.LNumber(v)
	case float64:
		return glua.LNumber(v)
	case []string:
		tbl := L.NewTable()
		for i, s := range v {
			tbl.RawSetInt(i+1, glua.LString(s))
		}
		return tbl
	case []any:
		tbl := L.NewTable()
		for i, item := range v {
			tbl.RawSetInt(i+1, ToLuaValue(L, item))
		}
		return tbl
	case map[string]string:
		tbl := L.NewTable()
		for k, s := range v {
			tbl.RawSetString(k, glua.LString(s))
		}
		return tbl
	case map[string]any:
		tbl := L.NewTable()
		for k, item := range v {
			tbl.RawSetString(k, ToLuaValue(L, item))
		}
		return tbl
	default:
		return glua.LString(fmt.Sprintf("%v", v))
	}
}

// FromLuaValue converts a glua.LValue into native Go types (string, float64, bool, []any, map[string]any).
func FromLuaValue(val glua.LValue) any {
	switch v := val.(type) {
	case *glua.LNilType:
		return nil
	case glua.LBool:
		return bool(v)
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return float64(v)
	case *glua.LTable:
		maxN := v.MaxN()
		isArray := maxN > 0
		count := 0
		v.ForEach(func(k, _ glua.LValue) {
			count++
			if _, ok := k.(glua.LNumber); !ok {
				isArray = false
			}
		})
		if count == 0 {
			return []any{}
		}
		if isArray && count == maxN {
			arr := make([]any, maxN)
			for i := 1; i <= maxN; i++ {
				arr[i-1] = FromLuaValue(v.RawGetInt(i))
			}
			return arr
		}
		m := make(map[string]any, count)
		v.ForEach(func(k, val glua.LValue) {
			m[k.String()] = FromLuaValue(val)
		})
		return m
	default:
		return v.String()
	}
}

// TableToStringSlice extracts a 1-indexed Lua table of strings (or single string) into a Go []string.
func TableToStringSlice(val glua.LValue) []string {
	if s, ok := val.(glua.LString); ok {
		return []string{string(s)}
	}
	tbl, ok := val.(*glua.LTable)
	if !ok {
		return nil
	}
	var out []string
	maxN := tbl.MaxN()
	for i := 1; i <= maxN; i++ {
		item := tbl.RawGetInt(i)
		if item != glua.LNil {
			out = append(out, item.String())
		}
	}
	return out
}

// TableToStringMap extracts a Lua string key-value table into map[string]string.
func TableToStringMap(val glua.LValue) map[string]string {
	tbl, ok := val.(*glua.LTable)
	if !ok {
		return nil
	}
	out := make(map[string]string)
	tbl.ForEach(func(k, v glua.LValue) {
		if v != glua.LNil {
			out[k.String()] = v.String()
		}
	})
	return out
}
