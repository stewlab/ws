# ws

Manage isolated development workspaces, Wayland GUI containers, and backups from the command line, an interactive terminal UI, or a local web dashboard.

```text
┌─ ws ─────────────────────────────────────────────────────────────────────────┐
│ Container: ws-my-app (Running)     OS: Ubuntu 24.04 (arm64)  Runtime: podman │
│ Workspace: ~/Projects/my-app -> /workspace                   Home: isolated  │
├──────────────────────────────────────────────────────────────────────────────┤
│ [r] Run / Attach Shell   [s] Stop Container   [b] Backup   [o] Switch OS     │
└──────────────────────────────────────────────────────────────────────────────┘
```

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
## Three Ways to Drive `ws`

1. **The CLI:**
   ```bash
   ws run                  # Enter workspace shell
   ws run arch             # Run Arch instead of the default Ubuntu
   ws volume backup        # Back up container /home/dev volume
   ```
2. **The Terminal UI (`ws` or `ws tui`):**
   Interactive keyboard/mouse dashboard for starting containers, switching OS distros, and inspecting storage.
3. **The Local Web Dashboard (`ws web`):**
   Starts a local server with a one-time access token so you can browse docs, inspect services, and run container commands from your browser.

## Full Documentation

- [Configuration & `.ws/config.toml`](../configuration.md)
- [Runtimes & Supported Operating Systems](../runtimes.md)
- [Backups & Restore Guide](../backups.md)
- [Composable Modules & Services](../server-modules.md)
- [Lua Scripting Reference](../LUA_API.md)
