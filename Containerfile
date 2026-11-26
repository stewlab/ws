# Containerfile for building the ws binary.
#
# Emit the binary as a build artifact (spod as pinned in go.mod):
#   scripts/build.sh .
#
# The script exports the artifact into bin/ on a local engine and copies it
# out of the built image on a remote client, which cannot export with
# --output type=local (macOS runs the engine in a podman machine).
#
# Build against a different spod than the go.mod pin:
#   scripts/build.sh --build-arg spod_ref=pin .
#   scripts/build.sh --build-arg spod_ref=v0.1.0 .
#
# Build against a local spod checkout (--target selects the chain that
# consumes the extra context; without it the build fails deliberately):
#   scripts/build.sh --build-context spod=/path/to/spod \
#     --target binary-local-spod .
#
# Run the test suite in the container (exit code is the test result):
#   podman build --target test .
#
# Every emitted binary is stamped with the embedded spod version, which
# `ws version` prints — for spod_ref=dev that is the dev branch's
# pseudo-version, whose suffix names the exact commit.
#
# The binary embeds the spod engine: container execution needs CGO for
# libcontainer's namespace constructor. zig cc is the single C compiler
# for every target — musl static, no per-target toolchain, no emulation:
# the container always runs on the builder platform while GOARCH selects
# the target architecture:
#   scripts/build.sh --build-arg GOARCH=arm64 .
# GOOS selects the target OS; scripts/build.sh defaults it, and GOARCH, to
# the host. Linux links CGO and is the product target; the other OSes build
# with CGO off (the embedded engine stubs out), so no macOS or Windows
# toolchain is involved:
#   scripts/build.sh --build-arg GOOS=darwin --build-arg GOARCH=arm64 .
# The Linux result is fully static and runs on any Linux with unprivileged
# user namespaces enabled.

FROM golang:1.27-alpine AS build

RUN apk add --no-cache git ca-certificates zig linux-headers

# GOARCH selects the target; unset defaults to the builder host architecture.
ARG GOARCH=
RUN arch="${GOARCH:-$(go env GOHOSTARCH)}"; \
    echo "$arch" > /tmp/goarch; \
    case "$arch" in \
      amd64) echo x86_64-linux-musl > /tmp/zigtarget ;; \
      arm64) echo aarch64-linux-musl > /tmp/zigtarget ;; \
      riscv64) echo riscv64-linux-musl > /tmp/zigtarget ;; \
      386) echo x86-linux-musl > /tmp/zigtarget ;; \
      arm) echo arm-linux-musleabihf > /tmp/zigtarget ;; \
      *) echo "unsupported GOARCH: $arch" >&2; exit 1 ;; \
    esac

# GOOS selects the target OS, which decides the toolchain: Linux links CGO
# against musl, everything else builds with CGO off.
ARG GOOS=linux

WORKDIR /src
# Workspace mode off: a host go.work must never redirect the pinned
# spod module to a path only the host can see. .containerignore keeps
# the file out of the context; this disables the mechanism itself.
ENV GOWORK=off

# Cache Go module downloads in a dedicated layer before copying source files
COPY go.mod go.sum ./
ARG spod_ref=pin
RUN if [ "$spod_ref" != "pin" ]; then GOPROXY=direct go get github.com/stewlab/spod@$spod_ref; fi && \
    go mod download

# The whole checkout, .git included, so the Go toolchain can stamp
# vcs.revision into the binary: a clone reports dev-<commit>, a
# submodule or worktree pointer (usable only on the host) and a tarball
# report plain dev. .containerignore keeps build outputs and workspace
# state out of the context, so a clean checkout reads as clean.
COPY . .

RUN V="$(git describe --tags --dirty 2>/dev/null || true)"; \
    export GOARCH="$(cat /tmp/goarch)"; \
    case "$GOOS" in \
      linux) export CGO_ENABLED=1 CC="zig cc -target $(cat /tmp/zigtarget)"; \
             static='-linkmode external -extldflags "-static"' ;; \
      *) export CGO_ENABLED=0; static= ;; \
    esac; \
    go build -trimpath -tags 'netgo osusergo' \
    -ldflags "-s -w $static ${V:+-X ws/internal/cli.version=$V} -X ws/internal/cli.spodVersion=$(go list -m -f '{{.Version}}' github.com/stewlab/spod)" \
    -o /out/ws .

# Run the unit tests; a failing suite fails the build.
FROM build AS test
RUN GOARCH="$(cat /tmp/goarch)" CGO_ENABLED=1 CC="zig cc -target $(cat /tmp/zigtarget)" go test -ldflags '-linkmode external -extldflags "-static"' ./...

# Same build against a local spod checkout. Only reached with
# --target binary-local-spod, which also supplies the extra build
# context. The go.mod check fails the build when --build-context is
# missing, since COPY --from would otherwise fall back to a container
# image that happens to be named "spod".
FROM golang:1.27-alpine AS build-local-spod

RUN apk add --no-cache git ca-certificates zig linux-headers

ARG GOARCH=
RUN arch="${GOARCH:-$(go env GOHOSTARCH)}"; \
    echo "$arch" > /tmp/goarch; \
    case "$arch" in \
      amd64) echo x86_64-linux-musl > /tmp/zigtarget ;; \
      arm64) echo aarch64-linux-musl > /tmp/zigtarget ;; \
      riscv64) echo riscv64-linux-musl > /tmp/zigtarget ;; \
      386) echo x86-linux-musl > /tmp/zigtarget ;; \
      arm) echo arm-linux-musleabihf > /tmp/zigtarget ;; \
      *) echo "unsupported GOARCH: $arch" >&2; exit 1 ;; \
    esac

WORKDIR /src
ENV GOWORK=off
COPY . .
COPY --from=spod . spod/
RUN test -f spod/go.mod

# Same target selection as the pinned build.
ARG GOOS=linux

# The sources must be present before tidy: it resolves the replace and
# records whatever dependencies the local spod needs.
RUN go mod edit -replace=github.com/stewlab/spod=./spod && go mod tidy

RUN V="$(git describe --tags --dirty 2>/dev/null || true)"; \
    export GOARCH="$(cat /tmp/goarch)"; \
    case "$GOOS" in \
      linux) export CGO_ENABLED=1 CC="zig cc -target $(cat /tmp/zigtarget)"; \
             static='-linkmode external -extldflags "-static"' ;; \
      *) export CGO_ENABLED=0; static= ;; \
    esac; \
    go build -trimpath -tags 'netgo osusergo' \
    -ldflags "-s -w $static ${V:+-X ws/internal/cli.version=$V} -X ws/internal/cli.spodVersion=local-$(git -C spod rev-parse --short HEAD 2>/dev/null || echo source)" \
    -o /out/ws .

FROM scratch AS binary-local-spod
COPY --from=build-local-spod /out/ws /ws

# Last so a plain build emits the pinned binary.
FROM scratch AS binary
COPY --from=build /out/ws /ws
