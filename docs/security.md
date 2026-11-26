# Network Security, Sandbox Hardening & Trash Retention

Security and data integrity are central to `ws`:

1. **Safe Default (Localhost-Only)**:
   By default, all container port mappings are strictly bound to `127.0.0.1` (`127.0.0.1:<port>:<port>`). Services are invisible to other machines on the LAN or public networks unless explicitly configured.
2. **Explicit LAN Exposure**:
   To make a service reachable from other computers on your local network (e.g., your laptop against a Forgejo or Ollama server on a homelab machine):
   ```sh
   ws expose forgejo lan       # Sets exposure = "lan" (binds to 0.0.0.0:3084:3084)
   ws expose forgejo localhost # Reverts exposure back to 127.0.0.1
   ```
3. **Security Audit Engine**:
   Run `ws security audit` anytime to audit network exposure, port conflicts, volume isolation, and container boundary status:
   ```sh
   ws security audit           # Formatted colorized terminal audit report
   ws security audit --json    # Machine-readable JSON output for CI pipelines
   ```

## Container Sandbox Hardening & MicroVMs

Configure isolation levels in `.ws/config.toml` under `[security]`:

```toml
[security]
default_exposure = "localhost"   # "localhost" or "lan"
sandbox = "standard"             # "strict", "standard", "permissive", or "microvm"
```

- **`standard`** (default): Rootless unprivileged user namespaces with volume isolation. Supported across all runtimes including `spod`.
- **`strict`**: Drops all Linux capabilities (`--cap-drop=ALL`), enforces `--security-opt no-new-privileges`, mounts the root filesystem `--read-only`, and provisions non-executable tmpfs for `/tmp` and `/run`. Requires `podman` or `docker` runtime (not supported on `spod`; launch fails closed before start).
- **`permissive`**: Relaxed capabilities for workloads requiring device access or system utilities.
- **`microvm`**: Real hardware virtualization boundary via `krun` / `libkrun` OCI microVM runtime, offering VM-level memory and kernel isolation with container startup speeds. Requires `podman` with `krun` installed.

## Network Exposure & Firewall Implications

- **`localhost`** (default): Binds strictly to `127.0.0.1`. Modules are only reachable from the local machine.
- **`lan`**: Binds to `0.0.0.0` (all IPv4 host interfaces). Services are reachable from other devices on the local network and any network routed to the host, subject to host and network firewalls.
- **Standalone `ws web`**: Defaults to `127.0.0.1:8484`. Use `ws web --exposure lan` to bind `0.0.0.0:8484`.

## Container Removal & Storage Trash Retention

- **`ws rm [profile]`** / **`ws trash`**:
  - Under `spod`, removing a container moves its rootfs and metadata to the storage trash (`~/.local/share/spod/storage/trash`) where it can be recovered or inspected.
  - Under `podman`, `docker`, or `nerdctl`, container removal is permanent and irreversible without storage trash. `ws trash` explicitly refuses these non-recoverable runtimes before mutating anything to prevent accidental permanent data loss. Use `ws rm` to confirm permanent removal.
  - `ws clean --trash` purges the global spod storage trash. It asks for confirmation (default No) or requires `--force` on non-TTY sessions.
