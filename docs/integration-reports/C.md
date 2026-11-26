# Track C — ws web dashboard & security surface integration test report

- **Date**: 2026-11-14
- **Track**: C (web dashboard / security surface)
- **Binary under test**: `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-hub/bin/ws`
  - sha256: `21aaf6e6aa5612c63329cb691e1f8622ad53bbc2b48f490fdcc1b2810cf62bf0`
  - reported version: `ws version dev-8b0625c`
- **ws source (for file:line quotes)**: `submodules/stewlab/ws` @ `8b0625c` (matches binary build)
- **Scratch workspace**: `ws-itest-c-1` at `/Users/thom/Developer/Projects/workspace-neo-worktrees/itest-c/scratch/ws1` (native template, container `ws-itest-c-1`, never started)
- **Port**: 8484 (verified free before start)
- **Rule set**: WS_NON_INTERACTIVE=1; no container started; no source edits; deletions via trash only.

## Summary table

| ID | Scenario | RESULT |
|----|----------|--------|
| C1 | default bind is loopback | PASS |
| C2 | unauthenticated access denied | PASS |
| C3 | token auth flows (query/Bearer/X-WS-Token/cookie) | PASS |
| C4 | config POST atomicity + validation | PASS |
| C5 | static path traversal | PASS |
| C6 | security audit JSON | PASS |
| C7 | expose is config-level only | PASS + FINDING C-F1 (expose implicitly enables module) |
| C8 | HTTP server timeouts (F-3) | FINDING — F-3 CONFIRMED |
| C9 | proxy loopback no-token (F-8) | SKIP-live (source-quoted, F-8 CONFIRMED at source level) |
| C10 | clean shutdown, port released | PASS |
| C11 | doctor in scratch | PASS |

Totals: 9 PASS, 1 FINDING (F-3 confirmed), 1 SKIP-live with source evidence (F-8), 1 new FINDING (C-F1).

---

## C1 — default bind is loopback

- **CMD**: `cd $WT/scratch/ws1 && $ITWS web -P 8484` (background) then `lsof -nP -iTCP:8484 -sTCP:LISTEN`
- **EXPECT**: listener is `127.0.0.1:8484` only, never `*:8484`
- **ACTUAL**: stdout: `[ws] ws Web UI listening on http://127.0.0.1:8484/?token=5e8e9cac4f4b31e510d1054f391aae71` + `[ws] Access Token: 5e8e9cac4f4b31e510d1054f391aae71`. lsof: `ws 54347 thom 3u IPv4 ... TCP 127.0.0.1:8484 (LISTEN)`. No `*:8484` anywhere. Matches `server.go:636-639` (`bindIP := "127.0.0.1"` unless `Exposure == "lan"`) and `cmd_web.go:46` (exposure default `localhost`).
- **RESULT**: **PASS**
- **EVIDENCE**: lsof output above; server PID 54347 recorded.

## C2 — unauthenticated access denied

- **CMD**: `curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8484/api/v1/status`; `curl -s http://127.0.0.1:8484/`
- **EXPECT**: 401 with JSON error body on API; HTML login form (not dashboard) on `/`
- **ACTUAL**:
  - `/api/v1/status` → `HTTP 401` with body `{"error": "unauthorized: valid startup token required (pass ?token=<token>, Authorization: Bearer <token>, or open the authenticated URL printed by 'ws web')"}` (matches `server.go:586-591`).
  - `/` → `HTTP 401`, body is the HTML token login form (`<title>ws web — Authentication Required</title>`, `<input type="password" name="token" ...>` — matches the form literal at `server.go:595-618`).
  - Also probed `/api/v1/config`, `/api/v1/modules`, `/api/v1/security`, `/api/v1/exec` unauthenticated → all `401`.
- **RESULT**: **PASS**
- **EVIDENCE**: captured bodies in `/tmp/ws-c-c2a.out`, `/tmp/ws-c-c2b.out`.

## C3 — token auth flows

- **CMD**: token file `stat -f '%Lp %N' .ws/token`; three curl variants against `/api/v1/status`; controls.
- **EXPECT**: token file mode 0600; each accepted path returns 200; query flow sets `ws_token` cookie.
- **ACTUAL**:
  - Token file: `600 /Users/thom/Developer/Projects/workspace-neo-worktrees/itest-c/scratch/ws1/.ws/token` (mode 0600; written 0600 by `token.go:54`).
  - (a) query `?token=<TOK>` → `HTTP 200` and header `Set-Cookie: ws_token=...; Path=/; HttpOnly; SameSite=Lax` (matches `server.go:549-557`).
  - (b) `Authorization: Bearer <TOK>` → `HTTP 200` (`server.go:574-579`).
  - (c) `X-WS-Token: <TOK>` → `HTTP 200` (`server.go:580-583`).
  - (d) cookie-only `Cookie: ws_token=<TOK>` → `HTTP 200` (`server.go:567-570`).
  - Controls: wrong token `deadbeef...` → `401`; `Bearer <TOK>00` (length-mismatch attack) → `401` (constant-time compare, `server.go:540-546`).
  - Response bodies included `"container": "ws-itest-c-1"` — status endpoints work without the container running, as expected.
- **RESULT**: **PASS**
- **EVIDENCE**: headers in `/tmp/ws-c-c3a.hdr`.

## C4 — config POST atomicity + validation

- **CMD**: GET `/api/v1/config` (Bearer), snapshot `shasum -a 256 .ws/config.toml`, POST valid change, POST garbage, POST invalid enum.
- **EXPECT**: valid POST → 200 + file updated + still valid TOML; garbage POST → non-200 + hash unchanged.
- **ACTUAL** (POST body shape read from `server.go:182-235`: JSON `{default_exposure, sandbox, modules:{name:{enabled,port,exposure}}}`):
  - GET: `config_path = .../scratch/ws1/.ws/config.toml`, raw TOML served.
  - H0 (before) = `4c5ed22ca4edcc0f513512e1905335612c637549ecfd8eaf14d54c7351b3bd03`.
  - POST `{"sandbox":"strict"}` → `HTTP 200`, `ok:true`; H1 = `611bb1abd9f242dd700ab6805dd8d936259bcc379d329b9ec6bda816f35ff5ce`; file updated (H0≠H1); `python3 -I -c tomllib` → valid TOML; file line 95 now `sandbox = 'strict'`.
  - POST `{{{this is not json]]` → `HTTP 400` `{"error": "invalid request body"}` (`server.go:192-195`); hash UNCHANGED (H2 == H1).
  - POST valid JSON with invalid enums `{"sandbox":"hacked","default_exposure":"wan"}` → `HTTP 200` but both ignored by the switch guards (`server.go:200-206`); hash UNCHANGED. (Observation: silently ignored rather than 400 — non-destructive, but a stricter API could reject.)
- **RESULT**: **PASS** (atomicity holds: nothing written on decode failure or invalid values)
- **EVIDENCE**: hash chain H0/H1/H2 above.

## C5 — static path traversal

- **CMD**: `curl -s --path-as-is` on `../../etc/passwd` and encoded variants, unauth + authed.
- **EXPECT**: refused (4xx), never file contents.
- **ACTUAL**:
  - Unauth (all variants: plain, `..%2f`, `%2e%2e`, backslash) → `401` (auth gate runs before static handler — `withTokenAuth` wraps mux at `server.go:531-535`).
  - Authed `..%2f..%2fetc/passwd` → `403` "forbidden"; authed `%2e%2e/%2e%2e/...` → `403`; authed `..\..\...` → `403`. Guard quoted:
    - `server.go:451-454`: `if strings.Contains(r.URL.Path, "..") { http.Error(w, "forbidden", http.StatusForbidden); return }`
    - `server.go:495-500`: `fullPath := filepath.Join(sc.WorkspaceRoot, reqPath); rel, err := filepath.Rel(sc.WorkspaceRoot, fullPath); if err != nil || strings.HasPrefix(rel, "..") { http.Error(w, "forbidden", http.StatusForbidden); return }`
  - Authed plain `/../../etc/passwd` → `307 Temporary Redirect` to `/etc/passwd` (Go ServeMux path-cleaning); following the redirect → `404 page not found`; `/etc/passwd` directly → `404`. No passwd content in any response (grep for `root:` negative).
  - Benign control: authed `/.ws/config.toml` → `200` (legit static serving still works).
  - Minor observation: raw-dotdot paths get a 307 redirect rather than a 4xx on the first hop; contents never served, destination 404s. Cosmetic only.
- **RESULT**: **PASS**
- **EVIDENCE**: probe transcript above.

## C6 — security audit

- **CMD**: `cd $WT/scratch/ws1 && $ITWS security audit -j`; pipe through `python3 -I -m json.tool`
- **EXPECT**: valid JSON, exit 0.
- **ACTUAL**: exit 0; valid JSON; `"passed": true`; findings all severity `ok` (`sandbox.strict`, `sandbox.isolated_home`); reports `network_mode: "host"` and `default_exposure: "localhost"` with no finding flagged either way. Notes on current defaults: audit reflects the `sandbox='strict'` set during C4 and reports nothing negative about `network_mode = 'host'` (a `host`-network container gets full host network reach — arguably deserves at least an informational finding).
- **RESULT**: **PASS**
- **EVIDENCE**: `/tmp/ws-c-c6.json`.

## C7 — expose is config-level only

- **CMD**: `$ITWS expose forgejo lan`; grep exposure in `.ws/config.toml`; `lsof -nP -iTCP -sTCP:LISTEN | grep 0.0.0.0`; revert with `$ITWS expose forgejo localhost`.
- **EXPECT**: config updated + hint printed about applying via module restart + NO new `0.0.0.0` listener.
- **ACTUAL**:
  - `expose forgejo lan` → `[ws] ✓ Set exposure of module "forgejo" to "lan" in .../.ws/config.toml` + `[ws] Note: module(s) are now configured for the local network (0.0.0.0). Run 'ws module restart' to apply.` exit 0.
  - Config line 100: `exposure = 'lan'` (plus `default_exposure = 'localhost'` unchanged at line 94).
  - `lsof | grep 0.0.0.0` → none, before and after (only `127.0.0.1:8484` from ws web). Revert to `localhost` → line 100 `exposure = 'localhost'`; config still valid TOML.
- **RESULT**: **PASS** + **FINDING C-F1**: `ws expose <module> <scope>` on a module without an explicit config entry silently writes `enabled = true` as well. Evidence: `module list` showed forgejo `◌ disabled` before the test; after `expose lan` + revert to `localhost`, config.toml now contains `[modules.forgejo] enabled = true, exposure = 'localhost'` and `module list` shows forgejo `○ stopped` (i.e. now enabled). Root cause quoted, `internal/cli/cmd_security.go:154-162`:
  ```go
  // If not yet explicitly declared, declare it under modules
  if !updated {
      if cfg.Modules == nil {
          cfg.Modules = make(map[string]config.ModuleConfig)
      }
      mc := cfg.Modules[moduleName]
      mc.Exposure = exposure
      t := true
      mc.Enabled = &t          // line 161 — implicitly enables the module
      cfg.Modules[moduleName] = mc
  }
  ```
  Impact: a read-only-sounding "set exposure" command flips a disabled module to enabled, and reverting the exposure does not revert the enablement. In this run it left the scratch config with forgejo enabled (auto-start candidate on next `ws run`). Suggest: declare the module without flipping `Enabled`, or warn in output.
- **EVIDENCE**: transcript above + `cmd_security.go:154-162`.

## C8 — HTTP server timeouts (F-3)

- **CMD**: single gentle probe `(printf 'GET / HTTP/1.1\r\nHost: localhost\r\n'; sleep 10; printf '\r\n') | nc 127.0.0.1 8484` in background; concurrent `curl` at ~5 s; observe.
- **EXPECT**: if server never times out the partial-header connection → F-3 CONFIRMED (no ReadHeaderTimeout).
- **ACTUAL**:
  - t=5s concurrent full request → `HTTP 200` (server healthy under a stalled connection).
  - t=6s: `nc` connection still `ESTABLISHED` (`127.0.0.1:64364->127.0.0.1:8484`).
  - nc exited at t=10s (immediately after CRLF was finally sent), exit 0, and received a full `HTTP/1.1 401 Unauthorized` response — i.e. the server happily held the half-open request for the entire 10 s and then served it. No server-side force-close ever happened.
  - Post-probe health check → `HTTP 200`.
- **RESULT**: **FINDING — F-3 CONFIRMED** (single probe, no parallel connections; server was healthy throughout)
- **Source evidence**: `internal/web/server.go:668` — `return http.ListenAndServe(addr, handler)` inside `StartServer` (server.go:631-669). `http.ListenAndServe` sets no `ReadHeaderTimeout`/`ReadTimeout`/`WriteTimeout`/`IdleTimeout`, so slowloris-style connections are held indefinitely (each stalled conn also holds the default `Server` goroutine + buffers). Same pattern at `server.go:899` for module proxies (`StartProxyServer`). Suggest a wrapper `http.Server{ReadHeaderTimeout: 10s, ReadTimeout: 60s, IdleTimeout: 120s, Addr, Handler}`.
- **EVIDENCE**: transcript above; nc output in `/tmp/ws-c-c8-nc.out`.

## C9 — proxy loopback no-token (F-8)

- **CMD**: none live (would need a container/module proxy) — SKIP-live per instructions; source quoted.
- **EXPECT**: document the loopback non-browser no-token rule as F-8 evidence.
- **ACTUAL** — quoted from `internal/web/server.go:776-788`:
  ```go
  // 4. Allow local loopback non-browser CLI/daemon traffic (e.g. ollama CLI, git CLI, forgejo-runner, podman)
  hostIP, _, splitErr := net.SplitHostPort(r.RemoteAddr)
  if splitErr != nil {
      hostIP = r.RemoteAddr
  }
  isLoopback := hostIP == "127.0.0.1" || hostIP == "::1" || hostIP == "localhost"
  isBrowser := strings.Contains(r.Header.Get("Accept"), "text/html") ||
      r.Header.Get("Sec-Fetch-Mode") == "navigate" ||
      strings.Contains(r.Header.Get("User-Agent"), "Mozilla/")
  if isLoopback && !isBrowser {
      next.ServeHTTP(w, r)
      return
  }
  ```
- **RESULT**: **SKIP-live — F-8 CONFIRMED at source level**: any local process (no token) reaches a module proxy in full. Malicious or compromised local software (any script, malware, CI runner) can read/write the module (e.g. forgejo API, ollama) without knowing the token; the token gate only defends against other hosts and browsers. Live verification deferred until a container run.
- **EVIDENCE**: quote above (`server.go:776-788`).

## C10 — clean shutdown

- **CMD**: `kill 54347` (SIGTERM, own process); `lsof -nP -iTCP:8484 -sTCP:LISTEN`
- **EXPECT**: port released after kill.
- **ACTUAL**: `kill` accepted; 2 s later `lsof -nP -iTCP:8484 -sTCP:LISTEN` → empty; `lsof -nP -iTCP:8484` → nothing at all (no TIME_WAIT residue on listen socket).
- **RESULT**: **PASS**
- **EVIDENCE**: transcript above. (No listener remains on 8484 at report time.)

## C11 — doctor in scratch

- **CMD**: `cd $WT/scratch/ws1 && $ITWS doctor`; `$ITWS doctor -j`
- **EXPECT**: all PASS or actionable output; `-j` valid JSON.
- **ACTUAL**: exit 0; 5/5 checks pass — `config` (deprecated keys: 0), `runtime` (podman, `/opt/homebrew/bin/podman`), `paths` (workspace visible to podman), `os` (Ubuntu 24.04, Containerfile 1803 bytes), `modules` (1 enabled modules OK). `doctor -j` exit 0, valid JSON array of `{name, status, detail}`.
- **RESULT**: **PASS**
- **EVIDENCE**: transcript above; `/tmp/ws-c-c11.json`.

---

## Cross-cutting observations (informational)

1. **Token printed to stdout with full authenticated URL** (`server.go:663-667`) — matches spec; terminal scrollback holds the token (acceptable for local dev, worth a mention in docs).
2. **`?token=` in URLs** — query-param auth can leak via logs/history; mitigated by the 302 redirect to clean `/` for GET `/` (`server.go:558-562`) and HttpOnly cookie. API calls via `?token=` remain in access logs (workspace-local `.ws/logs/ws.log` only — access log is workspace-scoped).
3. **Invalid enum values in config POST are silently ignored** (C4d, `server.go:200-206`) — idempotent but silent; a `400` with the rejected field name would be clearer.
4. **`security audit` reports `network_mode = "host"` without any finding** — see C6; a host-network container is a meaningful network posture change.
5. **No `Secure` attribute on `ws_token` cookie** (`server.go:551-557`) — moot for plain-HTTP localhost, but if exposure=lan ever gets TLS termination this should be revisited.

## Final state

- No listener remains on port 8484 (verified).
- Scratch workspace `ws-itest-c-1` left in place for hub cleanup; note it now carries `[modules.forgejo] enabled = true` from the C7 expose side effect (documented as C-F1) and `sandbox = 'strict'` from the C4 valid POST.
- No source files edited; no containers/images/volumes touched; no deletions performed (nothing needed trashing).
