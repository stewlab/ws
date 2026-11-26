#!/bin/sh
# Install the server-appliance tools Ubuntu does not package.
#
# Invoked from .ws/config.toml's update_command on first create and on
# `ws run -u` (and again by the module starter if a binary is missing).
# Every step is idempotent: existing binaries are left alone, apt-get is
# safe to repeat, and the script is architecture-aware for arm64/amd64.
set -eu

SUDO=
if [ "$(id -u)" -ne 0 ]; then
	SUDO="sudo"
fi

case "$(uname -m)" in
aarch64 | arm64) forgejo_arch=arm64 ;;
x86_64 | amd64) forgejo_arch=amd64 ;;
*)
	echo "[ws] Unsupported architecture: $(uname -m)" >&2
	exit 1
	;;
esac

# Pinned upstream releases. Override in the environment for a one-off run.
FORGEJO_VERSION="${FORGEJO_VERSION:-17.0.2}"
FORGEJO_RUNNER_VERSION="${FORGEJO_RUNNER_VERSION:-13.2.2}"

echo "[ws] Installing server appliance packages..."
$SUDO env DEBIAN_FRONTEND=noninteractive apt-get update
$SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
	ca-certificates curl openssh-server socat borgbackup git git-lfs python3 sccache zstd

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

if ! command -v forgejo >/dev/null 2>&1; then
	echo "[ws] Installing Forgejo ${FORGEJO_VERSION}..."
	curl -fsSL -o "$tmp/forgejo" \
		"https://codeberg.org/forgejo/forgejo/releases/download/v${FORGEJO_VERSION}/forgejo-${FORGEJO_VERSION}-linux-${forgejo_arch}"
	$SUDO install -m 0755 "$tmp/forgejo" /usr/local/bin/forgejo
fi

if ! command -v forgejo-runner >/dev/null 2>&1; then
	echo "[ws] Installing Forgejo runner ${FORGEJO_RUNNER_VERSION}..."
	curl -fsSL -o "$tmp/forgejo-runner" \
		"https://code.forgejo.org/forgejo/runner/releases/download/v${FORGEJO_RUNNER_VERSION}/forgejo-runner-${FORGEJO_RUNNER_VERSION}-linux-${forgejo_arch}"
	$SUDO install -m 0755 "$tmp/forgejo-runner" /usr/local/bin/forgejo-runner
fi

if ! command -v ollama >/dev/null 2>&1; then
	echo "[ws] Installing Ollama..."
	curl -fsSL -o "$tmp/ollama.tar.zst" \
		"https://ollama.com/download/ollama-linux-${forgejo_arch}.tar.zst"
	zstd -d -o "$tmp/ollama.tar" "$tmp/ollama.tar.zst"
	$SUDO tar -xf "$tmp/ollama.tar" -C /usr/local
fi

echo "[ws] Server appliance tools are ready."
