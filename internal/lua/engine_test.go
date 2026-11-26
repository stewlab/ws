package lua

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ws/internal/config"
	"ws/internal/template"
)

func TestEvalCodecsEnvAndFS(t *testing.T) {
	wsDir := t.TempDir()
	eng := NewEngine(wsDir, ContextCallbacks{
		Version: func() map[string]string { return map[string]string{"version": "test-1.0"} },
	})
	defer eng.Close()

	err := eng.EvalString(`
		local v = ws.version()
		assert(v.version == "test-1.0", "expected test-1.0")
		assert(v.os ~= nil and v.arch ~= nil, "expected os and arch")

		-- ws.env and ws.setenv
		assert(ws.env("WS_NONEXISTENT_VAR", "fallback") == "fallback")
		ws.setenv("WS_LUA_UNIT_TEST", "ok123")
		assert(ws.env("WS_LUA_UNIT_TEST") == "ok123")

		-- ws.json encode/decode (compact and pretty)
		local encoded = ws.json.encode({ a = "hello", num = 42, ok = true, list = { "x", "y" } })
		local decoded = ws.json.decode(encoded)
		assert(decoded.a == "hello" and decoded.num == 42 and decoded.ok == true)
		assert(decoded.list[1] == "x" and decoded.list[2] == "y")
		local pretty = ws.json.encode({ k = "v" }, true)
		assert(string.find(pretty, "\n") ~= nil, "expected pretty JSON newline")

		-- ws.toml encode/decode
		local tomlStr = ws.toml.encode({ section = { key = "val", count = 7 } })
		local tomlDec = ws.toml.decode(tomlStr)
		assert(tomlDec.section.key == "val" and tomlDec.section.count == 7)

		-- ws.fs full suite (mkdir, write, read, exists, isdir, glob, listdir)
		assert(ws.fs.mkdir("sub/nested") == true)
		assert(ws.fs.isdir("sub/nested") == true)
		assert(ws.fs.write("sub/nested/a.txt", "alpha") == true)
		assert(ws.fs.write("sub/nested/b.txt", "beta") == true)
		assert(ws.fs.exists("sub/nested/a.txt") == true)
		assert(ws.fs.isdir("sub/nested/a.txt") == false)
		assert(ws.fs.read("sub/nested/a.txt") == "alpha")

		local missing, readErr = ws.fs.read("sub/nested/does-not-exist.txt")
		assert(missing == nil and readErr ~= nil)

		local matches = ws.fs.glob("sub/nested/*.txt")
		assert(#matches == 2, "expected 2 glob matches, got " .. tostring(#matches))

		local entries = ws.fs.listdir("sub/nested")
		assert(#entries == 2, "expected 2 listdir entries")
	`)
	if err != nil {
		t.Fatalf("EvalString failed: %v", err)
	}
}

func TestHostInfoAndExec(t *testing.T) {
	wsDir := t.TempDir()
	eng := NewEngine(wsDir, ContextCallbacks{})
	defer eng.Close()

	err := eng.EvalString(`
		local info = ws.host.info()
		assert(info.os ~= nil and info.arch ~= nil)
		assert(info.workspace == "` + wsDir + `")

		local res = ws.host.exec({ "sh", "-c", "printf 'hello-%s' \"$CUSTOM_VAR\"" }, {
			capture = true,
			env = { CUSTOM_VAR = "world" },
		})
		assert(res.code == 0, "expected exit code 0")
		assert(res.stdout == "hello-world", "unexpected stdout: " .. tostring(res.stdout))

		local failRes = ws.host.exec({ "sh", "-c", "echo bad >&2; exit 7" }, {
			capture = true,
			ignore_error = true,
		})
		assert(failRes.code == 7, "expected exit code 7, got " .. tostring(failRes.code))
		assert(string.find(failRes.stderr, "bad") ~= nil)
	`)
	if err != nil {
		t.Fatalf("Host exec test failed: %v", err)
	}
}

func TestConfigOSStorageAndTemplateBindings(t *testing.T) {
	wsDir := t.TempDir()
	prevFS := template.TemplateFS
	template.SetFS(fstest.MapFS{
		"templates/config.toml":                 &fstest.MapFile{Data: []byte("version = '1'\n")},
		"templates/profiles/server/config.toml": &fstest.MapFile{Data: []byte("version = '1'\n[defaults]\nos = 'arch'\ncontainer_name = 'ws-server'\n")},
		"templates/profiles/server/ws.lua":      &fstest.MapFile{Data: []byte("ws.service('ollama', { command = {'ollama', 'serve'} })\n")},
		"templates/images/os/arch/os.toml":      &fstest.MapFile{Data: []byte("id = 'arch'\nbase_image = 'docker.io/archlinux/archlinux:base-devel'\npackage_manager = 'pacman'\ndefault_shell = '/usr/bin/fish'\ngui_modes = ['sway', 'labwc', 'cage', 'direct', 'none']\nsupports_nested = true\narches = ['x86_64', 'aarch64', 'riscv64']\n[install]\ncommand = ['true']\n[upgrade]\ncommand = ['true']\n")},
		"templates/images/os/ubuntu/os.toml":    &fstest.MapFile{Data: []byte("id = 'ubuntu'\nbase_image = 'docker.io/library/ubuntu:24.04'\npackage_manager = 'apt'\ndefault_shell = '/bin/bash'\ngui_modes = ['sway', 'labwc', 'cage', 'direct', 'none']\nsupports_nested = true\narches = ['x86_64']\n[install]\ncommand = ['true']\n[upgrade]\ncommand = ['true']\n")},
		"templates/images/os/fedora/os.toml":    &fstest.MapFile{Data: []byte("id = 'fedora'\nbase_image = 'registry.fedoraproject.org/fedora:41'\npackage_manager = 'dnf'\ndefault_shell = '/bin/bash'\ngui_modes = ['sway', 'cage', 'direct', 'none']\nsupports_nested = true\narches = ['x86_64']\n[install]\ncommand = ['true']\n[upgrade]\ncommand = ['true']\n")},
		"templates/images/os/alpine/os.toml":    &fstest.MapFile{Data: []byte("id = 'alpine'\nbase_image = 'docker.io/library/alpine:3.20'\npackage_manager = 'apk'\ndefault_shell = '/bin/sh'\ngui_modes = ['sway', 'cage', 'direct', 'none']\nsupports_nested = false\narches = ['x86_64']\n[install]\ncommand = ['true']\n[upgrade]\ncommand = ['true']\n")},
		"templates/images/os/freebsd/os.toml":   &fstest.MapFile{Data: []byte("id = 'freebsd'\nbase_image = 'docker.io/library/freebsd:14.2'\npackage_manager = 'pkg'\ndefault_shell = '/bin/sh'\ngui_modes = ['none']\nsupports_nested = false\narches = ['x86_64']\n[install]\ncommand = ['true']\n[upgrade]\ncommand = ['true']\n")},
	})
	t.Cleanup(func() { template.SetFS(prevFS) })

	cfg := config.DefaultConfig()
	cfg.Defaults.ContainerName = "ws-unit-test"
	if err := cfg.Save(filepath.Join(wsDir, ".ws", "config.toml")); err != nil {
		t.Fatal(err)
	}

	var execCalledWith []string
	eng := NewEngine(wsDir, ContextCallbacks{
		ContainerRun: func(wsRoot, profile string, cmd []string, extraEnvs map[string]string, workDir string, capture bool) (int, string, string, error) {
			execCalledWith = cmd
			return 0, "container-ok", "", nil
		},
	})
	defer eng.Close()

	err := eng.EvalString(`
		-- ws.config.load, resolve, save
		local raw = ws.config.load()
		assert(raw.version == "1")
		local resolved = ws.config.resolve("default")
		assert(resolved.container_name == "ws-unit-test")
		assert(resolved.os == "ubuntu")

		-- ws.os.list
		local distros = ws.os.list()
		assert(#distros >= 5, "expected at least 5 supported OS entries")

		-- ws.template.list and read
		local tmpls = ws.template.list()
		assert(#tmpls >= 2, "expected embedded templates")
		local srvToml = ws.template.read("profiles/server/config.toml")
		assert(string.find(srvToml, "ws-server", 1, true) ~= nil)

		-- ws.storage.backup path resolution
		local bpath = ws.storage.backup(".ws/backups")
		assert(string.find(bpath, ".ws/backups") ~= nil)

		-- ws.container.exec via callback
		local cres = ws.container.exec({ "echo", "inside" }, { capture = true })
		assert(cres.code == 0 and cres.stdout == "container-ok")
	`)
	if err != nil {
		t.Fatalf("Subsystem bindings failed: %v", err)
	}
	if len(execCalledWith) != 2 || execCalledWith[0] != "echo" || execCalledWith[1] != "inside" {
		t.Fatalf("expected ContainerRun callback with [echo inside], got %v", execCalledWith)
	}
}

func TestUINonInteractiveDefaultsAndStyle(t *testing.T) {
	t.Setenv("WS_NON_INTERACTIVE", "1")
	wsDir := t.TempDir()
	eng := NewEngine(wsDir, ContextCallbacks{})
	defer eng.Close()

	err := eng.EvalString(`
		local sel = ws.ui.select({
			title = "Pick one",
			options = {
				{ label = "First", value = "one" },
				{ label = "Second", value = "two" },
			},
			default = "two",
		})
		assert(sel == "two", "expected default 'two', got " .. tostring(sel))

		local ms = ws.ui.multiselect({
			title = "Pick many",
			options = { "borg", "ollama", "sccache" },
			defaults = { "borg", "sccache" },
		})
		assert(#ms == 2 and ms[1] == "borg" and ms[2] == "sccache")

		local inp = ws.ui.input({ title = "Port", default = "2222" })
		assert(inp == "2222")

		local pass = ws.ui.password("Passphrase")
		assert(pass == "")

		local conf = ws.ui.confirm({ title = "Proceed?", default = true })
		assert(conf == true)

		local styled = ws.ui.style({ bold = true, fg = "#00FF00" }, "StyledHeader")
		assert(string.find(styled, "StyledHeader") ~= nil)
	`)
	if err != nil {
		t.Fatalf("UI non-interactive test failed: %v", err)
	}
}

func TestTasksCommandsBootstrapHooksAndLocalConfig(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	localLua := `return { backup_host = "ser6.lan" }`
	if err := os.WriteFile(filepath.Join(dotWS, "local.lua"), []byte(localLua), 0644); err != nil {
		t.Fatal(err)
	}

	wsLua := `
		local cfg = ws.local_config({
			backup_user = "testuser",
			backup_host = "192.0.2.1",
		})
		assert(cfg.backup_host == "ser6.lan", "expected local.lua override")
		assert(cfg.backup_user == "testuser", "expected default user preserved")

		ws.command("backup", {
			short = "Run backup",
			run = function(ctx)
				ws.state.set({
					repo = ctx.flags.repo or cfg.backup_host,
					dry = ctx.flags.dry_run or false,
					dirs = ctx.args,
				})
			end,
		})

		ws.task("verify-only", function(ctx)
			local st = ws.state.get()
			st.verified = true
			ws.state.set(st)
		end)

		ws.bootstrap(function()
			local st = ws.state.get()
			st.bootstrapped = true
			ws.state.set(st)
		end)

		ws.service("ollama", {
			description = "Ollama server",
			command = { "ollama", "serve" },
			env = { OLLAMA_HOST = "0.0.0.0:11434" },
		})

		ws.hook("post_start", function(ctx)
			local st = ws.state.get()
			st.hook_profile = ctx.profile
			ws.state.set(st)
		end)
	`
	if err := os.WriteFile(filepath.Join(dotWS, "ws.lua"), []byte(wsLua), 0644); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(wsDir, ContextCallbacks{})
	defer eng.Close()

	if !HasWorkspaceScript(wsDir) {
		t.Fatalf("expected HasWorkspaceScript(%q) == true", wsDir)
	}

	if err := eng.LoadExtensions(); err != nil {
		t.Fatalf("LoadExtensions: %v", err)
	}

	if _, ok := eng.Commands["backup"]; !ok {
		t.Fatalf("expected backup command registered")
	}
	if _, ok := eng.Tasks["verify-only"]; !ok {
		t.Fatalf("expected verify-only task registered")
	}
	if _, ok := eng.Services["ollama"]; !ok {
		t.Fatalf("expected ollama service registered")
	}

	if err := eng.RunTask("backup", []string{"--dry-run", "--repo=ssh://custom", "/dir1", "/dir2"}); err != nil {
		t.Fatalf("RunTask backup: %v", err)
	}
	if err := eng.RunTask("verify-only", nil); err != nil {
		t.Fatalf("RunTask verify-only: %v", err)
	}
	if err := eng.RunBootstrap(); err != nil {
		t.Fatalf("RunBootstrap: %v", err)
	}
	if err := eng.RunHooks("post_start", map[string]any{"profile": "server"}); err != nil {
		t.Fatalf("RunHooks: %v", err)
	}

	if err := eng.EvalString(`
		local st = ws.state.get()
		assert(st.repo == "ssh://custom", "unexpected repo: " .. tostring(st.repo))
		assert(st.dry == true, "expected dry_run true")
		assert(st.dirs[1] == "/dir1" and st.dirs[2] == "/dir2", "unexpected dirs")
		assert(st.verified == true, "expected verified true")
		assert(st.bootstrapped == true, "expected bootstrapped true")
		assert(st.hook_profile == "server", "expected hook_profile 'server'")
	`); err != nil {
		t.Fatalf("verify state after tasks/bootstrap/hooks: %v", err)
	}
}

func TestEvalFileShebangAndREPL(t *testing.T) {
	wsDir := t.TempDir()
	script := filepath.Join(wsDir, "hello.lua")
	content := "#!/usr/bin/env -S ws lua\nws.state.set({ first_arg = arg[1], second_arg = arg[2] })\n"
	if err := os.WriteFile(script, []byte(content), 0755); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(wsDir, ContextCallbacks{})
	defer eng.Close()

	if err := eng.EvalFile(script, []string{"alpha", "beta"}); err != nil {
		t.Fatalf("EvalFile: %v", err)
	}

	if err := eng.EvalString(`
		local s = ws.state.get()
		assert(s.first_arg == "alpha" and s.second_arg == "beta")
	`); err != nil {
		t.Fatalf("verify args: %v", err)
	}

	var out bytes.Buffer
	in := strings.NewReader("1 + 2\nquit\n")
	if err := eng.RunREPL(in, &out); err != nil {
		t.Fatalf("RunREPL: %v", err)
	}
	if !strings.Contains(out.String(), "3") {
		t.Fatalf("expected REPL output to contain '3', got: %s", out.String())
	}
}
