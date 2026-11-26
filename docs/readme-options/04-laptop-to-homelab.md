# ws

One static binary for two jobs:
1. **On your laptop/workstation:** Keep your host OS clean by running development toolchains and GUI apps inside isolated, per-project containers.
2. **On a home server or mini-PC:** Run self-contained services (like Forgejo Git, Ollama, or a Borg backup target) with built-in encrypted backups to local drives and cloud remotes.

No daemon required, no external dependencies to install.

## Quick Install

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
## Two Ways to Use `ws`

### As a Coding Workspace
```bash
cd ~/Projects/app
ws run                     # Interactive shell with ~/Projects/app at /workspace
ws run --gui sway         # Run GUI apps in a nested Wayland window
ws volume backup           # Save your container's /home/dev volume
```

### As a Self-Contained Server / Homelab Box
```bash
ws module enable forgejo   # Enable Git server module
ws module enable borg-sshd # Enable Borg SSH backup receiver
ws start                   # Start container and background services
ws backup --verify         # Create + verify Borg archive & sync via Rclone
ws web                     # Launch token-protected web dashboard
```

## Guides & Reference

- [Configuration & `.ws/config.toml`](../configuration.md)
- [Runtimes (`podman`, `docker`, `nerdctl`, and built-in `spod`)](../runtimes.md)
- [Backups (`ws backup` vs `ws volume backup` vs `ws storage backup`)](../backups.md)
- [Server Modules & Background Services](../server-modules.md)
- [Lua Scripting API](../LUA_API.md)
