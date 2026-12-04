# ws

A standalone workspace & container manager: declarative TOML profiles, multi-OS images (Arch, Ubuntu, Fedora, Alpine, FreeBSD), GUI apps as native windows, persistent volumes, backups, and composable server services — on podman, docker, nerdctl, Apple `container`, or the embedded `spod` engine.

## Quick start

**Install** — archives for every platform ship on [releases](https://github.com/stewlab/ws/releases/latest) as `ws-<os>-<arch>.tar.gz` (Windows: `.zip`) with a `checksums.txt`. The binary is a single static executable — put it on your `PATH`:

macOS (Apple Silicon; Intel swaps `arm64` for `amd64`):

```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws/releases/latest/download/ws-darwin-arm64.tar.gz | tar -xzOf - ws-darwin-arm64 > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

Linux (`amd64` shown; `arm64`, `riscv64`, `386`, `arm` likewise):

```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws/releases/latest/download/ws-linux-amd64.tar.gz | tar -xzOf - ws-linux-amd64 > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

Windows (PowerShell; the archive carries the platform-suffixed name — rename it; ARM machines swap `arm64`):

```powershell
$dir = "$env:LOCALAPPDATA\Programs\ws"
Invoke-WebRequest https://github.com/stewlab/ws/releases/latest/download/ws-windows-amd64.exe.zip -OutFile "$env:TEMP\ws.zip"
Expand-Archive -Force "$env:TEMP\ws.zip" $dir
Move-Item -Force "$dir\ws-windows-amd64.exe" "$dir\ws.exe"
# $dir is not on PATH by default; registers it for future terminals
$path = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($path -split ';') -notcontains $dir) { [Environment]::SetEnvironmentVariable('Path', "$dir;$path", 'User') }
```

**If `ws` isn't found after install**, `~/.local/bin` isn't on your `PATH`. Run the line for your shell, then reopen the terminal:

```sh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc   # Zsh (macOS default, common on Linux)
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc  # Bash (default on most Linux distros)
```

**Create and enter a workspace** (the only two commands you need):

```sh
cd ~/Projects/my-project
ws init    # interactive wizard → .ws/config.toml
ws run     # build (first time), start, and attach
```

Default OS is Ubuntu on your native architecture. Fresh configurations default to private networking on external runtimes and host networking on the embedded spod engine. Starter templates scaffold purpose-built workspaces: `ws init --template minimal|dev|rust|python|desktop|server`. On Linux, `ws doctor` also checks the user-namespace permission the embedded engine needs — Ubuntu 23.10+ restricts it by default (see [docs/runtimes.md](docs/runtimes.md)).

## Screens

| Terminal UI | Setup wizard |
|---|---|
| ![Terminal UI dashboard](docs/screenshots/readme-tui.png) | ![Interactive init wizard](docs/screenshots/readme-init.png) |

## Commands

Every command documents itself — `ws --help`, `ws <command> --help`.

**Workspaces**

| Command | Description |
|---|---|
| `ws run [profile] [-- cmd]` | Start or attach to a container workspace session |
| `ws start [profile]` | Start the container in the background without attaching |
| `ws stop` | Stop the running workspace container |
| `ws status [-j]` | Runtime, image, and container state for a profile |
| `ws logs [-f] [-s <service>]` | Container, app, or service logs |
| `ws recreate` | Recreate container from image (drops container, keeps home volume) |
| `ws rename <name>` | Rename the workspace container and update the configuration |
| `ws rm` | Stop and remove (retained in storage trash for spod) |
| `ws clean` | Remove container, image, cached template exports, and storage trash |

**Setup & configuration**

| Command | Description |
|---|---|
| `ws init` | Interactive setup wizard to configure container OS, GUI, and isolation |
| `ws bootstrap` | Run the interactive bootstrap wizard from `.ws/config.toml` or `.ws/ws.lua` |
| `ws config` | Inspect, get, set, or edit TOML configuration |
| `ws migrate` | Rewrite deprecated config keys to their canonical form |
| `ws doctor` | One-pass preflight: config, runtime, connection, paths, OS, modules |
| `ws token` | Show or rotate the shared workspace access token |

**Images, templates & modules**

| Command | Description |
|---|---|
| `ws os` | List, build, and export workspace OS images |
| `ws template` | Manage and export embedded Containerfiles, configs, and kiosk scripts |
| `ws runtime` | Discover, inspect, and export container runtime modules |
| `ws module` | Discover, inspect, enable, and manage container modules |
| `ws qemu` | Inspect and manage rootless QEMU user-mode sysroots |

**Services, exposure & security**

| Command | Description |
|---|---|
| `ws expose <svc> <localhost\|lan>` | Set network exposure scope for a module or all modules |
| `ws security` | Audit workspace security posture, exposure, and isolation boundaries |
| `ws task` | List or execute workspace tasks from `.ws/config.toml` or `.ws/ws.lua` |

**Backups & data**

| Command | Description |
|---|---|
| `ws backup` | Back up workspace sources with Borg and Rclone (`--dry-run` rehearses) |
| `ws backup-verify` | Verify Borg backup repository integrity |
| `ws volume` | Inspect, list, back up, and restore container persistent volumes |
| `ws storage` | Back up and restore the embedded engine's container storage |

**Interfaces & internals**

| Command | Description |
|---|---|
| `ws` / `ws tui` | Interactive Terminal UI (dashboard, operating systems, templates) |
| `ws web` | Browser dashboard + console (authenticated; default `:8484`) |
| `ws lua` | Run a standalone Lua script, evaluate an expression, or start a REPL |
| `ws remote` | Manage consume-only remote ws appliance connections across the LAN |
| `ws spod` | Standalone, rootless, daemonless OCI containers (embedded engine) |
| `ws wasm` | WebAssembly (wasm32) compilation and browser container export helpers |
| `ws version` | Print detailed version information |

GUI apps run as native windows: `ws run --gui x11 -- xeyes` (Linux socket / macOS XQuartz).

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

**Using ws** — [configuration reference](docs/configuration.md) (every key, network modes, profiles) · [GUI apps on macOS](docs/macos-gui.md) · [macOS setup](docs/macos-setup.md) · [backups](docs/backups.md) · [storage & volumes](docs/storage.md) · [security](docs/security.md)

**Extending** — [service modules](docs/service-modules.md) · [server appliance](docs/server-modules.md) · [runtime modules](docs/runtime-modules.md) · [OS modules](docs/os-modules.md) · [Lua scripting](docs/scripting.md) · [Lua API](docs/LUA_API.md)

**Internals & operations** — [architecture](docs/architecture.md) · [runtimes & engines](docs/runtimes.md) · [OS images & emulation](docs/os-images.md) · [building from source](docs/building.md) · [web UI](docs/web.md) · [migration](docs/migration.md)

> `--distro` / `distro = "..."` are deprecated aliases for `--os` / `os = "..."` — accepted on load, never written back.
