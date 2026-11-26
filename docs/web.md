# Web UI, Zero-Touch Project Websites & WebAssembly

## 1. `ws web` Dashboard (`:8484`)

Launch the built-in HTTP server to inspect runtime metrics, composable services, and security posture with full TUI parity:

```sh
ws web                    # Starts server on http://127.0.0.1:8484
ws web --exposure lan     # Starts server on http://0.0.0.0:8484
```

API endpoints provided:
- `GET /api/v1/status` — Live container status, image, volume path, runtime engine
- `GET /api/v1/services` — Service health and port status
- `GET /api/v1/modules` — Discovered modules and configuration
- `GET /api/v1/security` — Security audit findings and isolation boundary
- `GET /api/v1/config` — Raw and parsed TOML configuration
- `POST /api/v1/action` — Start or stop the workspace container from the Web UI
- `POST /api/v1/exec` — Execute shell commands inside the running workspace container from the browser terminal

## 2. Zero-Touch Dynamic `index.html`

Generate a standalone project website in the workspace root:

```sh
ws init --site            # Scaffolds dynamic index.html alongside .ws/config.toml
```

- **Dynamic Markdown Loader**: Automatically loads `README.md`, `docs/*.md`, and any linked `.md` documents via client-side `fetch()` with copy buttons on all code blocks.
- **GFM Alert Rendering**: Full support for GitHub Alerts (`> [!NOTE]`, `> [!TIP]`, `> [!IMPORTANT]`, `> [!WARNING]`, `> [!CAUTION]`).
- **Config & Service Explorer**: Interactive configuration builder for `.ws/config.toml` with composable module toggles.
- **Container Terminal**: Execute live shell commands inside your running container when served via `ws web`, or inspect workspace state offline.

## Running Containers in the Browser (`ws web` vs. `wasm32`)

Two ways to interact with containers from a web browser:

1. **Live Container Terminal via `ws web` (Recommended)**:
   - Run `ws web` on your workstation or server and open `http://127.0.0.1:8484` → **Container Terminal**.
   - Commands you type execute directly inside your real Linux container (`POST /api/v1/exec`), and the **Web TUI Dashboard** lets you start/stop the container (`POST /api/v1/action`).
2. **Static Browser Emulation via `container2wasm` (`wasm32`)**:
   - Standard Linux containers use Linux kernel namespaces (`clone`/`unshare`/`cgroups`), which do not exist inside a browser tab's sandbox.
   - To run an OCI container purely client-side on a static web host (like GitHub Pages) with no backend server, `ws wasm export` uses [`container2wasm`](https://github.com/ktock/container2wasm) (`c2w`) to package a container image alongside a WebAssembly CPU emulator (TinyEMU/Bochs compiled to Wasm) that boots a full guest kernel inside the browser:
   ```sh
   # Export an OCI image to a standalone browser Wasm VM bundle
   ws wasm export --image alpine:latest -o container.wasm

   # Or compile the ws config/audit WebAssembly module (GOOS=js GOARCH=wasm)
   ws wasm build -o ws.wasm
   ```
