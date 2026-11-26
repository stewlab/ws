# ws

A standalone container and workspace manager packed into a single static binary.

## Why does `ws` exist?

| Tool | What's great | What's frustrating | How `ws` handles it |
| :--- | :--- | :--- | :--- |
| **Distrobox / Toolbx** | Fast, feels like host | Shares your host `$HOME` by default (container scripts can read `~/.ssh`) | Isolates `/home/dev` in a persistent volume by default (host `$HOME` is opt-in) |
| **Devcontainers** | Per-project configs | Tied to VS Code / Node.js CLI; heavy setup | Single static binary with a built-in terminal UI (`ws`) and web UI (`ws web`) |
| **Raw Podman / Docker** | Total control | Requires installing a runtime first; lots of long flags for GPU/Wayland/volumes | Orchestrates Podman/Docker/nerdctl if you have them, or falls back to its built-in `spod` runtime if you don't |

## Install (1-Click Copy)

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
## Get Started in 30 Seconds

```bash
cd ~/Projects/my-project
ws run
```

That's it. On first run, `ws` builds the workspace image, creates a persistent home volume, mounts your project at `/workspace`, and drops you into a shell.

## Documentation Index

- **[Configuration (`.ws/config.toml`)](../configuration.md)** — Profiles, mounts, Wayland GUI modes, and network exposure.
- **[Runtimes & OS Support](../runtimes.md)** — Podman, Docker, nerdctl, built-in `spod`, and multi-arch emulation.
- **[Backups](../backups.md)** — Backing up workspaces (`ws backup`), home volumes (`ws volume backup`), and Borg/Rclone setups.
- **[Services & Modules](../server-modules.md)** — Optional built-in services (Forgejo, Ollama, Borg, sccache).
- **[Lua Scripting](../LUA_API.md)** — Extending `ws` with `.ws/scripts/*.lua`.
