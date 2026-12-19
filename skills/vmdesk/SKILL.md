---
name: vmdesk
description: >-
  Manage isolated Windows QEMU+WHPX Linux desktop workspaces, custom qcow2 base
  templates, per-VM gVisor+sing-box dual-layer proxies (direct exit, relay->exit,
  and reusable proxy profiles with egress-matched timezone/locale on boot, runtime config lock, and Kill Switch), host folder SFTP
  mounts, and per-VM clipboard isolation via the `vmdesk` CLI (`--json`) or local
  Daemon API. Use whenever the user asks to create, start, stop, clone, inspect,
  run commands in, provision desktop for, commit templates from, mount folders to,
  or configure isolated proxy routing for VMDesk virtual machines.
---

# VMDesk Operational Skill

Use `vmdesk.exe` with `--json` (supported globally in any position before a `--` command separator) for all VMDesk automation. Never hand-edit `instances/<name>/run.json`, never kill QEMU processes directly unless `vmdesk vm stop <name> --force` fails, and never print or commit proxy credentials from `config.json`.

## Binary & Home Resolution

Locate `vmdesk.exe` in order:
1. `VMDESK_BIN` env var or `vmdesk` in `PATH`
2. Repo / portable path: `<repo>\bin\vmdesk.exe` (e.g. `E:\VMDesk\bin\vmdesk.exe`)
3. Packaged app runtime: `<install-dir>\resources\runtime\bin\vmdesk.exe`

Data directory defaults automatically via `VMDESK_HOME`, executable parent (if `images/` or `instances/` exists), or `%LOCALAPPDATA%\VMDesk`. Override explicitly with `--home <path>`.

> **Daemon preference**: When `vmdesk daemon` (`127.0.0.1:17890`) is running, `vm start`, `vm stop`, `proxy set`, and `proxy status` automatically route through the daemon so each VM keeps its persistent per-VM `gVisor netstack` virtual gateway, `sing-box` proxy runner, SFTP file share server, and clipboard broker alive across CLI invocations. Start the daemon before launching VMs that require desktop UI, file mounts, clipboard sync, or isolated proxy routing.

## Standard Workflows

### 1. Preflight & Environment Check

Always inspect host readiness before creating or starting VMs:

```powershell
vmdesk doctor --json
vmdesk image list --json
vmdesk vm list --json
```

Check `doctor.whpx_available` and `doctor.recommended_accel`:
- `whpx`: Intel VT-x / AMD-V + Windows Hypervisor Platform active (~8-12s cold boot).
- `tcg`: Automatic software fallback (`tcg,thread=multi`, ~40s cold boot). Inform the user that enabling VT-x / AMD-V in BIOS unlocks WHPX with zero config changes.

If no base image exists, pull an official Ubuntu Cloud Image (auto-verifies SHA256):

```powershell
vmdesk image pull ubuntu-24.04 --json
```

### 2. Provision an Isolated Desktop Workspace

```powershell
# 1. Create VM (qcow2 backing file, consistent hardware identity, IPv6 disabled by default)
vmdesk vm create sandbox-a `
  --image ubuntu-24.04-desktop `
  --cpus 4 --memory 4096 --disk 30 `
  --tz UTC --locale en_US.UTF-8 --region A --json

# 2. Boot and block until built-in Go SSH is ready
vmdesk vm start sandbox-a --wait-ssh --json

# 3. Verify guest OS, hardware profile, and timezone
vmdesk --json vm exec sandbox-a -- "uname -a && timedatectl show -p Timezone --value"
```

If creating from a minimal cloud image (`ubuntu-24.04`) and a GUI desktop is needed:

```powershell
vmdesk vm provision-desktop sandbox-a --json
```

To freeze a customized VM (browser, IDE, AI Desktop, dev tools preinstalled) as a reusable master template:

```powershell
vmdesk vm stop sandbox-a --json
vmdesk vm commit-template sandbox-a --as ubuntu-24.04-toolchain --json
```

### 3. Per-VM Dual-Hop Proxy, Reusable Profiles & Leak-Free Verification

Each VM owns an isolated L2 `gVisor netstack` gateway (`10.88.0.1` <-> guest `10.88.0.2`) paired with its own `sing-box` instance. Supported protocols: `socks5`, `http`, `shadowsocks`, `vless`, `vmess`, `trojan`, `hysteria2`.

```powershell
# Add relay and exit nodes (store secrets locally; never echo credentials in summaries)
vmdesk proxy node add relay-gw --role relay --type socks5 --server <RELAY_HOST> --port <PORT> --user <USER> --pass <PASS> --json
vmdesk proxy node add exit-a   --role exit  --type socks5 --server <EXIT_HOST>  --port <PORT> --user <USER> --pass <PASS> --json

# Or import an airport subscription / pasted share links in one shot (Base64 list, Clash YAML, sing-box JSON auto-detected).
# The subscription URL is a credential: pass it only on the command line, never print or persist it in notes/docs.
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --dry-run --json   # preview names/types/regions first
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --profiles --json   # persist + one direct profile per node
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --prune --json      # later refresh; referenced nodes are kept

# Compose & end-to-end test a reusable proxy profile (measures real latency, IP, country, TZ via sing-box)
vmdesk proxy profile add route-a --relay relay-gw --exit exit-a --json
vmdesk proxy profile test route-a --json

# Bind a VM's route via profile (or inline --mode direct|relay --exit/--relay) while it is STOPPED.
# Running or starting VMs are locked: proxy/identity/hardware edits return HTTP 409 — stop the VM first.
# On each boot of a direct/relay VM, the daemon probes the real egress and auto-matches timezone/locale/region_tag.
vmdesk proxy set sandbox-a --profile route-a --kill-switch=true --json
vmdesk vm start sandbox-a --wait-ssh --json   # response carries exit_sync {matched, changed, persisted, ip, country, timezone, locale, region}
```

**Mandatory verification after any proxy change**:

```powershell
vmdesk proxy status sandbox-a --json
vmdesk proxy test sandbox-a --json
```

Confirm:
1. `gateway.active` is `true`, `gateway.kill_switch` is `true`; the `vm start` response (or `exit_sync_warning`) shows whether the pre-boot egress match succeeded and was persisted.
2. `proxy test` returns the expected exit IP/metadata (never the host machine's IP).
3. If `proxy test` fails while Kill Switch is enabled, traffic was safely dropped instead of leaking to the host—inspect `instances/<name>/singbox.log` and re-run `vmdesk proxy profile test <profile> --json`.

**Runtime lock**: while a VM is running or starting, changing the proxy profile / exit IP / Kill Switch, timezone, locale, `region_tag`, CPU, or memory is rejected (`409 Conflict`). Only display settings stay live-editable. Never retry with a force flag—stop the VM, change the config, then start it again to re-run egress matching and Guest sync.

**Auto-alignment requires the daemon**: pre-boot egress matching and Guest sync run inside `vmdesk daemon`. `vmdesk vm start` uses the daemon automatically when `/api/health` responds; if it falls back to the offline direct-start path, `exit_sync` is absent and identity stays as stored. Check `GET /api/health` (or start `vmdesk daemon`) before relying on auto-alignment.

### 4. Host Folder Mounts & Clipboard Policy

Each VM defaults to its own isolated directory (`shared/<vm>` -> `/mnt/host`) and independent clipboard channel (never shared across VMs):

```powershell
# Mount an extra host folder (append --ro for read-only)
vmdesk mount add sandbox-a E:\Project /mnt/host/project --ro --json
vmdesk mount list sandbox-a --json

# Control clipboard isolation: off | host-to-guest | bidirectional
vmdesk clipboard set sandbox-a --mode host-to-guest --json
```

When the VM is already running under `vmdesk daemon`, call `POST http://127.0.0.1:17890/api/vms/<name>/mounts/sync` after CLI mount edits to sync immediately into the guest.

### 5. Diagnostics & Log Inspection

When a VM fails to start, SSH times out, or desktop VNC is unreachable:

```powershell
vmdesk vm status <name> --json
vmdesk vm logs <name> --type qemu --tail 80 --json
vmdesk vm logs <name> --type serial --tail 120 --json
```

- Check `instances/<name>/singbox.log` for proxy dial/TLS errors.
- If `daemon` is not running and the user needs desktop UI / proxy isolation, launch `vmdesk daemon --addr 127.0.0.1:17890` in the background and verify `GET http://127.0.0.1:17890/api/health`.

## Safety Rules

- Always append `--json` and inspect `"ok": true` + exit code `0`.
- Stop a VM cleanly (`vmdesk vm stop <name>`) before `commit-template` or `delete` (use `--force` only with user approval).
- Never expose `config.json` proxy passwords, UUIDs, or `runtime/ssh/id_ed25519` private keys in logs, chat replies, or commits.
- When running multiple isolated VMs concurrently, verify each VM's `--tz`, proxy routing (`vmdesk proxy status <vm>`), and mount paths independently to prevent cross-workspace contamination.

## Detailed Reference

For the complete CLI flag matrix, Daemon HTTP/WebSocket API endpoints, and hardware/network defaults, read [references/cli-and-api.md](./references/cli-and-api.md).
