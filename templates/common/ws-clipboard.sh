#!/usr/bin/env bash
# ws-clipboard — clipboard bridge between the host compositor and the kiosk
# (the nested sway/labwc session).
#
# Why this exists
# ---------------
# In a bridged kiosk (--gui sway / --gui labwc) the kiosk is its own compositor, so the host clipboard is
# invisible inside it: the two compositors keep two unrelated selections, and
# without this bridge a copy on one side never reaches a paste on the other.
# It mirrors selections with wl-copy, event-driven on both sides: one
# `wl-paste --watch` per type class, because a watcher only reports selections
# that offer the type it was told to watch. wl-copy only ever offers one MIME
# type per copy, hence the type choice below.
#
# Only data-control compositors get this bridge (sway and labwc do): their
# selection can be watched. cage implements none, so --gui cage simply has its
# own clipboard — to move data out of cage, write it into the workspace, which
# is bind-mounted at the same path on the host.
#
# Echo suppression
# ----------------
# To keep the two sides from bouncing a copy back and forth forever, every push
# records the payload digest as "last pushed to <side>"; the destination's own
# watcher sees that same digest and drops it once. Content, not timing: a real
# re-copy of identical bytes later still goes through.
#
# MIME types
# ----------
# Only ONE MIME type can be mirrored per copy (wl-copy offers one type, plus
# text aliases), so for each selection we pick the most useful one it offers:
#   1. text/uri-list, when at least one target exists inside the container (and
#      then only those reachable ones are mirrored) — the workspace and other
#      bind-mounted host paths keep their host path here, whereas the
#      container's $HOME is a private volume and /tmp is container-local;
#   2. an image/* type (paste the pixels);
#   3. otherwise text (text/plain, UTF8_STRING, any text/*).
# Set WS_CLIPBOARD_TYPE=<mime> to mirror only that type instead ("auto" is the
# default). A file copy with no reachable target falls through to the image or
# text it also offers (usually the URI list as text), so the kiosk clipboard
# only stays untouched when nothing is recognised at all.
#
# Started automatically by ws-sway; safe to run by hand. Ctrl-C or SIGTERM to
# stop. It re-establishes the watches if a connection drops.
# `--choose TYPES URILIST` prints the type it would pick (debug/self-test).
#
# Env overrides: WS_KIOSK_RT (legacy: WS_KIOSK_RT), WS_KIOSK_WL
#   (legacy: WS_KIOSK_WL), WS_HOST_RT, WS_HOST_WL, WS_CLIPBOARD_TYPE
#   (default: auto), WS_CLIPBOARD_DEBUG (1 = trace every decision to stderr).
set -euo pipefail

KIOSK_RT="${WS_KIOSK_RT:-/tmp/ws-kiosk-rt}"
HOST_RT="${WS_HOST_RT:-/run/user/1000}"
TYPE="${WS_CLIPBOARD_TYPE:-auto}"

# The compositor we want is a real socket, never a symlink: ws-sway symlinks
# the host socket *into* the sway runtime dir and the sway compositor then
# replaces it with its own. Selecting the non-symlink socket therefore finds
# the right one on each side, whatever the wayland-N numbering happens to be
# (sway always starts its search at wayland-1).
detect_socket() {
  local s
  for s in "$1"/wayland-*; do
    [[ -S "$s" && ! -L "$s" ]] && { printf '%s' "${s##*/}"; return 0; }
  done
  return 1
}

resolve_sockets() {
  if [[ -z "${WS_KIOSK_WL:-}" ]]; then
    for _ in $(seq 1 100); do
      WS_KIOSK_WL="$(detect_socket "$KIOSK_RT" || true)"
      [[ -n "$WS_KIOSK_WL" ]] && break
      sleep 0.1
    done
  fi
  if [[ -z "${WS_KIOSK_WL:-}" ]]; then
    printf 'ws-clipboard: no kiosk compositor socket in %s\n' "$KIOSK_RT" >&2
    exit 1
  fi
  if [[ -z "${WS_HOST_WL:-}" ]]; then
    WS_HOST_WL="$(detect_socket "$HOST_RT" || true)"
  fi
  if [[ -z "${WS_HOST_WL:-}" ]]; then
    printf 'ws-clipboard: no host compositor socket in %s\n' "$HOST_RT" >&2
    exit 1
  fi
  export WS_KIOSK_WL WS_HOST_WL
}

run_on() {
  local side="$1"
  shift
  case "$side" in
    host) XDG_RUNTIME_DIR="$HOST_RT" WAYLAND_DISPLAY="$WS_HOST_WL" "$@" ;;
    kiosk) XDG_RUNTIME_DIR="$KIOSK_RT" WAYLAND_DISPLAY="$WS_KIOSK_WL" "$@" ;;
  esac
}

# WS_CLIPBOARD_DEBUG=1 traces every decision to stderr (the bridge log).
dbg() {
  if [[ "${WS_CLIPBOARD_DEBUG:-0}" == "1" ]]; then
    printf 'ws-clipboard: %s\n' "$*" >&2
  fi
}

# choose_type TYPES URILIST -> the MIME type to mirror; non-zero if none fits.
choose_type() {
  local types="$1" urilist="${2:-}" t uri
  local -a tl
  read -ra tl <<<"$types"   # offered types may be newline- or space-separated
  if [[ "$TYPE" != "auto" ]]; then
    for t in "${tl[@]}"; do
      if [[ "$t" == "$TYPE" ]]; then printf '%s' "$t"; return 0; fi
    done
    return 1
  fi
  # A file copy is worth mirroring when at least one target is reachable here
  # (sync_one then mirrors just the reachable ones).
  if [[ -n "$urilist" ]]; then
    while IFS= read -r uri; do
      uri="${uri%$'\r'}"
      [[ "$uri" == file://* ]] || continue
      if [[ -e "${uri#file://}" ]]; then printf 'text/uri-list'; return 0; fi
    done <<<"$urilist"
  fi
  for t in "${tl[@]}"; do
    if [[ "$t" == image/* ]]; then printf '%s' "$t"; return 0; fi
  done
  for t in 'text/plain;charset=utf-8' 'text/plain' 'UTF8_STRING' 'STRING'; do
    for uri in "${tl[@]}"; do
      if [[ "$uri" == "$t" ]]; then printf '%s' "$uri"; return 0; fi
    done
  done
  for t in "${tl[@]}"; do
    # text/uri-list is only meaningful as a file copy, handled above.
    if [[ "$t" == text/* && "$t" != text/uri-list ]]; then printf '%s' "$t"; return 0; fi
  done
  return 1
}

# sync_one SIDE — mirror SIDE's current selection to the other side.
sync_one() {
  local side="$1" dst types urilist pick uri filtered payload digest state_in state_out seen
  dst="kiosk"; [[ "$side" == kiosk ]] && dst="host"
  cat >/dev/null 2>&1 || true   # drain the watcher's stdin; we fetch what we want

  # Deliberately no lock file here: wl-copy daemonises and would inherit an open
  # lock fd, holding the lock until the selection is replaced. Two overlapping
  # syncs would only duplicate a push, which is harmless.

  # The watch event fires as soon as the selection changes, sometimes before the
  # new offer carries its type list (sway especially): retry briefly instead of
  # dropping the copy on a transient empty answer.
  types=""
  for _try in 1 2 3 4 5 6 7 8; do
    types="$(run_on "$side" wl-paste --list-types 2>/dev/null || true)"
    [[ -n "$types" ]] && break
    sleep 0.1
  done
  [[ -n "$types" ]] || return 0
  urilist=""
  if grep -qxF 'text/uri-list' <<<"$types"; then
    urilist="$(run_on "$side" wl-paste --no-newline -t text/uri-list 2>/dev/null || true)"
  fi
  pick="$(choose_type "$types" "$urilist")" || { dbg "no usable type on $side"; return 0; }

  # Read the payload once into a file: it has to be hashed *and* replayed, and
  # a shell variable would truncate at NUL bytes (images, pdfs, …).
  payload="$(mktemp "${TMPDIR:-/tmp}/ws-clip.XXXXXX")"
  if [[ "$pick" == text/uri-list ]]; then
    filtered=""
    while IFS= read -r uri; do
      uri="${uri%$'\r'}"
      [[ "$uri" == file://* && -e "${uri#file://}" ]] || continue
      filtered+="$uri"$'\r\n'
    done <<<"$urilist"
    if [[ -z "$filtered" ]]; then dbg "no reachable file targets"; rm -f "$payload"; return 0; fi
    printf '%s' "$filtered" >"$payload"
  else
    for _try in 1 2 3 4 5; do
      run_on "$side" wl-paste --no-newline -t "$pick" >"$payload" 2>/dev/null || true
      [[ -s "$payload" ]] && break
      sleep 0.1
    done
    if [[ ! -s "$payload" ]]; then dbg "empty payload for $pick"; rm -f "$payload"; return 0; fi
  fi
  digest="$(sha256sum <"$payload" | cut -d' ' -f1)"

  # One copy wakes every watcher watching a type it offers, so the same digest
  # arrives a few times in a row: remember what was pushed in the last couple of
  # seconds. Deliberately time-boxed — copying identical bytes again later (after
  # the other side moved on) must still go through.
  seen="$KIOSK_RT/ws-clipboard.seen-$side"
  if [[ "$(cat "$seen" 2>/dev/null || true)" == "$digest" ]] &&
     (( $(date +%s) - $(stat -c %Y "$seen" 2>/dev/null || echo 0) < 3 )); then
    rm -f "$payload"
    return 0
  fi
  printf '%s\n' "$digest" >"$seen"

  # Echo suppression: what we inject comes straight back as an event on the
  # destination's watcher. So a watcher on side S compares against what was last
  # pushed *to* S; a push made here is recorded against its destination.
  state_in="$KIOSK_RT/ws-clipboard.to-$side"
  state_out="$KIOSK_RT/ws-clipboard.to-$dst"
  if [[ "$(cat "$state_in" 2>/dev/null || true)" == "$digest" ]]; then
    dbg "echo on $side dropped (${digest:0:12})"
    rm -f "$state_in" "$payload"
    return 0
  fi
  dbg "push $side -> $dst $pick ($(stat -c%s "$payload") bytes, ${digest:0:12})"
  # Record before pushing: wl-copy returns as soon as it has forked, and the
  # echo can arrive before a write placed after it would ever run.
  printf '%s\n' "$digest" >"$state_out"
  if ! run_on "$dst" wl-copy -t "$pick" <"$payload"; then
    rm -f "$state_out"
  fi
  rm -f "$payload"
}

# `wl-paste --watch` only reports selections that offer the type it was told to
# watch (without -t it watches text types only), so image copies would never
# wake the bridge. Run one watcher per type class; they all call the same sync,
# and the seen-digest check drops the duplicates.
WATCH_TYPES=(text/plain image/png image/jpeg)

# watch_side SIDE — supervise one watcher per type for SIDE. Returns as soon as
# one of them exits (socket gone, compositor restart) so the caller restarts the
# set, and takes its siblings down with it.
watch_side() {
  local side="$1" t pids=()
  trap 'for _p in "${pids[@]}"; do kill "$_p" 2>/dev/null || true; done; exit 0' INT TERM
  for t in "${WATCH_TYPES[@]}"; do
    run_on "$side" exec wl-paste --no-newline -t "$t" --watch "$0" --sync "$side" &
    pids+=("$!")
  done
  wait -n || true
  for t in "${pids[@]}"; do kill "$t" 2>/dev/null || true; done
  wait 2>/dev/null || true
}

# Stop the watchers with the bridge, so a killed bridge never leaves a
# wl-paste --watch child behind syncing twice.
trap 'for _j in $(jobs -p); do kill "$_j" 2>/dev/null || true; done; exit 0' INT TERM

case "${1:-}" in
  --choose)
    shift
    choose_type "${1:-}" "${2:-}"
    printf '\n'
    ;;
  --sync)
    resolve_sockets
    sync_one "${2:-host}"
    ;;
  *)
    resolve_sockets
    printf 'ws-clipboard: host %s/%s <-> kiosk %s/%s (types: %s)\n' \
      "$HOST_RT" "$WS_HOST_WL" "$KIOSK_RT" "$WS_KIOSK_WL" "$TYPE" >&2
    # Per-run state: a fresh kiosk must not inherit the previous run's idea of
    # what was already seen or pushed.
    rm -f "$KIOSK_RT"/ws-clipboard.seen-* "$KIOSK_RT"/ws-clipboard.to-*
    while :; do
      watch_side host & _hp=$!
      # Start the sway side a moment later: both deliver the current selection
      # at startup, and starting them together would swap the two clipboards on
      # first run. Host first = host wins, as before.
      sleep 0.5
      watch_side kiosk & _sp=$!
      wait -n || true
      kill "$_hp" "$_sp" 2>/dev/null || true
      wait 2>/dev/null || true
      # The kiosk window closing takes its socket with it. Idle until one
      # appears again instead of respawning both halves every second.
      if ! detect_socket "$KIOSK_RT" >/dev/null 2>&1; then
        printf 'ws-clipboard: kiosk socket gone; waiting for it to return\n' >&2
        while ! detect_socket "$KIOSK_RT" >/dev/null 2>&1; do sleep 1; done
        WS_KIOSK_WL="$(detect_socket "$KIOSK_RT")"
        export WS_KIOSK_WL
      fi
      sleep 1
    done
    ;;
esac
