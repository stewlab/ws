# macOS setup

ws on macOS drives VM-backed engines: [podman machine](https://podman-desktop.io/docs/podman-on-mac) and Apple `container`. The embedded spod engine is Linux-only (kernel namespaces); on macOS it manages images and the store only.

## Building on macOS

`scripts/build.sh .` builds a native `bin/ws` in the container — no host
Go toolchain — because the script targets the host OS and architecture by
default. See [Building from Source](../README.md#building-from-source).
The darwin binary drives the engines below; container execution remains
Linux-only.

## Runtime modules on macOS

```bash
ws runtime list    # podman, docker, nerdctl, apple-container — with source + binary
ws doctor          # one-pass preflight: config, runtime, connection, paths
```

`runtime = "auto"` probes in priority order: podman → docker → nerdctl → apple-container. Set `runtime = "apple-container"` explicitly to prefer it.

## Podman machine

```bash
brew install podman
podman machine init
podman machine start
ws init && ws run
```

- After every Mac reboot ws starts a stopped podman machine automatically (with a progress hint); only if that fails, run `podman machine start` yourself and retry.
- `CONTAINER_HOST` is honored verbatim when set (the podman CLI inherits it; ws skips its own probing).
- **Shared folders**: the VM can only bind-mount host paths under the configured shares (defaults: `/Users`, `/private`, `/var/folders`). ws reads the machine's *actual* share list, so extra shares are honored automatically, and a workspace outside them fails fast with the path and the fix — before any image build. Keep workspaces under `/Users` where possible; see [Adding a share](#adding-a-share) for other locations, and the exFAT/FAT caveat below.
- **User mapping**: keep-id has no host-UID meaning inside the machine VM; the podman module's `[capabilities.darwin]` override falls back to `--user <uid>:<gid>`, and the entrypoint provisions that user from `HOST_UID`/`HOST_GID`.
- File ownership through virtiofs: files created in the container appear owned by your Mac user; chown inside the container does not affect the host view.

### Adding a share

To use a workspace outside the default shares (e.g. `/Volumes/Data`):

**New machine** — declare the share at creation; the VM config, the virtiofs
device and the in-guest mount are all wired up for you:

```bash
podman machine init --volume /Volumes/Data:/Volumes/Data
```

**Existing machine** — the machine's config JSON and the guest's mount
units only change at `machine init`, so add both halves by hand (verified
against podman 6.2.0 / libkrun on 2026-11-20):

```bash
podman machine stop
# 1. Add a Mounts entry to the machine config (backup first):
#    ~/.config/containers/podman/machine/<provider>/<machine>.json
#    {"Source":"/Volumes/Data","Target":"/Volumes/Data",
#     "Tag":"<fresh random hex>","Type":"virtiofs","ReadOnly":false,
#     "OriginalInput":"","VSockNumber":null}
# 2. Start, then create the in-guest mountpoint + unit:
podman machine start
podman machine ssh -- 'sudo chattr -i / && sudo mkdir -p /Volumes/Data && sudo chattr +i /'  # / is immutable (ostree)
podman machine ssh -- 'printf "[Mount]\nWhat=<tag>\nWhere=/Volumes/Data\nType=virtiofs\nOptions=context=\"system_u:object_r:nfs_t:s0\"\n\n[Install]\nWantedBy=local-fs.target\n" | sudo tee /etc/systemd/system/Volumes-Data.mount && sudo systemctl daemon-reload && sudo systemctl enable --now Volumes-Data.mount'
```

Both halves survive reboots: the device is rebuilt from the machine config
at every start, the mount unit is on the guest disk. Note `containers.conf`
`[machine] volumes` is only read at `machine init` — adding it to an
existing machine and restarting does **not** create the share.

A machine restart stops running containers (their state persists); start
them again afterwards.

### exFAT/FAT volumes cannot be shared

The macOS machine hypervisors (libkrun/krunkit) cannot serve FAT-family
filesystems (exFAT, FAT32) over virtiofs: the share and guest mount exist,
but every file lookup returns "No such file or directory" (verified
2026-11-20 against a physical exFAT volume, an exFAT disk image and a
FAT32 partition; the same probe setup serves APFS fine). ws detects this
up front and names the cause. If the volume must stay exFAT (e.g. for
cross-platform use), it cannot be a workspace root — keep the workspace on
an APFS location (anything under `/Users` already is) and move data
separately; otherwise reformat the volume as APFS.

## Apple container (VERIFY tier)

The apple-container runtime module is a verified-on-Mac skeleton: every flag is marked `VERIFY` in its definition until confirmed via `container run --help` on macOS 26+, and all capabilities default to **false** — an unsupported request fails with one actionable error instead of sending a guessed flag.

```bash
brew install container        # or the Apple developer download
container system start        # required before any container command
ws init --runtime apple-container
ws run
```

Supported tier (epic OQ5 option A): create/run/stop/exec/logs + port publishing. `ws os build` is **pull-only** on apple-container (no image-build capability); docs state this plainly.

## Docker Desktop

Basic verified tier: `ws init && ws run && ws exec && ws stop` with `runtime = "docker"` (Docker Desktop running, `DOCKER_HOST` honored).

## Troubleshooting

- `... is outside the container engine's shared folders ...` — move the workspace under `/Users` or [add a share](#adding-a-share).
- `... is on a FAT-family volume ...` — the VM runtime cannot share exFAT/FAT filesystems over virtiofs; see [exFAT/FAT volumes cannot be shared](#exfatfat-volumes-cannot-be-shared).
- `podman machine is stopped` — ws normally starts it automatically; if that failed, run `podman machine start` and retry.
- `container system start` — required once per boot before Apple container commands.
- `ws-labwc: no compositor socket ...` — macOS has no Wayland session, so the nested modes (`sway`, `labwc`, `cage`, `direct`) cannot attach. Run GUI apps with `ws run --gui x11` (XQuartz X11 forwarding) instead — one-time setup in [GUI apps on macOS](macos-gui.md). ws prints a `gui_mode` hint before the session starts when the host cannot display the configured mode.
- `qemu: uncaught target signal 11 (Segmentation fault)` in a Rust build — upstream rustup-built `rustc` crashes under qemu-user emulation (verified against `rust:1.75`–`1.99`). Either build with distro Rust (Arch's `rust` package) inside the x86_64 image, or use the default Ubuntu image (native arm64) — plain `ws init` already sets that up; see [Configuration](configuration.md).
- Stale first-run errors after changing engines: `ws clean` (keeps the workspace bind and named home volume).

## Image architecture on Apple Silicon

The official Arch image is x86_64-only, so an Arch profile on an arm64 Mac
runs under qemu-user emulation (it works, at emulated speed — `ws status`
shows `arch=x86_64` with the platform-mismatch warning). For native arm64
containers use an OS that publishes arm64 images:

```bash
ws init                      # defaults: ubuntu, arch = "native", headless
ws run                      # arm64 container, no emulation
```

`arch = "native"` resolves to the host architecture on load. Fedora and
Alpine also publish multi-arch images; see [Configuration](configuration.md).
