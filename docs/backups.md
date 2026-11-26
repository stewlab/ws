# Backups

`ws` provides three clearly separated, non-overlapping backup scopes depending on what you want to archive:

| Scope | Command | Format | What It Backs Up |
|---|---|---|---|
| **1. Workspace & Server Data** | `ws backup` / `ws backup-verify` | Encrypted, deduplicated Borg repo + Rclone cloud sync | Project source directories, `.ws/config.toml`, Forgejo dumps, and service data configured under `[backup]` |
| **2. Container Home Volume** | `ws volume backup` / `ws volume restore` | Portable `.tar.gz` archive | A single container's persistent `/home/<user>` volume (defaults to the active profile's `<container>-home`) |
| **3. Full Engine Store** | `ws storage backup` / `ws storage restore` | Portable `.tar.gz` archive | The entire embedded `spod` store (every pulled/built OCI image, container rootfs, and named volume) |

## 1. Workspace & Service Backups (`ws backup`)

Configured declaratively in `[backup]` inside `.ws/config.toml` for encrypted, deduplicated Borg backups with optional Rclone offsite replication.

**Rehearse first — `--dry-run` is guaranteed write-free** (no repo init, no archive, no prune, no mirror sync; it only reads the repo and source directories):

```sh
# 1. Rehearse: inspect exactly what would run, writing nothing
ws backup --dry-run

# 2. Happy with the plan? Run it for real (prompts for the repo passphrase)
ws backup

ws backup --skip-rclone          # repo update only, skip the cloud mirror sync
ws backup --target sidecar       # run in the dedicated backup-tools image (always has borg)
ws backup --target container     # run the same backup inside the workspace container
ws backup /path/to/dir           # back up specific directories (replaces [backup].sources)
ws backup --repo ssh://user@host/path   # override the target repo for this run

# 3. Verify what landed
ws backup list
ws backup-verify --quick         # archives check + listing (fast, daily-driver)
ws backup-verify --deep --restore  # decrypt-verify every chunk + restore rehearsal
ws backup-verify --gdrive        # check the cloud mirror against the repo
```

Notes:

- The `repo` accepts a remote (`ssh://user@host/path`) or a local filesystem path (e.g. a mounted USB drive) verbatim; `[backup].rclone_source` overrides the Rclone mirror source for `ssh://` repos (Rclone cannot read `ssh://` URLs directly — point it at an sftp remote such as `piborg:/srv/borg`). For a local repo the default mirror source is the repo path itself.
- **Three execution targets.** `[backup].target` (or `--target`) selects where borg/borgmatic/rclone run; the passphrase is always prompted on the host and injected as env:
  - `host` (default) — binaries from the host PATH.
  - `container` — the workspace container; installs nothing at backup time: `borg`/`borgmatic`/`rclone` come from the workspace image (entries in the shipped Arch `packages.txt`). A customized image must keep them — `ws os export`, edit `packages.txt`, `ws os build` — or the preflight below will say so. The workspace must be startable.
  - `sidecar` — a dedicated one-off container from the `backup-tools` image (embedded under `templates/images/kvm/backup-tools`, built on first use into `.ws/container/backup-tools`, preserved user edits and all). The dev container never starts, the toolchain never depends on the workspace image, and Alpine is multi-arch so the sidecar is native on arm64 and x86_64. For `ssh://` repos the host's `~/.ssh` is bind-mounted read-only (agent forwarding does not survive the podman-machine VM boundary); a local repo outside the workspace and an external `rclone_config` are mounted at their real paths too. Borg's cache persists in the gitignored `.ws/cache/borg`. Override the image with `[backup].image` (a pre-built registry tag is pulled instead of built).
- Every backup subcommand preflights its binary **before** the passphrase prompt: a missing `borg`/`borgmatic` fails immediately with the fix (install it, or add the package and rebuild — or use `--target sidecar`, which cannot miss it), instead of surfacing as a bare `borg exited with status 127` after the secret was typed. `ws backup --dry-run` and `backup-verify --dry-run` only print commands, so they skip the preflight (and the sidecar image build).
- The mirror runs in whichever target is selected, reading the same `rclone_config` file through its mount; rclone refreshes OAuth tokens in memory, so a read-only mount of the config file is sufficient and the mirror behaves identically to a host run.
- `--dry-run` still needs the passphrase (it opens the repo read-only) but writes nothing — and it refuses to auto-initialize a fresh repo, announcing `[dry-run] would initialize` instead.
- Never run two backups against the same repo at the same time (any mix of host/container/sidecar) — repo locks protect the repository (you would just get lock errors).
- Unattended runs: set `BORG_PASSPHRASE` or `BORG_PASSPHRASE_FILE` (the prompt is skipped when either is set) — this also covers the sidecar, whose only secret channel is the injected env.
- `ws backup init` with `--target sidecar` builds the image during preflight (before the passphrase prompt) and then runs `borg init` in it — the resulting repo is plain Borg, usable from any target afterwards.
- A local repo whose parent directory is missing (drive not mounted) fails fast with a clear error instead of creating a repo directory at the mountpoint.

## 2. Container Home Volumes (`ws volume backup`)

Snapshots a container's persistent home volume (`<container>-home`, where `/home/<user>`, dotfiles, user-installed packages, and `.forgejo` live). When called with no arguments, it automatically infers the active profile's home volume — whether that home is a directory under `home_volume` (the default, `.ws/volumes/<container>-home`) or an engine-managed named volume (`home_volume = "engine"`):

```sh
ws volume list
ws volume backup                                      # Backs up active profile's <container>-home
ws volume backup ws-arch-home arch-home-backup.tar.gz # Explicit volume name and output path
ws volume restore arch-home-backup.tar.gz             # Restores into active profile's <container>-home
ws volume restore ws-arch-home arch-home-backup.tar.gz
ws volume rm ws-arch-home                             # Asks for confirmation before deleting
```

## 3. The Entire `spod` Store (`ws storage backup`)

Snapshots the complete `spod` engine store — every OCI image, container rootfs (symlinks preserved), and named volume (excluding trash, runtime sockets, and logs):

```sh
ws storage backup                  # default: <workspace>/.ws/backups/
ws storage backup /mnt/archive     # custom directory
ws storage restore .ws/backups/ws-storage-20261030-120000.tar.gz [--root /path/to/store]
```

Restoring into a populated store asks first (default No); scripts pass `--force` or aim `--root` at a fresh directory. Backups are portable: point `SPOD_ROOT`/`--root` at the restored directory and run. The storage commands cover the embedded engine and say so when another runtime is active; the TUI's `b` action runs the same backup.
