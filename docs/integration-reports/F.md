# Track F — Lua SDK, task system, config integrity/migration

- Date: 2026-11-14
- Binary: /Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/bin/ws
- Binary sha256: 21aaf6e6aa5612c63329cb691e1f8622ad53bbc2b48f490fdcc1b2810cf62bf0
- Version: dev-8b0625c (commit 8b0625c25c24556a80eb42acec98cfbdfa03854f — matches itest-f worktree gitlink `8b0625c25c24556a80eb42acec98cfbdfa03854f`)
- Source read (read-only): /Users/thom/Developer/Projects/workspace-neo/submodules/stewlab/ws (same commit)
- Scratch workspace: /Users/thom/Developer/Projects/workspace-neo-worktrees/itest-f/scratch/ws1 (name/container: ws-itest-f-1)
- Host: darwin/arm64, podman (ws-neo-dev machine up, untouched)

## Results

| ID | CMD | EXPECT | ACTUAL | RESULT | EVIDENCE |
|----|-----|--------|--------|--------|----------|

## Findings

### F-3 (HIGH — data loss) — `defaults.distro` is ignored at load and destroyed by `ws config migrate --write`
- `config.Load` seeds `Defaults.OS = 'arch'` from `DefaultConfig()` (config.go:316) and, to avoid exactly this masking hazard, blanks `NestedContainerMode` pre-unmarshal and restores it post-fold (config.go:519-521, 538-541) — but the same is NOT done for `os`/`distro`.
- Consequence in `foldDeprecated` (config.go:755-763): `if p.OS == "" { p.OS = p.Distro }` never fires for `[defaults]` (OS is seeded 'arch'), so a legacy-only `distro = 'ubuntu'` is silently ignored at runtime; `p.Distro = p.OS` then overwrites distro with 'arch'.
- Verified live: with `distro = 'ubuntu'` and no `os` in `[defaults]`, `ws config show` → `os = 'arch'`, and `ws.config.resolve` → `os=arch`.
- `ws config migrate --write` then rewrites the file replacing `distro = 'ubuntu'` with `os = 'arch'` — user value lost (verified; dry-run diff already shows `-distro = 'ubuntu'` / `+os = 'arch'`).
- Fix hint: blank `cfg.Defaults.OS` (and restore if fold leaves it empty) the same way `NestedContainerMode` is handled at config.go:519-521.

### F-6 (expected) — no Ctrl+C cancellation on the Lua/task path; child processes orphaned
- With a terminal-like SIGINT disposition, `ws task` running a Lua `ws.host.exec({"sleep","30"})`: ws dies immediately on SIGINT (exit -2), the `sleep 30` child survives as an orphan to full duration; the Lua function never resumes, so no user cleanup runs.
- Root cause: `exec.Command` without context (api_sys.go:413; same pattern cmd_task.go:99 for TOML tasks), no `signal.Notify` on the task/lua path (only runtime/runner.go:60 for `ws run` and cmd_logs.go:20).
- Behavioral note (F-6b): when ws itself is started as a background job from a non-interactive script, the inherited `SIG_IGN` makes SIGINT wholly ignored — the task runs to completion (Go preserves inherited ignore dispositions).

### F-1 — `ws.host.exec` / `ws.container.exec` arg-form and return-shape trap
- 2nd positional argument is an opts table: `opts := L.OptTable(2, ...)` (api_sys.go:398, api_ws.go:229). The natural `ws.host.exec("echo", "lua-exec-works")` errors: `bad argument #2 to exec (table expected, got string)` — args must be passed as `ws.host.exec({"echo","arg"})`.
- Return table is `{code, stdout, stderr}` (api_sys.go:451-455, api_ws.go:302-306) — no `output`/`exit_code` fields/aliases.
- The native init template ships no `.ws/ws.lua`, so there is no in-repo example teaching the correct form.

### F-2 — bootstrap consent/UX
- (a) `ws bootstrap --yes` → `Error: unknown flag: --yes` (cmd_bootstrap.go:215-237 defines no consent flag; bootstrap is only blocking when stdin is a TTY, cmd_bootstrap.go:63).
- (b) `ws init` unconditionally prints `✓ Bootstrap configuration saved to .ws/state.json` even when no bootstrap prompts/ws.lua exist and no state.json is written (cmd_init.go:133) — verified in the fresh scratch workspace.

### F-4 — `config set`/`config show` fidelity
- (a) `config set` rewrites the file via raw-map `toml.Marshal` + direct `os.WriteFile` (cmd_config.go:154-190): the `# ws Container Configuration` header and all user comments are stripped (verified).
- (b) `config show` renders in-memory fold artifacts that are not on disk — e.g. `distro = 'ubuntu'` displayed alongside `os` after fold (`p.Distro = p.OS`, config.go:763) — which can mislead users about file contents.

### F-5 — non-atomic writes for runtime workspace files (static)
- config.toml saves ARE atomic: config.go:564-573 `tmp := path + ".tmp"; os.WriteFile(tmp, full, 0644); os.Rename(tmp, path)` (used by module enable/disable, init, migrate).
- Direct non-atomic `os.WriteFile` for: `.ws/run-state.json` (runstate.go:61, also :78), `.ws/token` (token.go:54), `config set` target (cmd_config.go:190), `.ws/state.json` (cmd_bootstrap.go:176), `.ws/deprecation-warnings.json` (config.go:1157).

## Verdict / tally
- 42 recorded rows: 32 PASS, 8 FINDING rows (F-1, F-2a, F-2b, F-4a, F-4b, F-5, F-6, F-6b), 1 FAIL→FINDING (F-3 has two evidence rows), 1 informational (F10-prep).
- Core flows all work: Lua interpreter/-e/shebang/arg, two-phase `ws.command` registration + help/execution + builtin collision guard, TOML task schema + merge with Lua tasks, `ws.host.exec` (correct form), declarative bootstrap + idempotent state, deprecation-once store, migrate dry-run/.bak/no-op re-run, config get/set/path/show (valid TOML), module enable/disable (atomic save, `enabled=false` retained on disable), image build (68 s) + `ws.container.exec`, `ws stop`.
- The one high-severity defect: F-3 (`defaults.distro` masking + migrate data loss).

## Cleanup / environment state left behind
- Container `ws-itest-f-1`: stopped, left in place for hub cleanup. Image `localhost/ws-ws1-test-itest-f:latest` left in store (allowed). Volume `ws-itest-f-1-home` created by the run.
- Scratch dirs left for inspection: `itest-f/scratch/ws1` (main), `itest-f/scratch/ws-dep` (F6 migrated + `.bak`), `itest-f/scratch/ws-dep2` (pre-migration copy), `itest-f/scratch/hi.lua`, logs `f6-stderr*.txt`, `f9-run.log`, `f10.log`, `f10b.log`.
- No protected objects touched: `ws-neo-dev`, reserved images, ports, `main`, remotes — untouched. Deletions: none performed (no trash needed); orphan `sleep 30` killed via pkill (own process).

## Notes
- Source read-only at `/Users/thom/Developer/Projects/workspace-neo/submodules/stewlab/ws` @ 8b0625c (matches binary commit and itest-f gitlink).
- `ws status -q` exit 1 in F6 runs = container-not-running quiet semantics, not an error.
- F9 note: in-container `pwd` from default workdir prints the host-style workspace path (workspace bind resolves at the host path in-container); exec itself fine.
| F1a | `$ITWS lua -e 'print("hello from lua")'` | prints `hello from lua` | `hello from lua`, exit 0 | PASS | run log |
| F1b | `$ITWS lua -e 'print(arg[1], arg[2])' foo bar` | `foo bar` | `foo	bar` (tab-separated, both args correct), exit 0 | PASS | run log |
| F1c | `$ITWS lua $WT/scratch/hi.lua` (first line `#!/usr/bin/env -S ws lua`) | no shebang error; prints `shebang ok` | `shebang ok`, exit 0, no shebang error | PASS | run log; shebang strip: engine.go:122-145 EvalFile |
| F2a | `.ws/ws.lua` `ws.command("itest-hello", {short=..., run=fn})`; `$ITWS --help` | `itest-hello` listed in help | `  itest-hello   Say hello from a Lua-registered ws.command` | PASS | run log; wiring root.go:260 → cmd_task.go:117-162 |
| F2b | `$ITWS itest-hello world from lua` | executes Lua fn with args | `itest-hello got: world from lua`, exit 0 | PASS | run log; callback sig: single ctx table {args, flags} — engine.go:267-290 (CallByParam one arg), api_sys.go:133-174 luaRegisterTask |
| F2c | ws.lua registers `ws.command("status", ...)` (collision probe); `$ITWS --help` + `$ITWS status -q` | built-in not shadowed; Lua entry skipped | help shows built-in short desc `Show runtime, image, and container state for a profile`; `status -q` exits 1 (builtin quiet semantics), Lua shadow did NOT run | PASS | cmd_task.go:130-133 `if existing[name] { continue }` + live test |
| F3a | added `[tasks.itest-greet]` (command = string) + `[tasks.itest-arr]` (command = ["echo", ...]) to `.ws/config.toml`; `$ITWS task` | list merges TOML + Lua tasks | list shows itest-arr, itest-greet (TOML) + itest-hello (ws.command), itest-lua-task (ws.task) | PASS | schema config.go:201-208 TaskConfig; merge cmd_task.go:36-60 |
| F3b | `$ITWS task itest-greet hello` | executes; args pass through `sh -c` | `toml-greet hello` | PASS | runTOMLTask cmd_task.go:81-113 (sh -c <script> sh args...) |
| F3c | `$ITWS task itest-arr` | array-form command executes | `array-form-works` | PASS | run log |
| F3d | `$ITWS task itest-lua-task via-task` | Lua task runnable via `ws task` | `itest-lua-task ran with: via-task` | PASS | run log |
| F4a | `$ITWS lua -e 'ws.host.exec("echo", "lua-exec-works")'` (intuitive string-arg form) | (task-probe form) | `Error: bad argument #2 to exec (table expected, got string)` exit 1 | FINDING (F-1) | api_sys.go:398 `opts := L.OptTable(2, ...)` — 2nd arg is an opts table; args must be `ws.host.exec({"echo","arg"})`; return shape is {code,stdout,stderr} (api_sys.go:451-455), NOT {output, exit_code} |
| F4b | `ws.host.exec({"echo", "lua-exec-works"}, {capture=true})` | output + exit code correct | `stdout=[lua-exec-works
] code=0` | PASS | api_sys.go:392-457 |
| F4c | `ws.host.exec({"sh","-c","exit 7"}, {capture=true})` | exit_code 7 surfaced | `code=7` | PASS | api_sys.go:434-449 |
| F4d | non-capture `ws.host.exec({"echo","passthrough-ok"})` | passthrough to ws stdout; r.stdout empty | printed `passthrough-ok`; `r.stdout == ""` true; code=0 | PASS | api_sys.go:424-432 |
| F4e | non-capture failing cmd exit 3 | raises Lua error | `host command failed (exit 3): exit status 3` | PASS | api_sys.go:445-448 |
| F5a | `WS_NON_INTERACTIVE=1 $ITWS bootstrap --yes` | declarative bootstrap runs | `Error: unknown flag: --yes` — bootstrap defines no --yes flag | FINDING (F-2a) | cmd_bootstrap.go:215-237 (no --yes flag); plain bootstrap is already non-blocking without a TTY (cmd_bootstrap.go:63) |
| F5b | `WS_NON_INTERACTIVE=1 $ITWS bootstrap` after adding `[bootstrap]` + 4 `[[bootstrap.prompts]]` (select/input/confirm/multiselect) | `.ws/state.json` written with answers | state.json = {editor_choice:"vim", enable_extra:true, tools:["git","ripgrep"], user_name:"itest-user"} — defaults applied for all 4 prompt types | PASS | cmd_bootstrap.go:49-182; schema config.go:234-251 |
| F5c | edit state.json user_name→"edited-name"; re-run bootstrap | idempotent, answered values kept | re-run exit 0; user_name stays "edited-name"; other values unchanged | PASS | existing state read first: cmd_bootstrap.go:80-85/109-115/130-134/148-152 |
| F5-obs | `ws init` in a workspace without bootstrap config | — | init prints `✓ Bootstrap configuration saved to .ws/state.json` even though no prompts exist and state.json is never created | FINDING (F-2b) | cmd_init.go:133 unconditional printBootstrapSummaryCard; verified: no state.json in ws1/.ws after init |
| F6a | ws-dep copy with `[defaults] distro='ubuntu'`, `podman_mode='nested'` (no `os`); `$ITWS status -q` | deprecation notes printed once; `.ws/deprecation-warnings.json` created | both notes on stderr exactly once (distro→os, podman_mode→nested_container_mode); file created listing both notes; status -q exit 1 (not running) | PASS | root.go:364; config.go:747-777 fold, 1092-1159 WarnDeprecationsOnce/store |
| F6b | second `status -q` | no repeat warning | stderr 0 bytes | PASS | config.go:1092-1106 |
| F6c | `$ITWS config migrate` (dry) | DIFF shown, nothing written | unified diff printed + `Dry run: nothing written. Re-run with --write...`; file unchanged | PASS | cmd_migrate.go:93-96 |
| F6d | `$ITWS config migrate --write` | distro/podman_mode GONE, os='ubuntu' present, .bak kept | distro/podman_mode GONE, .bak kept (2663B), but `os = 'arch'` — the built-in DEFAULT replaces the user's distro='ubuntu'. Data loss. `nested_container_mode='off'` kept (canonical wins over podman_mode='nested' per config.go:745-746) | FAIL → FINDING (F-3) | see Findings; config.go:519-521 blanks only NestedContainerMode, 756-758 `if p.OS == ""` never true for defaults (seeded 'arch'), 763 `p.Distro = p.OS`, 796 sanitizedForSave drops Distro |
| F6d2 | load-time check of distro-only config (ws-dep2 = .bak copy) | os resolves to ubuntu | `config show`: os='arch', distro='arch'; `ws.config.resolve` → os=arch — defaults.distro is silently ignored at runtime too | FINDING (F-3, same root cause) | run log |
| F6e | `$ITWS config migrate` after --write | reports clean | `[ws] Nothing to migrate: config is already canonical.`; deprecation-warnings.json removed (ClearDeprecationStore) | PASS | cmd_migrate.go:87-91, 105 |
| F7a | `$ITWS config get defaults.terminal` | kitty | `kitty` | PASS | cmd_config.go:91-139 (reads raw TOML at LoadedPath) |
| F7b | `$ITWS config set defaults.terminal /bin/bash` | set succeeds | `[ws] ✓ Set defaults.terminal = /bin/bash in .ws/config.toml` | PASS | cmd_config.go:141-197 |
| F7c | get after set | /bin/bash | `/bin/bash` | PASS | run log |
| F7d | `$ITWS config path` | prints active path | `.../scratch/ws1/.ws/config.toml` | PASS | cmd_config.go:24-40 |
| F7e | `$ITWS config show` | full config dump | full TOML marshaled config printed (incl. in-memory fold artifacts like `distro` — see F-4b) | PASS | cmd_config.go:70-89 |
| F7f | tomllib parse after set | file remains valid TOML | valid; terminal='/bin/bash'; bootstrap/tasks sections intact | PASS | python3 tomllib |
| F7-obs | file content after set | — | `# ws Container Configuration` header comment and all user comments STRIPPED by config set (raw-map round-trip via toml.Marshal + os.WriteFile) | FINDING (F-4a) | cmd_config.go:154-190; file now starts `default_profile = '1'...` |
| F7-obs2 | `config show` output | — | shows `distro = 'ubuntu'` alongside `os` in [defaults] though the FILE has no distro key — in-memory fold artifact (`p.Distro = p.OS`, config.go:763) leaks into show | FINDING (F-4b, cosmetic) | run log |
| F8a | `$ITWS module list` | ids visible | borg-sshd, forgejo, ollama, registry, sccache, sites, web (all builtin, disabled) | PASS | cmd_module.go:28-190. NOTE: prints access token to stdout |
| F8b | `$ITWS module enable ollama` | `[modules.ollama] enabled = true` appears; valid TOML | exactly `[modules]\n[modules.ollama]\nenabled = true`; tomllib OK; no .tmp leftovers | PASS | cmd_module.go:252-318; save via cfg.Save → config.go:550-577 tmp+rename |
| F8d | `$ITWS module disable ollama` | enabled=false or key removed | key RETAINED: `enabled = false` (recorded which) | PASS | cmd_module.go:322-358 (sets *bool=false) |
| F8-static | code read | — | atomic save confirmed for module enable/disable: config.go:564-573 `tmp := path + ".tmp"; os.WriteFile(tmp,...); os.Rename(tmp, path)`. NON-atomic direct os.WriteFile: runstate.go:61 `return os.WriteFile(StatePath(workspaceRoot), data, 0600)`; token.go:54 `_ = os.WriteFile(p, []byte(tok+"\n"), 0600)`; cmd_config.go:190 `os.WriteFile(targetPath, data, 0644)` (also cmd_bootstrap.go:176 state.json; config.go:1157 deprecation-warnings.json) | FINDING (F-5) | quoted lines |
| F9a | `WS_NON_INTERACTIVE=1 $ITWS run -d` (in ws1) | ubuntu ws image built (my one allowed build) + container running | image `localhost/ws-ws1-test-itest-f:latest` built (18 steps, base docker.io/library/ubuntu:24.04), container `ws-itest-f-1` created+running detached; BUILD+RUN TIME: 68 s (arm64 native); `ws status` → State: running | PASS | f9-run.log; status exit 0 |
| F9b | `$ITWS lua -e 'ws.container.exec({"echo","in-container"},{capture=true})'` | output `in-container` | `stdout=[in-container
] code=0` | PASS | api_ws.go:223-308; callback path cmd_lua.go:27-31/35-92 |
| F9c | `ws.container.exec({"pwd"},{capture=true})` | exec works | pwd prints the macOS host workspace path (workspace bind path resolves in-container); exec code 0 | PASS (note) | default workdir = wsRoot (api_ws.go:275-278) |
| F9d | `$ITWS stop` | container stops | stopped, exit 0; container left in place for hub cleanup | PASS | run log |
| F10-prep | added `ws.task("itest-sleep")` to .ws/ws.lua running `ws.host.exec({"sleep","30"},{capture=true})`; code check | — | no signal handling on Lua/task path: signal.Notify only in runtime/runner.go:60 (`ws run`) and cmd_logs.go:20; lua uses plain exec.Command (api_sys.go:413) | (context) | grep log |
| F10a | `ws task itest-sleep &` from non-interactive zsh script; `kill -INT <ws pid>` after 2 s | (attempt 1) | ws IGNORED SIGINT, ran to completion (30 s), exit 0. Root cause: non-interactive shells set SIGINT=SIG_IGN for background jobs; Go runtime preserves inherited SIG_IGN | FINDING (F-6b, behavioral note) | f10.log `sleeping 30s...` + `slept, code=0` |
| F10b | same but SIGINT disposition reset to SIG_DFL before exec (emulates real terminal Ctrl+C) | record actual: ws exit? child survives? | ws exited IMMEDIATELY on SIGINT (exit -2, killed by SIGINT); `sleep 30` child ORPHANED and survived (pgrep: pid 59053 `sleep 30`); Lua script never finished, no cleanup ran | FINDING (F-6, as expected) | f10b.log stops after `sleeping 30s...`; orphan confirmed via pgrep; orphan killed via pkill (own process) |
