# Operating Systems & Images

## Supported Operating Systems

| OS | Flag / Profile | Package Mgr | Default Shell | arm64 hosts |
|---|---|---|---|---|
| **Arch Linux** | `--os arch` | `pacman` | `/usr/bin/fish` | emulated (x86_64-only, see below) |
| **Ubuntu 24.04** | `--os ubuntu` | `apt` | `/bin/bash` | native |
| **Fedora 41** | `--os fedora` | `dnf` | `/bin/bash` | native |
| **Alpine 3.20** | `--os alpine` | `apk` | `/bin/sh` | native |
| **FreeBSD 14.2** | `--os freebsd` | `pkg` | `/bin/sh` | — |

Each OS runs in its own container with a dedicated persistent home volume (`<container-name>-home`).

## Architectures & emulation

ws pulls images at your host's native architecture when the OS publishes one — Ubuntu, Fedora, and Alpine have real multi-arch images and run native on arm64. **Arch is the exception**: its container registry is x86_64-only in practice (the manifest's arm64 entry serves the amd64 image — verified 2026-11-15 via `uname -m` under `--platform linux/arm64`), so Arch on arm64 always runs under rootless **qemu-user emulation**: functional, but CPU-heavy work is several times slower. Consequences baked into the arch image: pacman's `DisableSandboxSyscalls` knob is enabled (its seccomp filter cannot load under qemu) and the default downloader is used (a curl `XferCommand` fails under qemu). For compile-heavy work on Apple Silicon stay on the default Ubuntu image (native arm64) — plain `ws init` already sets that up.

An explicit `arch = "x86_64"` (or any foreign arch) always emulates via rootless qemu-user; `ws qemu status|setup-rootfs` manages the foreign sysroots. (The `qemu_mode` key is accepted in config.toml for forward compatibility but does not change emulation.)

## Customizing and Adding Operating Systems

OSes are modules: an `os.toml` beside each Containerfile defines id, base image, package manager, shells, and supported arches ([os-modules.md](os-modules.md)). Customize without code:

```sh
ws os export arch    # writes Containerfile, packages.txt, helpers to .ws/container/os/arch/
ws os build arch     # rebuilds the image
```

ws reads `.ws/container/` first, falling back to a top-level `container/` from older layouts.

### Opting in to AUR packages (Arch)

The embedded arch template installs from official repositories only. To add AUR packages, export the template, add a `aur-packages.txt` (one per line, `#` comments), and append a build step installing `paru` through a throwaway build user:

```dockerfile
COPY aur-packages.txt /tmp/aurlist
RUN set -eux; \
    useradd -m builduser; \
    printf 'builduser ALL=(ALL) NOPASSWD: ALL\n' >/etc/sudoers.d/builduser; \
    su builduser -c 'git clone --depth 1 https://aur.archlinux.org/paru-bin.git /tmp/paru && \
      cd /tmp/paru && makepkg -si --noconfirm --needed && \
      paru -S --noconfirm --needed --removemake --aur $(grep -v "^#" /tmp/aurlist | grep .)'; \
    userdel -r builduser; \
    rm -f /etc/sudoers.d/builduser /tmp/aurlist
```

Rebuild with `ws os build arch`; the AUR layer exists only in your exported copy.

### Template versioning policy

Embedded templates are release artifacts: base images pin a specific release (ubuntu 24.04, alpine 3.20), rolling distributions pin a dated snapshot moved deliberately (`archlinux:base-devel-20261026.0.616606`), toolchains pin the minor (`golang:1.27-alpine`). Official repositories only — AUR and third-party repos are personalizations in your exported copy, never embedded. **Licensing policy: ws is MIT, so embedded images ship open-source packages only — no proprietary or closed-source applications** (vendor tools, closed-source agent CLIs). Open-source agent harnesses such as [opencode](https://github.com/sst/opencode) (MIT) are fine to include. If you want proprietary tools, install them interactively inside a running container or add them to your personal exported copy.

### Adding a new OS

1. Create `templates/images/os/<id>/{Containerfile,packages.txt,os.toml}` (copy an existing OS; shared helpers in `templates/common/` are staged automatically).
2. `os.toml` is the registry — `id` must match the directory name, `base_image` is the `FROM`; `ws os list`, `ws run --os <id>`, validation, and exports all derive from it.
3. Verify: `go test ./...`, `ws os build <id>`, `ws run --os <id>`.

## Using Images You Already Have

Workspace images are named `ws-<directory>`, suffixed `-<branch>` in git workspaces. Under spod, an image missing from the store is imported from local engine storage when present (podman/docker checked; their `save` formats are not converted yet, so ws names them and pulls instead of failing). The primitive is `ws spod import-oci REFERENCE ARCHIVE` (OCI-layout or docker-save tarballs).
