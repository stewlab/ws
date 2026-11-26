package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/template"
)

func TestLuaCommandEvalAndScriptFile(t *testing.T) {
	wsDir := t.TempDir()

	// 1. Test `ws lua -e`
	cmdEval := newLuaCommand(wsDir)
	cmdEval.SetArgs([]string{"-e", `ws.state.set({ from_eval = arg[1] })`, "arg-val-1"})
	if err := cmdEval.Execute(); err != nil {
		t.Fatalf("ws lua -e failed: %v", err)
	}

	stateBytes, err := os.ReadFile(filepath.Join(wsDir, ".ws", "state.json"))
	if err != nil {
		t.Fatalf("reading state.json after -e: %v", err)
	}
	if !strings.Contains(string(stateBytes), "arg-val-1") {
		t.Fatalf("expected state.json to contain 'arg-val-1', got: %s", stateBytes)
	}

	// 2. Test `ws lua <script.lua> [args...]` with shebang
	scriptPath := filepath.Join(wsDir, "runner.lua")
	scriptContent := "#!/usr/bin/env -S ws lua\nws.state.set({ script_arg = arg[1], second = arg[2] })\n"
	if err := os.WriteFile(scriptPath, []byte(scriptContent), 0755); err != nil {
		t.Fatal(err)
	}

	cmdScript := newLuaCommand(wsDir)
	cmdScript.SetArgs([]string{scriptPath, "first-val", "second-val"})
	if err := cmdScript.Execute(); err != nil {
		t.Fatalf("ws lua script.lua failed: %v", err)
	}

	stateBytes, err = os.ReadFile(filepath.Join(wsDir, ".ws", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stateBytes), "first-val") || !strings.Contains(string(stateBytes), "second-val") {
		t.Fatalf("unexpected state.json after script run: %s", stateBytes)
	}
}

func TestTaskCommandAndTopLevelUserCommands(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	wsLua := `
		ws.task("lint", {
			description = "Run workspace linter",
			run = function(ctx)
				ws.state.set({ lint_ran = true, fix = ctx.flags.fix or false })
			end,
		})

		ws.command("backup", {
			short = "Run workspace backup",
			run = function(ctx)
				ws.state.set({
					backup_ran = true,
					repo = ctx.flags.repo or "default-repo",
					dry_run = ctx.flags.dry_run or false,
					dirs = ctx.args,
				})
			end,
		})
	`
	if err := os.WriteFile(filepath.Join(dotWS, "ws.lua"), []byte(wsLua), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Test `ws task list`
	taskListCmd := newTaskCommand(wsDir)
	taskListCmd.SetArgs([]string{"list"})
	if err := taskListCmd.Execute(); err != nil {
		t.Fatalf("ws task list failed: %v", err)
	}

	// 2. Test `ws task lint --fix`
	taskRunCmd := newTaskCommand(wsDir)
	taskRunCmd.SetArgs([]string{"lint", "--fix"})
	if err := taskRunCmd.Execute(); err != nil {
		t.Fatalf("ws task lint --fix failed: %v", err)
	}
	stateBytes, err := os.ReadFile(filepath.Join(dotWS, "state.json"))
	if err != nil || !strings.Contains(string(stateBytes), `"lint_ran": true`) || !strings.Contains(string(stateBytes), `"fix": true`) {
		t.Fatalf("unexpected state after ws task lint: %s (%v)", stateBytes, err)
	}

	// 3. Test top-level `ws backup --dry-run --repo ssh://ser6/borg /data` via attachLuaUserCommands
	rootCmd := &cobra.Command{Use: "ws"}
	attachLuaUserCommands(rootCmd, wsDir)
	rootCmd.SetArgs([]string{"backup", "--dry-run", "--repo", "ssh://ser6/borg", "/data"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("top-level ws backup command failed: %v", err)
	}
	stateBytes, err = os.ReadFile(filepath.Join(dotWS, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"backup_ran": true`, `"ssh://ser6/borg"`, `"/data"`, `"dry_run": true`} {
		if !strings.Contains(string(stateBytes), want) {
			t.Fatalf("state.json missing %s; got:\n%s", want, stateBytes)
		}
	}
}

func TestBootstrapAndServiceCommands(t *testing.T) {
	t.Setenv("WS_NON_INTERACTIVE", "1")
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	serverLua, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "ws.lua"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/ws.lua: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dotWS, "ws.lua"), serverLua, 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Run `ws bootstrap` non-interactively and verify defaults are persisted to .ws/state.json
	bootCmd := newBootstrapCommand(wsDir)
	bootCmd.SetArgs([]string{})
	if err := bootCmd.Execute(); err != nil {
		t.Fatalf("ws bootstrap failed: %v", err)
	}

	stateBytes, err := os.ReadFile(filepath.Join(dotWS, "state.json"))
	if err != nil {
		t.Fatalf("expected .ws/state.json after bootstrap: %v", err)
	}
	for _, want := range []string{`"borg"`, `"ollama"`, `"sccache"`, `"2284"`, `"qwen2.5-coder:14b"`} {
		if !strings.Contains(string(stateBytes), want) {
			t.Fatalf("bootstrap state.json missing %s; got:\n%s", want, stateBytes)
		}
	}

	// 2. Run `ws module status` (and legacy `ws service list`)
	modCmd := newModuleCommand(wsDir)
	var modOut bytes.Buffer
	modCmd.SetOut(&modOut)
	modCmd.SetArgs([]string{"status"})
	if err := modCmd.Execute(); err != nil {
		t.Fatalf("ws module status failed: %v", err)
	}

	svcCmd := newServiceCommand(wsDir)
	var out bytes.Buffer
	svcCmd.SetOut(&out)
	svcCmd.SetArgs([]string{"list"})
	if err := svcCmd.Execute(); err != nil {
		t.Fatalf("ws service list failed: %v", err)
	}
}

// includeOSDefs adds the shipped OS module definitions to a test MapFS so
// config validation discovers them, mirroring the embedded tree.
func includeOSDefs(t *testing.T, mock fstest.MapFS) fstest.MapFS {
	t.Helper()
	osRoot := filepath.Join("..", "..", "templates", "images", "os")
	_ = filepath.Walk(osRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(filepath.Join("..", "..", "templates"), path)
		if err != nil {
			return nil
		}
		if data, err := os.ReadFile(path); err == nil {
			mock["templates/"+rel] = &fstest.MapFile{Data: data}
		}
		return nil
	})
	return mock
}

func TestInitCommandWithServerTemplate(t *testing.T) {
	serverCfg, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "config.toml"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/config.toml: %v", err)
	}
	serverLua, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "ws.lua"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/ws.lua: %v", err)
	}

	prevFS := template.TemplateFS
	template.SetFS(includeOSDefs(t, fstest.MapFS{
		"templates/profiles/server/config.toml": &fstest.MapFile{Data: serverCfg},
		"templates/profiles/server/ws.lua":      &fstest.MapFile{Data: serverLua},
	}))
	t.Cleanup(func() { template.SetFS(prevFS) })

	targetDir := t.TempDir()
	initCmd := newInitCommand(targetDir)
	initCmd.SetArgs([]string{"--template", "server", "--dir", targetDir, "--yes"})
	if err := initCmd.Execute(); err != nil {
		t.Fatalf("ws init --template server --yes failed: %v", err)
	}

	// Verify .ws/config.toml, .ws/ws.lua, and .ws/.gitignore were created and config.toml validates
	cfgPath := filepath.Join(targetDir, ".ws", "config.toml")
	luaPath := filepath.Join(targetDir, ".ws", "ws.lua")
	gitignorePath := filepath.Join(targetDir, ".ws", ".gitignore")

	for _, p := range []string{cfgPath, luaPath, gitignorePath} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s to exist after ws init --template server: %v", p, err)
		}
	}

	cfg, err := config.Load(cfgPath, targetDir)
	if err != nil {
		t.Fatalf("server template config.toml failed to load/validate: %v", err)
	}
	if cfg.Defaults.ContainerName != "ws-server" {
		t.Fatalf("expected container_name 'ws-server', got %q", cfg.Defaults.ContainerName)
	}

	giBytes, _ := os.ReadFile(gitignorePath)
	if !strings.Contains(string(giBytes), "local.lua") || !strings.Contains(string(giBytes), "state.json") {
		t.Fatalf("expected .ws/.gitignore to contain local.lua and state.json, got:\n%s", giBytes)
	}
}

func TestInitCommandWithSiteFlag(t *testing.T) {
	siteHtml, err := os.ReadFile(filepath.Join("..", "..", "templates", "sites", "index.html"))
	if err != nil {
		t.Fatalf("reading templates/sites/index.html: %v", err)
	}
	serverCfg, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "config.toml"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/config.toml: %v", err)
	}
	serverLua, err := os.ReadFile(filepath.Join("..", "..", "templates", "profiles", "server", "ws.lua"))
	if err != nil {
		t.Fatalf("reading templates/profiles/server/ws.lua: %v", err)
	}

	prevFS := template.TemplateFS
	template.SetFS(includeOSDefs(t, fstest.MapFS{
		"templates/profiles/server/config.toml": &fstest.MapFile{Data: serverCfg},
		"templates/profiles/server/ws.lua":      &fstest.MapFile{Data: serverLua},
		"templates/sites/index.html":            &fstest.MapFile{Data: siteHtml},
	}))
	t.Cleanup(func() { template.SetFS(prevFS) })

	targetDir := t.TempDir()
	initCmd := newInitCommand(targetDir)
	initCmd.SetArgs([]string{"--template", "server", "--site", "--dir", targetDir, "--yes"})
	if err := initCmd.Execute(); err != nil {
		t.Fatalf("ws init --template server --site --yes failed: %v", err)
	}

	wsSitePath := filepath.Join(targetDir, ".ws", "site", "index.html")
	indexBytes, err := os.ReadFile(wsSitePath)
	if err != nil {
		t.Fatalf("expected .ws/site/index.html to exist in targetDir: %v", err)
	}
	if !strings.Contains(string(indexBytes), "ws — Standalone Workspace &amp; Container Manager") {
		t.Fatalf("index.html did not contain expected title: %s", string(indexBytes)[:100])
	}
	if _, err := os.Stat(filepath.Join(targetDir, "index.html")); err == nil {
		t.Fatalf("expected root index.html NOT to exist in targetDir")
	}
}
