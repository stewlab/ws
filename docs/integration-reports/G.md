# Track G — TUI/CLI UX Audit (ws pre-beta integration campaign)

- **Date:** 2026-11-14
- **Binary:** `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/bin/ws` — `dev-8b0625c` (commit 8b0625c25c24556a80eb42acec98cfbdfa03854f), sha256 `21aaf6e6aa5612c63329cb691e1f8622ad53bbc2b48f490fdcc1b2810cf62bf0`, darwin/arm64, Go 1.27.4
- **Source read from (read-only):** `/Users/thom/Developer/Projects/workspace-neo/submodules/stewlab/ws` @ 8b0625c (matches binary)
- **Terminal under test:** pty harness, Menlo 14px, dark #1e1e1e. Sizes used: 100×34 (default), plus 100×33 / 100×40 (TUI/wizard), 120×66 / 120×18 (help/status). COLORTERM=truecolor, TERM=xterm-256color.
- **Harness:** `$HUB/scratch/ux/driver.py` (pty + pyte + Pillow). Raw captures in `$HUB/scratch/ux/caps/`, rendered text in `caps/*.render.txt`, PNGs in `$HUB/scratch/ux/shots/` and `$HUB/assets/`.
- **Workspaces:** `$WT/scratch/{empty,wizard,wizard2,wizard3,ws1,readme-init,probe}` under `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-g/`.

Metric used throughout: **SGR count** = number of `\x1b[…m` sequences in the raw pty byte stream (≈0 = unstyled output).

---

## G1 — First contact in an empty directory

### G1a — bare `ws` in empty dir
- **CMD:** `cd $WT/scratch/empty && ws` (pty, 100×34)
- **EXPECT (good product):** a novice sees a clear pointer to `ws init` / guided first-run, not an overwhelming default dashboard.
- **ACTUAL:** bare `ws` on a TTY **launches the full TUI dashboard** (root.go:177-201 — interactive + no args → `LaunchTUI`) built on defaults for a directory that has no workspace. Screen: hero box "FOCUSED CONTAINER: ws-empty ● STOPPED / NOT CREATED", sections Container Details / Network & Ports / Storage / Host Environment / Quick Actions (13 keys), header hint `[↑/↓ Scroll • r Run • q Quit]`, footer `── 0% ── (Use ↑/↓, j/k, PgUp/PgDn, or Mouse Wheel to scroll)`. The only hint that this dir is not a workspace: `Config:    defaults — no config` (no command named). Keybindings ARE visible (header + Quick Actions + footer). SGR **226** (styled). Quit with `q` clean, exit 0.
- **FINDING (defect):** empty-dir TUI shows `Mode: isolated (volume: -home)` — the volume name is missing the container prefix. Cause: `internal/tui/home.go:229` uses `m.profile.ContainerName + "-home"` but the TUI never derives `ContainerName` from the directory (CLI does it in `resolveContext`, root.go:352-356).
- **RESULT: FINDING** (low entry barrier is good — no crash, everything readable, wizard key `[w]` offered in Quick Actions — but no explicit "run ws init to set up this directory" callout, plus the `-home` cosmetic bug).
- **EVIDENCE:** `caps/G1a-empty-bare.txt`, `shots/g1a-empty-tui.png`, `shots/g1a-empty-tui-scrolled.png`, `caps/G1.render.txt`.

### G1b — `ws status` in empty dir
- **CMD:** `ws status` (pty + plain)
- **ACTUAL:** full status table with `Config:    defaults (no config.toml — run 'ws init')` — **names the fix**. Under pty: SGR 70 (cyan keys, white values, dim hints). Also `Image: … [missing (will be built on first run)]` sets expectations.
- **RESULT: PASS** (actionable, styled on TTY, plain when piped).
- **EVIDENCE:** `caps/probe-status*.txt`, `caps/G1b-status-plain.txt`.

### G1c — `ws run` in empty dir (aborted at build step to preserve the single allowed build)
- **CMD:** `ws run` (pty), Ctrl+C after 3 s
- **ACTUAL:** before any build work, two guidance lines to stderr:
  `[ws] No configuration found in <dir> — using built-in defaults (os=arch, runtime=podman).`
  `[ws] Run 'ws init' to customize; the container starts anyway.`
  then `[ws] Building image ws-empty-test-itest-g:latest from …/ws-templates/arch/os/arch/Containerfile …` and it immediately starts pulling. A novice who just wanted to look gets a full image build kicked off with zero further confirmation. SGR **0** (unstyled CLI path).
- **RESULT: PASS with FINDING** (guidance is actionable; but `ws run` in an un-configured dir starts a potentially minutes-long build without a "this will build/download an image (~X min)" heads-up).
- **EVIDENCE:** `caps/G1c-empty-run.txt`, `shots/g1c-empty-run.png`.

---

## G2 — Init wizard experience

- **CMD:** `ws init` (no flags) in fresh `$WT/scratch/wizard*` (pty, 100×34 and 100×40). Full walk with Enter-through-defaults; completed 3 times (probe → cancel path, 2 completions).
- **Flow observed:** intro card (title + "Press Esc or Ctrl+C at any prompt to cancel.") → **Phase 1 form** (5 fields on one page: Workspace Template, Workspace Directory, Container OS, Container Runtime Engine, Container Name) → **Phase 2 pages**: Desktop GUI Mode + Home Directory Isolation → Update-on-create confirm → Target Architecture + Networking (auto-hidden for spod) → Nested Containers (hidden on this host) → GPU/Audio/KVM confirms → Eject/Copy Templates + destination → "Save configuration?" → summary card.
- **Keys:** huh default (`↑/↓ down • / filter • shift+tab back • enter select`; confirms also accept `y`/`n`; quit = Esc/Ctrl+C per wizard.go:209-213).
- **Labels self-explanatory?** Yes — every select option carries a consequence description ("Isolated (Persistent named volume at /home/<user> — keeps host clean)"). The OS options carry toolchain notes. The runtime list even flags the unconfirmed macOS `apple-container` skeleton with its VERIFY(w3) gate inline.
- **Defaults safe?** Yes: standard template, arch (or native default OS from seeded config), runtime auto, GUI none, home isolated, net host, nested off, update_on_create false, save=Yes. Nothing destructive; overwrite confirm only appears if config exists (verified hidden on fresh dir).
- **Summary card tells next steps?** Yes:
  `✓ Configuration successfully saved to …/.ws/config.toml (Container: ws-wizard3)`
  `Next steps: run 'ws run' (or 'ws run -u' to update packages) or 'ws tui' to manage your container.` (wizard.go:482-483)
- **Cancel path:** Esc/Ctrl+C → `Setup cancelled. No changes were saved.` — clean.
- **Verification:** `ws doctor` in the wizard-produced workspace: 5/5 checks pass (`config`, `runtime`, `paths`, `os`, `modules`).
- **FINDINGS:**
  1. Interactive `init` asks **~13 questions over 7 screens** — all answerable with Enter, but the "low entry barrier" promise really lives in `--yes`/`--template`, which the wizard never mentions on-screen.
  2. "Eject / Copy Templates to Disk?" — the word "Eject" is confusing jargon; and when No is selected the "Template Destination Directory" input below is still shown (should hide with the No).
  3. Networking option label "Host (Required for spod; shares the host network)" is pre-highlighted as default even on a podman host where "Private" is viable — spod-centric default text.
  4. At 34 rows the intro title scrolls off the top of phase-1 (minor).
- **RESULT: PASS** (with the 4 findings above). SGR **1144** for the full wizard session (heavily styled: purple titles, pink Yes/No buttons, green selected option).
- **EVIDENCE:** `caps/G2full*.txt`, `caps/G2.render.txt`, `shots/g2-f0-start.png` (intro+phase1), `g2-f6.png` (GUI/home), `g2-f9.png` (arch/network), `g2-f11.png` (GPU/audio/KVM), `g2-f14.png` (templates), `g2-f15.png` (save confirm), `g2-f16.png` (summary card); doctor output in transcript.

---

## G3 — TUI main view + colorfulness metric

- **CMD:** `ws` (bare) in init'd `$WT/scratch/ws1` (native template: ubuntu, container ws-itest-g-1), pty 100×34.
- **EXPECT:** styled dashboard, visible keybindings, footer/hint bar, informative empty state, clean quit.
- **ACTUAL:**
  - SGR count **786** — the TUI is richly styled (the Phase-2 hypothesis "TUI output unstyled" is **disproven**; TUI uses lipgloss in 8/8 files).
  - Keybindings visible: header pill `[↑/↓ Scroll • r Run • q Quit]`, "Quick Actions & Navigation" lists 13 keys with one-line descriptions ([r] [u] [v] [s] [b] [c] [m] [o] [t] [e] [l] [w] [q]), footer shows scroll % + how to scroll.
  - Empty state (no container yet): hero box `● STOPPED / NOT CREATED`, `Image: … [not built]` (when derivable), `Host Path: (created on container start)`. The fastest unblock is visible: `[r] Run / Attach Container`.
  - Quit via `q` — clean exit 0, no stray sessions.
- **FINDING (defect):** in this state the TUI **omits the Image row entirely** (Container Details shows only Target/Profile) because `profile.ImageName` is only derived by the CLI's `resolveContext` (root.go:357-361), not in the TUI's `cfg.Resolve` path (same root cause as the G1 `-home` volume bug: `internal/tui/home.go` relies on fields the CLI derives post-Load).
- **RESULT: PASS** (with the Image-row finding).
- **EVIDENCE:** `caps/G3-tui.txt`, `shots/g3-tui-top.png`, `shots/g3-tui-actions.png`.

---

## G4 — TUI with a live container

- **Build:** `cd $WT/scratch/ws1 && ws run -d` — ubuntu native image via podman. **Build time 1.6 s wall** — all 18 Containerfile steps were cache hits (a sibling track had built the identical ubuntu recipe just before; a cold build is the expected 1-5 min). Container `ws-itest-g-1` created + running detached. Note: podman printed `Successfully tagged localhost/ws-ws1-test-itest-g:latest` **and** `…ws-ws1-test-itest-f:latest` (second tag from the sibling track's concurrent COMMIT sharing cache — recorded verbatim in the log).
- **TUI with RUNNING container (pty 100×33):** hero box turns green-bordered `● RUNNING`, header pill `[ws-itest-g-1 ● RUNNING]`, status row + runtime (`Runtime: podman (/opt/homebrew/bin/podman)`) + storage volume path all visible. SGR 118 for the session.
- **Recreate consent:**
  - CLI path (drift induced by adding an env to `[envs]`): captured exactly —
    `[ws] Configuration of ws-itest-g-1 changed since the container was created (mounts, environment, hardware, or image recipe).`
    `[ws] Recreating discards ws-itest-g-1's container layer (named volumes are kept). Continue? [y/N] n`
    `[ws] Keeping the existing container. Re-run with --recreate to replace it.`
    → consent prompt exists, explains the consequence, default No, cancel names the flag. **Model behavior.** (confirmRecreate, root.go:408-423)
  - TUI path: **`[c] Recreate Container` does NOT prompt for consent.** app.go:185-188 sets `PendingAction="recreate"` and quits; root.go:192-194 sets `flagRecreate=true`, which makes `confirmRecreate` return true immediately (root.go:413-415) — the container is recreated with no y/N. Code-read evidence; not executed (would have destroyed the running test container).
- **FINDING:** TUI `[c]` recreate bypasses the consent the CLI has; the TUI body even describes it as "re-spawns container while preserving volume" without saying the layer is discarded.
- **Also noted:** `ws status` (TTY) shows `Host Path: /var/home/core/.local/share/containers/storage/volumes/…` on macOS — that path lives inside the podman machine VM, not on the Mac; presented without qualification it misleads.
- **RESULT: PASS** for status/consent-in-CLI; **FINDING** for TUI recreate consent + VM-path presentation.
- **EVIDENCE:** `caps/G4b-tui-running.txt`, `shots/g4b-tui-running.png`, `caps/G4c-consent2.txt`, `shots/g4c-recreate-consent.png`, `shots/g4c-recreate-cancelled.png`, build log `out/G4-build.log`.

---

## G5 — --help completeness & consistency

Captures: `$HUB/scratch/ux/help/help-*.txt` (plain) + TTY capture `caps/G5-root-help-tty.txt` (SGR 80 — help IS colorized on TTY via the custom template, root.go:206-210).

| Command | Verdict | Issue |
|---|---|---|
| root | PASS w/ issues | 35 commands in one flat alphabetical list (no groups); **TTY help template drops the `Long` intro paragraph** that piped mode shows (root.go:209 template has no `{{.Long}}`); backtick-quoted `` `ws runtime list` `` in flag help loses its backticks ("Runtime module id (auto, spod, or one from ws runtime list)"); `spod` listed on macOS with no "not available on this OS" note |
| run | PASS w/ finding | All 22 flags described; but `--build` "Force rebuild" vs `--rebuild` "Rebuild" are two near-synonyms (one is presumably redundant); no Long/Examples section |
| start | FINDING | Duplicates all 22 run flags verbatim, including meaningless ones for a background start (`--detach -d`, `--ephemeral`, `--gui`, `--shell`) — flag soup for the reader |
| stop | PASS | Minimal, clear |
| status | PASS | `-j/--json`, `-q/--quiet` described |
| logs | PASS+ | **Best-in-class**: Long shows 5 usage lines (container, -s service, --app, --app -f + filters, --last-error); every flag described |
| backup | PASS | 4 subcommands + overrides; `-v, --verbosity` ("Borgmatic verbosity level") is jargon-y |
| volume | PASS | Aliases `vol/volumes`; 6 subcommands; Shorts say what they do |
| module | PASS | 10 subcommands, aliases `mod/modules` |
| config | PASS | get/set Shorts include example keys |
| init | PASS w/ finding | Long documents --yes/--template; but `--template` example says "(e.g. 'server')" while the embedded profiles are **native, desktop, server** — two of three undiscoverable from help; `--config` (pre-seed file) shadows/clashes conceptually with global `-C/--config` |
| web | PASS | `--no-auth` carries an inline warning |
| doctor | PASS | Short lists exactly what is checked; minimal flags |
| task | PASS | Aliases `tasks`, `run-task` |
| (hidden) proxy | SKIP | Intentionally hidden (cmd_web.go:90) — fine, but zero trace anywhere |

**RESULT: PASS overall** — no command lacks a Short, no flag lacks a description; findings: start's flag duplication, --build/--rebuild redundancy, template names undiscoverable, TTY Long drop.

---

## G6 — Error-message quality inventory (Phase-2 input)

Pool: **125 error sites** (`fmt.Errorf`/`errors.New`/`Fprintf(os.Stderr`) in `internal/cli` + `internal/runtime` (non-test). 15 sampled:

| # | Site | Message (gist) | Names the fix? |
|---|---|---|---|
| 1 | cmd_backup.go:163 | `backup target %q needs %q on PATH — install it (e.g. brew install borg, pacman -S borg), or bake it into the image and set [backup].target = "container"` | YES (commands + config key) |
| 2 | cmd_backup.go:158 | `…add its package to .ws/container/os/<os>/packages.txt (ws os export, edit packages.txt, ws os build), or run on the host with [backup].target = "host"` | YES (3-step workflow) |
| 3 | doctor (G8b, live) | `defaults: invalid runtime 'bogus-engine' (runtime modules: apple-container, docker, nerdctl, podman; a binary path also works)` + `hint: fix the config errors above; ws config migrate rewrites deprecated keys` | YES (valid values + repair cmd) |
| 4 | root.go:419-420 (live, G4c) | `container %s must be recreated (%s); re-run with --recreate to replace it — the container layer is discarded, named volumes are kept` | YES (flag + consequence) |
| 5 | runtime/ops.go:59-62 | `unsupportedCapability`: `runtime module %q does not support %s (%s); see 'ws runtime list'` | YES (single funnel for capability gaps) |
| 6 | runtime/volume.go:144 | `no volume named %s to back up (see 'ws volume list'; a profile's home volume is named <container>-home)` | YES |
| 7 | cmd_security.go:131 / cmd_module.go:264 | `module %q not found (run 'ws module list')` | YES |
| 8 | cmd_runtime.go:156 | `builtin runtime module %q not found (see 'ws runtime list')` | YES |
| 9 | builder.go:173/181 | `sandbox mode 'strict' is not supported by runtime %q (…needs a runtime module with the strict capability — see 'ws runtime list')` | YES |
| 10 | cmd_task.go:75 | `task %q not found in .ws/config.toml or .ws/ws.lua` | PARTIAL (names where tasks live, not how to list) |
| 11 | cmd_task.go:84 | `task %q has an empty command` | NO |
| 12 | cmd_volume.go:68/104/156 (×3) | `no volume specified and could not infer container home volume` | NO (doesn't say "pass a name" or "home_mode=isolated required") |
| 13 | cmd_volume.go:163 | `volume %s not found or has no active mountpoint` | NO (CLI wrapper — ironically the layer below, volume.go:144, DOES hint) |
| 14 | cmd_module.go:207 | `module %q not found` | NO (sibling site :264 has the hint — inconsistent) |
| 15 | cmd_doctor.go:163 | `doctor found %d failure(s)` | N/A (summary; details above it) |

**The pattern to extend (Phase 2):** good messages share 3 traits — (1) name the **offending value and where it lives** (`config key`, `volume name`), (2) list **valid alternatives** inline (`(must be 'localhost' or 'lan')`, runtime module list), (3) end with a **command in backticks** that unblocks (`see 'ws … list'`, `re-run with --recreate`, `ws config migrate`). `unsupportedCapability` (ops.go:59-62) is the canonical single-funnel helper; Phase 2 should port the same shape to the ~6 NO-sites above (volume/​module-not-found/​empty-command).

**Best 3:** cmd_backup.go:163, doctor runtime check (G8b live), root.go:419-420. **Worst 3:** cmd_volume.go:68, cmd_volume.go:163, cmd_module.go:207.

---

## G7 — Progressive disclosure map

**NOVICE path (measured):**
- `ws init --template native --yes` → writes `.ws/config.toml`, prints a **Next Steps card** ("1. Start container & modules: `ws run -u` … 4. Re-run onboarding wizard anytime: `ws bootstrap`").
- `ws run -d` → builds image if missing, creates + starts container, prints `[ws] Container ws-itest-g-1 running detached.`
- **Total: 2 commands, 0 required flags, 0 required decisions.** Verdict: **the ≤2-command promise holds** (pure zero-config path works too: `ws run` in any dir, guided by G1c messages).
- Interactive alternative: `ws init` wizard = ~13 Enter-able questions, all defaults safe (G2).
- **Nothing essential requires a flag**: os/gui/home/runtime all default sanely; `--update -u` is optional and advertised post-init.
- **Advanced pushed in the novice's face?** The wizard's Phase-2 page (arch/networking/nested/GPU/audio/KVM/templates) appears for everyone — 6 of the ~13 questions are expert-grade. A "simple" vs "advanced" wizard mode would fix it.

**EXPERT surface inventory:**
- `ws run` flags (22): `--os --arch --gui --home --net --nested-containers --containerfile --entrypoint -e/--ephemeral -d/--detach --shell --dry-run --recreate --build --rebuild -u/--update --update-command --publish --port -v/--volume -E/--env` (+hidden `--distro`, `--podman` aliases).
- Config sections (config.go Config struct): `version, default_profile, defaults, hardware, mounts, envs, profiles, backup, tasks, services, bootstrap, security, modules, remotes, volume_helper_image` (15).
- Extension points: Lua API (docs/LUA_API.md): `ws.task`, `ws.command`, `ws.service`, `ws.bootstrap` + sub-modules `ws.host/container/runtime/config/state/ui/fs/json/toml`; runtime modules (`apple-container, docker, nerdctl, podman` + embedded spod); OS modules (`os.toml`); profile templates (`native, desktop, server`); wasm helpers; remote appliances; web/token/proxy.
- Expert commands: `lua, qemu, migrate, security, storage, backup-verify, expose, rename, rm, clean, wasm, remote, runtime, os, template, token, web, bootstrap` (18 beyond the novice 2).

**RESULT: PASS** — novice path meets the ≤2-commands/zero-required-flags bar; finding: wizard doesn't offer a short/advanced split.

---

## G8 — Guidance gaps at runtime

| Scenario | What the user gets | Told what to do next? | Verdict |
|---|---|---|---|
| (a) stopped container → `ws status` | `State:      exited (start with: ws run default)` (green "exited" on TTY, SGR 72) | YES — restart command inline | PASS |
| (b) doctor FAIL (runtime='bogus-engine') | `✗ fail config: defaults: invalid runtime 'bogus-engine' (runtime modules: …; a binary path also works)` + `hint: fix the config errors above; ws config migrate rewrites deprecated keys`, exit 1 | YES — names key, valid values, repair cmd | PASS (best example) |
| (c) `ws logs` with no container | `Error: container ws-wizard3 does not exist — nothing to log` | NO — doesn't say `ws run` first; also not TTY-styled | FINDING |
| (d) `ws task` with no tasks | `[ws] No tasks registered (define [tasks.<name>] in .ws/config.toml or ws.task in .ws/ws.lua).` | YES — both definition mechanisms named | PASS |
| (e) bonus: `ws stop` on running → `…`, on missing container | `[ws] Container %s does not exist — nothing to stop.` (cmd_stop.go:26) | Partially (states fact; fine) | PASS |

**EVIDENCE:** `caps/G8a-status-stopped.txt`, `shots/g8a-status-stopped.png`, `caps/G8b-doctor-fail.txt`, `shots/g8b-doctor-fail.png`, transcripts for (c)/(d).

---

## G9 — Unstyled-output inventory (Phase-2 colors input)

- `fmt.Print*` sites in `internal/cli` (non-test): **316**.
- lipgloss/termenv in `internal/cli`: **6 files** (cmd_status.go, cmd_module.go, cmd_service.go, cmd_security.go, cmd_bootstrap.go, cmd_remote.go) — these six render styled tables (status styling is TTY-gated at cmd_status.go:125-132). All other CLI commands print plain. `internal/tui`: 8/8 files styled.
- Prefix conventions found: `[ws]` × **136** sites, `[dry-run]` × **4**, success/warn glyphs `✓ ✗ •` × **31** lines (e.g. `[ws] ✓ Enabled module …`).
- 10 sampled `[ws]` prints and their color opportunity:
  1. `[ws] No volumes found.` (cmd_volume.go:37) — dim/info
  2. `[ws] Backing up volume %s to %s…` (:78) — action/cyan verb, dim path
  3. `[ws] Volume %s backed up successfully to %s` (:82) — **success green + ✓**
  4. `[ws] Restoring volume %s from %s…` (:111) — action
  5. `[ws] Volume %s restored successfully from %s` (:115) — **success**
  6. `[ws] Removing volume %s…` (:132) — destructive/orange
  7. `[ws] No volume backup archives found.` (:216) — dim
  8. `[ws] Container %s does not exist — nothing to stop.` (cmd_stop.go:26) — info
  9. `[ws] Container %s is not running (status: %s).` (cmd_stop.go:30) — warn-yellow for status value
  10. `[ws] Stopping container %s…` (cmd_stop.go:33) — action
- Measured styling gaps (live, on TTY): `ws run` output SGR 0 (G1c/G4c), `ws doctor` SGR 0 despite ✓/✗ markers (G8b), `ws logs`/`ws task` SGR 0. Meanwhile `ws status` on TTY = SGR 68-72, root `--help` = 80, TUI dashboard = 226-786.
- **RESULT: FINDING** — styling exists but covers ~20% of CLI surface; doctor's plain ✓/✗ and run/stop/volume/task `[ws]` lines are the highest-value colorize targets.

---

## G10 — README screenshots

Produced into `$HUB/assets/` (dark #1e1e1e, Menlo, verified legible + >20 kB):

| File | Content | Geometry | Size |
|---|---|---|---|
| `readme-tui.png` | TUI dashboard, container RUNNING (green hero, sections, quick actions) | 100×33 | 84 kB |
| `readme-init.png` | Init wizard phase-1 with title + intro + 5 prompts | 100×40 | 94 kB |
| `readme-status.png` | `ws status` styled (cyan labels, green running, [present]) | 120×18 | 41 kB |
| `readme-help.png` | `ws --help` colorized (35 commands, flags) | 120×66 | 171 kB |

All four open cleanly (rendered + inspected). Note: `ws --help` on a TTY never shows the Long intro (G5 finding), so readme-help.png faithfully shows what a user sees.

---

## PHASE-2 UX BACKLOG (prioritized)

1. **Colorize the `[ws]` CLI lines** — a small style helper (success=green+✓, action=cyan, warn=orange, dim) applied to the 136 `[ws]` sites; measured zero SGR for run/stop/volume/task/doctor today (G9; G3 metric). Keep TTY-gating like cmd_status.go:125.
2. **Style doctor's ✓/✗ markers** — currently plain text even on TTY (G8b, SGR 0): green pass / red fail / yellow warn + dim hints.
3. **Extend the actionable-error pattern to the 6 NO-sites** — cmd_volume.go:68/104/156/163, cmd_module.go:207, cmd_task.go:84 (G6 table); port `unsupportedCapability`'s "(see `ws …`)" shape.
4. **TUI `[c]` recreate must consent** — CLI has confirmRecreate (root.go:413-423); TUI path (app.go:185-188 → root.go:192-194) recreates without prompting (G4).
5. **TUI name-derivation parity** — empty-dir dashboard shows `volume: -home` (home.go:229) and hides the Image row because `ContainerName`/`ImageName` are only derived in CLI `resolveContext` (root.go:352-361) (G1a, G3).
6. **Post-init next-step card for template-less wizard** — the summary card exists (wizard.go:483) but doesn't mention `ws init --yes`/`--template native|desktop|server`; also fix "Eject" wording and hide the template-destination input when No (G2 findings).
7. **Empty-dir first-contact callout** — TUI in a non-workspace dir should show a "not a workspace yet — press w for the setup wizard (ws init)" banner instead of only `defaults — no config` (G1a).
8. **Build-time heads-up** — `ws run` in an unconfigured dir immediately starts a minutes-long image build; print "(first run builds the image, ~X min)" or confirm (G1c).
9. **`ws start` flag diet + `--build`/`--rebuild` dedup** — start duplicates all 22 run flags incl. no-op `--detach/--ephemeral/--gui/--shell`; `--build` vs `--rebuild` near-synonyms on run (G5).
10. **TTY help template drops the Long intro** — add `{{.Long}}` to the colorized template (root.go:209); also make `--template native|desktop` discoverable in `init` help, and qualify the podman-VM volume path shown on macOS by `ws status` (G4/G5).

---

*End of Track G report. Raw evidence: `$HUB/scratch/ux/{caps,shots,help,out}/`; harness: `$HUB/scratch/ux/driver.py`.*
