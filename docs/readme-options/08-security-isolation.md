# ws

Every time you run `npm install`, `pip install`, or `cargo build` directly on your laptop, third-party build scripts run with full read access to your `~/.ssh`, `~/.aws`, and browser profile.

`ws` puts your development environment inside a fast, persistent container where:
- Your current project directory is mounted at `/workspace`.
- Your container's `/home/dev` lives in an isolated persistent volume—your host `~/.ssh` and credentials are never mounted unless you explicitly pass `--home-mode host`.
- GUI apps can run inside a nested Wayland compositor (`--gui sway`) isolated from the host session, so background host windows can't snoop on the container's clipboard or keystrokes.
- Network services bind to `127.0.0.1` by default.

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
## Quick Start

```bash
cd ~/Projects/untrusted-repo
ws run                     # Standard isolated workspace
ws run --sandbox strict    # Drop all capabilities, read-only rootfs
ws security audit          # Inspect isolation boundary, mounts, and ports
```

Works with your existing `podman`, `docker`, or `nerdctl` install, or uses its built-in `spod` runtime when no external engine is present.

## Documentation

- [Configuration & Sandbox Modes](../configuration.md)
- [Runtimes & Platform Support](../runtimes.md)
- [Backups & Verification](../backups.md)
- [Modules & Local Services](../server-modules.md)
- [Lua Scripting Reference](../LUA_API.md)
