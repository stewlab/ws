# ws

`ws` is a command-line tool and terminal UI for managing container workspaces. It lets you work inside clean, persistent Linux or FreeBSD containers per project without cluttering your host OS.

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
cd ~/Projects/my-project
ws run
```

- **Runtimes:** Works with `podman`, `docker`, and `nerdctl` on all platforms, and includes a built-in runtime (`spod`) so it works even if no other container tool is installed.
- **Operating Systems:** Ubuntu (default, multi-arch), Arch, Fedora, Alpine, FreeBSD (`ws run arch`, `ws run fedora`, etc.).
- **Storage:** Mounts your project directory at `/workspace` and keeps `/home/dev` in a separate persistent volume (`<container>-home`).
- **Backups:**
  - `ws backup` — backs up workspace configs, service data, and Borg/Rclone archives.
  - `ws volume backup` — exports your container's `/home/dev` volume to a `.tar.gz`.
  - `ws storage backup` — snapshots the entire `spod` image/container store.

## Documentation

| Guide | What it covers |
| :--- | :--- |
| **[Configuration](../configuration.md)** | `.ws/config.toml`, profiles, mounts, Wayland GUI modes, and sandbox settings |
| **[Runtimes & OS Images](../runtimes.md)** | Using Podman/Docker/nerdctl/spod, custom Containerfiles, and multi-arch emulation |
| **[Backups & Recovery](../backups.md)** | Local tarballs, encrypted Borg repositories, mounting archives, and Rclone sync |
| **[Services & Modules](../server-modules.md)** | Running Forgejo, Borg SSH, Ollama, sccache, and `ws web` |
| **[Lua Scripting](../LUA_API.md)** | Writing custom automation hooks and scripts with the built-in Lua runtime |
