# Track E — Source & Build Matrix Report

- **Track:** E (ws pre-beta integration test campaign)
- **Date:** 2026-11-14
- **Source SHA:** 8b0625c25c24556a80eb42acec98cfbdfa03854f (branch `test/itest-build`, clean)
- **Worktree:** `/Users/thom/Developer/Projects/workspace-neo-worktrees/ws/itest-build`
- **Canonical binary ($ITWS):** `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/bin/ws` (Version: dev-8b0625c)
- **Toolchain:** go1.27.4 darwin/arm64
- **Scratch dir:** `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/scratch/e/`

---

## E1 — Full unit suite + vet

- **CMD:** `cd $SRC && GOWORK=off go test ./...` ; `GOWORK=off go vet ./...`
- **EXPECT:** all packages `ok`; vet clean.
- **ACTUAL:** vet clean (exit 0). Tests: 17 packages, 16 ok, **FAIL ws/internal/runtime** with 3 failing tests:
  - `--- FAIL: TestBuildRunArgs` — builder_test.go:45 "expected the darwin --user fallback, got ... --userns=keep-id --user 0 ..."
  - `--- FAIL: TestDefaultsMatrix` — defaults_test.go:32 "darwin podman must fall back from keep-id (epic OQ2/W3)"
  - `--- FAIL: TestRunArgsPerPlatformCapabilities` — platform_argv_test.go:48 "darwin podman must use the --user fallback"
- **RESULT: FAIL** (test/source drift, see FINDING-E1 below)
- **Wall time:** real 9.41s (user 9.66s, sys 4.27s), cold-ish run; warm re-run ~0.2s (cached).

### FINDING-E1 — darwin keep-id behavior change landed without updating 3 tests
At 8b0625c the W3 verification flipped darwin podman from the `--user` fallback back to keep-id, but the tests asserting the old behavior were left behind:
- `templates/runtimes/podman/runtime.toml:57-66` — `[capabilities.darwin]` comment block: "VERIFY(w3) RESOLVED on a real Mac (podman machine, 2026-11-14): keep-id works ... It REPLACED a keep_id = false override ... No darwin override needed; keep_id = true (base) applies." Base `keep_id = true` at line 26.
- `internal/runtime/builder.go:236-239` — `if isNativeRuntime(h.RuntimeName) || caps.Bool("keep_id") { args = append(args, "--userns=keep-id", "--user", "0") }` → emits keep-id on darwin, matching the new TOML.
- Stale tests (assert pre-W3 behavior): `internal/runtime/builder_test.go:44-47`, `internal/runtime/defaults_test.go:32-34`, `internal/runtime/platform_argv_test.go:48`.

Verdict: production behavior looks intentional and documented (dated today); the 3 tests are stale. Action for Phase 2: update the three tests to the keep-id-on-darwin expectation.

## E2 — Cross-platform compile matrix (standards §2)

- **CMD:** from `$SRC`, for each target: `CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build -o $SCRATCH/<out> .` **and** full-package check `CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build ./...`
- **EXPECT:** all four compile with zero errors; no build-tag boundary breakage.

| Target | build `.` rc | build `./...` rc | Artifact | Size | file(1) |
|---|---|---|---|---|---|
| windows/amd64 | 0 | 0 | ws-windows.exe | 24,680,448 | PE32+ console x86-64 |
| linux/amd64 | 0 | 0 | ws-linux-amd64 | 24,463,124 | ELF x86-64, statically linked |
| linux/arm64 | 0 | 0 | ws-linux-arm64 | 22,646,843 | ELF ARM aarch64, statically linked |
| freebsd/amd64 | 0 | 0 | ws-freebsd | 24,250,138 | ELF x86-64 "for FreeBSD 12.3", statically linked |

- **ACTUAL:** matches EXPECT. All four compile with zero errors; the full `./...` compile check also passed for every GOOS/GOARCH, so no file fails a build-tag boundary. Windows-only deps (mousetrap, coninput, go-localereader) downloaded and compiled fine.
- **RESULT: PASS**
- **EVIDENCE:** `rc=0` x8 (4 targets x 2 build modes); `file` output above confirms correct per-OS executable formats, all static.

## E3 — wasm target (standards §2)

- **CMD (1):** `GOOS=js GOARCH=wasm go build -o $SCRATCH/ws.wasm ./cmd/ws-wasm`
- **CMD (2):** `WS_NON_INTERACTIVE=1 $ITWS wasm build -o $SCRATCH/ws2.wasm`
- **EXPECT:** both compile; record sizes.

| Build | rc | Size | file(1) |
|---|---|---|---|
| direct `go build` (ws.wasm) | 0 | 6,094,103 bytes | WebAssembly binary module version 0x1 (MVP) |
| `ws wasm build` (ws2.wasm) | 0 | 6,094,103 bytes | WebAssembly binary module version 0x1 (MVP) |

- **ACTUAL:** matches EXPECT. The ws CLI path printed `[ws] Compiling ws WebAssembly binary to .../ws2.wasm (GOOS=js GOARCH=wasm)...` then `[ws] ✓ Successfully built`. Both artifacts are byte-identical in size (deterministic build).
- **RESULT: PASS**

## E4 — Goldens locked (regression lock)

- **CMD (1):** `GOWORK=off go test ./internal/runtime -run TestGoldenArgv` (no WS_GOLDEN_UPDATE set)
- **EXPECT:** PASS — committed darwin goldens match the darwin argv builder.
- **ACTUAL (1):** `--- PASS: TestGoldenArgv (0.00s)` / `ok ws/internal/runtime 0.201s`
- **CMD (2):** `GOWORK=off go test ./internal/runtime -v` (full package)
- **ACTUAL (2):** 33 PASS / 3 FAIL (FAIL: TestBuildRunArgs, TestDefaultsMatrix, TestRunArgsPerPlatformCapabilities — identical to E1). Package exits FAIL.
- **RESULT: PASS** (the golden-lock requirement itself) — with the caveat that the package as a whole is red solely from the FINDING-E1 stale tests.

### Supporting evidence for FINDING-E1
`internal/runtime/testdata/golden/argv.darwin.json` contains 14 x `--userns=keep-id` + `--user 0` and its last commit is `040bbdf fix(runtime): darwin starts containers as root so the entrypoint can provision` — i.e. the goldens WERE updated to the new W3 keep-id behavior, while the three hand-written tests (builder_test.go:44, defaults_test.go:32, platform_argv_test.go:48) still assert the old `--user 1000:1000` darwin fallback. TestGoldenArgv passing while those three fail proves the drift is test-side only, not builder-side.

## E5 — Release-flag build (standards §2)

- **CMD:** `go build -trimpath -ldflags "-s -w" -o $SCRATCH/ws-release .` ; `go build -o $SCRATCH/ws-plain .` ; `$SCRATCH/ws-release version`
- **EXPECT:** release build succeeds; record sizes + %-reduction; version prints `dev-8b0625c` style.

| Binary | rc | Size | Notes |
|---|---|---|---|
| ws-release (-trimpath -ldflags "-s -w") | 0 | 16,193,858 bytes | |
| ws-plain (no flags) | 0 | 23,331,682 bytes | byte-size identical to $ITWS (deterministic build) |

- **Size reduction:** 7,137,824 bytes = **30.6%** smaller with trimpath+strip.
- **Version output:** `Version: dev-8b0625c` / `Go Version: go1.27.4` / `Git Commit: 8b0625c25c24556a80eb42acec98cfbdfa03854f` / `OS/Arch: darwin/arm64` — matches expected `dev-8b0625c` style.
- **RESULT: PASS**

## E6 — zig/musl container test build

- **CMD:** n/a — skipped.
- **EXPECT:** SKIP with reason; CI evidence quoted.
- **ACTUAL:** SKIP. Reason: the CI `test` job runs `podman build --target test .` — a full in-image `go test ./...` with zig cc as the only C compiler (musl-based toolchain in the image). Too heavy for the local 8 GB VM budget per campaign rules (timebox/risk), so it is left to CI.
- **RESULT: SKIP**
- **EVIDENCE** (`.github/workflows/build.yml`, at 8b0625c):
  - L46-49: `jobs:` ... `test:` `name: Test suite (in-container)` `runs-on: ubuntu-latest` `timeout-minutes: 30`
  - L57-61:
    ```
      - name: Run the full test suite in the container
        # `--target test` runs `go test ./...` inside the image; a failing
        # test fails the build. zig cc is the only C compiler — installed
        # in the image, not on the runner.
        run: podman build --target test .
    ```
  - L4-6 header comment: "(no Go toolchain on the runner — the full test suite runs inside the image's `test` target, and the binary is emitted from the Containerfile's `binary` stage; GOARCH cross-compilation is handled in-container by zig cc)."

## E7 — Static hardening confirms (findings register)

- **CMD:** three greps from `$SRC` (grep #2/#3 piped through `grep -v _test`).
- **EXPECT:** bare `http.ListenAndServe` present in internal/web (F-3 open); `netip` absent (§7); `filepath.IsLocal`/`os.Root` absent (F-1 open).

| Grep | Hits | Matches expectation? |
|---|---|---|
| `grep -rn "http.ListenAndServe" internal/web/` | 2: `internal/web/server.go:668`, `internal/web/server.go:899` | Yes — F-3 (bare listeners) still open |
| `grep -rn "netip" internal/ \| grep -v _test` | 0 (rc=1) | Yes — §7 (no netip) holds |
| `grep -rn "filepath.IsLocal\|os.Root" internal/ \| grep -v _test` | 0 (rc=1) | Yes — F-1 (no filepath.IsLocal / os.Root hardening yet) still open |

- **ACTUAL (context for F-3):**
  - server.go:668 — Web UI server: `return http.ListenAndServe(addr, handler)` (prints token/no-auth notice above).
  - server.go:899 — module proxy: `return http.ListenAndServe(addr, handler)` (prints "token auth active" above).
- **RESULT: PASS** (all three register states confirmed as expected).

## E8 — gofmt / style inventory (feeds Phase 2 full-repo comment/style pass)

### E8.1 — `gofmt -l .`
- **CMD:** `gofmt -l .` (from `$SRC`)
- **ACTUAL:** 2 files not gofmt-clean (both minor map-key alignment drift in test fixtures):
  - `internal/lua/engine_test.go` (gofmt -d: collapses over-aligned map keys in fstest.MapFS fixture)
  - `internal/template/template_test.go` (gofmt -d: expands under-aligned map keys in fstest.MapFS fixture)
- **RESULT: FINDING** (trivial; one `gofmt -w` fixes both)

### E8.2 — TODO/FIXME/XXX count in internal/
- **CMD:** `grep -rEn "TODO|FIXME|XXX" internal/ --include="*.go"` (also verified case-insensitive: 0)
- **ACTUAL: total = 0** (TODO: 0, FIXME: 0, XXX: 0). Top-10 file:line list: empty.
- **RESULT: PASS** — the tree is marker-clean; work is tracked in `backlog/` instead of code markers. Nothing for Phase 2 to sweep here.

### E8.3 — 3 largest internal/cli/cmd_*.go files, comment-quality verdict
Selected by `wc -l`: cmd_backup.go 909, cmd_service.go 664, cmd_module.go 428 (next: cmd_backup_test.go 520, test file).

**internal/cli/cmd_backup.go — 909 lines, 75 comment lines**
Samples (10+): :88-89 buildBorgEnvOverrides doc; :120-121 target-precedence doc; :122-127 preflightBackupTools ("Without it a missing borg only surfaces after the secret has been typed... a hard stop would be a regression"); :141-142 ("Build/pull happens here, before the passphrase prompt: the slow step must not follow the secret"); :150-151 ("The binary name rides as $1 so a user-controlled WS_BORGMATIC_BIN is never interpolated into the shell string"); :187-193 borgDispatcher doc; :263-270 sidecarMounts doc ("podman auto-creates missing bind sources as root-owned dirs"); :304-308 sidecarRunArgs doc; :404-408 rcloneMirrorSource doc; :442-445 ("Live runs only: a dry run must never write, not even MkdirAll. A missing parent directory means the repo drive is not mounted — fail loudly").
- Verdict: **human/consistent** — dense, "why"-focused, explains sequencing, security and failure modes in a consistent voice.
- One blemish: `cmd_backup.go:602-606` is a duplicated edit artifact —
  ```
  // A dry-run extract writes nothing; the working directory only needs
  // to exist. Host mode gets a throwaway temp dir; container mode uses
  // the mounted workspace (a host temp dir would not exist there).
  // Host mode gets a throwaway temp dir; container and sidecar modes
  // must stay inside the mounted workspace (a host temp dir would not
  // exist there).
  ```
  (the second sentence is a near-duplicate with updated wording; the first should have been deleted). FINDING-E8a: stale duplicate comment.

**internal/cli/cmd_service.go — 664 lines, only 9 comment lines total**
All 9 sampled (the file has exactly this many): :19 ResolvedService doc; :24-25 ensureSelfBinaryInContainer ("...inside containers created before the read-only host binary mount was added" — good why); :74 startSingleService doc; :89 "Remove stale PID file before starting"; :171 ensureAndPrintServices doc; :178 "Start enabled services that are not yet running"; :243 newServiceCommand doc; :632 streamServiceLog doc.
- Verdict: **human but very sparse** — consistent godoc voice, no robotic/stale text, but ~1 comment per 74 lines; the PID-file, dispatch and status-table logic are undocumented. Phase 2 should add why-comments here.

**internal/cli/cmd_module.go — 428 lines, only 9 comment lines total**
All 9 sampled: :111 "First display all resolved workspace modules (in the exact order of `ws status`)"; :139 "Then display any remaining catalog modules not yet in resolvedSvcs"; :266-268 ("Platform and capability gates: a module that cannot run here or needs an absent host feature fails with one actionable error instead of a broken service later"); :360 lifecycle attach; :365 "Expose as `ws module status` since `ws module list` shows the catalog of available modules"; :403-404 hostFeatureSupported ("Unknown feature names fail closed (typo protection)").
- Verdict: **human/consistent, sparse** — the present comments are precise and explain behavior intent (fail-closed gates, display ordering); density is low but nothing stale.

- **RESULT: FINDING (informational)** — overall: comments are human and consistent wherever present; no robotic/AI-stamped patterns found. Phase 2 actions: (a) `gofmt -w` the 2 test files, (b) remove the duplicated block at cmd_backup.go:602-606, (c) consider raising comment density in cmd_service.go/cmd_module.go.

---

## Track E summary

| ID | Scenario | RESULT |
|---|---|---|
| E1 | full unit suite + vet | **FAIL** (3 stale darwin keep-id tests; vet clean) |
| E2 | cross-platform compile matrix | **PASS** (windows/linux-amd64/linux-arm64/freebsd, all rc=0) |
| E3 | wasm target | **PASS** (6,094,103 bytes, deterministic) |
| E4 | goldens locked | **PASS** (TestGoldenArgv ok; full pkg has the same 3 E1 fails) |
| E5 | release-flag build | **PASS** (30.6% smaller; prints dev-8b0625c) |
| E6 | zig/musl container test build | **SKIP** (CI `build.yml:61` `podman build --target test .` covers it) |
| E7 | static hardening confirms | **PASS** (F-3 confirmed at server.go:668/899; §7 netip absent; F-1 absent) |
| E8 | gofmt/style inventory | **FINDING** (2 unformatted test files; 0 TODO/FIXME/XXX; duplicate comment cmd_backup.go:602-606; sparse comments in cmd_service/cmd_module) |

**Findings register:**
- **FINDING-E1 (FAIL → fix tests):** darwin keep-id behavior change (commit 040bbdf + runtime.toml:57-66 VERIFY(w3) RESOLVED) updated builder + goldens but left 3 tests asserting the old `--user <uid>:<gid>` darwin fallback: `internal/runtime/builder_test.go:44-47`, `internal/runtime/defaults_test.go:32-34`, `internal/runtime/platform_argv_test.go:48`. Test-side only; builder matches goldens.
- **FINDING-E8a:** duplicated stale comment block `internal/cli/cmd_backup.go:602-606`.
- **E8 housekeeping:** `gofmt -w` needed on `internal/lua/engine_test.go` + `internal/template/template_test.go`.

*End of report — track E, source sha 8b0625c.*
