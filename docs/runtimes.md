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
