# ws

I got tired of two things: polluting my host OS with project-specific compilers and packages, and fighting Docker daemons or complex YAML files just to get a clean Linux shell on my code.

`ws` is a single binary that drops you into a persistent, isolated container workspace for whatever directory you're working in. Your project folder is mounted at `/workspace`. Your container's `/home/dev` is kept in its own volume so container scripts can't touch your host `~/.ssh` or `~/.gnupg` unless you ask them to.

If you already have `podman`, `docker`, or `nerdctl` installed, `ws` uses them. If you don't (or you're setting up a fresh machine), `ws` has a lightweight runtime (`spod`) baked right into the binary so it works out of the box.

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
## Using It

Go to any project folder and run `ws`:

```bash
cd ~/Projects/my-app
ws init          # optional: pick your OS (Arch, Ubuntu, Fedora, Alpine, FreeBSD)
ws run           # drops you into your container shell
```

Or just type `ws` with no arguments to open the terminal UI.

## Everyday Commands

```bash
ws               # Interactive terminal dashboard (TUI)
ws run           # Open a shell in the workspace container
ws run -- make   # Run a single command inside the container and exit
ws start / stop  # Start or stop the container in the background
ws status        # Check container state, mounts, and active services
ws web           # Open the local web dashboard & docs (token-protected)
ws backup        # Snapshot workspace & services (supports Borg + Rclone)
```

## Documentation

- [Runtimes & Platform Support](../runtimes.md) — Using Podman, Docker, nerdctl, or the built-in `spod` runtime.
- [Configuration (`.ws/config.toml`)](../configuration.md) — Profiles, Wayland GUI apps, mounts, and isolation modes.
- [Backups & Restore](../backups.md) — Backing up workspaces, container home volumes, and Borg/Rclone remotes.
- [Services & Modules](../server-modules.md) — Running Forgejo, Borg SSH, Ollama, or sccache inside a workspace.
- [Lua Scripting API](../LUA_API.md) — Automating builds and hooks with the built-in Lua runtime.
