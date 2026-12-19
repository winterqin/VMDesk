# Changelog

All notable changes to **VMDesk** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Pre-boot egress identity matching**: before each boot, `direct` / `relay` VMs probe the real egress IP through their own virtual gateway and auto-match `timezone`, `locale`, and `region_tag` (persisted to `vm.json`), then idempotently sync them into the Guest (`timedatectl`, `/etc/default/locale`, `/etc/profile.d/99-vmdesk-locale.sh`, `~/.vnc/xstartup`) once SSH is ready — restarting the desktop session only when something actually changed. `POST /api/vms/{name}/start` and `vmdesk vm start` now report `exit_sync` / `exit_sync_warning`.
- Reusable **Proxy Profiles** (`vmdesk proxy profile add|list|remove|test`, `/api/proxy/profiles`, and Desktop Proxy Pool UI) with real end-to-end sing-box latency & egress verification.
- Per-VM **Display & Performance Controls** (`DisplayConfig`, live `xrandr` fixed/auto resolution switching, VNC quality/scale controls, and one-click XFCE/Firefox performance optimization).
- Unit tests covering `config`, `api` daemon handlers, `netgw` isolation & concurrency, and `proxy` outbound generation.
- Repository engineering guardrails: `.githooks/pre-commit`, `scripts/install-hooks.ps1`, `scripts/wt.ps1`, `scripts/check-docs-guard.ps1`, and `scripts/verify-e2e.ps1`.
- Architecture Decision Records (`docs/DECISIONS.md`) and Troubleshooting Playbook (`docs/TROUBLESHOOTING.md`).
- CI upgrades: docs/link/redline guard, Electron main/preload syntax verification, and race-detector-enabled Go test execution when `gcc` is available.

### Changed
- **Runtime configuration lock (breaking)**: changing proxy profile / exit IP / Kill Switch, timezone, locale, `region_tag`, CPU, or memory now returns HTTP `409 Conflict` while a VM is running or starting, and `vmdesk proxy set` refuses with a clear message — live proxy hot-switching is no longer exposed (display settings stay live-editable). Bind the route while the VM is stopped; the next boot aligns timezone/locale/region automatically.
- Split GitHub Releases into rolling `nightly` prereleases on `master` pushes and versioned official releases triggered by `v*.*.*` tags or manual dispatch.
- Refreshed `docs/DESIGN.md` and `desktop/package.json` metadata to accurately reflect SFTP sharing and core isolation positioning.

## [0.1.0] - 2026-12-18

### Added
- **Stage 1**: Portable QEMU x86_64 + WHPX/TCG adaptive virtualization engine, SHA256-verified Ubuntu 24.04 base image download, pure-Go ISO9660 `cloud-init` seed generator, consistent hardware identity profiles, and single-binary `--json` Go CLI (`vmdesk.exe`).
- **Stage 2**: Electron + React multi-tab desktop workspace client with embedded adaptive noVNC, one-click XFCE4 + TigerVNC desktop provisioning, per-VM sandboxed SFTP host folder mounts, token-isolated 3-tier clipboard sync, and `qcow2` `commit-template` workflow.
- **Stage 3**: Driverless per-VM `gVisor netstack` L2 virtual gateway + dedicated `sing-box` single/dual-hop proxy engine (`direct` / `relay -> exit`), atomic live hot-switch with forced old-connection purge, Fail-Closed Kill Switch, remote proxy TCP DNS, L2 IPv6 drop, and host LAN blocking.
- Automated Windows x64 release packaging (`Setup`, `Portable`, `Green ZIP`, standalone CLI, and `SHA256SUMS.txt`).
