# Runtime modules

A runtime module is a declarative `runtime.toml` that teaches ws how to drive a container engine: binary candidates, version probing, connection handling, capability flags, and the argv fragments for each operation. The embedded spod engine is the only native runtime; every other engine — podman, docker, nerdctl, Apple container, or one you write — is a module.

## Discovery

Definitions load in ascending precedence (later wins by id):

1. builtin: `templates/runtimes/<id>/runtime.toml` (embedded in the ws binary)
2. user: `~/.config/ws/runtimes/<id>/runtime.toml`
3. workspace: `.ws/runtimes/<id>/runtime.toml`

```bash
ws runtime list          # table: ID, NAME, SOURCE, PLATFORMS, BINARY
ws runtime info podman   # full parsed definition + resolved binary
ws runtime export podman # eject a builtin to .ws/runtimes/ for editing
ws runtime eject podman  # alias for export
```

Edits in `.ws/runtimes/<id>/` override the builtin for that workspace only; `~/.config/ws/runtimes/` applies user-wide. A broken definition fails discovery with the file and offending field named.

## Schema

```toml
id = "myengine"            # REQUIRED; must equal the directory name
name = "My Engine"         # display name
description = "..."
platforms = ["linux"]      # GOOS allowlist; default = all
auto_priority = 100        # auto-probe order, ascending (spod probes at 0)
binaries = ["myengine"]    # exec.LookPath candidates; default [id]

[version]                  # optional probe used to identify unknown binaries
args = ["--version"]
regex = 'myengine version ([0-9]+)\.([0-9]+)'
minimum = "1.0"

[connection]
mode = "local"             # local | socket | remote
env = ["MYENGINE_HOST"]    # when set, trusted verbatim; probing skipped
preflight = ["myengine", "info"]  # failure yields the module's hint

[capabilities]             # ALL default false; unknown key = warning
keep_id = true             # every capability maps to a required [args]
user_override = true       # fragment (validated at load)
port_publish = true
# keep_id_fallback = "--user {uid}:{gid}"   # used when keep_id = false

[capabilities.darwin]      # per-GOOS capability overrides
keep_id = false

[args]                     # argv fragments; {placeholders} typed
name = ["--name", "{name}"]
publish = ["-p", "{bind}:{host_port}:{container_port}"]

[ops]                      # standalone operations
inspect_container = ["inspect", "--format", "{{.State.Status}}"]
image_exists = ["image", "inspect", "{ref}"]
image_save_oci = ["save", "--format", "oci-archive", "{ref}", "{path}"]

[env]                      # env set on every invocation (usually empty)
```

Rules enforced at load:

- id must equal the directory name; platforms must be valid GOOS values
- an enabled capability whose required `[args]` fragment is missing = error
- an unknown `{placeholder}` in any fragment = error (typo protection)
- unknown `[ops]` key = error; unknown `[args]`/top-level key = warning (forward compatibility)

## Capability negotiation

ws never branches on engine names. When you request something the module cannot do (nested containers on a module without `nested_unmask`, `sandbox = "microvm"` without `microvm`, ports without `port_publish`), you get one actionable error naming the capability and the fix — never a silently-dropped flag.

## Auto selection

`runtime = "auto"` picks the native spod engine on Linux, then the discovered module with the lowest `auto_priority` that targets this platform and has a binary on PATH. Explicit `runtime = "<id>"` always wins. Legacy spellings keep working: `runtime = "podman:/path/to/bin"`, `runtime = "custom"`, `--runtime /path` (unidentified binaries get the docker-dialect definition, exactly as before; `ws config migrate` rewrites them).

## Authoring walkthrough

```bash
ws runtime export podman          # -> .ws/runtimes/podman/runtime.toml
$EDITOR .ws/runtimes/podman/runtime.toml
ws runtime list                   # SOURCE column shows "workspace"
ws doctor                         # resolution + connection check
```
