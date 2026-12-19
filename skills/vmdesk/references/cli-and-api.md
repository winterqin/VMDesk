# VMDesk CLI & Daemon API Reference

Complete reference for `vmdesk.exe` CLI subcommands and the local `vmdesk daemon` HTTP/WebSocket API (default `http://127.0.0.1:17890`).

---

## Global CLI Flags

Allowed anywhere before `--`:

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--json` | `false` | Emit structured JSON (`{"ok": true, ...}` or `{"ok": false, "error": "..."}`) |
| `--home <path>` | Auto-detected | Override VMDesk data directory (`images/`, `instances/`, `shared/`, `config.json`) |

---

## CLI Command Reference

### Environment & Images

```powershell
vmdesk doctor --json
vmdesk image list --json
vmdesk image pull [--force] <ubuntu-24.04|ubuntu-22.04> --json
```

### VM Lifecycle

```powershell
# Create a VM backed by a read-only base image
vmdesk vm create <name> `
  [--image ubuntu-24.04] `
  [--cpus 4] [--memory 4096] [--disk 30] `
  [--tz UTC] [--locale en_US.UTF-8] [--region US] `
  [--user alex] [--password <pwd>] [--hostname desktop-xxxxxx] `
  [--accel auto|whpx|tcg] `
  [--mask-hw=true] [--block-ipv6=true] --json

# List / inspect / control
vmdesk vm list --json
vmdesk vm status <name> --json
vmdesk vm start <name> [--accel auto|whpx|tcg] [--wait-ssh] [--timeout 180] --json
vmdesk vm stop <name> [--force] --json
vmdesk vm delete <name> [--force] --json

# Run commands over built-in Go SSH client (place --json before --)
vmdesk --json vm exec <name> [--timeout 120] -- <command...>

# Inspect serial console or QEMU stderr logs
vmdesk vm logs <name> [--type serial|qemu] [--tail 80] --json

# Install XFCE4 + TigerVNC + CJK fonts + SSHFS + Guest Agent inside guest
vmdesk vm provision-desktop <name> --json

# Clone an existing VM with fresh hardware identity & optional timezone/region override
vmdesk vm clone <src> <dst> [--tz America/Los_Angeles] [--region US] --json

# Flatten a stopped VM's qcow2 disk into a new reusable base template
vmdesk vm commit-template <name> --as <template-name> --json
```

### Mounts & Clipboard

```powershell
vmdesk mount list <vm> --json
vmdesk mount add <vm> <host-path> <guest-path> [--ro] --json
vmdesk mount remove <vm> <mount-id> --json

vmdesk clipboard set <vm> --mode off|host-to-guest|bidirectional --json
```

### Proxy Nodes, Profiles & Per-VM Routing

```powershell
# Manage reusable global proxy node pool
vmdesk proxy node list --json
vmdesk proxy node add <node-name> `
  --type socks5|http|shadowsocks|vless|vmess|trojan|hysteria2 `
  [--role relay|exit|any] `
  --server <host> --port <port> `
  [--user <user>] [--pass <pass>] [--uuid <uuid>] [--method <cipher>] `
  [--tls] [--sni <sni>] [--region <tag>] --json
vmdesk proxy node remove <node-name> --json

# Batch-import a subscription URL, a local file, or stdin ('-'). Body auto-detected as Base64 share-link list / Clash YAML / sing-box JSON.
# Share links: vless:// vmess:// ss:// trojan:// hysteria2:// socks5:// http(s):// — Reality/uTLS/WS/gRPC/flow/obfs mapped into node `extra`.
# --tag <tag>    prefix node names with "<tag>-" so one subscription stays grouped
# --prune        (needs --tag) drop "<tag>-" nodes missing from this fetch; nodes referenced by profiles or VMs are kept (prune_kept)
# --profiles     create a direct-mode profile per imported node
# --role/--region/--note  override role (exit|relay|any) / region tag / note; region is otherwise guessed from flag emoji + names
# --user-agent   default clash.meta/1.19.0 (airports pick format by UA); --dry-run previews without saving
# Never echo the subscription URL (it carries an access token) in logs, notes, or replies.
vmdesk proxy import --url <SUBSCRIPTION_URL> [--tag <tag>] [--prune] [--profiles] [--role exit|relay|any] [--region <tag>] [--note <text>] [--user-agent <ua>] [--dry-run] --json
vmdesk proxy import --file <path|-> [--tag <tag>] ... --json

# Compose and end-to-end test reusable proxy profiles (direct or relay -> exit)
vmdesk proxy profile list --json
vmdesk proxy profile add <profile-name> --exit <exit-node> [--relay <relay-node>] [--region <tag>] [--note <text>] --json
vmdesk proxy profile test <profile-name> --json
vmdesk proxy profile remove <profile-name> --json

# Bind per-VM proxy routing while stopped (by profile or explicit nodes); running/starting VMs return 409
vmdesk proxy set <vm> [--profile <profile-name>] [--mode system|direct|relay] [--exit <node>] [--relay <node>] [--kill-switch=true] --json
vmdesk proxy status <vm> --json
vmdesk proxy test <vm> --json
```

### Daemon

```powershell
vmdesk daemon [--addr 127.0.0.1:17890] [--home <path>]
```

---

## Daemon HTTP & WebSocket API

Base URL: `http://127.0.0.1:17890` (CORS enabled). All JSON responses include `"ok": true|false`.

### System & Images

| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `GET` | `/api/health` | Check daemon health, home directory, and server time |
| `GET` | `/api/doctor` | Host capability report (QEMU, WHPX, sing-box, images) |
| `GET` | `/api/images` | List local `.img` / `.qcow2` base templates |
| `POST` | `/api/images/pull` | Download & SHA256-verify base image (`{"alias":"ubuntu-24.04","force":false}`) |
| `GET` | `/api/jobs/{id}` | Poll async background job status (e.g. `provision-desktop`) |

### Virtual Machines

| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `GET` | `/api/vms` | List all VMs with config, runtime, and actual qcow2 disk size |
| `POST` | `/api/vms` | Create VM (`name`, `base_image`, `cpus`, `memory_mb`, `disk_size_gb`, `timezone`, `locale`, `region_tag`, `username`, `password`, `hostname`, `mask_hw`, `block_ipv6`) |
| `GET` | `/api/vms/{name}` | VM status + live `gateway` stats (`active_conns`, `total_tcp_proxied`, `total_dns_proxied`) |
| `DELETE` | `/api/vms/{name}?force=false` | Delete VM and stop associated host services |
| `POST` | `/api/vms/{name}/start` | Start VM with per-VM `gVisor` gateway (`{"accel":"","wait_ssh":false}`); for `direct`/`relay` modes probes the egress pre-boot, auto-matches `timezone`/`locale`/`region_tag`, and returns `exit_sync` (`matched`, `changed`, `persisted`, `ip`, `country`, `city`, `org`, `timezone`, `locale`, `region`) plus `exit_sync_warning` |
| `POST` | `/api/vms/{name}/stop` | Stop VM and tear down gateway/SFTP (`{"force":false}`) |
| `POST` | `/api/vms/{name}/exec` | Execute SSH command (`{"command":"...","timeout":180}`) |
| `GET` | `/api/vms/{name}/logs?type=serial\|qemu` | Fetch last 150 lines of serial or QEMU logs |
| `POST` | `/api/vms/{name}/provision-desktop` | Async (`202`) desktop installation; returns `job.id` |
| `POST` | `/api/vms/{name}/commit-template` | Commit stopped VM disk to new template (`{"as":"my-template"}`) |
| `POST` | `/api/vms/{name}/clone` | Clone VM (`{"dst_name":"...","timezone":"...","region_tag":"..."}`) |
| `GET` | `/api/vms/{name}/vnc-ready` | Probe guest TigerVNC (`5901`) readiness (`{"desktop_ready": true}`) |

### Mounts, Clipboard & Proxy

| Method | Endpoint | Purpose |
| :--- | :--- | :--- |
| `GET` / `POST` | `/api/vms/{name}/mounts` | List or add host directory mounts (`host_path`, `guest_path`, `read_only`) |
| `DELETE` | `/api/vms/{name}/mounts/{id}` | Remove a mount |
| `POST` | `/api/vms/{name}/mounts/sync` | Push updated SFTP mounts to a running VM |
| `GET` / `POST` | `/api/vms/{name}/clipboard` | Read or write host clipboard buffer for this VM |
| `PUT` | `/api/vms/{name}/clipboard/mode` | Switch mode (`off`, `host-to-guest`, `bidirectional`) |
| `GET` / `POST` | `/api/proxy/nodes` | List or save proxy node definitions |
| `DELETE` | `/api/proxy/nodes/{name}` | Delete proxy node |
| `POST` | `/api/proxy/nodes/parse` | Parse one share link (`{"link": "..."}`) into a node draft without saving |
| `POST` | `/api/proxy/subscription` | Batch import: `{"url" \| "content", "tag", "prune", "profiles", "role", "region", "note", "user_agent"}` → `summary {added, updated, pruned, prune_kept, profiles_created, skipped, info_entries, nodes}`; upstream failures return `502` |
| `POST` | `/api/proxy/nodes/{name}/ping` | Measure TCP reachability and latency (`latency_ms`) to node |
| `GET` / `POST` | `/api/proxy/profiles` | List or save reusable direct/dual-hop proxy profiles |
| `DELETE` | `/api/proxy/profiles/{name}` | Delete proxy profile |
| `POST` | `/api/proxy/profiles/{name}/test` | End-to-end sing-box chain test returning latency, egress IP, country, org, and timezone |
| `GET` / `PUT` | `/api/vms/{name}/proxy` | Inspect or set VM proxy config (by `profile_name` or inline nodes); `PUT`/`POST` on a running or starting VM returns `409 Conflict` |
| `POST` | `/api/vms/{name}/proxy/test` | Query external IP info from inside the VM |
| `PUT` | `/api/vms/{name}/config` | Update VM config including dynamic guest resolution (`xrandr`); while running/starting, changes to `timezone`/`locale`/`region_tag`/`cpus`/`memory_mb` return `409 Conflict` (display settings stay live) |
| `POST` | `/api/vms/{name}/optimize-desktop` | Apply desktop guest performance optimizations |

### WebSocket Display Stream

- `WS /ws/vms/{name}/vnc?target=auto|desktop|console` — Transparent RFB/VNC <-> WebSocket bridge consumed by `@novnc/novnc`.

---

## Hardware Masking & Network Isolation Defaults

When `--mask-hw=true` (default):
- **NIC**: Intel `e1000e` with randomized real vendor OUI MAC (ASUS / Gigabyte / ASRock / Lenovo, never `52:54:00`).
- **SMBIOS**: Type 0/1/2 spoofed with consistent consumer desktop vendor profile (ASUS PRIME B760M-A, Lenovo ThinkCentre M70q Gen 4, Dell OptiPlex 7010, MSI PRO B760M-A), randomized UUID v4 and serials.
- **Storage**: Q35 ICH9 AHCI with `Samsung SSD 870 EVO 1TB` model and randomized serial.
- **Hostname / User**: Randomized `desktop-xxxxxx`, default user `alex` (no virtualization brand strings).
- **Virtual Gateway**: Isolated subnet `10.88.0.0/24` (gateway `10.88.0.1`, guest `10.88.0.2`), L2 IPv6 drop when `block_ipv6=true`, remote DNS over proxy TCP (`1.1.1.1:53` / `8.8.8.8:53`), host LAN blocked.
