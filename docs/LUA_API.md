# ws Lua API Reference

`ws` embeds a pure-Go Lua 5.1 runtime powered by [`gopher-lua`](https://github.com/yuin/gopher-lua). It provides full access to container operations, host execution, filesystem access, serialization, and interactive UI components.

---

## 1. Execution Modes

### Standalone Script Runner
Execute any standalone Lua script:
```bash
ws lua script.lua arg1 arg2
```

### Shebang Support
Scripts can be executed directly as executables:
```lua
#!/usr/bin/env -S ws lua
print("Current workspace container:", ws.config.resolve().container_name)
```

### Inline Evaluation
Evaluate a Lua snippet from the command line:
```bash
ws lua -e 'print("Host OS:", ws.host.info().os, "Runtime:", ws.runtime.detect().name)'
```

### Interactive REPL
Launch an interactive REPL session with auto-printing of expression results:
```bash
ws lua
# Or drop into REPL after evaluating:
ws lua -i -e 'c = ws.config.resolve()'
```

### Workspace Script (`.ws/ws.lua`)
When `ws` runs in a workspace, it automatically loads:
1. `~/.config/ws/init.lua` (user-global extensions, if present)
2. `<workspace>/.ws/ws.lua` (workspace-specific tasks, services, and hooks)

---

## 2. Global `ws` Namespace

### Core Utilities

#### `ws.version()` -> `table`
Returns version and build metadata:
```lua
local v = ws.version()
print(v.version, v.go_version, v.commit, v.built, v.os, v.arch)
```

#### `ws.env(key, [default])` -> `string|nil`
Reads an environment variable from the host process:
```lua
local port = ws.env("PORT", "8080")
```

#### `ws.setenv(key, val)`
Sets an environment variable in the host process:
```lua
ws.setenv("BORG_RELOCATED_REPO_ACCESS_IS_OK", "yes")
```

#### `ws.log(msg)` / `ws.warn(msg)` / `ws.error(msg)`
Formatted logging to stdout and stderr with the standard `[ws]` prefix.

#### `ws.local_config(defaults)` -> `table`
Merges gitignored machine-specific settings from `.ws/local.lua` over `defaults`:
```lua
local cfg = ws.local_config({
  backup_host = "10.0.0.241",
  backup_path = "/srv/backups",
})
```

---

## 3. Extensibility & Registrations

### `ws.task(name, spec)`
Registers a named task invocable via `ws task <name> [args...]`:
```lua
ws.task("ssh-setup", {
  description = "Install SSH key on backup server",
  run = function(ctx)
    local host = ctx.flags.host or "10.0.0.241"
    ws.host.exec({ "ssh-copy-id", host })
  end,
})
```

`ctx` contains:
- `ctx.args`: Positional arguments table (1-indexed).
- `ctx.flags`: Parsed flag options table (e.g. `--repo foo` -> `ctx.flags.repo`).

### `ws.command(name, spec)`
Registers a top-level CLI command on `ws` (e.g. `ws my-cmd`):
```lua
ws.command("backup", {
  short = "Back up sources to remote Borg repository",
  run = function(ctx)
    -- ...
  end,
})
```

### `ws.service(name, spec)`
Registers a background container service managed via `ws module start|stop|status` (or `ws service`):
```lua
ws.service("ollama", {
  description = "Local LLM server with GPU passthrough",
  command = { "ollama", "serve" },
  port = "11484",
  exposure = "localhost", -- "localhost" (127.0.0.1) or "lan" (0.0.0.0)
  env = { OLLAMA_HOST = "127.0.0.1:11484" },
})
```

### `ws.bootstrap(fn)`
Registers the interactive onboarding handler triggered by `ws bootstrap` or `ws init --template <name>`:
```lua
ws.bootstrap(function()
  local choice = ws.ui.select({
    title = "Select deployment target:",
    options = { "local", "staging", "prod" },
  })
  local state = ws.state.get()
  state.target = choice
  ws.state.set(state)
end)
```

---

## 4. Sub-Modules

### `ws.host`
Host execution and system details:
- `ws.host.info()`: returns `{ os, arch, hostname, home, workspace }`.
- `ws.host.exec(cmd, [opts])`: executes command on the host. `opts` table can specify `{ env, dir, capture, ignore_error }`. Returns `{ code, stdout, stderr }`.

### `ws.container`
Workspace container interaction:
- `ws.container.status([profile])`: returns `{ name, image, os, runtime, exists, running, status, needs_recreate }`.
- `ws.container.start([profile])`: starts the persistent container in the background.
- `ws.container.stop([profile])`: stops the container.
- `ws.container.clean([profile], [keep_image])`: removes the container.
- `ws.container.exec(cmd, [opts])`: executes command inside the workspace container.

### `ws.runtime`
Container engine detection:
- `ws.runtime.detect([preference])`: returns `{ name, bin, uid, gid, username, home, has_dri, has_kvm, has_nvidia, has_wayland }`.

### `ws.config`
TOML configuration access:
- `ws.config.load([path])`: loads and parses `config.toml`.
- `ws.config.resolve([profile])`: resolves profile defaults into a flattened configuration table.
- `ws.config.save(tbl, [path])`: serializes and writes configuration to disk.

### `ws.state`
Persistent workspace state storage (`.ws/state.json`):
- `ws.state.get()`: loads state JSON as a Lua table.
- `ws.state.set(tbl)`: saves Lua table to `.ws/state.json`.

### `ws.ui`
Terminal prompt and TUI widgets (powered by Charmbracelet `huh` and `lipgloss`):
- `ws.ui.select({ title, description, options, default })`: single-choice select prompt.
- `ws.ui.multiselect({ title, description, options, defaults })`: multiple-choice select prompt.
- `ws.ui.input({ title, description, placeholder, default })`: text input prompt.
- `ws.ui.password({ title, description })`: masked password prompt.
- `ws.ui.confirm({ title, description, default })`: yes/no confirmation prompt.
- `ws.ui.style({ bold, italic, fg, bg }, text)`: renders styled ANSI text.

### `ws.fs`
Filesystem helpers:
- `ws.fs.read(path)` -> `content, err`
- `ws.fs.write(path, content)` -> `ok`
- `ws.fs.exists(path)` -> `bool`
- `ws.fs.isdir(path)` -> `bool`
- `ws.fs.mkdir(path)` -> `ok`
- `ws.fs.glob(pattern)` -> `matches_tbl`
- `ws.fs.listdir(path)` -> `entries_tbl`

### `ws.json` & `ws.toml`
Data encoders and decoders:
- `ws.json.encode(val, [pretty])` / `ws.json.decode(str)`
- `ws.toml.encode(val)` / `ws.toml.decode(str)`
