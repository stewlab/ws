# Storage Architecture & Failure Handling

## Volume Transparency

`ws` provides complete transparency into where data lives on your host filesystem and how it maps into containers:

```
HOST FILESYSTEM                                    CONTAINER FILESYSTEM
<workspace-dir>/.ws/volumes/<container>-home       ---> /home/<user>  (isolated home volume, default)
<workspace-dir>                                    ---> /workspace    (bind mount, always live)
/tmp/ws-svc-<name>.log (in container)              ---> Container background service logs
```

With `home_volume = "engine"` (or before the setting existed), the home is an
engine-managed named volume instead, stored wherever the engine keeps volumes:

```
~/.local/share/spod/storage/volumes/<name>/_data   ---> /home/<user>  (spod)
<engine volume root>/<name>/_data                  ---> /home/<user>  (podman/docker)
```

## Storage Modes (`home_mode`)

Configured via `home_mode` in `[defaults]` or `[profiles.<name>]`:

1. **`isolated` (Default)**:
   - User home directory (`/home/<user>`) is a dedicated persistent home volume named `<container-name>-home`.
   - Software installed via user paths (`~/.local`, `~/.cargo`, `~/.npm`), dotfiles, and background service state persist across container recreations and image rebuilds.
   - Where the data lives is chosen by `home_volume` (see below): a directory inside the workspace by default, or engine storage.
2. **`none` (Ephemeral)**:
   - No persistent home volume. All filesystem writes outside `/workspace` are written to the container layer and disappear whenever the container is removed or recreated.
   - Ideal for clean-room builds, throwaway test containers, and single-purpose CI appliances.
3. **`host`**:
   - Directly maps host paths or home directories.

## Home Volume Location (`home_volume`)

Configured via `home_volume` in `[defaults]` or `[profiles.<name>]`, only
meaningful with `home_mode = "isolated"`:

| Value | Meaning |
|---|---|
| a path (default `.ws/volumes`) | The home lives as a plain directory `<path>/<container-name>-home`, bind-mounted into the container. Relative paths resolve against the workspace root; `~` expands. Visible on the host, trivially backed up, and deletable with `ws rm --volumes`. |
| `"engine"` | Legacy behavior: an engine-managed named volume at whatever location the engine assigns (inside the podman machine's VM disk on macOS, `~/.local/share/spod/storage/volumes/` for spod). |

Notes:

- `.ws/volumes/` is gitignored automatically; home data never gets committed.
- On macOS the directory crosses the engine VM's virtiofs share, so it must
  live under a shared root — `ws run` fails fast with the share remedy
  otherwise. Engine mode keeps home data inside the VM disk instead, which
  can be faster for I/O-heavy homes at the cost of transparency.
- Changing `home_volume` recreates the container (the mount is baked in at
  creation). On the first run after switching to a directory, ws migrates an
  existing engine named volume into that directory automatically and removes
  the engine copy; if data exists in both places, the run stops and tells
  you how to reconcile with `ws volume backup`/`ws volume restore`.

## Deleting Home Volume Data

- **`ws rm`** removes the container and **keeps** the home data by default,
  printing where it lives. `ws run` reuses it for the recreated container.
- **`ws rm --volumes`** also permanently deletes the home data — after a
  `[y/N]` confirmation naming the path and size (the flag counts as consent
  in non-interactive runs). Engine volumes are deleted through the engine,
  bypassing spod's storage trash.
- **`ws volume rm <name>`** deletes a single volume (same confirmation).

## Inspecting Storage Locations

- **`ws volume path [name]`**: Prints the exact host filesystem path of the home volume (directory, or engine mountpoint).
- **`ws volume list`**: Lists engine volumes and, in dir mode, the workspace home volume directory (driver `dir`).
- **`ws status`**: Displays Storage Mode, Volume Name, Host Path, and `/workspace` mapping in standard and JSON (`--json`) output.
- **`ws tui`**: Displays the active Storage Architecture box on the main dashboard.

## Failure handling

- Audio devices mount as directory volumes, so sleeping or re-enumerated sound hardware cannot break container start (`crun: cannot stat /dev/snd/hwC0D0`).
- Failed starts self-heal: the broken container is removed, host devices re-detected, and the container recreated — the home volume is untouched.
- Signals (Ctrl+C) forward cleanly to the container child process.
- Panics restore the terminal, save diagnostics to `.ws/logs/last_error.log` and `.ws/logs/crash-<timestamp>.log`, and are inspectable via `ws logs --last-error`.
