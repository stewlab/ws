#!/usr/bin/env bash
# ws-entrypoint — distrobox-style user bootstrap for the ws workspace image.
#
# The image ships no regular user. At run time ws passes:
#   HOST_UID / HOST_GID  — invoking user's IDs (rootless podman
#                          --userns=keep-id maps them 1:1, so bind mounts
#                          keep host ownership)
#   WS_USER              — desired user name (default: host $USER)
#   WS_HOME              — home dir inside the container
#                         (ws bind-mounts the host home or a
#                         persistent volume there)
#
# This script (running as container root) creates the group/user if missing,
# grants passwordless sudo, then drops to the user and execs the command with
# the environment intact (DISPLAY, WAYLAND_*, PULSE_SERVER, API keys, …).
set -euo pipefail

HOST_UID="${HOST_UID:-0}"
HOST_GID="${HOST_GID:-0}"
WS_USER="${WS_USER:-dev}"
WS_HOME="${WS_HOME:-/home/$WS_USER}"
# Login shell for the run-time user (interactive shells, tmux panes, --shell).
# ws passes it as WS_CONTAINER_SHELL.
WS_SHELL="${WS_CONTAINER_SHELL:-/usr/bin/fish}"

log() { printf '[ws-entrypoint] %s\n' "$*" >&2; }

# Already the target user (or image built with one)? Just exec.
if [[ "$(id -u)" == "$HOST_UID" && "$HOST_UID" != "0" ]]; then
  exec "$@"
fi

if [[ "$(id -u)" != "0" ]]; then
  log "not root and UID mismatch; exec'ing as-is"
  exec "$@"
fi

if [[ "$HOST_UID" == "0" ]]; then
  # No user mapping requested (e.g. plain `docker run` without env): stay root.
  log "HOST_UID unset/0 — running as root"
  exec "$@"
fi

# ── group ──────────────────────────────────────────────────────────────────
WS_GROUP="${WS_GROUP:-$WS_USER}"
if ! getent group "$HOST_GID" >/dev/null; then
  groupadd -g "$HOST_GID" "$WS_GROUP"
fi
GROUP_NAME="$(getent group "$HOST_GID" | cut -d: -f1)"

# ── user ───────────────────────────────────────────────────────────────────
# Fall back rather than creating a user with a shell that cannot run.
if [[ ! -x "$WS_SHELL" ]]; then
  log "warning: login shell $WS_SHELL not present in the image; using /bin/bash"
  WS_SHELL=/bin/bash
fi
if ! getent passwd "$HOST_UID" >/dev/null; then
  # -m only populates skel when the home dir doesn't already exist (e.g. it's
  # a host-home bind mount), which is exactly what we want.
  useradd -m -u "$HOST_UID" -g "$HOST_GID" -d "$WS_HOME" -s "$WS_SHELL" "$WS_USER"
else
  # Already provisioned (running container, e.g. after a restart): keep the
  # home and shell in sync with what was asked for this time.
  _u="$(getent passwd "$HOST_UID" | cut -d: -f1)"
  if [[ "$_u" != "$WS_USER" ]]; then
    # podman pre-creates a passwd entry for the mapped uid, named after the
    # ENGINE-side user (podman machine's VM: "core", GECOS "CoreOS Admin",
    # locked password) — rename it so $USER and the sudoers entry are WS_USER.
    usermod -l "$WS_USER" "$_u" 2>/dev/null ||
      log "warning: could not rename passwd entry '$_u' to '$WS_USER' (keeping '$_u')"
    _u="$(getent passwd "$HOST_UID" | cut -d: -f1)"
  fi
  # The pre-created entry carries the ENGINE-side primary gid (e.g. 1000),
  # not HOST_GID — newuidmap/newgidmap refuse to map for a process whose
  # passwd/group entry does not match its actual uid:gid, which broke
  # nested podman ("Target process is owned by a different user").
  if [[ "$(getent passwd "$HOST_UID" | cut -d: -f4)" != "$HOST_GID" ]]; then
    usermod -g "$GROUP_NAME" "$_u"
  fi
  # Same entry, same reason: clear the engine's GECOS ("CoreOS Admin").
  if [[ "$(getent passwd "$HOST_UID" | cut -d: -f5)" != "" ]]; then
    usermod -c "" "$_u" 2>/dev/null || true
  fi
  if [[ "$(getent passwd "$HOST_UID" | cut -d: -f6)" != "$WS_HOME" ]]; then
    usermod -d "$WS_HOME" "$_u"
  fi
  if [[ "$(getent passwd "$HOST_UID" | cut -d: -f7)" != "$WS_SHELL" ]]; then
    usermod -s "$WS_SHELL" "$_u"
  fi
  unset _u
fi
USER_NAME="$(getent passwd "$HOST_UID" | cut -d: -f1)"

mkdir -p "$WS_HOME"
chown "$USER_NAME:$GROUP_NAME" "$WS_HOME"

# ── passwordless sudo (dev container convention, like distrobox) ──────────
# Written BEFORE the (potentially slow) recursive home chowns, and followed
# by a readiness marker: `ws` waits for /run/ws-provisioned before exec'ing
# update-on-create and sessions. A getent-based wait is useless here — podman
# pre-creates a passwd entry for the mapped uid (engine VM copy), so it
# succeeds before this script has done anything. /run is container-local, so
# the marker is fresh every start.
printf '%s ALL=(ALL:ALL) NOPASSWD: ALL\n' "$USER_NAME" > "/etc/sudoers.d/$USER_NAME"
chmod 440 "/etc/sudoers.d/$USER_NAME"
touch /run/ws-provisioned

# Ensure user owns key XDG dot-directories and data paths inside persistent home
for _d in "$WS_HOME" "$WS_HOME/.local" "$WS_HOME/.config" "$WS_HOME/.cache" "$WS_HOME/.ssh" "$WS_HOME/.agents" "$WS_HOME/Projects"; do
  if [[ -d "$_d" ]]; then
    chown -R "$USER_NAME:$GROUP_NAME" "$_d" 2>/dev/null || true
  fi
done
unset _d

# ── mask systemd pacman hooks that fail in rootless containers ────────────
if [[ -d /etc/pacman.d ]]; then
  mkdir -p /etc/pacman.d/hooks 2>/dev/null || true
  for _hk in 20-systemd-tmpfiles.hook 30-systemd-daemon-reload.hook 30-systemd-daemon-reload-user.hook; do
    ln -sf /dev/null "/etc/pacman.d/hooks/$_hk" 2>/dev/null || true
    ln -sf /dev/null "/usr/share/libalpm/hooks/$_hk" 2>/dev/null || true
  done
  unset _hk
  # Comment out noisy build-time curl XferCommand so pacman uses its native downloader (avoids 404 spam on optional .db.sig)
  sed -i 's/^XferCommand = \/usr\/bin\/curl/#XferCommand = \/usr\/bin\/curl/' /etc/pacman.conf 2>/dev/null || true
fi

# ── strict sandbox hardening (WS_SANDBOX=strict) ──────────────────────────
if [[ "${WS_SANDBOX:-standard}" == "strict" ]]; then
  umask 077
  chmod 700 "$WS_HOME" 2>/dev/null || true
  printf 'umask 077\n' > /etc/profile.d/ws-sandbox-strict.sh 2>/dev/null || true
fi

# ── nested containers (WS_NESTED_CONTAINERS=nested) ──────────────────────────────────
# The image's own podman engine runs containers inside this one, with its
# store on the home volume. ws hands in seccomp=unconfined and
# /dev/net/tun at creation; three seeds here make first boot work. All
# idempotent — the config files land on the persistent home volume and are
# rewritten only when missing, so user edits survive.
if [[ "${WS_NESTED_CONTAINERS:-off}" == "nested" ]]; then
  if [[ ! -x /usr/bin/podman ]]; then
    log "warning: WS_NESTED_CONTAINERS=nested but the image has no podman — rebuild with --build"
  else
    # subuid/subgid: a subordinate-ID range for the second-level user
    # namespace. It must fit inside THIS container's own mapping (see
    # /proc/self/uid_map), hence the computed count; start at 2000 to stay
    # clear of real users. Without it, newuidmap refuses the nested mapping.
    _max_uid="$(awk '{e=$1+$3-1; if(e>m)m=e} END{print m+0}' /proc/self/uid_map)"
    _sub_count=$((_max_uid - 1999))
    if ((_sub_count > 0)); then
      _sub_line="${USER_NAME}:2000:${_sub_count}"
      for _sub_file in /etc/subuid /etc/subgid; do
        grep -q "^${USER_NAME}:" "$_sub_file" 2>/dev/null ||
          printf '%s\n' "$_sub_line" >> "$_sub_file"
      done
      unset _sub_file
    else
      log "warning: nested containers: no usable subordinate-ID range in this mapping"
    fi
    unset _max_uid _sub_count _sub_line

    # newuidmap/newgidmap need CAP_SETUID/CAP_SETGID over THIS container's
    # user namespace to write the nested mapping. Caps baked at image BUILD
    # time carry a rootid that does not translate into the container's user
    # namespace — the kernel silently ignores them and nested rootless
    # engines die with "cannot set up namespace using newuidmap". Setting
    # them HERE, from inside the running container, writes xattrs the
    # kernel honors. The setuid bit must go too: the kernel prefers file
    # caps, so a setuid bit plus stale caps equals no elevation at all.
    if command -v setcap >/dev/null 2>&1; then
      [[ -x /usr/bin/newuidmap ]] &&
        { chmod u-s /usr/bin/newuidmap 2>/dev/null || true; setcap cap_setuid=ep /usr/bin/newuidmap 2>/dev/null || true; }
      [[ -x /usr/bin/newgidmap ]] &&
        { chmod u-s /usr/bin/newgidmap 2>/dev/null || true; setcap cap_setgid=ep /usr/bin/newgidmap 2>/dev/null || true; }
    fi

    # storage.conf: force fuse-overlayfs. The graph root sits on this
    # container's overlay, and the kernel refuses overlay-on-overlay;
    # fuse-overlayfs (/dev/fuse, passed by ws) is the
    # rootless way through. Rootless graph/run roots are podman defaults.
    _cc_dir="$WS_HOME/.config/containers"
    if [[ ! -f "$_cc_dir/storage.conf" ]]; then
      mkdir -p "$_cc_dir"
      printf '[storage]\ndriver = "overlay"\n\n[storage.options.overlay]\nmount_program = "/usr/bin/fuse-overlayfs"\n' \
        > "$_cc_dir/storage.conf"
    fi
    # containers.conf: podman 6 enables unprivileged ICMP by default, which
    # makes crun write ping_group_range into the read-only /proc/sys of a
    # nested container and abort creation. Opt out.
    if [[ ! -f "$_cc_dir/containers.conf" ]]; then
      mkdir -p "$_cc_dir"
      printf '[containers]\nenable_unprivileged_icmp = false\n' > "$_cc_dir/containers.conf"
    fi
    chown -R "$USER_NAME:$GROUP_NAME" "$_cc_dir"
    unset _cc_dir
  fi
fi

# NOTE: no supplementary-group setup (video/render/audio/…). shadow-utils
# cannot lock /etc/group inside a rootless user namespace, and it isn't
# needed: podman --device + the host's udev ACLs on /dev/* already grant the
# mapped UID full device access (verified with nvidia-smi / /dev/dri).

# ── session services for the Wayland-only GUI modes ───────────────────────
# ws passes:
#   WS_GUI_MODE       direct | cage | sway | labwc | x11 (x11 uses the host
#                     X server — unix socket on Linux, XQuartz TCP on macOS —
#                     so nothing is started here for it)
#   WS_NO_DISPLAY     1 when --no-display was given
#   WS_SHARE_RUNTIME  minimal | all
#   WS_CAGE_RT        private runtime dir for --gui nested (default below)
#   WS_SWAY_RT        private runtime dir for --gui sway (used by ws-sway)
GUI_MODE="${WS_GUI_MODE:-direct}"
NO_DISPLAY="${WS_NO_DISPLAY:-0}"
SHARE_RUNTIME="${WS_SHARE_RUNTIME:-minimal}"
XWS_LOG="/tmp/xwayland-satellite.log"

# --share-runtime minimal (the default) bind-mounts only individual sockets
# from XDG_RUNTIME_DIR, so the directory itself is container-local and podman
# created it root-owned. xwayland-satellite creates its own Wayland socket
# inside it, so it has to be writable by the session user. With
# --share-runtime all the real host directory is mounted and already correct —
# leave it alone.
if [[ -n "${XDG_RUNTIME_DIR:-}" && "$SHARE_RUNTIME" != "all" ]]; then
  mkdir -p "$XDG_RUNTIME_DIR" 2>/dev/null || true
  if [[ -d "$XDG_RUNTIME_DIR" && -O "$XDG_RUNTIME_DIR" ]]; then
    chown "$USER_NAME:$GROUP_NAME" "$XDG_RUNTIME_DIR" 2>/dev/null || true
    chmod 700 "$XDG_RUNTIME_DIR" 2>/dev/null || true
  fi
fi

# Session bus: in minimal mode the host's bus socket is mounted when it exists;
# if it doesn't (non-systemd host), start a container-local one so
# notifications/portal clients still have something to talk to.
if [[ "$NO_DISPLAY" != "1" && -n "${XDG_RUNTIME_DIR:-}" && ! -S "$XDG_RUNTIME_DIR/bus" ]] &&
   command -v dbus-daemon >/dev/null 2>&1; then
  if setpriv --reuid="$HOST_UID" --regid="$HOST_GID" --init-groups -- \
       env "HOME=$WS_HOME" "USER=$USER_NAME" "LOGNAME=$USER_NAME" \
           "XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR" \
       dbus-daemon --session --address="unix:path=$XDG_RUNTIME_DIR/bus" --fork \
       >>/tmp/ws-dbus.log 2>&1; then
    log "container-local dbus session bus at unix:path=$XDG_RUNTIME_DIR/bus"
    # Exec'd clients get ENV_ARGS from ws, which cannot know
    # about a bus it didn't start; make login shells pick it up.
    printf 'export DBUS_SESSION_BUS_ADDRESS="${DBUS_SESSION_BUS_ADDRESS:-unix:path=%s/bus}"\n' \
      "$XDG_RUNTIME_DIR" > /etc/profile.d/ws-container-dbus.sh
  fi
fi

# --gui direct: serve X11 from INSIDE the container with xwayland-satellite.
# The socket lands in the container-local /tmp/.X11-unix, which is deliberately
# NOT bind-mounted in this mode, so a container X client can only ever reach
# this server and never the host's.
#
# --gui cage/sway deliberately do NOT start it: cage and sway embed their own
# Xwayland for the apps they host, and a second server would hand any
# `podman exec`'d X app a straight route to the host compositor, defeating the
# kiosk boundary.
#
# --gui x11 uses the host's X server instead — no satellite.
#
# The socket guard also covers a bare `podman run` of the image (the image CMD
# goes through this same entrypoint) where nothing mounted a compositor socket.
WL_NAME="${WAYLAND_DISPLAY:-wayland-0}"
if [[ "$GUI_MODE" == "direct" && "$NO_DISPLAY" != "1" && -n "${XDG_RUNTIME_DIR:-}" &&
      -S "$XDG_RUNTIME_DIR/$WL_NAME" ]]; then
  if command -v xwayland-satellite >/dev/null 2>&1; then
    if ! pgrep -u "$HOST_UID" -f xwayland-satellite >/dev/null 2>&1; then
      mkdir -p /tmp/.X11-unix
      chown "$HOST_UID:$HOST_GID" /tmp/.X11-unix 2>/dev/null || true
      setpriv --reuid="$HOST_UID" --regid="$HOST_GID" --init-groups -- \
        env "HOME=$WS_HOME" "USER=$USER_NAME" "LOGNAME=$USER_NAME" \
            "XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR" \
            "WAYLAND_DISPLAY=$WL_NAME" "DISPLAY=:0" \
        xwayland-satellite :0 >>"$XWS_LOG" 2>&1 &
      log "xwayland-satellite started on DISPLAY=:0 (log: $XWS_LOG)"
    fi
  else
    log "xwayland-satellite not installed in container; skipping container-local X11 server (pure Wayland active)"
  fi
fi

# --gui cage/sway do NOT need setup here: the kiosk compositor's runtime-dir
# problem (it must bind a socket named after $WAYLAND_DISPLAY, which collides
# with the host socket bind-mounted at that path) is handled by
# /usr/local/bin/ws-cage and /usr/local/bin/ws-sway, which ws
# uses as the kiosk commands. That has to be a per-run wrapper rather than
# entrypoint setup, because the compositor consumes the symlink on every
# invocation and clients are normally `podman exec`'d in later, never seeing
# this script's environment at all. See container/ws-cage.sh / ws-sway.sh.

if [[ "$#" -eq 2 && "$1" == "sleep" && "$2" == "infinity" ]]; then
  set -- sh -c 'trap "exit 0" TERM INT; while :; do sleep 3600 & wait $!; done'
fi

log "user $USER_NAME (uid=$HOST_UID gid=$HOST_GID) ready; exec: $*"
exec setpriv --reuid="$HOST_UID" --regid="$HOST_GID" --init-groups -- \
  env "HOME=$WS_HOME" "USER=$USER_NAME" "LOGNAME=$USER_NAME" "$@"
