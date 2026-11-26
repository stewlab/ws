# Scripting, Automation & Lua Extensibility

## Scripting & Automation

```sh
# Health check: exits 0 if running, 1 if stopped
ws status -q

# Machine-readable JSON output
ws status --json

# Dry-run command inspection without execution
ws run --dry-run
ws run --os alpine --runtime spod --net host -d --dry-run

# Run one-off commands inside the container
ws run -- /bin/bash -c "pacman -Qqe"
ws run alpine -- cat /etc/os-release
```

## Extensibility & Lua Scripting (`ws lua`)

`ws` includes an embedded pure-Go Lua runtime (`github.com/yuin/gopher-lua`). It requires **zero CGO** and preserves 100% static compilation (`zig cc` / `musl`).

The Lua subsystem provides:
1. **Standalone Lua Interpreter (`ws lua`)**: execute scripts, evaluate one-liners (`-e`), start an interactive REPL, or author standalone shebang scripts (`#!/usr/bin/env -S ws lua`).
2. **Workspace Extensions (`.ws/ws.lua`)**: define custom commands (`ws.command`), tasks (`ws.task`), interactive setup wizards (`ws.bootstrap`), and background container services (`ws.service`).
3. **Comprehensive `ws.*` SDK**: access host execution, JSON/TOML, persistent state, TUI prompts (`charmbracelet/huh`), and direct bindings to `ws` container, runtime, and volume subsystems. Full API reference: [LUA_API.md](LUA_API.md).

### Standalone Usage

```bash
# Evaluate Lua one-liners with host and runtime inspection
ws lua -e 'print("OS:", ws.host.info().os, "Runtime:", ws.runtime.detect().name)'

# Execute a Lua script with arguments
ws lua build.lua --release --target x86_64

# Start an interactive Lua REPL
ws lua

# Standalone shebang script (chmod +x deploy.lua)
#!/usr/bin/env -S ws lua
local info = ws.host.info()
ws.log("Deploying workspace from " .. info.workspace)
```

Auto-loads `~/.config/ws/init.lua` (if present) and `<workspace>/.ws/ws.lua`.

### Workspace SDK Reference (`ws.*`)

| Module | Key Functions | Description |
|---|---|---|
| **System** | `ws.version()`, `ws.env(k, def)`, `ws.setenv(k, v)`, `ws.log/warn/error()` | Logging and environment variables |
| **Local Config** | `ws.local_config(defaults)` | Loads defaults merged with gitignored `.ws/local.lua` overrides |
| **Data & Files** | `ws.json.encode/decode()`, `ws.toml.encode/decode()`, `ws.fs.*` | JSON, TOML parsing, and filesystem operations |
| **Persistent State** | `ws.state.get(k)`, `ws.state.set(k, v)`, `ws.state.all()`, `ws.state.clear()` | Key-value store persisted across runs in `.ws/state.json` |
| **Host Exec** | `ws.host.info()`, `ws.host.exec(cmd, opts)` | Host details and sub-process execution (`capture`, `env`, `dir`) |
| **Interactive TUI** | `ws.ui.select()`, `ws.ui.multiselect()`, `ws.ui.input()`, `ws.ui.password()`, `ws.ui.confirm()`, `ws.ui.style()` | Rich interactive forms via `huh` and `lipgloss` (non-interactive fallback when `WS_NON_INTERACTIVE=1`) |
| **Subsystem Bridges** | `ws.config.*`, `ws.runtime.*`, `ws.container.*`, `ws.os.*`, `ws.volume.*`, `ws.storage.*`, `ws.template.*` | Direct programmatic control over `ws` internals |

### Custom Commands, Tasks, and Services

Register extensions in `<workspace>/.ws/ws.lua`:

```lua
-- Register a first-class top-level CLI command (e.g. `ws deploy`)
ws.command("deploy", {
  short = "Deploy project to staging or production",
  run = function(ctx)
    local target = ctx.flags.target or "staging"
    ws.log("Deploying to " .. target)
    ws.host.exec({ "git", "push", target, "main" })
  end,
})

-- Register a workspace task (run via `ws task lint`)
ws.task("lint", {
  description = "Run formatting and linter checks",
  run = function(ctx)
    ws.runtime.exec({ "cargo", "clippy", "--all-targets" })
  end,
})

-- Register a container background service (managed via `ws module [start|stop|status]`)
ws.service("metrics", {
  description = "Prometheus node exporter daemon",
  command = { "/usr/bin/node_exporter", "--web.listen-address=:9100" },
})
```
