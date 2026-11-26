# Migrating to runtime/OS modules

This release makes container engines and OSes declarative modules. **Nothing breaks**: every legacy spelling keeps working, warns once, and `ws config migrate` rewrites it.

## What changed for users

| Before | After |
|---|---|
| Runtimes hard-coded as podman/docker/nerdctl/spod | Declarative runtime modules (`ws runtime list`); ship your own in `.ws/runtimes/` |
| OSes fixed in Go (arch, ubuntu, fedora, alpine, freebsd) | OS modules (`ws os list` shows source); add yours in `.ws/container/os/<id>/` |
| `[remotes.<n>] forgejo_port/ollama_port/...` | `[remotes.<n>.services] <module> = "<port>"` — any module can declare a remote |
| `ws service check` alias "doctor" | `ws doctor` is a global preflight; service check keeps `check`/`test` |
| Volume helper image baked in | `[defaults] volume_helper_image` (default unchanged) |
| Engine-specific behavior keyed on names | Capability negotiation: unsupported requests fail with one actionable error |

## Known behavior changes (deliberate)

- Nested containers on runtimes without the `nested_unmask` capability (docker, nerdctl) now **fail fast** with an actionable error instead of sending `--security-opt unmask=all`, which those engines reject.
- Sandbox validation messages are capability-worded (no engine names).
- `ws volume`, `ws os restore`, `ws qemu`, and the `ws.volume.*` Lua bindings now honor the **configured** runtime — previously they re-detected and could silently use the embedded engine under `runtime = "docker"`.

## Migrate

```bash
ws config migrate           # diff of intended changes (dry run)
ws config migrate --write   # apply; original kept at config.toml.bak
ws config migrate           # confirm: "Nothing to migrate"
```

Deprecated keys (`distro`, `podman_mode`, the five legacy remote port keys, `runtime = "custom"`, `runtime = "<id>:<path>"`) load with a one-time warning per workspace until migrated. Aliases are not removed in patch releases; removals are announced in release notes first.

## Release notes (modules milestone)

- **New**: runtime modules (`ws runtime list/info/export/eject`), OS modules (`ws os list` with sources), `ws doctor` preflight, `ws config migrate`, per-GOOS capability overrides, `[defaults] volume_helper_image`, module `platforms`/`requires_features`/`packages_overrides`/`[remote]` sections.
- **Fixed**: `ws volume`, `ws os restore`, `ws qemu`, and `ws.volume.*` Lua honor the configured runtime; nested containers on incapable runtimes fail fast instead of sending rejected flags; the host ws binary is never bind-mounted into VM guests on macOS.
- **CI**: full suite on macOS (darwin job) alongside the Linux in-container suite; darwin argv goldens lock the macOS behavior.
- **Docs**: [runtime modules](runtime-modules.md), [OS modules](os-modules.md), [service modules](service-modules.md), [macOS setup](macos-setup.md), this migration guide.
