#!/bin/sh
# Build the ws binary in a container.
#
# A podman client without a local engine (macOS, where the engine runs in a
# podman machine) cannot export build artifacts with --output type=local.
# This script exports into bin/ on a local engine and copies the artifact
# out of the built image otherwise, so the same invocation works on both.
#
# podman, docker, and nerdctl are supported: the first found is used, and
# CONTAINER_RUNTIME overrides the choice. The copy-out path belongs to
# podman; docker and nerdctl export with --output.
#
# Usage: scripts/build.sh [container build arguments] [context]
#   scripts/build.sh .
#   scripts/build.sh --build-arg GOARCH=arm64 .
#   scripts/build.sh --build-arg GOOS=darwin --build-arg GOARCH=arm64 .
#   scripts/build.sh --build-context spod=/path/to/spod --target binary-local-spod .
#   scripts/build.sh --target test .   # suite only, no artifact
#
# GOOS and GOARCH default to the host, so the plain invocation emits a
# binary for the machine running it. Pass --build-arg to cross-build; any
# other engine flag passes through, e.g. --no-cache to rebuild from scratch.
#
# The context defaults to ".".
set -eu

cd "$(dirname "$0")/.."

artifact=/ws
output=bin/ws
target=
goos=
goarch=

die() {
	printf '%s\n' "$*" >&2
	exit 2
}

runtime=${CONTAINER_RUNTIME:-}
if [ -z "$runtime" ]; then
	for candidate in podman docker nerdctl; do
		if command -v "$candidate" >/dev/null 2>&1; then
			runtime=$candidate
			break
		fi
	done
fi
[ -n "$runtime" ] || die "build.sh: no container engine found (podman, docker, or nerdctl)"

# Scanned in a function so the build call below keeps its arguments intact.
scan() {
	while [ "$#" -gt 0 ]; do
		case $1 in
		--target)
			[ "$#" -ge 2 ] || die "build.sh: --target requires a value"
			target=$2
			shift 2
			;;
		--target=*)
			target=${1#*=}
			shift
			;;
		--build-arg)
			[ "$#" -ge 2 ] || die "build.sh: --build-arg requires a value"
			record_build_arg "$2"
			shift 2
			;;
		--build-arg=*)
			record_build_arg "${1#*=}"
			shift
			;;
		-t | --tag | --tag=* | --output | --output=* | --iidfile | --iidfile=*)
			die "build.sh: $1 is set by the script"
			;;
		*)
			shift
			;;
		esac
	done
}

# The caller's GOOS and GOARCH win; the defaults below skip them.
record_build_arg() {
	case $1 in
	GOOS=*) goos=${1#*=} ;;
	GOARCH=*) goarch=${1#*=} ;;
	GOOS) goos=${GOOS:-} ;;
	GOARCH) goarch=${GOARCH:-} ;;
	esac
}

scan "$@"

# Without a target the build stops at the artifact stage, which is last.
if [ -z "$target" ]; then
	set -- --target binary "$@"
	target=binary
fi

# Targets other than the artifact chains have nothing to extract.
case $target in
binary | binary-local-spod) ;;
*) exec "$runtime" build "$@" ;;
esac

# The artifact targets follow the host unless the caller chose a target.
# An unrecognised host leaves the Containerfile default (linux) in place.
if [ -z "$goos" ]; then
	case $(uname -s 2>/dev/null || true) in
	Darwin) goos=darwin ;;
	Linux) goos=linux ;;
	FreeBSD) goos=freebsd ;;
	MINGW* | MSYS* | CYGWIN*) goos=windows ;;
	esac
fi
if [ -z "$goarch" ]; then
	case $(uname -m 2>/dev/null || true) in
	arm64 | aarch64) goarch=arm64 ;;
	x86_64 | amd64) goarch=amd64 ;;
	i386 | i686) goarch=386 ;;
	armv6l | armv7l) goarch=arm ;;
	riscv64) goarch=riscv64 ;;
	esac
fi
[ -z "$goos" ] || set -- --build-arg "GOOS=$goos" "$@"
[ -z "$goarch" ] || set -- --build-arg "GOARCH=$goarch" "$@"

mkdir -p bin

if [ "$runtime" = podman ]; then
	case $("$runtime" info --format '{{.Host.ServiceIsRemote}}') in
	false)
		exec "$runtime" build --output type=local,dest=bin "$@"
		;;
	true) ;;
	*)
		die "build.sh: cannot determine whether the podman engine is local"
		;;
	esac
else
	exec "$runtime" build --output type=local,dest=bin "$@"
fi

# Remote client: build the artifact stage as an image and copy the binary
# out of it. The image and the container are throwaway.
image=ws-build-$$
container=ws-build-$$
cleanup() {
	"$runtime" rm -f "$container" >/dev/null 2>&1 || true
	"$runtime" rmi -f "$image" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP

"$runtime" build --tag "$image" "$@"
"$runtime" create --name "$container" "$image" >/dev/null
"$runtime" cp "$container:$artifact" "$output"
