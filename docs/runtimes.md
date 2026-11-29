# Runtime Modules, Platforms & Custom Runtimes

`ws` drives container engines through **runtime modules** — declarative `runtime.toml` definitions (binaries, version probes, connection handling, capabilities, argv fragments). The embedded `spod` engine is the only native runtime; everything else is a module, and shipping your own takes one TOML file in `.ws/runtimes/` (see [runtime-modules.md](runtime-modules.md) for the definition format and discovery order).

```sh
ws runtime list          # discovered modules with source + resolved binary
ws runtime export podman # eject a builtin for editing
ws doctor                # one-pass preflight: config, runtime, connection, paths
```

Shipped modules: **podman** (rootless keep-id, CDI GPU passthrough, nested builds), **docker** (daemon CLI, `DOCKER_HOST` honored), **nerdctl** (containerd), **apple-container** (macOS VM-per-container; `container system start` required, run/exec tier — see [macos-setup.md](macos-setup.md)).

Requests a module cannot satisfy (nested containers on docker, microvm without krun) fail with one actionable error naming the capability — never a silently-dropped flag.

## Platform Compatibility

Release archives: `ws-<os>-<arch>.tar.gz` (`.zip` for Windows) for `ws-linux-{amd64,arm64,riscv64,386,arm}`, `ws-darwin-{amd64,arm64}`, `ws-windows-{amd64,arm64}`, `ws-freebsd-{amd64,arm64}`, plus a `checksums.txt`.

- **Linux (`amd64`, `arm64`, `riscv64`, `386`, `arm`)**: Full support for the shipped runtime modules and built-in `spod`.
- **macOS (`amd64`, `arm64`)**: Verified tiers — podman machine and Apple container (run/exec tier; `ws os build` is pull-only there), Docker Desktop basic tier. CI runs the full suite on macOS. See [macos-setup.md](macos-setup.md).
- **Windows & FreeBSD (`amd64`, `arm64`)**: Shipped modules compile and run best-effort; plus `ws spod` for OCI image and store management.

```sh
ws run --runtime podman            # Use Podman
ws run --runtime docker            # Use Docker
ws run --runtime nerdctl           # Use nerdctl
ws run --runtime spod --net host   # Use built-in spod runtime
```

### spod prerequisites on Linux (user namespaces)

The embedded engine is rootless and daemonless: starting a container
creates a **user namespace** and unshares the mount, PID, IPC, and UTS
namespaces — no root, no setuid helpers. Kernels that deny unprivileged
user namespace creation break container start with an opaque `EPERM`.
**Ubuntu 23.10 and 24.04 ship AppArmor defaults that do exactly this**
(`kernel.apparmor_restrict_unprivileged_userns=1`); the failure surfaces
deep inside libcontainer as `failed to unshare ... Operation not permitted`.

ws handles this before it can waste your time: `ws run`/`ws start` probes
the exact namespace sequence before building anything and fails with the
remedies, and `ws doctor` reports it as the `userns` check. Two fixes,
either one sufficient:

1. Grant the ws binary the `userns,` permission with the shipped profile
   — nothing else is widened:

   ```sh
   sudo install -m 0644 contrib/apparmor/ws /etc/apparmor.d/ws
   sudo apparmor_parser -r /etc/apparmor.d/ws
   ```

2. Or lift the restriction system-wide (every unprivileged binary may then
   create user namespaces). Persist it across reboots by writing the value
   to a file under `/etc/sysctl.d/`:

   ```sh
   sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0
   ```

The probe re-executes the ws binary itself, so it reflects exactly what a
container start will attempt — including the case where a profile covers
one install path of ws but you run another.

## Custom Runtimes & Engine Wrappers

Any engine is a runtime module. The legacy spellings below still work
(and `ws config migrate` rewrites them); the canonical form is
`runtime = "<module-id>"` plus `runtime_bin`:

```sh
ws run --runtime /opt/podman/bin/podman            # dialect inferred from the name
ws run --runtime podman:/usr/local/bin/wrapper.sh  # explicit dialect:path
ws run --runtime podman --runtime-bin /usr/local/bin/my-podman
```

```toml
[defaults]
runtime = "podman"                      # or a full path
runtime_bin = "/opt/podman/bin/podman"  # executable path override
```

```sh
export WS_RUNTIME_BIN="podman:/usr/local/bin/podman-wrapper.sh"
```
