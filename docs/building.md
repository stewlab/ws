# Building from Source & Development

## Building from Source

Build in a container — no host toolchain:

```sh
scripts/build.sh .
mkdir -p ~/.local/bin && install -m 755 bin/ws ~/.local/bin/ws
ws version

scripts/build.sh --target test .   # full test suite; failure fails the build
```

The script uses the first container engine it finds — podman, docker, or
nerdctl; `CONTAINER_RUNTIME` overrides the choice — and exports the binary
into `bin/`. A local engine runs `<engine> build --output
type=local,dest=bin`; a remote podman client (macOS, where podman runs the
engine in a machine) instead copies the binary out of the built image,
since `--output type=local` is unsupported there. Engine flags pass
through, so `--no-cache` rebuilds every layer.

`install` (not `cp`) replaces the file by rename, so a running ws never
blocks it with "Text file busy". `GOOS` and `GOARCH` default to the host,
so `scripts/build.sh .` emits a `bin/ws` for the machine it runs on. Pass
them to cross-build instead — Linux is the product target, cross-compiled
in-container by zig cc for amd64, arm64, riscv64, 386, and arm, no
per-target toolchain, no emulation:

```sh
scripts/build.sh --build-arg GOOS=linux --build-arg GOARCH=arm64 .
```

The macOS, Windows, and FreeBSD binaries build with CGO off, since the
embedded engine stubs out outside Linux, and need no target toolchain. On
macOS the result drives podman machine, apple-container, or Docker
Desktop; container execution (`ws build`, lifecycle) stays Linux-only.

Build against a different spod than the pin (`dev` resolves the branch
head direct from the VCS; the stamp proves which one landed):

```sh
scripts/build.sh --build-arg spod_ref=dev .
scripts/build.sh --build-arg spod_ref=v0.1.0 .
scripts/build.sh --build-context spod=/path/to/spod \
  --target binary-local-spod .
```

Or build with ws itself — the workspace image ships `go`, so
`ws os build` creates it (under spod, `ws run` imports an existing image
from local engine storage without a download, else builds it):

```sh
ws run -- sh -c 'GOWORK=off CGO_ENABLED=1 go build -trimpath -tags netgo,osusergo -ldflags "-s -w -linkmode external -extldflags -static" -o bin/ws .'
install -m 755 bin/ws ~/.local/bin/ws
```

Host builds need Go 1.27+, a C compiler, and CGO (spod's libcontainer
constructor — without CGO the binary compiles but cannot run spod containers).
To guarantee a 100% statically linked binary against **musl** with **zero glibc
dependencies**, compile using `zig cc`:

```sh
GOWORK=off CGO_ENABLED=1 CC="zig cc -target x86_64-linux-musl" \
  go build -trimpath -tags 'netgo osusergo' \
  -ldflags '-s -w -linkmode external -extldflags "-static"' -o ws .
install -m 755 ws ~/.local/bin/ws
```

(For aarch64, use `CC="zig cc -target aarch64-linux-musl"` and `GOARCH=arm64`.)

`GOWORK=off` builds against the tracked spod pin instead of any
enclosing workspace. The Development & Testing section covers other
spod refs and local checkouts.

## Development & Testing

Development happens on short-lived feature branches off `main`, merged
through pull requests gated by CI; conventions are in CONTRIBUTING.md
and the release runbook in RELEASING.md.

ws pins a spod version in `go.mod`; `GOWORK=off` builds against the pin
when an enclosing workspace would interfere:

```sh
GOWORK=off CGO_ENABLED=1 go build -o ws .
GOWORK=off go test ./...
```

Test against another spod ref or a local checkout:

```sh
# Any ref (main, a branch, a commit): record the pseudo-version, build, restore the pin
GOWORK=off go get github.com/stewlab/spod@main
GOWORK=off CGO_ENABLED=1 go build -trimpath -tags 'netgo osusergo' \
  -ldflags '-s -w -linkmode external -extldflags "-static"' -o ws .
git restore go.mod go.sum

# A local checkout: a git-ignored go.work, removed when done
cat > go.work <<EOF
go 1.27.3

use .

replace github.com/stewlab/spod => /path/to/spod
EOF
CGO_ENABLED=1 go build -o ws .
trash go.work
```

A leftover `go.work` cannot break container builds: `.containerignore`
excludes it from the build context and the Containerfile builds with
`GOWORK=off`, so image builds always resolve the tracked pin. Host
builds with a `go.work` present use the local spod — that is the point
of the overlay — so remove it when you are done.

Native Linux builds keep CGO enabled (spod's libcontainer namespace init
is a cgo constructor; `netgo osusergo` keep DNS and user lookups in Go).
`CGO_ENABLED=0` Linux builds compile but cannot execute spod containers.
The source tree keeps `NOTICE` and `LICENSE-APACHE-2.0` alongside ws's
MIT `LICENSE` (spod is vendored/used under Apache-2.0); release binary
archives ship the ws binary alone — keep the licenses alongside when you
redistribute (e.g. in `~/.local/share/licenses/ws/`).

spod storage follows `engine.DefaultRoot`: `SPOD_ROOT` overrides
`XDG_DATA_HOME/spod/storage` (default `~/.local/share/spod/storage`).
spod runs host networking only — `ws init` writes `network_mode = "host"`
for it — while fresh configurations on external runtimes default to
private networking. An explicit `network_mode` in the config always wins,
and where host networking cannot reach the real host (an engine VM on
macOS/Windows), ws publishes configured ports on private networking
instead and says so.
