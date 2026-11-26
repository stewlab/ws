# Architecture & Comparison

## Key Features

- **Flexible Runtime Support**: Works with `podman`, `docker`, `nerdctl`, or the built-in `spod` convenience runtime (included so you can run containers out-of-the-box without installing an external runtime).
- **Cross-Platform**: Release binaries for Linux, macOS, Windows, and FreeBSD (`amd64` and `arm64` each).
- **Multi-OS Templates**: Built-in templates for Arch Linux, Ubuntu, Fedora, Alpine, and FreeBSD.
- **Extensible Export Model**: Eject embedded templates and package lists (`packages.txt`) to customize OS images locally.
- **Three-Tier Backup & Restore**: Distinct, non-overlapping backup scopes: `ws backup` (encrypted Borg + Rclone backups of workspace directories & service state), `ws volume backup` (tarball snapshot of a container's persistent home volume), and `ws storage backup` (full archive of the `spod` store).
- **Self-healing runs**: resilient device node handling (e.g. dynamic sound cards), automatic container recovery, and signal forwarding for clean Ctrl+C handling.
- **Display Isolation**: Nested Wayland compositors (Sway, Labwc, Cage) with bidirectional clipboard sync, plus X11 passthrough on Linux and macOS (XQuartz) via `gui_mode = "x11"`.

## Why `ws`? (Architecture & Comparison)

`ws` combines per-project development environments, container management, and server services into a single standalone binary:

1. **Single Static Binary**:
   - Ships as a single static binary on Linux (`musl`) and native binaries on macOS, Windows, and FreeBSD that include:
     - Support for `podman`, `docker`, and `nerdctl`, plus the built-in [`spod`](https://github.com/stewlab/spod) runtime as a lightweight, zero-setup default when no external runtime is installed.
     - A pure-Go Lua 5.1 scripting runtime ([`gopher-lua`](https://github.com/yuin/gopher-lua)).
     - An interactive Terminal UI ([`bubbletea`](https://github.com/charmbracelet/bubbletea)) and built-in Web UI server (`ws web`).
     - Integrated Borg + Rclone backup and verification commands.
     - Composable service modules (Forgejo, CI Runner, Ollama, sccache, OCI Registry).
2. **Works With Your Existing Runtimes or Standalone**:
   - On Linux, macOS, Windows, and FreeBSD, `ws` works seamlessly with `podman`, `docker`, and `nerdctl`.
   - If you don't have a container runtime installed (or want a lightweight, daemonless option on Linux), the built-in `spod` runtime works out of the box with zero setup.
3. **Desktop Workspaces & Server Services**:
   - On a workstation or laptop: isolated multi-OS development environments (Arch, Ubuntu, Fedora, Alpine, FreeBSD) with optional Wayland GUI compositors and persistent home volumes.
   - On a home server: a single `.ws/config.toml` file manages Git & CI/CD (Forgejo), local LLMs (Ollama), build caches (`sccache`), and Borg backups.

| Tool Category | Examples | How They Work | Key Differences vs. `ws` |
|---|---|---|---|
| **Daemon Containers** | Docker, Podman Desktop | System-wide background daemons (`dockerd`, sockets). | Requires separate daemon installation and socket permissions; no built-in TUI/Web dashboard, Wayland compositor isolation, or backup orchestration. |
| **Container Wrappers** | Distrobox, Toolbx | Shell scripts wrapping host `podman` or `docker`. | Not self-contained (requires pre-installed runtime); lacks declarative project config (`.ws/config.toml`), Wayland compositor isolation, and service/appliance management. |
| **Dev Environments** | Devcontainers, Codespaces | Spec-based environments built on Node.js CLI & Docker. | Tied to specific editors or cloud providers; requires Docker daemon; does not manage homelab services, CI runners, or Borg/Rclone backups. |
| **Homelab Web Stacks** | CasaOS, Umbrel, Cosmos | Multi-container web operating system dashboards. | Designed to take over an entire machine; cannot be checked into a project repo or run as an isolated per-project developer workspace. |
| **Package Managers** | Nix, Devbox, Flox | Package-level isolation via the Nix store. | Isolates binaries and `$PATH` only—no Linux namespace isolation, no Wayland GUI isolation, cannot run full multi-distro container rootfses or volume snapshots. |
