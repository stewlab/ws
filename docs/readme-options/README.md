# 10 Alternate README.md Options for `ws`

Here are the 10 distinct styles for `ws`'s root `README.md`. Each file is written with a focused perspective and tone:

1. **[01-craftsperson-note.md](01-craftsperson-note.md)** — *Personal, conversational, direct.* Focuses on developer sanity, avoiding host clutter, and the craft of having one tool that just works.
2. **[02-unix-manpage.md](02-unix-manpage.md)** — *Zero fluff, pure signal.* Unix `ws(1)` man-page format with synopsis, quick start, and command table.
3. **[03-practical-developer.md](03-practical-developer.md)** — *Workflow-driven, friendly, action-first.* Focuses on everyday commands, speed, and eliminating boilerplate docker files.
4. **[04-laptop-to-homelab.md](04-laptop-to-homelab.md)** — *Workstation dev & mini-PC appliances.* Shows how `ws` bridges local coding on a laptop with running home server services (Forgejo, Borg, Ollama).
5. **[05-problem-solution.md](05-problem-solution.md)** — *Why ws exists.* Direct comparison table contrasting `ws` against Distrobox/Toolbx, Devcontainers, and raw Docker/Podman.
6. **[06-visual-tour.md](06-visual-tour.md)** — *Interface first.* ASCII diagram of the TUI, followed by how to drive `ws` via CLI, TUI, and Web UI.
7. **[07-cookbook-cheatsheet.md](07-cookbook-cheatsheet.md)** — *60-second cookbook.* Problem/solution recipes for quick copy-pasting.
8. **[08-security-isolation.md](08-security-isolation.md)** — *Security & isolation first.* Emphasizes protecting `~/.ssh` and host credentials against malicious `npm`/`pip` packages, nested Wayland sandbox, and capability dropping.
9. **[09-portable-toolchain.md](09-portable-toolchain.md)** — *Portable toolchain.* "One binary on a USB stick or fresh box" highlighting embedded distros, built-in spod engine, and zero-setup deployment.
10. **[10-modern-oss.md](10-modern-oss.md)** — *Modern open source.* Clean, balanced, scannable layout with quick start, features list, and topic guides table.

---

### Next Step: Proposed `docs/` Topic Split
Once you select a preferred README style (or combine elements from multiple options), the monolithic reference documentation will move into dedicated guides:
- `docs/RUNTIMES.md` — Podman, Docker, nerdctl, spod, FreeBSD, multi-arch.
- `docs/CONFIGURATION.md` — `.ws/config.toml`, profiles, mounts, Wayland GUI.
- `docs/BACKUPS.md` — `ws backup`, `ws volume backup`, `ws storage backup`, Borg/Rclone.
- `docs/MODULES_AND_SERVICES.md` — Forgejo, Borg SSH, Ollama, sccache, web.
- `docs/LUA_API.md` — Lua scripting hooks and automation.
