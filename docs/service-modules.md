# Service modules

A service module is a declarative `module.toml` that packages something runnable into a workspace: OS packages to install, one or more background services to run inside the container, tasks, published ports, and defaults — all expanded into ordinary ws config when the module is enabled. No Go code, no registration: a directory with one TOML file is a module. Forgejo + CI runner + registry, Ollama, sccache, the OCI registry, the SSH backup vault, the static site server, and the ws web dashboard itself are all modules.

Service modules are one of three module kinds sharing one discovery model:

| Kind | Definition | Package docs |
|---|---|---|
| **Service modules** (this doc) | `module.toml` — packages, services, tasks, ports | [server-modules.md](server-modules.md) for the shipped set |
| Runtime modules | `runtime.toml` — teaches ws a container engine | [runtime-modules.md](runtime-modules.md) |
| OS modules | `os.toml` + Containerfile — a workspace OS image | [os-modules.md](os-modules.md) |

## Discovery

Definitions load in ascending precedence (later wins by name):

1. builtin: `templates/modules/<name>/module.toml` (embedded in the ws binary)
2. user: `~/.config/ws/modules/<name>/module.toml`
3. workspace: `.ws/modules/<name>/module.toml`

```bash
ws module list          # table: STATUS, MODULE, ACCESS URL, SOURCE, DESCRIPTION
ws module info <name>   # the fully parsed definition
```

Unlike runtime and OS modules, a `module.toml` that fails to parse is
**silently skipped** — there is no load-time validation. If your module does
not appear in `ws module list`, the TOML is malformed: check it with
`ws module info <name>` after fixing, and mind that a module with no `name`
key takes its directory's name.

## Schema

```toml
name = "mydaemon"            # defaults to the directory name
description = "What it does" # shown in ws module list/info
packages = ["mydaemon"]      # appended to the OS install line (see below)
requires = []                # PARSED BUT NOT ENFORCED — document, don't rely
optional = []                # packages installed only if present (e.g. gpu)
default_port = "9090"        # published host port when the user enables none
default_exposure = "localhost"  # localhost | lan
data_paths = ["~/.mydaemon"] # state paths: shown in status, checked by the
                             #   security audit; add them to [backup].sources
                             #   yourself if you want them archived
platforms = ["linux"]        # GOOS allowlist; empty = all (enable-time gate)
requires_features = ["kvm"]  # host capability gate: kvm fuse tun gpu dri
                             #   nvidia_cdi audio pulseaudio pipewire wayland
                             #   (unknown feature = refused enable, fail closed)

[packages_overrides.apt]     # per-package-manager package lists; keys match
mydaemon = "mydaemon-tools"  #   the OS module's package_manager (apt, pacman,
                             #   dnf, apk); wins over `packages` when present

[params]                     # module parameter defaults; overridable from
port = "9090"                #   [modules.<name>.params] in config.toml
data_dir = "~/.mydaemon"
exposure = "localhost"

[services.mydaemon]          # a background process run INSIDE the container
description = "My daemon"
port = "{{port}}"            # published as <port>:<port>
protocol = "http"            # http (default) | https | ssh | tcp — picks the
                             #   health probe; a service with no port and no
                             #   health_url is probed as a live process
exposure = "{{exposure}}"    # localhost | lan
bind_ip = ""                 # explicit bind override (rarely needed)
access_url = "http://localhost:{{port}}/"  # optional, shown by ws module status
health_url = "http://{{bind_addr}}:{{port}}/health"  # probed by ws module check
data_paths = ["~/.mydaemon"]
auto_start = true            # start when the container starts (default true)
depends_on = []              # PARSED BUT NOT ENFORCED — see "Ordering" below
env = { MYDAEMON_PORT = "{{port}}" }
command = ["mydaemon", "--port", "{{port}}"]        # string or [argv]; a string
                                                    # with shell metachars runs
                                                    # under sh -c

[tasks.dump]                 # a ws task ("ws task dump"), host or container
description = "Dump mydaemon state"
target = "container"         # host (default) | container
command = "mydaemon dump > /workspace/.ws/dump.sql"

[remote]                     # makes the module consumable from OTHER ws
port = "9090"                # workspaces over the LAN via [remotes.<n>]
[remote.env]
MYDAEMON_URL = "http://{{host}}:{{port}}"
```

### What a module expands into

Enabling a module (`ws module enable <name>`, a profile's `uses = [...]`, or
the bootstrap wizard) writes `[modules.<name>]` into `.ws/config.toml`. On
every load, the enabled module's definition is merged into ordinary config:

- `packages` are appended to the profile's install line (`update_command`) —
  the OS module's `package_manager` picks the prefix (`apt-get install -y`,
  `pacman -S --needed`, ...), so the same module installs on every OS. They
  install when that line runs — at container creation with
  `update_on_create = true`, or on demand via `ws run --update` — not at
  enable time.
- each `[services.<s>]` becomes a `[services.<s>]` entry: started inside the
  container by `ws module start`, auto-started with the container, pidfile
  `/tmp/ws-svc-<s>.pid`, log `/tmp/ws-svc-<s>.log`.
- `port` is published (`-p`) according to `exposure`: `localhost` binds
  127.0.0.1, `lan` binds 0.0.0.0 — the bind surfaces as `{{bind_addr}}`.
- `tasks` merge into the workspace tasks.

Explicit config always wins: `[services.mydaemon]` written by hand in
`config.toml` overrides the module's field by field, and
`[modules.<name>] port`/`exposure`/`params` override the module's defaults.

### Interpolation

Inside `command`, `env`, `access_url`, `health_url`: `{{port}}`,
`{{exposure}}`, `{{bind_addr}}` (127.0.0.1 or 0.0.0.0 per exposure), and
every `[params]` key (`{{data_dir}}`, ...). In `[remote.env]`: `{{host}}` and
`{{port}}` of the remote appliance.

## Lifecycle

```bash
ws module enable mydaemon [--port 9091] [--exposure lan]  # activate for this workspace
ws module start|stop|restart mydaemon [...]               # service control (in container)
ws module status                                          # live health of configured modules
ws module check [mydaemon ...]                            # probe now (HTTP, SSH banner, TCP)
ws module logs mydaemon [-f]                              # /tmp/ws-svc-<s>.log
ws module disable mydaemon                                # deactivate (data kept)
```

## Ordering

`depends_on` is parsed but **not enforced** — there is no scheduler. The
shipped idiom is a readiness wait-loop in the dependent's command (see
`forgejo-runner`, which polls Forgejo's `/api/v1/version` before
registering):

```toml
command = ["sh", "-c", "until curl -s http://{{bind_addr}}:{{port}}/ready >/dev/null 2>&1; do sleep 1; done; exec mydaemon-worker"]
```

## Authoring walkthrough

Build a module for a small HTTP service — from nothing to a running,
health-checked service. Everything happens inside your workspace; nothing
needs a ws rebuild.

1. **Create the module directory and definition** —
   `.ws/modules/hello/module.toml`:

   ```toml
   name = "hello"
   description = "Tiny HTTP hello service (module tutorial)"
   packages = ["python3"]
   default_port = "8199"
   default_exposure = "localhost"
   data_paths = ["~/.hello"]

   [params]
   port = "8199"
   exposure = "localhost"

   [services.hello]
   description = "Tiny HTTP hello service"
   port = "{{port}}"
   exposure = "{{exposure}}"
   health_url = "http://{{bind_addr}}:{{port}}/"
   data_paths = ["~/.hello"]
   command = ["python3", "-m", "http.server", "{{port}}", "--bind", "{{bind_addr}}"]

   [tasks.hello-greet]
   description = "Greet from inside the container"
   target = "container"
   command = "echo hello from $(hostname)"
   ```

2. **Verify discovery** (the SOURCE column must say `workspace`):

   ```bash
   ws module list
   ws module info hello
   ```

   If `hello` is missing, the TOML failed to parse — see the note under
   Discovery.

3. **Enable it.** The enable step enforces `platforms` and
   `requires_features` (this module has neither):

   ```bash
   ws module enable hello
   ```

   This writes `[modules.hello] enabled = true` into `.ws/config.toml` and
   adds `python3` to the container's install list.

4. **Apply and run.** The service's port is baked in at container creation,
   so recreate if the container predates the enable (`ws run` offers this
   when config drifts, or pass `--recreate`), then:

   ```bash
   ws module start hello
   ws module status          # waits for health_url to answer
   curl http://localhost:8199/
   ws module logs hello
   ws task hello-greet
   ```

   `python3` ships in every ws OS image, so the package list here is
   belt-and-braces — a module needing anything less common installs it on
   the next update run.

5. **Iterate.** Edits to `module.toml` apply on the next ws invocation —
   re-run `ws module info hello` to check the parse, `ws module restart
   hello` to pick up command changes.

Commit `.ws/modules/hello/module.toml` with the workspace so the whole team
gets the service; move it to `~/.config/ws/modules/hello/` to reuse it
across workspaces; upstream it into `templates/modules/hello/` (plus a
`module_test.go` fixture entry) to ship it in the binary — see
[CONTRIBUTING.md](../CONTRIBUTING.md). There is no `ws module export` (the
eject command covers runtime/OS templates only) — copy the file by hand.

## Gotchas

- **A service command that binds loopback only** cannot be reached through a
  published port; front it with socat exactly like the `sccache` module does.
- **Health probing** is protocol-aware: HTTP (a 401 still counts as alive),
  SSH banner, or TCP connect — and a service with no port and no
  `health_url` is probed as a live daemon process instead.
- **Lua `ws.service()`** (see [scripting.md](scripting.md)) registers
  services into the same lifecycle and appears in `ws module status` — but
  it is config-side, not a module; a module is the right home for anything
  reusable across workspaces.
- **Builtin edits need a rebuild**: `templates/modules/` is embedded in the
  binary. The workspace and user layers exist precisely so you never have to.
