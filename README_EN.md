<div align="center">
  <img src="desktop/build/icon.png" alt="VMDesk Logo" width="84" height="84" />
  <h1>VMDesk</h1>
  <p><strong>Hardware-Isolated Local Linux Desktop Workspaces on Windows · Per-VM Userspace L2 Gateway & Dual-Hop Proxy · Golden Image Factory · AI-First CLI & Skill</strong></p>

  <p>
    <a href="https://winterqin.github.io/VMDesk/"><img src="https://img.shields.io/badge/Live_Demo-Project_Showcase-be7e22?style=flat-square" alt="Live Showcase" /></a>
    <a href="https://github.com/winterqin/VMDesk/releases"><img src="https://img.shields.io/github/v/release/winterqin/VMDesk?style=flat-square&color=3c7b55&label=Release" alt="Release" /></a>
    <img src="https://img.shields.io/badge/Platform-Windows_x64-3f6b8a?style=flat-square" alt="Windows x64" />
    <img src="https://img.shields.io/badge/Stack-Go_%2B_QEMU_%2B_gVisor_%2B_sing--box-33302b?style=flat-square" alt="Tech Stack" />
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-be7e22?style=flat-square" alt="MIT License" /></a>
  </p>

  <p>
    <a href="README.md">简体中文</a> · <strong>English</strong> ·
    <a href="https://winterqin.github.io/VMDesk/">Live Showcase</a> ·
    <a href="https://github.com/winterqin/VMDesk/releases">Releases</a> ·
    <a href="skills/vmdesk/SKILL.md">AI Agent Skill</a> ·
    <a href="docs/DESIGN.md">Architecture</a>
  </p>
</div>

---

> **Why VMDesk?**
> Shared-kernel subsystems and containers share the host network stack and kernel surface. Browser-only sandboxes cannot run native desktop apps or AI Desktop clients. Traditional hypervisors are bloated and lack native per-VM transparent proxy routing, egress-consistent identity, or AI-friendly automation.
> **VMDesk** combines **QEMU + WHPX**, a driverless per-VM **gVisor userspace L2 gateway + sing-box dual-hop proxy engine**, **copy-on-write `qcow2` golden templates**, **realistic hardware identity profiles**, and a **single-binary `--json` Go CLI**—letting you run multiple fully isolated Linux desktops with independent network exits side-by-side on Windows.

<div align="center">
  <img src="docs/ui-preview-v2.png" alt="VMDesk Multi-Tab Isolated Desktop Workspace" width="96%" />
  <br />
  <sub>Multi-Tab Isolated Desktop Workspace · Adaptive Embedded noVNC · Integrated Terminal & Serial Logs</sub>
</div>

---

## Core Engineering Highlights

- **True Hardware-Isolated Desktop VMs (`QEMU + WHPX`)**: Dedicated Linux kernels with automatic WHPX hardware acceleration detection (gracefully falling back to multi-threaded TCG if BIOS VT-x/AMD-V is off). Install any browser, IDE, AI Desktop app, or toolchain freely.
- **Driverless Per-VM L2 Gateway & Dual-Hop Proxy**: Zero host virtual NIC drivers or admin routing-table hacks. Every VM attaches via QEMU `-netdev socket` to its own userspace **gVisor netstack** L2 stack and dedicated **sing-box** engine supporting **Direct Exit**, **Relay → Exit (`detour`)**, and reusable **Proxy Profiles** with real end-to-end latency & egress verification (`SOCKS5`, `HTTP(S)`, `Shadowsocks`, `VLESS`, `VMess`, `Trojan`, `Hysteria2`). Nodes come from single share links (`vless://`, `vmess://`, `ss://`, `trojan://`, `hysteria2://`, …) or one-shot **subscription import** (Base64 link lists, Clash YAML, sing-box JSON; filters quota/expire pseudo-nodes, infers `region` from flag emoji and names).
- **Runtime Config Lock, Pre-Boot Egress Matching & Zero-Leak Guard**: Proxy route / exit IP, Kill Switch, timezone, locale, region tag, CPU and memory are **locked while a VM is running or starting** (`409 Conflict`), preventing mid-session IP drift. Before every boot the VM's own gateway probes the real egress IP and **auto-matches timezone / locale / region tag** to the exit's location, persisting them and idempotently syncing the Guest once SSH is up. Fail-closed **Kill Switch**, forced **remote proxy TCP DNS**, **L2 IPv6 drop**, and **host LAN blocking** are built into the gateway layer.
- **Golden Image Factory (`qcow2` Copy-on-Write)**: Pure-Go ISO9660 `cloud-init` seed generation and SHA256-verified Ubuntu Cloud Image downloads. Spawn fresh isolated instances in seconds from read-only base images, provision XFCE4 desktops in one command, and freeze customized environments back into reusable templates via `commit-template`.
- **Consistent Hardware Identity**: Each instance persists its own realistic hardware profile—Intel `e1000e` NIC with real vendor OUI MAC, consumer motherboard/BIOS/UUID SMBIOS data, standard AHCI SSD model, randomized `desktop-xxxxxx` hostname, and per-VM timezone & locale.
- **Controlled Data Boundaries & AI-First Control Plane**: Single Go binary (`vmdesk.exe`) serving CLI (`--json` everywhere + built-in popup-free Go SSH), HTTP/WebSocket daemon, per-VM sandboxed SFTP host folder mounts, 3-tier token-isolated clipboard (`off` / `host-to-guest` / `bidirectional`), and an official [`skills/vmdesk/SKILL.md`](skills/vmdesk/SKILL.md).

---

## Use Cases

- **Local AI Agent Desktop Sandboxes**: Give autonomous coding or computer-use agents full Linux desktops with real VM boundaries—install packages, browse, and run untrusted scripts safely, then wipe or re-clone from a clean template in seconds.
- **Multi-Network & Cross-Region Verification**: Run concurrent desktops bound to separate proxy profiles; each boot re-aligns timezone, locale, and region tag to the exit's location alongside remote DNS, so geo-sensitive or multi-tenant web and desktop apps see zero cross-contamination.
- **Reusable Golden Image Workflows**: Pre-bake browsers, dev toolchains, and desktop apps once into a read-only `qcow2` template and spin up clean clones instantly.
- **Zero-Pollution Security & QA Labs**: Inspect untrusted binaries or desktop clients inside isolated VMs with host-LAN blocking, read-only SFTP shares, and disabled/one-way clipboard controls.

---

## Architectural Comparison

| Capability | **VMDesk** | Shared-Kernel Subsystems / Containers | Headless CLI VM Launchers | Browser Sandboxes | Heavy Desktop Hypervisors |
| :--- | :---: | :---: | :---: | :---: | :---: |
| Isolated Linux kernel + arbitrary desktop apps | ✅ | ⚠️ Shared kernel | ⚠️ Headless by default | ❌ Browser only | ✅ |
| Driverless per-VM L2 gateway + dual-hop proxy | ✅ Built-in | ❌ Shared stack | ❌ Guest env vars only | ⚠️ App-level only | ❌ Manual router VM |
| Egress-matched identity (pre-boot tz/locale) + runtime lock + Kill Switch | ✅ Built-in | ❌ | ❌ | ⚠️ App-level only | ❌ |
| Automated hardware identity (MAC / SMBIOS / SSD) | ✅ Default on | ❌ | ❌ | ⚠️ JS layer only | ❌ Manual config |
| Portable bundle + instant `qcow2` template commit | ✅ | ⚠️ OS-coupled | ✅ | ✅ Profiles only | ⚠️ Heavy clones |
| Native AI-first `--json` CLI + REST + Agent Skill | ✅ Native | ⚠️ Ad-hoc scripts | ⚠️ Basic CLI | ❌ | ❌ |

---

## Quick Start

### 1. Prebuilt Windows Releases (Zero System Pollution)

Download from [GitHub Releases](https://github.com/winterqin/VMDesk/releases) (bundles portable QEMU x86_64, `sing-box`, and `vmdesk.exe`):

- `VMDesk-Setup-*-x64.exe` — Standard installer
- `VMDesk-Portable-*-x64.exe` — Single-file portable build (`VMDeskData` alongside binary)
- `VMDesk-Green-*-win-x64.zip` — Extract-and-run archive
- `vmdesk-cli-*-windows-amd64.exe` — Standalone Go CLI engine

### 2. CLI Workflow (`--json` Everywhere)

```powershell
# Check virtualization & pull SHA256-verified Ubuntu 24.04 base image
vmdesk doctor --json
vmdesk image pull ubuntu-24.04 --json

# Create two isolated workspaces from the base image (or use --image ubuntu-24.04-desktop after commit-template)
vmdesk vm create sandbox-a --image ubuntu-24.04 --cpus 4 --memory 4096 --tz UTC --region A --json
vmdesk vm create sandbox-b --image ubuntu-24.04 --cpus 4 --memory 4096 --tz America/New_York --region B --json

# Start and execute commands over built-in Go SSH
vmdesk vm start sandbox-a --wait-ssh --json
vmdesk --json vm exec sandbox-a -- "uname -a && hostnamectl --static"
vmdesk vm stop sandbox-a --json

# Define nodes + reusable dual-hop proxy profile and run end-to-end verification
vmdesk proxy node add relay-gw --role relay --type socks5 --server <RELAY_HOST> --port <PORT> --user <USER> --pass <PASS> --json
vmdesk proxy node add exit-a   --role exit  --type socks5 --server <EXIT_HOST>  --port <PORT> --user <USER> --pass <PASS> --json
# Or import a whole subscription (Base64 / Clash / sing-box). The URL carries an access token: keep it local, never commit or paste it into docs.
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --dry-run --json   # preview first
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --profiles --json   # persist (auto-create one direct profile per node)
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --prune --json      # refresh later: update in place, drop vanished nodes (referenced ones are kept)
vmdesk proxy profile add route-a --relay relay-gw --exit exit-a --json
vmdesk proxy profile test route-a --json

# Bind while stopped (locked at runtime); each boot probes the exit and aligns timezone/locale/region
vmdesk proxy set sandbox-a --profile route-a --kill-switch=true --json
vmdesk vm start sandbox-a --wait-ssh --json   # returns exit_sync: egress IP / country / timezone / locale / region
vmdesk proxy test sandbox-a --json

# Read-only host folder mount, one-way clipboard, and golden template commit
vmdesk mount add sandbox-a E:\Project /mnt/host/project --ro --json
vmdesk clipboard set sandbox-a --mode host-to-guest --json
vmdesk vm stop sandbox-a --json
vmdesk vm commit-template sandbox-a --as ubuntu-24.04-toolchain --json
```

### 3. AI Agent Skill Integration

VMDesk ships an official cross-agent skill at [`skills/vmdesk/SKILL.md`](skills/vmdesk/SKILL.md) with automatic workspace discovery via [`.agents/skills.json`](.agents/skills.json):

```powershell
npx skills add winterqin/VMDesk
```

---

## Build from Source

Requires Windows 10/11 x64, Go 1.26+, Node.js 22+, pnpm 10+.

```powershell
cd core
go vet ./... && go test ./...
go build -o ..\bin\vmdesk.exe .\cmd\vmdesk

..\bin\vmdesk.exe daemon --addr 127.0.0.1:17890

cd ..\desktop
pnpm install && pnpm dev
```

---

## Documentation, Roadmap & License

- Architecture & Module Index: [docs/DESIGN.md](docs/DESIGN.md) · Decisions (ADR): [docs/DECISIONS.md](docs/DECISIONS.md) · Troubleshooting: [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) · Changelog: [CHANGELOG.md](CHANGELOG.md)
- Upcoming Stage 4 milestones (Remote SSH Host Management, per-VM WebSocket audio streaming, QMP memory snapshots, and redacted diagnostic bundles) are tracked via [GitHub Issues](https://github.com/winterqin/VMDesk/issues).
- Licensed under [MIT](LICENSE). Star the repo if VMDesk is useful to your workflow!
