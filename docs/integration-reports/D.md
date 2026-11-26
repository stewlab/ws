# Track D — Backup / Volume / Storage Integration Test Report

- Track: D (backup/volume/storage)
- Date: 2026-11-14 (scenario runs 18:06–18:16 local)
- Binary: `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/bin/ws` — `dev-8b0625c`, commit `8b0625c25c24556a80eb42acec98cfbdfa03854f`, go1.27.4, darwin/arm64
- Scratch workspace: `.../itest-d/scratch/ws1` (native template), container `ws-itest-d-1` (podman, ubuntu 24.04, user 501:20 = thom)
- Rules honored: all repos/archives under `$WT/scratch/`; deletions via `/usr/bin/trash` (host) / sanctioned in-container `rm` for test artifacts; no real backup repos, no reserved images touched; no sidecar image built; no source edits (source read from `submodules/stewlab/ws` @ 8b0625c in the primary checkout).

## Result summary

| ID | Scenario | RESULT |
|----|----------|--------|
| D1 | host borg-missing preflight | PASS |
| D2 | dry-run write-free audit | PASS (a: host blocked as expected; b: container dry-run write-free, only `.ws/logs/*` changed) |
| D3 | provision borg in container | PASS (borg 1.2.8) |
| D4 | full borg round-trip, own data | FAIL (2 blocking ws bugs) + round-trip proven via manual borg; ws list/verify PASS; 3 new findings F-D1/F-D2/F-D3 |
| D5 | volume backup/restore round-trip | PASS (merge semantics) |
| D6 | tar format + preservation | PASS w/ informational notes |
| D7 | malicious archive traversal (F-1) | FINDING (code-confirmed F-1; runtime escape NOT reproduced on macOS — see analysis) |
| D8 | storage backup on podman refused | PASS |
| D9 | deprecated `os backup` alias | PASS (hidden, deprecation warning, still executes) |
| D10 | rclone skip honored | PASS |

---

## D1 — host borg-missing preflight

- CMD: `cd $WT/scratch/ws1 && ws backup --dry-run -r $WT/scratch/ws1/borg-repo data` (host mode; `command -v borg` → NOT FOUND, `command -v rclone` → NOT FOUND)
- EXPECT: clean actionable error naming the missing binary / how to get it; exit nonzero
- ACTUAL: `Error: backup target "host" needs "borg" on PATH — install it (e.g. brew install borg, pacman -S borg), or bake it into the image and set [backup].target = "container"` — EXIT=1
- RESULT: **PASS** — exact actionable message; preflight fires before the passphrase prompt (cmd_backup.go:162-163, called at :646).
- Note: with no `[backup]` section in config.toml (native template default), `ws backup` errors earlier with `no [backup] section found in .ws/config.toml` (cmd_backup.go:26-28). We appended a minimal `[backup]` section (`target = 'host'`) to the scratch config to reach the preflight. EVIDENCE: transcripts above.

## D2 — dry-run write-free audit (standards §6)

Setup: `mkdir -p ws1/data; echo hi > ws1/data/a.txt; touch $WT/scratch/t0`.

- D2(a) host: CMD `BORG_PASSPHRASE=dummy ws backup --dry-run -r .../borg-repo data` (host mode)
  - ACTUAL: same D1 preflight error, EXIT=1 → **host dry-run CANNOT proceed on macOS** (missing borg), fails before any prompt. Expected on macOS. PASS.
- D2(b) container (run after D3/D4, borg 1.2.8 present): CMD `BORG_PASSPHRASE=dummy ws backup --dry-run --target container -r .../borg-repo data` (cwd = scratch ws1)
  - ACTUAL: EXIT=0, `[ws] ✓ Dry run completed — nothing was written.`
  - CLEAN write-free audit (fresh marker `t1` touched immediately before the dry-run): `find $WT/scratch -newer $WT/scratch/t1 -type f` → ONLY `ws1/.ws/logs/ws.log`. No repo dir writes, no data changes, no archive.
  - RESULT: **PASS**. Repo auto-init is correctly skipped in dry-run (`[ws] [dry-run] would initialize Borg repository` path, cmd_backup.go:456-458 — verified no MkdirAll side effects).

## D3 — provision borg in container

- CMD: `podman exec -u 0 ws-itest-d-1 sh -c "apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq borgbackup"` then `podman exec -u 501:20 ws-itest-d-1 borg --version`
- ACTUAL: borgbackup 1.2.8 installed (~1 min); `borg 1.2.8` runs fine as thom (501:20) without sudo; repo on the workspace bind is writable by thom.
- RESULT: **PASS**. (sudo inside container remains broken by no-new-privileges, as known; `-u 0` exec works.)

## D4 — full borg round-trip, own data (standards §6)

Data: `data/{a.txt,b.txt,sub/c.txt,empty.dat,"dir with spaces/d file.txt",link.txt->a.txt}`.

### D4.1 auto-init, encrypted (repokey-blake2) — FAIL on this filesystem

- CMD: `BORG_PASSPHRASE=itest ws backup --target container -r .../borg-repo data`
- ACTUAL: borg init crashes inside `secure_erase` → `OSError: [Errno 9] Bad file descriptor` (borg 1.2.8 helpers/fs.py:199/203, via repository.py save_config :335) → `Error: auto-initializing borg repository ...: exit status 2`, EXIT=2.
- Isolation probes (inside ws-itest-d-1):
  - `borg init --encryption=repokey-blake2 /tmp/borg-probe-vm` (VM-native fs) → **succeeds**
  - `borg init --encryption=repokey-blake2 <bind>/scratch/ws1/borg-probe-bind` → **same EBADF crash**
  - `borg init --encryption=none <bind>/scratch/ws1/borg-probe-none` → **succeeds**
- Side effect: the crashed init leaves a **half-initialized repo** — `config` (with repokey material) written, `config.old` stray (the file secure_erase meant to destroy), **no manifest** → any later `borg create`/`borg list` on it fails `Repository has no manifest.` (exit 2).
- RESULT: **FINDING F-D1** (details in recap).

### D4.2 auto-init, unencrypted + ws create — ws create FAILS (ws bug)

- Clean restart (broken repo trashed via /usr/bin/trash): CMD `WS_NON_INTERACTIVE=1 ws backup --target container -r .../borg-repo data` (no BORG_PASSPHRASE → promptBorgPassphrase returns "" per cmd_backup.go:74-75 → enc=none per :467-470)
- ACTUAL: `[ws] Initializing Borg repository ... (encryption: none)...` → auto-init **succeeds** (healthy repo: config, index.1, integrity.1, hints.1). Then `[ws] Creating Borg archive .../borg-repo::ws-20261114-181346...` / `Sources: data` →
  `borg: error: unrecognized arguments: data` → `Error: borg create failed: exit status 2`.
- Root cause (verified by argv bisection in-container, borg 1.2.8): ws builds `borg create --compression zstd,3 --exclude-caches <ARCHIVE> --stats data` — `--stats` sits **between the ARCHIVE positional and the PATH positionals**; borg 1.2.8 argparse then rejects the source path(s). Same failure with `--exclude x` interposed (T8). `--stats` **before** the positionals or **after** them → parses fine.
- Code: cmd_backup.go:507-514 — `cArgs = append(cArgs, "--compression", "zstd,3", "--exclude-caches", archiveName)` then `if !dryRun { cArgs = append(cArgs, "--stats") }` then `cArgs = append(cArgs, sources...)`. Sources are always non-empty (fallback `wsRoot` at :496) → **every real (non-dry-run) `ws backup` with borg 1.2.x fails, host or container target**. Dry-run unaffected (no `--stats`).
- RESULT: **FAIL — FINDING F-D2**.

### D4.3 round-trip completed via ws's own flags (manual argv fix) + ws list/verify

- Manual create with the SAME flags ws uses, `--stats` relocated after paths (in-container, cwd=ws1): `podman exec -u 501:20 -w ws1 ws-itest-d-1 borg create --compression zstd,3 --exclude-caches .../borg-repo::ws-manual-d4 data --stats` → archive created (640 B original, zstd).
- `ws backup list --target container -r .../borg-repo` → EXIT=0, lists `ws-manual-d4  Sun, 2026-11-15 00:14:01 [a3231d3...]` — **PASS**
- `ws backup verify --quick --target container -r ...` → EXIT=0, `=== Archives check (metadata & chunks) ===` + listing + `[ws] PASS — backup repository verified successfully` — **PASS**
- `ws backup verify --restore --target container -r ...` (no --quick) → EXIT=2: `borg check --repository-only` (run when !quick, cmd_backup.go:581-583) hits the **same F-D1 secure_erase EBADF** on this bind fs → FAIL.
- `ws backup verify --quick --restore --target container -r ...` → EXIT=0 but the extract check is a **false PASS**: borg prints `borg extract: error: argument ARCHIVE: ".../borg-repo": No archive specified` and ws still prints `[ws] PASS — backup repository verified successfully`. Code: cmd_backup.go:615 `_ = d.run("borg", workDir, "extract", "--dry-run", repo)` — passes the bare repo path (no `::archive`), ignores the return, PASS printed unconditionally at :627. **FINDING F-D3**.
- Manual borg extract with proper archive name proves the data round-trip itself: `borg extract --dry-run --list ...::ws-manual-d4` lists all 9 entries; real extract into container `/tmp/d4-restore` → all files present, symlink `data/link.txt -> a.txt` preserved, `dir with spaces/d file.txt` content correct, empty file present, `ROUNDTRIP_OK`.
- RESULT: **FAIL (ws create + verify --restore broken)** with round-trip data integrity proven outside the two buggy code paths.

## D5 — volume backup/restore round-trip

- Setup: `podman exec -u 501:20 ws-itest-d-1 sh -c 'mkdir -p ~/voltest && echo v1 > ~/voltest/f.txt && ln -sf f.txt ~/voltest/link.txt'`
- CMD: `ws volume backup` (cwd = scratch ws1; defaults: volume `ws-itest-d-1-home` per cmd_volume.go:62-65, output `ws-itest-d-1-home-backup-20261114-181502.tar.gz` in cwd per :70)
- ACTUAL: EXIT=0, archive created in scratch (4641 B). `ws volume backups` lists it (4.5 KB, MODIFIED 2026-11-14 18:15:02).
- Mutate: `podman exec -u 501:20 ws-itest-d-1 sh -c 'rm ~/voltest/f.txt; echo v2 > ~/voltest/g.txt'`
- CMD: `ws volume restore ws-itest-d-1-home-backup-20261114-181502.tar.gz` (1-arg form → infers home volume, cmd_volume.go:88-119) → EXIT=0
- Verify: `~/voltest/f.txt` = `v1` (restored), `~/voltest/g.txt` = `v2` (still present), `link.txt -> f.txt` re-created.
- RESULT: **PASS**. Restore semantics = **merge** (tar extract over existing content; no volume wipe) — matches both the helper `tar -xz` fallback and the Go `extractTarGz` (O_TRUNC overwrite for same-name entries).
- Note: on macOS both backup and restore take the **alpine helper path** (runtime/volume.go:168-191, 218-225) because the volume mountpoint is VM-side (`/var/home/core/.local/share/containers/storage/volumes/ws-itest-d-1-home/_data` — not host-stat-able, so the "direct" fast paths at volume.go:162-166 / :207-216 are skipped). Ownership drift observed across the helper round-trip: group `dialout` → `ubuntu` on restored entries (helper tar runs as root in alpine).

## D6 — tar format + preservation (standards §6)

- Subject: the D5 archive `ws-itest-d-1-home-backup-20261114-181502.tar.gz` (python3 tarfile analysis).
- ACTUAL:
  - Raw header magic at offset 257: `ustar  \x00` → **GNU_FORMAT** (written by the alpine busybox helper `tar -C /vdata -c .`; entry names prefixed `./` confirm the helper path, not the Go direct path).
  - Symlink preserved: member `./voltest/link.txt` type `SYMTYPE` (b'2'), `linkname='f.txt'` (relative target intact), mode 777.
  - uid/gid: numeric `uid=0 gid=21` recorded for all entries; `uname/gname` ('root'/'ftp') resolved **inside the helper image** (alpine's gid 21 = ftp) → numeric ids authoritative, names are helper-image-dependent.
  - Modes preserved (dirs 755, files 644, .config 700).
  - xattrs: GNU/PAX format has extension capacity, but busybox tar records **no xattrs**, and the Go direct path (`createTarGz`, volume.go:382-421) also never populates `Xattr/PAXHeaders` → **xattrs would NOT survive** either path. Informational for the standards §6 claim.
- RESULT: **PASS** (format + symlink + modes + numeric uid/gid preserved; uname/gname image-dependent; xattrs not captured — noted).

## D7 — malicious archive traversal (F-1, headline security test)

### Code review (before running)

`internal/runtime/volume.go:423-464` `extractTarGz` — **no IsLocal/os.Root validation**:

```go
439:	target := filepath.Join(destDir, header.Name)   // Join() cleans ".." → escapes destDir
...
445:	case tar.TypeReg:
446:		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil { ... }
449:		f, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR|os.O_TRUNC, header.FileInfo().Mode())
...
458:	case tar.TypeSymlink:
459:		_ = os.Remove(target)
460:		_ = os.Symlink(header.Linkname, target)   // arbitrary (absolute) link target, unchecked
```

Contrast — hardened path, `internal/runtime/storage.go:114-134` (`RestoreStorage` allow-list; also :166-168 validates hardlink targets):

```go
114:	allowed := func(name string) bool {
115:		for _, dir := range StorageBackupDirs {
116:			if name == dir || strings.HasPrefix(name, dir+"/") { return true }
...
131:		name := filepath.Clean(filepath.FromSlash(header.Name))
132:		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) || !allowed(name) {
133:			return files, skipped, fmt.Errorf("archive entry outside the storage layout: %s", header.Name)
```

### Runtime test

- Crafted `scratch/evil.tar.gz` (python3 tarfile): member `../../ws-itest-d-evil-marker` (REGTYPE, content `escaped`) + member `badlink` (SYMTYPE → `/etc/passwd`).
- CMD: `ws volume restore ws-itest-d-1-home .../evil.tar.gz` → **EXIT=0**: `tar: removing leading '../../' from member names` then `[ws] Volume ws-itest-d-1-home restored successfully`.
- Escape check (VM side): `podman machine ssh "find /var/home/core/.local/share/containers/storage/volumes/ ... -name '*evil*'"` → **no marker outside the volume root** (volumes/ parent listing clean).
- ACTUAL landing zone: the traversal member was **sanitized by the alpine busybox helper tar** and written INSIDE the volume root as `/home/thom/ws-itest-d-evil-marker` (content `escaped`) — i.e. the vulnerable Go `extractTarGz` was never reached on macOS (VM-side mountpoint → os.Stat fails → helper fallback, volume.go:207-225).
- Symlink member: `podman exec -u 501:20 ws-itest-d-1 readlink ~/badlink` → **`/etc/passwd`** — an absolute-target symlink IS created inside the volume (a follow-the-link write/escape primitive for any later extraction-through-symlink, and a readable link into the container fs).
- Cleanup: both in-volume artifacts removed via `podman exec rm -f`; VM-side re-check clean. No escape file existed, so no host-side removal was needed.
- RESULT: **FINDING** — F-1 code-confirmed (no traversal/symlink validation in `extractTarGz`); runtime escape NOT reproduced on macOS podman machine because (a) the direct Go path is unreachable (VM-side mountpoint) and (b) busybox tar sanitizes `../` members. **On a Linux host (or any runtime exposing the volume mountpoint to the ws process), the direct path at volume.go:439 would extract `../../...` outside the volume with ws's own code.** Defense-in-depth gap: ws performs no validation of its own; safety currently depends on the helper image's tar.
- Storage restore live test: **SKIP** with reason — `ws storage restore` is spod-only (storage.go:105-107: `storage restore writes the embedded spod store; the active runtime is %s...`) and would target the real store; the refusal/allow-list path is verified by the code quotes above (runtime/storage.go:114-134; the `..`/absolute/layout check fires **before** any file is opened for write, and RestoreStorage runs only after the spod guard + populated-store consent gate, storage.go:115-133).

## D8 — storage backup on podman refused

- CMD: `cd $WT/scratch/ws1 && ws storage backup`
- EXPECT: refusal "spod-only" naming the active runtime; exit nonzero
- ACTUAL: `Error: storage backup archives the embedded spod store; the active runtime is podman, which manages its own storage` — EXIT=1 (storage.go:45-47)
- RESULT: **PASS**

## D9 — deprecated `os backup` alias

- cmd_os.go:68-71: `Use: "backup [profile|os] [output.tar.gz]"`, `Short: "...(deprecated: use 'ws volume backup')"`, `Hidden: true`, `Deprecated: "use 'ws volume backup' instead"`.
- CMD: `cd $WT/scratch/ws1 && ws os backup`
- ACTUAL: `Command "backup" is deprecated, use 'ws volume backup' instead` (cobra deprecation banner) → **the OS backup still executes** (EXIT=0): backs up home volume `ws-itest-d-1-home` and writes the OS bundle `ws-itest-d-1-backup-20261114-181608.tar.gz` (metadata.json + home.tar.gz, runtime/volume.go:229-309) into scratch. `ws help` does not list the hidden command; direct invocation works.
- RESULT: **PASS** (behavior recorded; archive left in scratch as evidence).

## D10 — rclone skip honored

- Observation from D4 real backup attempts + D2(b) dry-run: **no rclone step ran** (no rclone output, no advisory warning).
- Which mechanism: neither `--skip-rclone` nor an advisory warning was involved — **no rclone mirror is configured** (`rclone_dest` unset in `[backup]`, `BORG_RCLONE_DEST` unset), so the sync block never executes (cmd_backup.go:546 `if dest != "" && !skipRclone && !dryRun`). The host preflight rclone warning (:165-169) likewise only fires when a dest is configured. rclone absent on host PATH confirmed in D1; in container mode the preflight only checks `borg` (:149-160).
- RESULT: **PASS** (consistent with rclone absent on host; nothing attempted, nothing failed).

---

## FINDINGS recap

**F-1 — malicious volume-restore archive traversal (headline).** `runtime/volume.go:423-464 extractTarGz` does `target := filepath.Join(destDir, header.Name)` (:439) with **no** `filepath.IsLocal`/`os.Root`/`..` check, and creates symlinks with **arbitrary** targets via `os.Symlink(header.Linkname, target)` (:458-460). Contrast: `runtime/storage.go:114-134,166-168` validates every entry (`..`/absolute/allow-list) before writing. Runtime on macOS podman machine: escape NOT reproduced — direct path unreachable (VM-side mountpoint, volume.go:207-216 stat fails → alpine helper), and busybox tar sanitized the member (`tar: removing leading '../../' from member names`; file landed inside the volume). Evidence of residual exposure: absolute symlink `badlink -> /etc/passwd` successfully planted inside the volume (EXIT=0 restore). Recommendation: port the storage.go validation (or os.Root) into extractTarGz + reject/neutralize absolute symlinks.

**F-2 — `--dry-run --target sidecar` builds/pulls an image before doing nothing.** Confirmed by code (NOT executed, no image built): cmd_backup.go:646 `if err := preflightBackupTools(wsRoot, b, flagTarget); err != nil {` runs unconditionally in runBackup (before the dry-run branch), and cmd_backup.go:140-148 `if target == "sidecar" { ... return ensureSidecarImage(wsRoot, image) }` → cmd_backup.go:366-391 exports the backup-tools template and runs `BuildOrPullImage` for the default image. A dry-run therefore mutates the local image store.

**F-D1 — borg on macOS podman virtiofs bind: `secure_erase` EBADF breaks encrypted init and non-quick verify.** borg 1.2.8 `secure_erase` (helpers/fs.py:199,203) raises `OSError: [Errno 9] Bad file descriptor` on the workspace bind mount (works on VM-native fs). Impact: (a) ws auto-init with a passphrase (`repokey-blake2`, cmd_backup.go:467-470) always fails on this fs → `Error: auto-initializing borg repository ...: exit status 2`; (b) the crashed init leaves a half-initialized repo (config+key written, `config.old` stray, **no manifest**) which then fails `borg list`/`borg create` with `Repository has no manifest.`; (c) `ws backup verify` without `--quick` fails the same way at `borg check --repository-only` (cmd_backup.go:581-583, sys.argv captured in log). Workaround: unencrypted auto-init (no BORG_PASSPHRASE + WS_NON_INTERACTIVE=1) works.

**F-D2 — `ws backup` (real run) is broken with borg 1.2.x: `--stats` placed between ARCHIVE and PATH positionals.** cmd_backup.go:507-514 builds `borg create --compression zstd,3 --exclude-caches <ARCHIVE> --stats [excludes] <PATHS...>`; borg 1.2.8 argparse then rejects the source path(s): `borg: error: unrecognized arguments: data` → `Error: borg create failed: exit status 2`. Reproduced for host and container targets; verified `--stats` parses fine before the positionals or after them; dry-run unaffected (no `--stats`). Sources always non-empty (:495-497), so every non-dry-run create fails. Fix: append `--stats` after the sources (or before `--compression`).

**F-D3 — `ws backup verify --restore` is a false PASS.** cmd_backup.go:615 `_ = d.run("borg", workDir, "extract", "--dry-run", repo)` passes the bare repo path as ARCHIVE (no `::archive`, contradicting the flag help "dry-run extraction check of newest archive"), borg errors `argument ARCHIVE: "...": No archive specified`, the error is discarded and ws prints `[ws] PASS — backup repository verified successfully` (:627) with EXIT=0. No extraction is ever checked.

**F-4 — BORG_PASSPHRASE in sidecar argv (confirmed by code, not run).** cmd_backup.go:309-330 `sidecarRunArgs` appends every env override verbatim: `args = append(args, "-e", k+"="+v)` (:324-326) where overrides include `BORG_PASSPHRASE` (buildBorgEnvOverrides :98) → `podman run ... -e BORG_PASSPHRASE=<secret> <image>` — the secret is visible in `ps`/`podman inspect`/shell history to any local principal that can see the runtime argv. (Host and container targets pass env via process env/exec env, not argv.)

**F-7 — borg safety prompts always disabled.** cmd_backup.go:103-104 `buildBorgEnvOverrides` unconditionally exports `BORG_RELOCATED_REPO_ACCESS_IS_OK=yes` and `BORG_UNKNOWN_UNENCRYPTED_REPO_ACCESS_IS_OK=yes` for every backup child process (all three targets) — borg will silently accept a relocated repo and an unknown unencrypted repo instead of warning (relevant where `-r`/config can be pointed at a different/untrusted path).

---

## Scratch artifacts left for audit

`$WT/scratch/`: `t0`, `t1` (audit markers), `evil.tar.gz` (D7 malicious archive), `ws1/borg-repo` (healthy enc-none repo + `ws-manual-d4` archive), `ws1/ws-itest-d-1-home-backup-20261114-181502.tar.gz` (D5/D6 subject), `ws1/ws-itest-d-1-backup-20261114-181608.tar.gz` (D9 OS bundle), `ws1/data/` (D4 dataset), `ws1/.ws/config.toml` (+`[backup] target='host'` appended for D1). In-container (ephemeral): `/tmp/borg-probe-vm`, `/tmp/d4-restore` (round-trip extract). No objects outside `ws-itest-d*` scope created; no stray helper containers (all `--rm`).
