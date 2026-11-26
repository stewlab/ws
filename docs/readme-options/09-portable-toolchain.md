# ws

Drop one static binary onto a fresh machine, laptop, or server and you have a complete container workspace manager—embedded Containerfiles, a terminal UI, a token-protected web dashboard, a Lua scripting engine, and a built-in container runtime (`spod`) if the machine doesn't already have Podman or Docker.

## Install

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
## What's Inside the Binary?

- **Workspace Manager:** Mounts your project at `/workspace` with a persistent `/home/dev` volume.
- **5 Built-in OSes:** Ubuntu (default, multi-arch), Arch, Fedora, Alpine, FreeBSD (`ws os list`); starter templates: `ws init --template minimal|dev|rust|python|desktop|server`.
- **Flexible Runtime Driver:** Uses `podman`, `docker`, or `nerdctl` if installed, or its built-in `spod` runtime out of the box.
- **Simple Backups:** `ws volume backup` for container home directories, `ws backup` for full Borg/Rclone snapshots.
- **TUI & Web UI:** Run `ws` for the terminal interface or `ws web` for the browser dashboard.

## Essential Commands

```bash
ws init              # Create a .ws/config.toml for the current project
ws run               # Build (if needed) and open an interactive shell
ws status            # Inspect container, volumes, and services
ws eject             # Copy embedded Containerfiles into .ws/ to customize them
```

## Topic Guides

- [Runtimes & Custom Engines](../runtimes.md)
- [Configuration & GUI Modes](../configuration.md)
- [Backups & Restore](../backups.md)
- [Services & Modules](../server-modules.md)
- [Lua API](../LUA_API.md)
