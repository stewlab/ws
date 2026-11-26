# backlog

> Living index of all issues. Each issue has its own file in `backlog/`.

---

## Issues

| Issue | Priority | Status | Branch | Tags |
|-------|----------|--------|--------|------|
| [Add Multi-Workspace Dashboard TUI (Browse and Control All ws Containers)]( backlog/add-multi-workspace-dashboard-tui-browse-and-control-all-ws-containers.yaml ) | Medium | Backlog | - | tui, dashboard, multi-workspace, containers, ux |
| [Add service access URLs to status tables and service info subcommand]( backlog/add-service-access-urls-to-status-tables-and-service-info-subcommand.yaml ) | High | Completed | feat/homelab-e2e-verification | cli, services, info, ux |
| [Add ws volume backups Subcommand to Inspect Snapshot Archives]( backlog/add-ws-volume-backups-subcommand-to-inspect-snapshot-archives.yaml ) | Medium | In Progress | feat/homelab-e2e-verification | volume, backup, storage, cli |
| [Beta campaign medium cluster — web timeouts, rename volume, pty 0x0, lua cancel, apple-container gate, bootstrap flags]( backlog/beta-campaign-medium-cluster-web-timeouts-rename-volume-pty-0x0-lua-cancel-apple-container-gate-bootstrap-flags.yaml ) | High | Backlog | fix/beta-medium-findings | ws,web,pty,lua,rename,apple-container,integration-campaign |
| [Beta hardening: backup restore resolution, traversal guards, HTTP timeouts, expose gate, engine reachability]( backlog/beta-hardening-backup-restore-resolution-traversal-guards-http-timeouts-expose-gate-engine-reachability.yaml ) | Immediate | Completed | - | ws, security, backup, hardening, release |
| [Beta UX polish + low findings — CLI styling, guidance, help parity, atomic writes]( backlog/beta-ux-polish-low-findings-cli-styling-guidance-help-parity-atomic-writes.yaml ) | High | Backlog | feat/beta-ux-polish | ws,ux,cli,colors,guidance,help,integration-campaign |
| [Darwin provisioning: podman --user passwd-entry rename + /run/ws-provisioned readiness marker]( backlog/darwin-provisioning-podman-user-passwd-entry-rename-run-ws-provisioned-readiness-marker.yaml ) | Immediate | Completed | - | ws, darwin, provisioning, sudo, release |
| [Declarative file provisioning: render templated config files instead of shell-generating them]( backlog/declarative-file-provisioning-render-templated-config-files-instead-of-shell-generating-them.yaml ) | Medium | Backlog | - | config, templates, modules, provisioning, ux |
| [Default Collapsed Documentation Submenus Across All 10 Web Designs]( backlog/default-collapsed-documentation-submenus-across-all-10-web-designs.yaml ) | High | In Progress | feat/homelab-e2e-verification | web, docs, ui, submenus |
| [Fix backup — borg --stats positional break, virtiofs repo init, verify --restore false pass]( backlog/fix-backup-borg-stats-positional-break-virtiofs-repo-init-verify-restore-false-pass.yaml ) | Immediate | Completed | fix/backup-borg-integration | ws,backup,borg,blocker,integration-campaign |
| [Fix config migrate — legacy defaults.distro value silently destroyed]( backlog/fix-config-migrate-legacy-defaults-distro-value-silently-destroyed.yaml ) | Immediate | Completed | fix/config-migrate-distro-preservation | ws,config,migration,data-loss,blocker,integration-campaign |
| [Fix forgejo runner readiness race and entrypoint dotdir permissions]( backlog/fix-forgejo-runner-readiness-race-and-entrypoint-dotdir-permissions.yaml ) | High | Completed | feat/homelab-e2e-verification | services, forgejo, permissions |
| [Harden volume restore — path traversal + absolute symlink planting]( backlog/harden-volume-restore-path-traversal-absolute-symlink-planting.yaml ) | Immediate | Completed | fix/volume-restore-traversal-guard | ws,security,volume,restore,tar,zip-slip,integration-campaign |
| [Home volume location setting: .ws/volumes default, migration, ws rm --volumes]( backlog/home-volume-location-setting-ws-volumes-default-migration-ws-rm-volumes.yaml ) | High | Completed | feat/home-volume-location | ws, volumes, storage, rm, migration, home |
| [Honor container name flag in ws init templates and display in summary]( backlog/honor-container-name-flag-in-ws-init-templates-and-display-in-summary.yaml ) | High | Completed | feat/homelab-e2e-verification | cli, init, template |
| [Licensing: open-source-only image policy — proprietary CLIs removed, opencode (MIT) approved]( backlog/licensing-open-source-only-image-policy-proprietary-clis-removed-opencode-mit-approved.yaml ) | High | Completed | - | ws, licensing, mit, release |
| [macOS GUI: x11 mode via XQuartz — Linux-identical GUI apps in containers]( backlog/macos-gui-x11-mode-via-xquartz-linux-identical-gui-apps-in-containers.yaml ) | High | Completed | feat/macos-x11-gui | ws, gui, macos, x11, xquartz, release |
| [macOS: track upstream libkrun virtiofs FAT/exFAT limitation and add a share-management subcommand]( backlog/macos-track-upstream-libkrun-virtiofs-fat-exfat-limitation-and-add-a-share-management-subcommand.yaml ) | Low | Backlog | - | ws, darwin, shares, podman-machine |
| [Multi-arch + starter profiles: --platform emission, packages_file, minimal/dev/rust/python templates]( backlog/multi-arch-starter-profiles-platform-emission-packages-file-minimal-dev-rust-python-templates.yaml ) | High | Completed | - | ws, multiarch, templates, profiles, release |
| [Native Borg Execution and Subcommands in ws backup]( backlog/native-borg-execution-and-subcommands-in-ws-backup.yaml ) | High | In Progress | feat/homelab-e2e-verification | backup, borg, rclone, cli |
| [Non-Interactive Forgejo App Config Seeding and Atomic Dump Reliability]( backlog/non-interactive-forgejo-app-config-seeding-and-atomic-dump-reliability.yaml ) | High | In Progress | feat/homelab-e2e-verification | forgejo, server, templates, backup |
| [Plugin architecture: spod sole native runtime, declarative runtime/OS/service modules, capability negotiation, real macOS support]( backlog/plugin-architecture-spod-sole-native-runtime-declarative-runtime-os-service-modules-capability-negotiation-real-macos-support.yaml ) | High | Planning | - | runtime, containers, modules, os, darwin, config, refactor |
| [Relocate site template to .ws/site/index.html and add explicit creation manifest]( backlog/relocate-site-template-to-ws-site-index-html-and-add-explicit-creation-manifest.yaml ) | High | Completed | feat/homelab-e2e-verification | cli, init, site, transparency |
| [Remove gcc Requirement from spod Linux Runtime via Pure-Go Namespace Bootstrap]( backlog/remove-gcc-requirement-from-spod-linux-runtime-via-pure-go-namespace-bootstrap.yaml ) | Medium | Backlog | feature/daemonless-oci | container, runtime, oci, cgo, portability, cross-compilation, spod, architecture |
| [Remove redundant port column and clean service descriptions]( backlog/remove-redundant-port-column-and-clean-service-descriptions.yaml ) | High | Completed | feat/homelab-e2e-verification | cli, services, ux, tui |
| [Replace GPL-3.0 Lilipod with Standalone Apache-2.0 Daemonless OCI Engine using libcontainer and go-containerregistry]( backlog/replace-gpl-3-0-lilipod-with-standalone-apache-2-0-daemonless-oci-engine-using-libcontainer-and-go-containerregistry.yaml ) | High | In Progress | feature/spod-runtime | container, runtime, oci, libcontainer, go-containerregistry, licensing, apache-2.0, architecture, ws |
| [Resolve sudo broken by no-new-privileges default — updates silently fail]( backlog/resolve-sudo-broken-by-no-new-privileges-default-updates-silently-fail.yaml ) | Immediate | Completed | fix/sudo-no-new-privileges-defaults | ws,security,sudo,update,blocker,integration-campaign |
| [Service-module authoring docs + VM-engine module fixes]( backlog/service-module-authoring-docs-vm-engine-module-fixes.yaml ) | High | Completed | docs/service-modules | ws, modules, docs, proxy, task, vm-engines |
| [UX polish: lipgloss ui layer, runtime guidance, consent gates, Lua cancellation, comment pass]( backlog/ux-polish-lipgloss-ui-layer-runtime-guidance-consent-gates-lua-cancellation-comment-pass.yaml ) | High | Completed | - | ws, ux, tui, lua, polish, release |
| [W1 loader foundation: runtimemod/osdef definition schemas, TOML parsing, discovery precedence, ws runtime list/info/export/eject]( backlog/w1-loader-foundation-runtimemod-osdef-definition-schemas-toml-parsing-discovery-precedence-ws-runtime-list-info-export-eject.yaml ) | High | Completed | - | runtime, modules, os, loader, config |
| [W2 runtime modules: extract podman/docker/nerdctl/apple-container templates, golden-argv parity, capability negotiation replaces dialect branches, honor configured runtime everywhere]( backlog/w2-runtime-modules-extract-podman-docker-nerdctl-apple-container-templates-golden-argv-parity-capability-negotiation-replaces-dialect-branches-honor-configured-runtime-everywhere.yaml ) | High | Completed | - | runtime, containers, refactor, tests |
| [W3 macOS functional support: podman machine and Apple container end-to-end, darwin guards, connection env awareness, bind preflight, UID semantics, darwin CI]( backlog/w3-macos-functional-support-podman-machine-and-apple-container-end-to-end-darwin-guards-connection-env-awareness-bind-preflight-uid-semantics-darwin-ci.yaml ) | High | Planning | - | macos, darwin, runtime, ci |
| [W4 OS modules: os.toml definitions for arch ubuntu fedora alpine freebsd, delete the Go registry and UpgradeCommand switch, custom OS discovery]( backlog/w4-os-modules-os-toml-definitions-for-arch-ubuntu-fedora-alpine-freebsd-delete-the-go-registry-and-upgradecommand-switch-custom-os-discovery.yaml ) | High | Planning | - | os, modules, templates |
| [W5 service module genericisation: generic remotes model, remote_env interpolation, per-package-manager package lists, helper image default]( backlog/w5-service-module-genericisation-generic-remotes-model-remote-env-interpolation-per-package-manager-package-lists-helper-image-default.yaml ) | Medium | Planning | - | modules, remotes, config |
| [W6 naming sweep and compatibility aliases: dialect to module-id vocabulary, deprecation warnings, ws config migrate]( backlog/w6-naming-sweep-and-compatibility-aliases-dialect-to-module-id-vocabulary-deprecation-warnings-ws-config-migrate.yaml ) | Medium | Planning | - | config, rename, compat |
| [W7 defaults matrix, preflight command, docs and release notes: platform defaults, README platform claims, macOS setup guides, darwin CI, release notes]( backlog/w7-defaults-matrix-preflight-command-docs-and-release-notes-platform-defaults-readme-platform-claims-macos-setup-guides-darwin-ci-release-notes.yaml ) | Medium | Planning | - | defaults, docs, ci, ux |

---

## Reference Docs (not issues — architecture/documentation)

| Doc | Location |
|-----|----------|

