# Server Appliances, Composable Modules & Forgejo

## Composable Modules & Server Infrastructure

`ws` includes a declarative, composable module architecture that turns any workspace or homelab appliance into a self-contained development, CI/CD, backup, and AI workstation with zero manual daemon management.

### Built-in Modules

Each built-in module provides overridable defaults and non-colliding default ports:

| Module / Service | Default Port | Exposure | Description | Health Endpoint | Data Paths |
|---|---|---|---|---|---|
| `borg-sshd` | `2284` | `localhost` | Secure SSH daemon for Borg backup repositories | `tcp://127.0.0.1:2284` | `/srv/backups/borg` |
| `forgejo` | `3084` | `localhost` | Forgejo Git forge and CI/CD web interface | `http://127.0.0.1:3084/api/healthz` | `~/.forgejo`, `.ws/backups` |
| `sccache` | `4284` | `localhost` | Distributed Rust / C / C++ compiler cache | `tcp://127.0.0.1:4284` | `~/.cache/sccache` |
| `registry` | `5084` | `localhost` | Private OCI Container Registry v2 | `http://127.0.0.1:5084/v2/` | `/var/lib/registry` |
| `sites` | `8084` | `localhost` | Static project site & documentation server | `http://127.0.0.1:8084/index.html` | `/workspace` |
| `web` | `8484` | `localhost` | `ws web` HTTP Dashboard & Telemetry API | `http://127.0.0.1:8484/api/v1/status` | — |
| `ollama` | `11484` | `localhost` | Ollama local LLM coding assistant server | `http://127.0.0.1:11484/api/tags` | `~/.ollama` |

The module format — every field of `module.toml`, the interpolation
vocabulary, and a from-scratch authoring walkthrough — is documented in
[service-modules.md](service-modules.md).

### Module Discovery & Override Precedence

1. **Built-in embedded modules**: `templates/modules/*/module.toml`.
2. **User global modules**: `~/.config/ws/modules/*/module.toml`.
3. **Workspace local modules**: `.ws/modules/*/module.toml`.
4. **Explicit `.ws/config.toml` overrides**: any values under `[modules.<name>]` or `[services.<name>]` override module defaults.

Manage modules via the CLI:

```sh
ws module list                                  # List all discovered modules and enabled state
ws module info forgejo                          # Inspect services, tasks, and data paths for forgejo
ws module enable forgejo                        # Enable forgejo module in .ws/config.toml
ws module enable ollama --port 11484 --exposure lan  # Enable with custom port and LAN exposure
ws module disable sccache                       # Disable module
```

## Server Appliances & Single-Purpose Containers

`ws` includes a production-ready appliance template for dedicated LAN servers (home lab mini-PCs, build boxes):

```bash
ws init --template server
ws bootstrap
```

The interactive onboarding wizard allows selective enablement of:
- **Borg Backup Vault (`borg-sshd`)**: Dedicated SSH daemon for `borg serve` over LAN.
- **Ollama LLM Server (`ollama`)**: Offline inference with model selection (`llama3.1:8b`, `qwen2.5-coder:14b`, `nomic-embed-text`) and GPU passthrough.
- **Distributed Build Cache (`sccache`)**: Shared compilation cache for Rust and C++ on port 4284.
- **Forgejo Server (`forgejo`)**: Lightweight self-hosted Git forge and CI runner.
- **LAN OCI Registry (`registry`)**: Local container image registry on port 5084.

### Running Single-Purpose Containers

Two architectural patterns for single-purpose containers (a dedicated Git forge, LLM server, backup vault):

**Pattern 1 — Dedicated Appliance Directories (per-service workspaces)** — recommended for long-running services and clean directory separation:

```bash
mkdir -p ~/appliances/forgejo && cd ~/appliances/forgejo
ws init --template server
# In .ws/config.toml, keep only the forgejo service and configure port 3000
ws start
```

Each appliance directory maintains its own `.ws/config.toml`, independent container (`ws-forgejo`), persistent volume (`ws-forgejo-home`), and port mapping, fully isolated from any other workspace.

**Pattern 2 — Multi-Profile Single Workspace (concurrent profiles)** — one `.ws/config.toml` declares multiple single-purpose profiles:

```toml
[profiles.forgejo]
container_name = "ws-forgejo"
ports = ["3000:3000"]
update_command = "sudo pacman -Syu --noconfirm --needed forgejo git git-lfs"

[profiles.forgejo.services.forgejo]
description = "Forgejo Git server"
port = "3000"
command = ["sh", "-c", "mkdir -p $HOME/.forgejo && forgejo web --work-path $HOME/.forgejo --port 3000"]

[profiles.ollama]
container_name = "ws-ollama"
ports = ["11434:11434"]

[profiles.ollama.services.ollama]
description = "Ollama LLM server"
port = "11434"
command = ["ollama", "serve"]
```

Start each single-purpose container independently:

```bash
ws start forgejo    # Starts ws-forgejo detached with Forgejo on port 3000
ws start ollama     # Starts ws-ollama detached with Ollama on port 11434
ws status           # Shows both containers running concurrently
```

### Managing Container Modules & Services (`ws module`)

Services defined in `[services.<name>]` in `.ws/config.toml` or via `ws.service()` in `.ws/ws.lua` (plus composable modules in `templates/modules/`) auto-launch when the container starts and are monitored by `ws`:

| Command | Description |
|---|---|
| `ws module status [profile]` | List all configured modules/services, auto-start status, ports, and live health |
| `ws module start [name...]` | Start one or more modules/services inside the running container (with pre-flight TCP port conflict detection) |
| `ws module stop [name...]` | Stop running modules/services inside the container |
| `ws module logs <name> [-f] [--tail N]` | Stream or view logs from a background module (`/tmp/ws-svc-<name>.log`) |
| `ws module check [name...]` | Run live health probes (HTTP, SSH banner, TCP socket) against workspace modules |
| `ws module list` | Discover and list composable catalog modules, default ports, and sources |
| `ws module info <name>` | Display full module schema, declared services, and parameters |
| `ws module enable <name>` | Enable a composable module in `.ws/config.toml` |
| `ws module disable <name>` | Disable a composable module in `.ws/config.toml` |

You can also press `[v]` inside the `ws tui` dashboard to verify and start all container background services interactively.

## Forgejo Git Appliance Setup & Best Practices

### 1. Database Selection: Why SQLite3?

Forgejo prompts for a database engine on initial launch (`http://localhost:3084`):
- **Recommended**: **SQLite3**
- **Why**:
  - **Zero Overhead**: Embedded directly inside Forgejo (`libsqlite3`); no background MySQL or PostgreSQL daemon consuming 300MB+ of system RAM.
  - **Zero Network Attack Surface**: The database is a single file (`~/.forgejo/data/forgejo.db`); no database port (3306 or 5432) is exposed to the container or network.
  - **Unified Backups**: The SQLite database resides on the persistent home volume (`ws-server-home`), so `ws volume backup` (or `ws task backup-forgejo`) creates an atomic snapshot of all repositories, issues, users, and database state without external database daemons.

### 2. First-Time Configuration
1. Open `http://localhost:3084` (or your host LAN IP if exposure is set to `lan`) in your browser.
2. Set **Database Type** to `SQLite3`.
3. Set **Database Path** to `/home/<user>/.forgejo/data/forgejo.db` (default).
4. Review **General Settings** (Instance Title, Server Domain `localhost`, HTTP Port `3084`).
5. (Optional) In **Administrator Account Settings** at the bottom, enter an admin username, password, and email. If omitted, the first registered user automatically becomes the administrator.
6. Click **Install Forgejo**.

### 3. Pushing Code to Repositories
After creating a repository in Forgejo:
- **HTTP Clone / Push** (simplest, zero SSH key setup required):
  ```bash
  git remote add origin http://localhost:3084/<username>/<repo>.git
  git push -u origin main
  ```
- **SSH Clone / Push**: add your SSH public key in Forgejo (Profile Settings → SSH / GPG Keys), then clone/push via SSH on the configured port.

### 4. Pre-configuring Forgejo CI (Forgejo Actions) & Runners
Forgejo ships native support for GitHub Actions-compatible CI pipelines (`.forgejo/workflows/*.yaml` or `.github/workflows/*.yaml`).

- **Server-Side Activation**: the `server` template automatically activates Actions and the Package/OCI Container Registry in `$HOME/.forgejo/custom/conf/app.ini`:
  ```ini
  [actions]
  ENABLED = true
  DEFAULT_ACTIONS_URL = github   # allows using community actions like actions/checkout@v4 directly

  [packages]
  ENABLED = true                 # activates the built-in OCI container registry & package repositories
  ```
- **Automated CI Runner Daemon (`forgejo-runner`)**: the `server` template includes `forgejo-runner` as a managed background service (`[services.forgejo-runner]`). It automatically:
  1. Waits for Forgejo's web server to become ready.
  2. Generates an internal runner registration token via `forgejo actions generate-runner-token`.
  3. Registers the runner under labels `self-hosted:host,arch:host,linux:host`.
  4. Launches `forgejo-runner daemon` to poll and execute pending CI jobs.

### 5. OCI Container Registry & spod Container Access in CI
- **Registry Communication**:
  - **Forgejo Built-in Container Registry**: with `[packages] ENABLED = true`, Forgejo serves an OCI Container Registry at `http://localhost:3084/v2/`. Push/pull workflow build images directly with `podman login localhost:3084` or `docker login localhost:3084`.
  - **Standalone LAN Registry**: the server profile also runs an OCI Distribution Registry service on port 5084 (`localhost:5084`).
- **spod Container Execution in CI Workflows**: because the runner executes in `:host` mode within the container userland, CI workflows have **direct access to the `ws spod` CLI**:
  ```yaml
  name: CI Build & Container Test
  on: [push]
  jobs:
    build:
      runs-on: self-hosted
      steps:
        - uses: actions/checkout@v4
        - name: Build and Test Project
          run: |
            cargo test
        - name: Build OCI Image with spod
          run: |
            ws spod build -t localhost:3084/${{ github.repository }}:${{ github.sha }} .
        - name: Run spod Container Test
          run: |
            ws spod run --rm localhost:3084/${{ github.repository }}:${{ github.sha }} /bin/true
  ```
  This gives workflows full OCI container lifecycle management without Docker-in-Docker or privileged daemon sockets.

### 6. Forgejo Backup & Disaster Recovery Architecture

All Forgejo data lives in the container's persistent home volume (`ws-server-home` at `~/.local/share/spod/storage/volumes/ws-server-home/_data/.forgejo`). The `server` template provides a turnkey multi-tier backup and disaster recovery system:

- **Tier 1 — Atomic Application Dumps (`ws task backup-forgejo`)**: creates a self-contained, consistent `.tar.gz` dump containing:
  - SQLite database snapshot (`data/forgejo.db` + `forgejo-db.sql`)
  - All Git repositories (`data/forgejo-repositories`)
  - Custom configuration (`custom/conf/app.ini`)
  - LFS data, packages, avatars, and attachments

  Archives are written to the workspace host directory `.ws/backups/`:
  ```bash
  ws task backup-forgejo
  # Output: [ws] Forgejo backup completed successfully: /workspace/.ws/backups/forgejo-dump-<timestamp>.tar.gz
  ```
- **Tier 2 — Disaster Recovery Restore (`ws task restore-forgejo`)**: restores a dump archive back into the container:
  ```bash
  ws task restore-forgejo .ws/backups/forgejo-dump-<timestamp>.tar.gz
  ws module start forgejo
  ```
- **Tier 3 — Automated Daily Backup Daemon (`[services.forgejo-backup]`)**: when enabled during `ws bootstrap` or in `.ws/config.toml`, a background timer service runs daily atomic dumps and rotates out archives older than 14 days.
- **Tier 4 — Remote Borg Integration (`ws backup`)**: the pre-configured `[backup]` section includes `.ws/backups` and `.forgejo` in Borg backup sources, enabling automated encrypted offsite replication to your Borg vault.

## Cross-Host Remotes (Consume-Only)

Connect client machines to a central `ws` development server across your network in a secure, consume-only mode:

```sh
# Add a remote appliance
ws remote add my-remote http://192.168.1.50 --forgejo-port 3084 --ollama-port 11484 --registry-port 5084

# List remotes
ws remote list

# Remove a remote
ws remote rm my-remote
```
