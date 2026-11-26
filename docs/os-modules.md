# OS modules

An OS is a directory with three files: `os.toml` (definition), `Containerfile`, and `packages.txt`. The shipped set lives in `templates/images/os/<id>/`; custom OSes need no Go changes.

## Discovery

1. builtin: `templates/images/os/<id>/os.toml` (embedded)
2. user: `~/.config/ws/os/<id>/os.toml`
3. workspace: `.ws/container/os/<id>/os.toml` — the same directory `ws os export` ejects to

`ws os list` shows every discovered OS with its source; `ws os export [os] [dir]` copies the full set (os.toml included) for editing.

## Schema

```toml
id = "tiny"                       # REQUIRED; must equal the directory name
name = "Tiny Linux"
description = "..."
base_image = "docker.io/library/alpine:3.20"
package_manager = "apk"           # key used by module packages_overrides
default_shell = "/bin/sh"
default_terminal = ""             # "" = no terminal emulator packaged
gui_modes = ["none", "sway"]      # validated against the config set
supports_nested = false
arches = ["x86_64", "aarch64"]

[install]                         # argv arrays, never shell strings
command = ["apk", "add", "{packages}"]

[upgrade]                         # required; replaces the old Go switch
command = ["sh", "-c", "sudo apk upgrade --no-cache"]

[clean]                           # optional
command = ["apk", "cache", "clean"]
```

## Walkthrough

```bash
ws os export alpine .ws/container     # eject
$EDITOR .ws/container/os/alpine/os.toml
ws os list                            # source shows "workspace"
ws os build                           # builds with your edits
```

A malformed os.toml names the file and field; other OSes keep working. An unknown OS id in config errors with the full discovered list.
