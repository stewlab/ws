# GUI apps in containers on macOS (XQuartz X11)

Linux GUI applications run inside ws containers on macOS as **native windows
on your Mac's desktop**. The same `gui_mode = "x11"` knob works on Linux and
macOS — ws picks the transport per host:

| Host | Transport | DISPLAY inside the container |
|---|---|---|
| Linux | Host X11 socket passthrough (`/tmp/.X11-unix` bind) | `:0` |
| macOS | X11 over TCP to **XQuartz**, bridged by the engine VM | `host.containers.internal:0` |

Containers always run inside a Linux VM on macOS (podman machine), so no X11
socket can cross the VM boundary — the container's X connection travels over
TCP and the engine's host bridge (gvproxy) terminates it **on the Mac
itself**, meaning XQuartz sees the connection coming from `127.0.0.1`.

## One-time setup

1. **Install XQuartz** (an X11 display server for macOS):

   ```bash
   brew install --cask xquartz
   ```

2. **Log out and back in** (or reboot) — the install only finishes once its
   launchd agents start. Until then `DISPLAY` stays unset and ws will tell
   you exactly this.

3. **Allow network clients**: open XQuartz → **Settings → Security** → check
   **"Allow connections from network clients"**.

4. **Fully quit and reopen XQuartz** (⌘Q, not just closing the window), then
   verify it listens on TCP 6000:

   ```bash
   lsof -i :6000
   ```

5. **Authorize the container bridge**:

   ```bash
   xhost + 127.0.0.1
   ```

   The bridge terminates on your Mac, so `127.0.0.1` is the deterministic
   source XQuartz sees. Notes:

   - **Never** run bare `xhost +` — that disables access control entirely
     and any device on your network could watch your screen or capture
     keystrokes.
   - xhost entries live inside the X server and are **lost every time
     XQuartz restarts** — re-run the command (or put it in a login script).
   - xhost has no subnet/CIDR syntax; authorize individual IPs only
     (`xhost +inet:<ip>`).

## Everyday use

```bash
ws run --gui x11 -- xeyes        # ephemeral: X11 client straight from the VM
ws run --gui x11                 # persistent session; run GUI apps from the shell
ws run --gui none                # back to headless
```

To make it the default for a profile, set it in `.ws/config.toml` (or the
per-machine `.ws/local.toml`):

```toml
[defaults]
gui_mode = 'x11'
```

ws prints a setup hint before the session whenever XQuartz is missing, still
dormant (fresh install), or running — follow those lines if anything fails.

## Troubleshooting

- **`cannot open display`** — work through, in order: XQuartz running
  (`open -a XQuartz`), `lsof -i :6000` shows a listener, network-clients
  setting enabled, `xhost + 127.0.0.1` re-run since the last XQuartz restart.
- **Blurry or GL-failing apps** — there is no GPU/Metal passthrough; GL is
  software-rendered. Force it explicitly: `LIBGL_ALWAYS_SOFTWARE=1`.
- **GTK / Qt apps refuse to start** — they prefer Wayland; pin the X backend:
  `GDK_BACKEND=x11` (GTK) or `QT_QPA_PLATFORM=xcb` (Qt).
- **Firewall prompt** — allow incoming connections for XQuartz.
- **Modern Wayland-native apps (GTK4/Electron) render poorly** — XQuartz's
  X11 feature set is old. Headless + web fallback is planned (see the
  workspace backlog); for now, prefer X11-capable builds of your apps.

## Raw podman / Docker (no ws)

The same mechanics work without ws:

```bash
podman run -it --rm -e DISPLAY=host.containers.internal:0 <image> <app>
docker run -it --rm -e DISPLAY=host.docker.internal:0 <image> <app>
```

Same XQuartz setup as above.

## Apple Containers — experimental

Apple's `container` CLI (macOS 26+) runs one microVM per container on a
vmnet subnet (`192.168.64.0/24`, the Mac is the gateway at `192.168.64.1`),
and each container gets its own `192.168.64.x` IP:

```bash
container run -it --rm -e DISPLAY=192.168.64.1:0 <image> <app>
```

Authorize the container's IP per run (no CIDR support — find it with
`container inspect`): `xhost +inet:<container-ip>`. Port publishing needs
`container` ≥ 0.4.1, and macOS **Local Network** permissions have caused
forwarding breakage (apple/container #919). ws does not wire this runtime
for GUI yet — treat it as experimental.

## See also

- [macOS setup](macos-setup.md) — runtimes, shared folders, Apple Silicon
- [Configuration](configuration.md#gui-modes--display-isolation) — all `gui_mode`s
