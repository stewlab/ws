# ws

A standalone workspace & container manager: declarative TOML profiles, multi-OS images (Arch, Ubuntu, Fedora, Alpine, FreeBSD), GUI apps as native windows, persistent volumes, backups, and composable server services — on podman, docker, nerdctl, Apple `container`, or the embedded `spod` engine.

## Quick start

**Install** — grab the archive for your platform from [releases](https://github.com/stewlab/ws/releases/latest) (`ws-<os>-<arch>.tar.gz`; Windows: `.zip`) into `~/.local/bin`:

```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws/releases/latest/download/ws-darwin-arm64.tar.gz | tar -xzOf - ws-darwin-arm64 > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

If `ws` is "command not found", add `~/.local/bin` to your `PATH`.

**Create and enter a workspace** (the only two commands you need):

```sh
cd ~/Projects/my-project
ws init    # interactive wizard → .ws/config.toml
ws run     # build (first time), start, and attach
```

Default OS is Ubuntu on your native architecture. Starter templates scaffold purpose-built workspaces: `ws init --template minimal|dev|rust|python|desktop|server`. On Linux, `ws doctor` also checks the user-namespace permission the embedded engine needs — Ubuntu 23.10+ restricts it by default (see [docs/runtimes.md](docs/runtimes.md)).

## Screens

| Terminal UI | Setup wizard |
|---|---|
| ![Terminal UI dashboard](docs/screenshots/readme-tui.png) | ![Interactive init wizard](docs/screenshots/readme-init.png) |

| Workspace status | Command reference |
|---|---|
| ![ws status output](docs/screenshots/readme-status.png) | ![ws --help overview](docs/screenshots/readme-help.png) |

## Everyday commands

```sh
ws                  # interactive TUI            ws web          # browser dashboard + console (127.0.0.1:8484)
ws run [-- cmd]     # start/attach session       ws status [-j]  # runtime, image, volume, drift
ws stop             # stop container             ws logs [-f]    # container/service logs
ws run --gui x11 -- xeyes   # GUI app as a native window (Linux socket / macOS XQuartz)
```

Every command documents itself — `ws --help`, `ws <command> --help`. Highlights: `ws doctor` (one-pass preflight: config, runtime, paths, OS, modules), `ws backup` (Borg/Rclone; rehearse with `--dry-run`), `ws volume backup|restore`, `ws module enable forgejo|ollama|sccache|registry`, `ws expose <svc> <localhost|lan>`, `ws task`, `ws lua`, `ws os|template|runtime export`, `ws security audit`, `ws wasm build`.

## Architectures

OS images are used at your host's native architecture when the OS publishes one (Ubuntu, Fedora, Alpine: real arm64). Arch publishes x86_64-only container images, so on arm64 hosts it runs under rootless qemu-user emulation — functional, but CPU-heavy work is several times slower and package operations need the emulation knobs baked into its image. For compile-heavy work on Apple Silicon stay on the default Ubuntu image (native arm64).

## Backups

```sh
ws backup --dry-run    # rehearse: prints exactly what would run, writes nothing
ws backup              # real run (Borg, encrypted; prompts for the repo passphrase)
ws backup-verify --quick
```

Configured in `[backup]` in `.ws/config.toml` (local path or `ssh://` repo, Rclone mirror). Guide: [docs/backups.md](docs/backups.md).

## Building from source

```sh
scripts/build.sh .            # container build → bin/ws (GOOS/GOARCH args cross-compile)
scripts/build.sh --target test .
make install                  # host build via Go 1.27+; see docs/building.md for zig cc/musl static
```

## Documentation

| Document | Contents |
|---|---|
| [docs/configuration.md](docs/configuration.md) | `.ws/config.toml` reference, network modes, GUI modes, profiles |
| [docs/macos-gui.md](docs/macos-gui.md) | GUI apps on macOS via XQuartz (setup, `xhost`, troubleshooting) |
| [docs/macos-setup.md](docs/macos-setup.md) | macOS runtimes, podman machine, emulation notes |
| [docs/os-images.md](docs/os-images.md) | OS templates, image customization, arch/emulation behavior |
| [docs/backups.md](docs/backups.md) | Backup scopes, verification, remote repos, mirrors |
| [docs/server-modules.md](docs/server-modules.md) | Forgejo/Ollama/sccache/registry modules, server appliance, remotes |
| [docs/service-modules.md](docs/service-modules.md) | The `module.toml` format: schema, discovery, authoring walkthrough |
| [docs/architecture.md](docs/architecture.md) | Design rationale, comparison vs Docker/Distrobox/Devcontainers |
| [docs/security.md](docs/security.md) | Localhost defaults, LAN exposure, sandbox levels, trash retention |
| [docs/storage.md](docs/storage.md) | Volumes, `home_mode`, failure handling |
| [docs/scripting.md](docs/scripting.md) + [docs/LUA_API.md](docs/LUA_API.md) | Lua SDK, tasks, bootstrap |
| [docs/building.md](docs/building.md) · [docs/runtimes.md](docs/runtimes.md) · [docs/runtime-modules.md](docs/runtime-modules.md) · [docs/os-modules.md](docs/os-modules.md) | Build, engine + module definition formats |
| [docs/web.md](docs/web.md) · [docs/migration.md](docs/migration.md) · [docs/readme-options/](docs/readme-options/) | Web UI, migration, alt README framings |

> `--distro` / `distro = "..."` are deprecated aliases for `--os` / `os = "..."` — accepted on load, never written back.
