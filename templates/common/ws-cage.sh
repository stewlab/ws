#!/usr/bin/env bash
# ws-cage — launch cage inside the container with a usable private runtime dir.
#
# Why this exists
# ---------------
# In --gui cage, cage is BOTH a Wayland client of the host compositor AND the
# compositor for the apps it hosts, so wlroots must bind its own listening
# socket. It names that socket after $WAYLAND_DISPLAY — normally "wayland-0" —
# which is exactly the path where ws bind-mounts the HOST's
# compositor socket. bind() then fails with EADDRINUSE, and the unlink fallback
# fails with EBUSY because that path is a mountpoint, not a plain file.
#
# The workaround is to point cage at a private runtime dir containing a SYMLINK
# to the host socket: cage connects through the symlink, then unlinks it and
# binds its own socket at that path. Apps it hosts inherit this dir, so they
# reach cage's compositor and never the host's — which is the kiosk boundary.
#
# The symlink has to be re-created on EVERY run, not once at container start:
# cage consumes it (unlinks the symlink) and also removes its own socket when
# it exits. Doing this here rather than in the entrypoint means it works for
# both the persistent path (where clients are `podman exec`'d and never see the
# entrypoint's environment) and the non-persistent one, where the entrypoint
# exec's cage directly.
#
# No clipboard bridge: cage implements no data-control, so there is nothing to
# watch or manage — its kiosk simply has its own clipboard. To move data out of
# cage, write it into the workspace (bind-mounted at the same path on the
# host). For a clipboard that works in both directions use --gui sway.
set -euo pipefail

CAGE_RT="${WS_CAGE_RT:-/tmp/ws-cage-rt}"
HOST_RT="${WS_HOST_RT:-${XDG_RUNTIME_DIR:-/run/user/1000}}"
WL_NAME="${WAYLAND_DISPLAY:-wayland-0}"

# ws-clipboard resolves the cage dir from the environment; pin it here too so a
# hand-run ws-cage.sh behaves like the `podman exec` one.
export WS_CAGE_RT="$CAGE_RT"

if [[ ! -S "$HOST_RT/$WL_NAME" ]]; then
  printf 'ws-cage: no compositor socket at %s/%s\n' "$HOST_RT" "$WL_NAME" >&2
  printf 'ws-cage: is the container running with --gui cage against a Wayland session?\n' >&2
  exit 1
fi

mkdir -p "$CAGE_RT/pulse"
# The dir is container-local (podman may have created it root-owned in an older
# layout); we run as the session user, so take it over where we can.
chmod 700 "$CAGE_RT" "$CAGE_RT/pulse" 2>/dev/null || true

# -f replaces the stale socket a previous cage left behind; -n never descends
# through an existing symlink. Either way we end up linked to the host socket.
ln -sfn "$HOST_RT/$WL_NAME" "$CAGE_RT/$WL_NAME"
# PULSE_SERVER/DBUS_SESSION_BUS_ADDRESS are absolute paths so apps using them
# are unaffected, but clients that probe XDG_RUNTIME_DIR directly still work.
if [[ -S "$HOST_RT/bus" ]]; then
  ln -sfn "$HOST_RT/bus" "$CAGE_RT/bus" || true
fi
if [[ -S "$HOST_RT/pulse/native" ]]; then
  ln -sfn "$HOST_RT/pulse/native" "$CAGE_RT/pulse/native" || true
fi
if [[ -S "$HOST_RT/pipewire-0" ]]; then
  ln -sfn "$HOST_RT/pipewire-0" "$CAGE_RT/pipewire-0" || true
fi

# cage and everything it hosts must look only at this dir.
export XDG_RUNTIME_DIR="$CAGE_RT"

exec cage "$@"
