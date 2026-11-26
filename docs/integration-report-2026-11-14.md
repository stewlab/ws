# ws Integration Test Campaign — Consolidated Report (2026-11-14)

Binary: `dev-8b0625c` (staging tip, includes darwin root-start provisioning fix + readiness marker).
Host: macOS 27.2 arm64, podman machine (libkrun, 5 vCPU/8 GB), XQuartz active. 6 tracks × parallel sub-agents, one git worktree each, scratch data only. Raw per-scenario evidence: `docs/integration-reports/{A..G}.md` (this repo), harness + raw captures in the itest-hub worktree.

**Totals: 133 scenarios — 112 PASS, 21 FINDING/FAIL rows across 24 deduplicated findings. Zero protected resources touched; all scratch objects trashed; snapshot diff clean.**

## Verdict

The core is solid: lifecycle, init/doctor/status, dry-run argv, device-probe stripping, provisioning race fix, exports, web auth/bind/traversal guard, config atomicity, Lua two-phase registration, deprecation folding, and GUI-over-XQuartz all pass. **Four items should block the beta** (B-1..B-4 below); the rest are filed for the post-beta queue.

## Beta blockers

| ID | Finding | Evidence |
|---|---|---|
| **B-1** | `no-new-privileges` (default for `nested_container_mode = off`, incl. the native template) makes **sudo unusable in containers** → update-on-create and every `sudo pacman/apt` fails; `ws run -u` prints `Warning: package update returned an error` and **exits 0** — silent failure. Works only in nested mode (dev workspace) because nested drops the flag and sets `seccomp=unconfined`. | A-1, B5; `podman inspect` SecurityOpt diff: neo-dev `label=disable,seccomp=unconfined` vs itest-a `no-new-privileges,label=disable` |
| **B-2** | **Every real `ws backup` fails**: `--stats` is placed between the ARCHIVE and PATH positionals (cmd_backup.go:507-514) → borg 1.2.x argparse rejects all source paths ("unrecognized arguments: data"). Verified parse order matters. | D4 |
| **B-3** | **`config migrate --write` destroys legacy values**: `defaults.distro` is silently ignored by Load (only `nested_container_mode` is un-masked, config.go:519-521) → `distro='ubuntu'` resolves to `os='arch'` and migrate rewrites that corruption into the file. User-value destruction on every migrated legacy config. | F track; config.go fold/sanitize paths |
| **B-4** | `go test ./...` is red: 3 stale unit tests still assert the pre-fix darwin `--user` argv (`builder_test.go:44`, `defaults_test.go:32`, `platform_argv_test.go:48`). Goldens were updated; these weren't. Test-side only. | E1 |

## Security findings

| ID | Finding | Evidence |
|---|---|---|
| **S-1** | `ws volume restore` extraction has **no path validation** (`filepath.Join(destDir, header.Name)`, volume.go:423-464; no IsLocal/os.Root/`..` check; absolute symlinks planted unchecked) — restore planted `badlink → /etc/passwd` inside the volume (exit 0). macOS runtime escape masked only by the busybox-helper fallback sanitizing `../..`; the Go direct path is reachable on Linux hosts. Contrast: `ws storage restore` IS allow-listed (storage.go:114-134). | D7 |
| **S-2** | No `http.Server` timeouts anywhere (`http.ListenAndServe`, server.go:668 + proxy :899) — slowloris probe held a partial-header connection 10 s+ with the server happily waiting. | C8, E7 |
| **S-3** | Sidecar backup passes `BORG_PASSPHRASE` as `-e` on the `podman run` argv — secret visible in process list. | D (sidecarRunArgs cmd_backup.go:323-326) |
| **S-4** | `expose <module>` on an **undeclared** module silently sets `enabled = true` too (cmd_security.go:161) — reverting exposure doesn't revert the enablement. | C7 |

## Medium

- **M-1** borg `secure_erase` gets EBADF on macOS virtiofs binds → encrypted repo auto-init always fails (leaves a half-repo) and breaks `verify` non-quick; `enc=none` works. (D4)
- **M-2** `verify --restore` false-PASSes: passes bare repo (no `::archive`) to `borg extract --dry-run` and discards the error (cmd_backup.go:615/627). (D4)
- **M-3** Ctrl+C startup-window race: ^C during early attach kills the podman client (exit 130) instead of forwarding. (B2)
- **M-4** initial container pty size is 0×0 (no winsize until first resize) — can break TUI apps at attach. (B3)
- **M-5** `ws rename` doesn't rename the home volume; `status -j` then reports a wrong `home_volume` → next recreate orphans home data. (A7)
- **M-6** Lua tasks have no cancellation: Ctrl+C kills ws, orphans `ws.host.exec` children (plain exec.Command, api_sys.go:413). (F10)
- **M-7** `bootstrap --yes` = unknown flag; `ws init` always prints "Bootstrap configuration saved" even when nothing was saved. (F5/F2)
- **M-8** `--runtime apple-container --dry-run` runs a real engine preflight before the capability gate → raw XPC error instead of the module-naming capability error. (B6)

## Low / polish

- **L-1** drift hint says `run 'ws run' to apply` but plain run refuses — must say `--recreate`. (A6)
- **L-2** `init --force` resets `container_name` to the template default, discarding user naming. (A10)
- **L-3** `config set` strips the file's header/comments; `config show` leaks in-memory fold artifacts (`distro`) not in the file. (F7)
- **L-4** non-atomic direct writes: `.ws/run-state.json`, `.ws/token`, `config set`, `state.json`, deprecation store (config.toml itself IS tmp+rename). (F8)
- **L-5** `BORG_RELOCATED_REPO_ACCESS_IS_OK=yes` / `UNKNOWN_UNENCRYPTED…=yes` always exported. (D)
- **L-6** module proxy allows non-browser loopback clients without a token (server.go:776-788). (C9)
- **L-7** `runtime export` writes 0644 for everything (no .sh exec bits). (A8 — did not reproduce for podman; keep as code-level note)

## UX findings (Track G — full detail + 4 README PNGs in assets/)

- CLI print surface is unstyled: **316 `fmt.Print` sites, only 6 files use lipgloss** (status/module/service/security/bootstrap/remote); run/stop/task/logs print 0 SGR. TUI is already well-styled (786 SGR — disproves the initial hypothesis). → Phase 2 P2.1 scope confirmed: the CLI, not the TUI.
- **TUI `[c]` recreate bypasses the consent prompt entirely** (CLI consent is exemplary — consequence + flag named). (G4)
- First contact: bare `ws` in an empty dir launches the TUI with no "run `ws init`" callout; `status`/`run` DO name it (pattern exists, extend). `ws logs` with no container doesn't say "run ws run first". (G1, G8)
- `start` duplicates all 22 run flags (several no-ops); `--build` vs `--rebuild` redundant; TTY help template drops the Long intro (root.go:209). (G5)
- Wizard: ~13 sequential questions with no simple/advanced split; "Eject" jargon; final card's next-steps are good. (G2)
- TUI omits the Image row (name-derivation parity bug). (G3)
- Error-message pattern to extend: `unsupportedCapability` (ops.go:59-62) and confirmRecreate already name value+valid-values+repair-command; 125 error sites sampled — worst are volume/module "could not infer" trio. (G6)
- Novice path verified: `ws init` (defaults) → `ws run` = 2 commands, 0 required flags. Holds. (G7)

## What passed (abridged)

Init/doctor/status JSON+quiet codes · dry-run argv for gui/net/ephemeral · device-probe stripping (empty XDG_RUNTIME_DIR, absent /dev/snd) · provisioning race fix (cold-volume create → sudo-ready <1s) · ephemeral self-cleanup · drift consent UX · start/stop/logs/rename · exports with correct exec bits · template/os/runtime lists · web auth (3 token flows, constant-time), loopback-only bind, traversal guard, config POST atomicity · security audit · expose config-level semantics · Lua -e/shebang/arg · two-phase `ws.command` registration incl. collision guard · TOML+Lua task merge · bootstrap state · deprecation warn-once + migrate dry-run/.bak · config get/set/show · module enable/disable · container exec from Lua · Ctrl+C forwarding (child survives, ws survives, terminal unchanged) · mid-attach resize via engine client · GUI x11 argv+hints+dormant block · xclock over XQuartz · runtime matrix honest errors · cross-compile windows/linux/freebsd + wasm · goldens locked · release build 30.6% smaller · backup dry-run write-free (container mode) · volume round-trip · GNU tar preservation (symlink/modes/uid-gid) · storage-restore allow-list · spod-only refusals · deprecation aliases.

## Phase 2 priorities (recommended order)

1. B-4 stale tests → suite green (test-side, mechanical).
2. B-2 `--stats` positional fix + B-3 migrate value-preservation (small, high-damage).
3. B-1 sudo/NNP decision: drop NNP for standard sandbox when sudo is provisioned, or run update-commands as root exec — needs your design call.
4. S-1 restore hardening (IsLocal-style checks + symlink policy), S-2 http.Server timeouts, S-4 expose force-enable.
5. UX sprint (P2.1 CLI styling on lipgloss, P2.2 guidance lines, P2.3 README screenshots — already produced, P2.4 full-repo comment/style pass, P2.5 remaining findings).
