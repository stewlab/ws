# Declarative Configuration (`.ws/config.toml`)

The workspace is always the current directory: ws does not search parent
directories or use an inherited `$WORKSPACE`. Config is discovered in
priority order: `--config <path>`, then `<workspace>/.ws/config.toml`,
then `~/.config/ws/config.toml`. A bare `<workspace>/config.toml` is
deliberately not consulted — the declarative file lives in `.ws/`.

```toml
version = "1"
default_profile = "arch"

# [defaults] is the base profile; named [profiles.<name>] overlay it. Every
# key below is valid in a profile too.
[defaults]
os = "arch"                    # arch | ubuntu | fedora | alpine | freebsd (or an OS module id)
arch = "native"                # native | x86_64 | aarch64 | riscv64 (aliases amd64/arm64 normalize on load)
runtime = "auto"               # auto | spod | podman | docker | nerdctl (or a runtime module id)
gui_mode = "none"              # none | sway | labwc | cage | direct | x11
home_mode = "isolated"         # isolated | host | none
home_volume = ".ws/volumes"    # where isolated home data lives: a path (default: <workspace>/.ws/volumes/<container>-home) or "engine" for a named engine volume
network_mode = "host"          # private | host — see "Network Modes" below
nested_container_mode = "off"  # nested | shared | off
share_runtime = "minimal"      # minimal (sockets only) | all (wider /run sharing)
recreate = "ask"               # what a run does on config/image drift: ask | auto | off
shm_size = "2g"                # /dev/shm size (engine format); spod has no cgroup limits and ignores it
pids_limit = 8192              # process limit; likewise ignored by spod
container_name = ""            # default: ws-<directory>
image_name = ""                # image tag; default: ws-<directory>
terminal = "kitty"             # terminal command the GUI attachment wrapper drives
shell = "/usr/bin/fish"        # login shell; the image's own default applies when unset
containerfile = ""             # workspace-relative Containerfile replacing the OS image's recipe
packages_file = ""             # workspace-relative package list replacing the built-in image's
entrypoint = ""                # workspace-relative entrypoint script replacing the embedded one
update_on_create = true
update_command = "sudo pacman -Syu --noconfirm --needed openssh socat borg forgejo sccache git-lfs"
ports = ["3000:3000", "2222:2222"]  # published under private networking — see "Network Modes"
sandbox = "standard"           # strict | standard | permissive | microvm
exposure = "localhost"         # default port exposure for services and ports: localhost | lan
uses = []                      # module names this profile activates

# Accepted for forward compatibility, currently unused by image builds:
# qemu_mode, build_context.
# Deprecated (load with a one-time warning; `ws config migrate` rewrites):
# distro (use os), podman_mode (use nested_container_mode).

[hardware]
gpu = true
audio = true
kvm = true

[[mounts]]
source = "~/.agents/skills"
target = "~/.agents/skills"

[security]
default_exposure = "localhost"   # binds to 127.0.0.1 by default; use "lan" for 0.0.0.0
sandbox = "standard"             # strict, standard, permissive, or microvm (krun)

# [modules.<name>] activates a service module (ws module enable writes this);
# keys: enabled, port, exposure, bind_ip, command, env, data_paths, params.
# The module format itself: docs/service-modules.md.
[modules.forgejo]
enabled = true
port = "3084"
exposure = "localhost"

[modules.ollama]
enabled = true
port = "11484"
exposure = "localhost"

[modules.web]
enabled = true
port = "8484"
exposure = "localhost"

[services.forgejo]
description = "Forgejo Git server"
port = "3084"
command = ["sh", "-c", "mkdir -p $HOME/.forgejo && forgejo web --work-path $HOME/.forgejo --port 3084"]

[tasks.lint]
description = "Run static analysis checks"
command = "cargo clippy --all-targets"

[backup]
repo = "ssh://borg@10.0.0.241:2284/srv/backups/borg"
sources = ["src", "docs", ".ws/config.toml", ".forgejo/data"]
keep_daily = 7
keep_weekly = 4

[remotes.beelink]
url = "http://192.168.1.50"
forgejo_port = "3084"
ollama_port = "11484"
registry_port = "5084"

[profiles.alpine]
os = "alpine"
container_name = "ws-alpine"
gui_mode = "direct"
shell = "/bin/sh"

[profiles.freebsd]
os = "freebsd"
container_name = "ws-freebsd"
gui_mode = "none"
shell = "/bin/sh"

# Example: pin the host architecture explicitly (arm64/aarch64 on Apple
# Silicon, x86_64 on a PC) — no qemu-user emulation.
[profiles.fast]
os = "ubuntu"
arch = "native"
gui_mode = "none"
shell = "/bin/bash"
container_name = "ws-native"

# Nested labwc desktop; needs a host Wayland session (see GUI Modes below).
[profiles.desktop]
os = "ubuntu"
arch = "native"
gui_mode = "labwc"
shell = "/bin/bash"
container_name = "ws-desktop"
```

Profiles are named overlays: `ws run <name>` merges them over `[defaults]`.
Whole-workspace starter templates also ship built in (`ws init --template
minimal|dev|rust|python|desktop|server`), and `ws template export <name>`
ejects one for editing.

## Network Modes (`network_mode`)

`network_mode` decides how the container attaches to networking and what
happens to service ports. The wizard and `ws init --template` write the
runtime-appropriate value when a configuration is created — `host` for the
embedded spod engine, `private` for external runtimes — and an existing
value is never rewritten.

**`private`** (external runtimes: podman, docker, nerdctl) runs the
container on an isolated bridge network:

- `ports` entries publish to the host. Without an explicit bind address in
  the port spec, `exposure` picks the interface: `localhost` (the default)
  binds the loopback interface, `lan` binds every interface. A service's
  own `exposure` in `[services.<name>]` or `[modules.<name>]` overrides
  the profile default per port.
- The workspace host is reachable from the container through the
  `host.containers.internal` and `host.docker.internal` aliases.

**`host`** shares the host's network namespace, with no isolation:

- On Linux this is the machine's own stack: services bind on the host's
  interfaces directly and `ports` entries are ignored (nothing to
  publish — the container is already on the host network).
- **spod supports host networking only**: its rootless design runs without
  a bridge, so a spod workspace must keep `network_mode = "host"`. See
  [runtimes](runtimes.md) for spod's other requirements.
- On macOS and Windows, podman/docker engines run inside a VM: `host`
  shares the **engine VM's** network, not the machine you are sitting at,
  and configured ports would silently go unpublished. When a profile
  configured on such a host has ports, ws switches it to private
  networking and publishes them (printing a note when it does).

## GUI Modes & Display Isolation

- **`none`** (Default): Headless daemon execution without GUI or audio passthrough — the common case for development work.
- **`sway`**: Nested Wayland tiling compositor with bidirectional clipboard synchronization (`ws-clipboard`).
- **`labwc`**: Floating, Openbox-style Wayland compositor with taskbar (`waybar`).
- **`cage`**: Single-application kiosk compositor.
- **`direct`**: Direct terminal attach without a nested Wayland compositor.
- **`x11`**: Host X server passthrough — the host's `/tmp/.X11-unix` socket on
  Linux; XQuartz over TCP on macOS (DISPLAY bridges through the engine VM; see
  [macOS setup](macos-setup.md)).

The nested modes (`sway`, `labwc`, `cage`) and `direct` attach to a **host
Wayland session**. macOS has none, so its GUI path is `x11` (XQuartz);
Windows has neither, so it stays on the default `none`. Running a Wayland
mode on a host without Wayland fails with `ws-labwc: no compositor socket …`.
ws prints a `gui_mode` hint before the session starts when the host cannot
display the configured mode (or, for x11, when XQuartz still needs setup).

## Backups (`[backup]`)

```toml
[backup]
repo = "ssh://borg@[IP_ADDRESS]:2284/srv/backups/borg"
# Where borg/borgmatic/rclone run — "host" (default), "container"
# (workspace image must ship them), or "sidecar" (dedicated backup-tools
# image, built on first use; the dev container never starts).
target = "sidecar"
# Optional: a pre-built sidecar image instead of the embedded default
# (pulled, not built — for registry-restricted environments).
# image = "registry.example.com/backup-tools:1.2.3"
sources = ["src", ".ws"]
keep_daily = 7
keep_weekly = 4
keep_monthly = 6
```

See [Backups](backups.md) for the full reference, `--dry-run` rehearsal, and
per-target mount behavior.

## Per-Project Workspaces

Any repository can define its environment by committing `.ws/`: team
members (and CI) clone and run `ws run` from the repository root — ws
reads `.ws/config.toml` from the current directory, binds it into
`/workspace`, and starts the container exactly as declared. Nothing but
ws itself is needed on the host.

```sh
cd /path/to/my-project
ws init                  # wizard generates .ws/config.toml & .ws/.gitignore
git add .ws/ && git commit -m "chore: add reproducible ws configuration"
```

Layout — config and ejected templates commit; logs and caches don't:

```
my-project/.ws/
├── config.toml       # COMMIT: profile, OS, mounts, envs
├── container/        # COMMIT (optional): ejected templates
├── Containerfile     # COMMIT (optional): custom project image build
├── packages.txt      # COMMIT (optional): custom package list
└── .gitignore        # COMMIT: auto-generated, ignores logs/cache/tmp
```

`packages_file` in a profile points at a package list (workspace-relative,
e.g. `packages_file = ".ws/packages.txt"`) that replaces the built-in OS
image's list for builds — this is how the starter templates (`dev`, `rust`,
…) ship curated package sets without ejecting a whole recipe. Workspace
recipes under `.ws/container/os/<os>/` keep full authority: a packages_file
never overrides a recipe's own packages.txt.
