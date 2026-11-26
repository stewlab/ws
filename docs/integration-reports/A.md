# Track A — Container lifecycle & core CLI surface

- Date: 2026-11-14
- Binary: /Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/bin/ws
- Binary sha256: 21aaf6e6aa5612c63329cb691e1f8622ad53bbc2b48f490fdcc1b2810cf62bf0
- Version: dev-8b0625c (merged staging; includes darwin root-start provisioning fix + /run/ws-provisioned readiness marker)
- Scratch workspace: /Users/thom/Developer/Projects/workspace-neo-worktrees/itest-a/scratch/ws1 (container: ws-itest-a-1)
- Host: darwin/arm64, podman 6.2.0 (ws-neo-dev machine up, untouched)
- Build time (image, A4): cache-hit 2s (identical Containerfile cached from sibling itest tracks); cold-volume provisioning <1s

## Results

| ID | CMD | EXPECT | ACTUAL | RESULT | EVIDENCE |
|----|-----|--------|--------|--------|----------|

## Findings

| A1a | `ws init --template native --dir scratch/ws1 --yes --name ws-itest-a-1` | exit 0, config + .gitignore created, summary card | exit 0; card shows container/next steps (incl. `ws run -u`, `ws start -u`, `ws module status`, `ws bootstrap`); config.toml has defaults.os=ubuntu, gui_mode=none, container_name=ws-itest-a-1 | PASS | config.toml lines: os='ubuntu', container_name='ws-itest-a-1' |
| A1b | `ws doctor` | PASS lines, exit 0 | 5/5 pass: config (deprecated keys: 0), runtime podman, paths visible, os Ubuntu 24.04 + Containerfile 1803B, modules 0 OK | PASS | doctor exit=0 |
| A1c | `ws status -j` | valid JSON (jq .) | valid JSON; exists=false, status=not_found, image=ws-ws1-test-itest-a:latest, config_drift=false | PASS | jq . ok |
| A1d | `ws status -q` (pre-first-run) | exit non-zero (not exists) | exit 1, no stdout noise | PASS |  |
| A1e | `ws status` (pre-first-run) | novice guidance; shows what will happen | 'State: not created'; Image: ws-ws1-test-itest-a:latest [missing (will be built on first run)]; volume note '(creates on container start)' — good novice UX; exit 0 | PASS |  |
| A2a | `ws run --dry-run` | argv has NO DISPLAY env (gui none) | grep -c DISPLAY = 0; argv shows `--label ws.gui.mode=none` | PASS | /tmp/a2-base.txt |
| A2b | `ws run --gui x11 --dry-run` | argv contains `-e DISPLAY=host.containers.internal:0` | present in run argv AND in trailing exec argv; label ws.gui.mode=x11 | PASS | /tmp/a2-x11.txt |
| A2c | `ws run --net private --dry-run` | argv contains `--add-host host.containers.internal:host-gateway` | present (plus `--add-host host.docker.internal:host-gateway`); `--network=host` absent as expected | PASS | /tmp/a2-net.txt |
| A2d | `ws run --ephemeral --dry-run` | throwaway name `-eph-<ts>` + `--rm` | `--rm -i --name ws-itest-a-1-eph-1794700437`; NOTE: no home-volume mount in ephemeral argv (isolated home skipped) | PASS | /tmp/a2-eph.txt |
| A3 | `XDG_RUNTIME_DIR=<emptydir> ws run --dry-run` | no wayland-0 / /bus mounts, no wayland env, no -v /dev/snd; run never breaks on missing devices | 0 hits for wayland-0, /bus, WAYLAND (case-insens), /dev/snd; provided empty XDG_RUNTIME_DIR passed through as -e only; exit 0 | PASS | /tmp/a3.txt |
| A4a | `ws run -d` (first: image build) | build + detached start; record build time | exit 0; build used podman cache (2s total; layers cached from sibling itest tracks w/ identical Containerfile). Fresh-volume boot: container created, running detached. Volume ws-itest-a-1-home recreated fresh (CreatedAt 17:55:54). | PASS | /tmp/a4-rund.log /tmp/a4-cold-rund.log; volume inspect CreatedAt |
| A4b | `ws run -d` then IMMEDIATELY `ws run -- bash -lc 'getent passwd 501; test -f /run/ws-provisioned && echo MARKER_OK'` (cold volume, probe 0.4s after run-d) | wait-for-marker works: exec reaches fully provisioned container; user exists; marker present | getent → `thom:*:501:1000:CoreOS Admin:/home/thom:/bin/bash`; MARKER_OK; probe exit 0 in 0.4s. waitForProvisioning polls /run/ws-provisioned 150x200ms then getent fallback (root.go:949-974); entrypoint writes sudoers BEFORE slow chowns, marker last (templates/common/entrypoint.sh:88-95) | PASS | /tmp/a4-cold-probe.log |
| A4c | `ws run -- sudo -n true` | exit 0, no password prompt | exit 1: `sudo: The "no new privileges" flag is set, which prevents sudo from running as root.` — default argv carries `--security-opt no-new-privileges` (see A2a), which makes sudo inside the container ALWAYS fail, independent of provisioning. Not a password prompt; provisioning raced fine. | FINDING | /tmp/a4-sudo.log; see Finding A-1 |
| A4d | `podman exec -u 501:20 ws-itest-a-1 getent passwd 501`; `podman exec -u 0 ... ls /etc/sudoers.d/` | name thom (rename fix); sudoers file present | getent → thom:*:501:1000 (login renamed from podman's pre-created 'core' 'CoreOS Admin' entry; GECOS still 'CoreOS Admin' — cosmetic, usermod -l doesn't touch GECOS, entrypoint.sh:68-73). sudoers.d: README, thom | PASS | live exec output |
| A5 | `ws run --ephemeral -- echo ephemeral-ok` | prints, exits 0, no leftover `-eph-` container | `[ws] Launching ephemeral ubuntu container (ws-itest-a-1-eph-1794700640)...` → `ephemeral-ok`, exit 0; `podman ps -a` has zero `-eph-` names (self-removed via --rm) | PASS | /tmp/a5.log |
| A6a | sed gui_mode none→x11; `ws status` | drift warning shown | `Drift:      config changed since creation (run 'ws run' to apply)` — shown, exit 0. (Minor: hint says 'run ws run' but plain run refuses — see A6b.) | PASS | /tmp/a6-status.txt |
| A6b | `WS_NON_INTERACTIVE=1 ws run` (drifted) | non-interactive refusal naming --recreate | exit 1; `[ws] Configuration of ws-itest-a-1 changed since the container was created (mounts, environment, hardware, or image recipe).` / `Error: container ws-itest-a-1 must be recreated (configuration changed); re-run with --recreate to replace it — the container layer is discarded, named volumes are kept` | PASS | /tmp/a6-run.txt |
| A6c | `ws run --recreate` | recreate, container back, provisioning clean | exit 0, 0.8s; new container id; `Up 1 second`; post-recreate probe: getent 501 → thom, MARKER_OK, uid=501(thom) gid=20; drift line gone from status | PASS | /tmp/a6-recreate.txt /tmp/a6-post.log |
| A7a | `ws stop` | stopped | exit 0; `Exited (0)` | PASS | /tmp/a7-stop.txt |
| A7b | `ws start` | running | exit 0; `running detached`; `Up` | PASS | /tmp/a7-start.txt |
| A7c | `ws logs --tail 5` | works | exit 0; ws-entrypoint lines (dbus bus, user thom ready) | PASS | /tmp/a7-logs1.txt |
| A7d | `ws logs --last-error` | works (may be empty) | exit 0; showed last error: the A6 drift refusal w/ timestamp, context, args, platform | PASS | /tmp/a7-logs2.txt |
| A7e | `ws logs --app --tail 5` | ws.log tail | exit 0; ws.log lines: `INFO cli start: ws logs --tail 5 (version dev-8b0625c)` etc. | PASS | /tmp/a7-logs3.txt |
| A7f | `ws rename ws-itest-a-2` then back | container+config renamed, renamed back ok | exit 0 both; container renamed LIVE (Up, no restart); config.toml container_name updated each time; volume NOT renamed (stays ws-itest-a-1-home) | PASS + FINDING | see Finding A-3 |
| A8a | `ws template export all scratch/exports` | .sh 0755, .toml/.txt 0644 | exit 0; 5/5 .sh = -rwxr-xr-x (0755); 27 toml/txt = -rw-r--r-- (0644); spot: common/ws-clipboard.sh 0755, config.toml 0644 | PASS | find/stat output |
| A8b | `ws os export ubuntu scratch/osx` | files present | exit 0; 'Exported 21 files for ubuntu.'; 10 .sh all 0755 (common + os/ubuntu trees) | PASS | /tmp/a8-osexp.txt |
| A8c | `ws runtime export podman scratch/rtx` | note runtime.toml mode / any .sh mode | exit 0; only runtime.toml written 0644 (fine); ZERO .sh land in podman runtime export — known scripts-stripped-bits finding does NOT reproduce for podman (builtin podman runtime ships no scripts) | PASS | /tmp/a8-rtexp.txt |
| A9a | `ws template list` | lists embedded templates | exit 0; 'Embedded Templates (44 files)' grouped by origin (common/root/images/modules/profiles/runtimes/sites) | PASS | /tmp/a9-t.txt |
| A9b | `ws os list` | ubuntu+arch+fedora+alpine visible | exit 0; arch, ubuntu 24.04, fedora 41, alpine 3.20, freebsd 14.2 — base image, pkg mgr, shells, arches shown | PASS | /tmp/a9-o.txt |
| A9c | `ws runtime list` | podman/docker/nerdctl/apple-container; missing ones noted not error | exit 0; table: apple-container (/usr/local/bin/container), docker (not found), nerdctl (not found), podman (/opt/homebrew/bin/podman) | PASS | /tmp/a9-r.txt |
| A9d | `ws qemu status` | harmless status | exit 0; aarch64+riscv64 (ubuntu) both 'Not Installed' w/ paths | PASS | /tmp/a9-q.txt |
| A9e | `ws module list` | lists modules | exit 0; 7 builtin modules, all disabled, access URLs + shared token note | PASS | /tmp/a9-m.txt |
| A10a | `ws init --template native --dir scratch/ws1 --yes` (.ws exists, no force) | refusal 'already exists; pass --force' | exit 1; exact: `Error: /…/scratch/ws1/.ws/config.toml already exists; pass --force (-f) to overwrite` | PASS | /tmp/a10-refuse.txt |
| A10b | `ws init --template native --dir scratch/ws1 --yes --force` (no --name) | overwrites; record container_name preserved vs reset | exit 0; config REGENERATED; container_name RESET to template default `ws-native` (was ws-itest-a-1) — NOT preserved; quote style changed ('single' → "double"); .ws/logs, token, run-state.json untouched. Restored name via sed to ws-itest-a-1; status then shows existing container + drift (config hash changed) → cleared by final `run --recreate` | FINDING | /tmp/a10-force.txt; see Finding A-4 |
| A11a | `ws volume list` | shows ws-itest-a-1-home (post-rename state) | exit 0; ws-itest-a-1-home listed w/ mountpoint (ws-itest-a-2-home never created — rename does not touch volumes). NOTE: lists ALL podman volumes incl. other tracks' and protected ws-neo-dev-home (read-only) | PASS | /tmp/a11-list.txt |
| A11b | `ws volume path ws-itest-a-1-home` | host mountpoint printed | exit 0; `/var/home/core/.local/share/containers/storage/volumes/ws-itest-a-1-home/_data` | PASS | /tmp/a11-path.txt |
| A11c | `ws volume backups` | empty/none | exit 0; `[ws] No volume backup archives found.` | PASS | /tmp/a11-backups.txt |


## Findings

### A-1 (HIGH) — default `--security-opt no-new-privileges` makes sudo unusable inside containers; `run -u` update silently fails with exit 0
- Default run argv carries `--security-opt no-new-privileges` (A2a). Inside the container, ANY `sudo` invocation fails: `sudo: The "no new privileges" flag is set, which prevents sudo from running as root.` (probes `ws run -- sudo -n true`, A4c/A4b).
- The entrypoint writes passwordless sudoers (templates/common/entrypoint.sh:84-93, "dev container convention, like distrobox") and the update path builds `sudo pacman -Syu …` style update commands (internal/module/module.go:279), so the advertised `ws run -u` update ALWAYS fails its update step: live `ws run -u` printed `[ws] Warning: package update returned an error: exit status 1` and still exited **0**, then attached as if all was well.
- Impact: the documented update-on-create/`run -u` flow never updates anything on any OS whose update command uses sudo, with zero non-zero exit signal. Either drop no-new-privileges for the update exec (run it via `podman exec -u 0` instead of sudo), or fail hard / warn loudly. (ws-neo-dev presumably runs different opts — this is about the generated argv defaults.)
- The A4 scenario's literal EXPECT (sudo -n true → exit 0) is unachievable under current defaults; provisioning itself raced clean (A4b PASS).

### A-2 (LOW) — status drift hint contradicts the guard
- Drifted status prints `Drift: config changed since creation (run 'ws run' to apply)` but `ws run` under drift refuses and demands `--recreate` (A6b). Hint should say `run 'ws run --recreate'`.

### A-3 (MEDIUM) — `ws rename` does not rename the home volume; `status -j` then misreports it
- After `ws rename ws-itest-a-2`: config updated, container renamed live, but the mounted volume stays `ws-itest-a-1-home` while `status -j` reports `home_volume: ws-itest-a-2-home` (volume_path empty). Actual mount verified via `podman inspect`: `volume ws-itest-a-1-home -> /home/thom`.
- Trap: the next `run --recreate` (or first run on a host where the old-named volume isn't mounted) derives the volume name from container_name and would create an EMPTY `ws-itest-a-2-home`, silently orphaning the old home data. Rename should either rename the volume or record the volume name explicitly in config.

### A-4 (LOW) — `init --force` resets `container_name` to the template profile default, discarding user naming
- `ws init --force` without `--name` regenerated config with `container_name = "ws-native"` (template default), losing the previous `ws-itest-a-1`; user's chosen name silently replaced (A10b). Also regenerated TOML quote style flips 'single' → "double" (hand-written template vs marshal path inconsistency). Preserving the existing container_name on --force (or echoing the change loudly) would avoid surprise.

### A-5 (INFO) — identical Containerfile content ⇒ shared image ID across workspaces; build output lists sibling tags
- `podman build` of ws-ws1-test-itest-a printed `Successfully tagged localhost/ws-ws1-test-itest-{a,b,f,g}:latest` — all four tracks' images are the same image ID/digest (identical content). Benign podman content-addressing, but the output reads as if this build tagged other workspaces' images; confusing UX.

### A-6 (INFO) — build/provisioning timing (A4 note)
- Image build was fully cache-hit (2s; sibling tracks built identical layers minutes earlier), so cold-build time was NOT measured in isolation. Cold-volume provisioning on plain `run` is lightweight (user rename + sudoers + marker ≪1s); heavy OS update is gated behind `run -u` (which currently fails per A-1). waitForProvisioning marker logic verified working: exec 0.4s after `run -d` reached a fully provisioned container (root.go:949-974).

## Final state
- ws-itest-a-1: running, provisioned (thom, marker OK), drift-free; volume ws-itest-a-1-home intact. Image ws-ws1-test-itest-a:latest left in store for hub cleanup (per rules). Scratch exports at scratch/{exports,osx,rtx}, artifacts in /tmp/a*.log|txt.
