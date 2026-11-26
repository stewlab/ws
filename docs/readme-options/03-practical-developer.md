# ws

`ws` gives every project on your machine its own clean Linux (or FreeBSD) environment without slowing you down.

Instead of installing twenty versions of Node, Rust, Python, and system libraries onto your laptop—or writing boilerplate `docker-compose.yml` files for every repo—you drop the `ws` binary in your `PATH` and run `ws run`.

## 1. Install `ws`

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
## 2. How Day-to-Day Work Looks

```bash
# 1. Enter any project directory
cd ~/Projects/my-service

# 2. Open a shell inside the container (your code is mounted at /workspace)
ws run

# 3. Need a GUI browser or IDE inside the container with its own clipboard?
ws run --gui sway

# 4. Want to back up your container home directory before experimenting?
ws volume backup
```

## What Makes `ws` Different?

- **Use any runtime (or none at all):** Works with `podman`, `docker`, and `nerdctl` on any OS. If you don't have a container engine installed, `ws` includes a built-in lightweight runtime (`spod`) so you don't have to install anything else.
- **Safe home directory by default:** Your container gets its own persistent `/home/dev` volume. A rogue npm script inside the container cannot read your host's `~/.ssh` or `~/.aws` credentials.
- **GUI support:** Run Linux GUI apps in a nested Wayland window (`--gui sway`/`labwc`) or straight on the host display — X11 on macOS via XQuartz (`--gui x11`, see docs/macos-gui.md).
- **Built-in backups:** Snapshot your container home volume (`ws volume backup`) or run automated Borg + Rclone encrypted backups (`ws backup`).

## Next Steps

- **[Configuration Guide](../configuration.md)** — Customizing `.ws/config.toml`, profiles, and mounts.
- **[Runtimes & OS Images](../runtimes.md)** — Switching between Arch, Ubuntu, Fedora, Alpine, and FreeBSD.
- **[Backups & Disaster Recovery](../backups.md)** — How `ws backup`, `ws volume backup`, and `ws storage backup` fit together.
- **[Services & Homelab Modules](../server-modules.md)** — Running Forgejo, Ollama, and Borg SSH.
- **[Lua Scripting](../LUA_API.md)** — Writing custom automation in `.ws/scripts/*.lua`.
