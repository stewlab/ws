# ws(1)

`ws` — portable container and workspace manager.

## Synopsis

`ws` manages per-project container environments from a single static binary. It mounts your current directory into a persistent container (Arch, Ubuntu, Fedora, Alpine, or FreeBSD), isolates `/home/dev` in a dedicated volume, forwards Wayland GUI sockets when requested, and orchestrates `podman`, `docker`, `nerdctl`, or its built-in `spod` runtime.

## Installation

**Linux (`x86_64`)**
```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws-dev/releases/latest/download/ws-linux-amd64.tar.gz | tar -xzOf - > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

**Linux (`arm64` / `aarch64`)**
```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws-dev/releases/latest/download/ws-linux-arm64.tar.gz | tar -xzOf - > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

**macOS (`Apple Silicon / arm64`)**
```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws-dev/releases/latest/download/ws-darwin-arm64.tar.gz | tar -xzOf - > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

**macOS (`Intel / x86_64`)**
```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws-dev/releases/latest/download/ws-darwin-amd64.tar.gz | tar -xzOf - > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

**FreeBSD (`x86_64`)**
```bash
mkdir -p ~/.local/bin && curl -fsSL https://github.com/stewlab/ws-dev/releases/latest/download/ws-freebsd-amd64.tar.gz | tar -xzOf - > ~/.local/bin/ws && chmod +x ~/.local/bin/ws
```

**Windows (`PowerShell / x86_64`)**
```powershell
Invoke-WebRequest -Uri "https://github.com/stewlab/ws-dev/releases/latest/download/ws-windows-amd64.zip" -OutFile "$env:TEMP\ws.zip"; Expand-Archive -Force "$env:TEMP\ws.zip" "$HOME\.local\bin"
```

**WebAssembly (`wasm32` / Browser Container Export)**
```bash
ws wasm export --image alpine:latest -o container.wasm
```

### Ensure `~/.local/bin` is in your PATH

If running `ws` reports `command not found`, add `~/.local/bin` to your shell profile:

**Bash (`~/.bashrc`):**
```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && source ~/.bashrc
```

**Zsh (`~/.zshrc` — macOS default):**
```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc
```

**Fish (`~/.config/fish/config.fish`):**
```fish
fish_add_path ~/.local/bin
```
## Quick Start

```bash
cd ~/src/project
ws run                    # attach to interactive shell (builds image on first run)
ws run arch              # run an Arch workspace instead of the default Ubuntu
ws run -- cargo test      # run a command inside the workspace and exit
```

## Subcommands

| Command | Description |
| :--- | :--- |
| `ws` / `ws tui` | Launch interactive terminal UI |
| `ws init` | Configure `.ws/config.toml` interactively |
| `ws run [os] [-- cmd]` | Start and attach to workspace container |
| `ws start` / `ws stop` | Manage background container lifecycle |
| `ws status [--json]` | Show runtime, container, volume, and service status |
| `ws volume backup` | Archive the container's `/home/dev` volume to `.tar.gz` |
| `ws backup` | Run full workspace/service snapshot (optional Borg + Rclone) |
| `ws web` | Start token-authenticated local web UI and doc viewer |

## Manuals

- [Configuration & Profiles](../configuration.md)
- [Runtimes (`podman`, `docker`, `nerdctl`, `spod`)](../runtimes.md)
- [Backup & Recovery Guide](../backups.md)
- [Background Services & Modules](../server-modules.md)
- [Lua Scripting Reference](../LUA_API.md)
