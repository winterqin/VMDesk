<div align="center">
  <img src="desktop/build/icon.png" alt="VMDesk Logo" width="84" height="84" />
  <h1>VMDesk</h1>
  <p><strong>Windows 本地硬件级隔离桌面工作区 · 每 VM 独立用户态 L2 网关与双跳代理 · 黄金母镜像工厂 · AI-First CLI & Skill</strong></p>

  <p>
    <a href="https://winterqin.github.io/VMDesk/"><img src="https://img.shields.io/badge/Live_Demo-项目展示页-be7e22?style=flat-square" alt="Live Showcase" /></a>
    <a href="https://github.com/winterqin/VMDesk/releases"><img src="https://img.shields.io/github/v/release/winterqin/VMDesk?style=flat-square&color=3c7b55&label=Release" alt="Release" /></a>
    <img src="https://img.shields.io/badge/Platform-Windows_x64-3f6b8a?style=flat-square" alt="Windows x64" />
    <img src="https://img.shields.io/badge/Stack-Go_%2B_QEMU_%2B_gVisor_%2B_sing--box-33302b?style=flat-square" alt="Tech Stack" />
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-be7e22?style=flat-square" alt="MIT License" /></a>
  </p>

  <p>
    <strong>简体中文</strong> · <a href="README_EN.md">English</a> ·
    <a href="https://winterqin.github.io/VMDesk/">在线展示页</a> ·
    <a href="https://github.com/winterqin/VMDesk/releases">下载发行版</a> ·
    <a href="skills/vmdesk/SKILL.md">AI Agent Skill</a> ·
    <a href="docs/DESIGN.md">架构设计</a>
  </p>
</div>

---

> **为什么需要 VMDesk？**
> 共享内核的容器或子系统容易造成宿主机与多实例间的网络栈与内核耦合；浏览器多开沙箱无法运行原生桌面软件与 AI Desktop 工具；传统重型虚拟机又缺少原生每实例透明代理、出口身份一致性与 AI 自动化控制面。
> **VMDesk** 将 **QEMU + WHPX**、免驱动的 **每 VM 独立 gVisor 用户态 L2 网关 + sing-box 双跳代理引擎**、**`qcow2` 母镜像秒级派生**、**硬件画像一致性** 与 **AI-First 单二进制 CLI** 融为一体——让你在一台 Windows 电脑上，像切换标签页一样并行操控多台完全隔离、各自独立网络出口的完整 Linux 桌面工作区。

<div align="center">
  <img src="docs/ui-preview-v2.png" alt="VMDesk 多标签隔离桌面工作区预览" width="96%" />
  <br />
  <sub>多标签并发桌面工作台 · 内嵌 noVNC 自适应 Ubuntu XFCE 桌面 · 底部集成终端与串口日志</sub>
</div>

<details>
<summary>📸 展开查看工作区总览与双层代理控制抽屉</summary>
<br />
<p align="center">
  <img src="docs/ui-preview-home.png" alt="VMDesk 多工作区主页" width="48%" />
  <img src="docs/ui-preview-desktop.png" alt="VMDesk 独立代理与控制抽屉" width="48%" />
</p>
</details>

---

## 核心能力与工程特点

| 核心特点 | 底层实现与工程价值 |
| :--- | :--- |
| **真 VM 硬件级隔离，不止无头终端** | 基于 **QEMU + WHPX** 硬件加速（自动探测 BIOS Intel VT-x / AMD-V，未开启时优雅降级 `tcg,thread=multi` 开箱运行），每台实例独占 Linux 内核与完整桌面环境，可自由安装**任意浏览器、IDE、AI Desktop 客户端与开发工具**。 |
| **免驱动每 VM 独立 L2 网关 + 双跳透明代理** | 无需管理员权限安装宿主机虚拟网卡或修改系统路由表：每台 VM 通过 `-netdev socket` 接入专属 **gVisor netstack** 用户态 L2 协议栈与独立 **sing-box** 引擎，支持**单跳直连 / 双跳链式（中转→出口）**及**可复用代理线路 Profile（支持端到端延迟与出口探测）**。 |
| **运行态锁定 + 开机前出口自动对齐 + 零泄漏防线** | 代理线路 / 出口 IP、Kill Switch、系统时区、Locale、地区标签与算力**仅关机前可修改**，运行或启动中一律以 `409 Conflict` 锁定，杜绝中途换 IP 触发风控；每次开机前经本 VM 虚拟网关真实探测代理出口，按出口时区与国家**自动匹配**时区 / 语言 / 地区标签并持久化，SSH 就绪后幂等同步进 Guest。默认开启 **Fail-Closed Kill Switch**（代理故障即丢包，绝不回落宿主机真实网络）、**远端代理 TCP DNS**、**L2 丢弃 IPv6** 及**宿主机私有网段隔离**。 |
| **黄金母镜像工厂（`qcow2` CoW）** | 纯 Go 内置 ISO9660 `cloud-init` 种子盘生成与官方 Ubuntu 镜像 SHA256 自动校验；基于只读母盘 + 差分盘秒级克隆新工作区，配好整套软件后一条 `commit-template` 即可固化为新的可复用母盘。 |
| **硬件画像与环境一致性** | 每实例持久化生成独立非虚拟化标识：Intel `e1000e` 千兆网卡 + 真实厂商 OUI MAC、消费级主板/BIOS/UUID SMBIOS 配置、标准 AHCI SSD 标识、随机主机名 `desktop-xxxxxx`，配合独立时区与 Locale。 |
| **受控数据边界 + AI-First 自动化底座** | 单一 Go 二进制 `vmdesk.exe` 统一提供 CLI（全局 `--json` + 内置无黑框 SSH）、REST/WebSocket Daemon、按 VM 独立沙箱 SFTP 共享目录与三档令牌隔离剪贴板（`off` / `host-to-guest` / `bidirectional`），并内置标准 [`skills/vmdesk/SKILL.md`](skills/vmdesk/SKILL.md)。 |

---

## 典型应用场景

- **AI Agent 本地隔离执行沙箱**：为自主编码或 Computer-Use Agent 提供带独立内核与桌面的隔离环境，可随意装包、操作浏览器、执行高风险脚本，任务结束一键销毁或从只读母盘瞬时重置，宿主机零风险。
- **多环境与跨区域网络验证**：并行运行多台独立工作区，每台绑定不同代理线路 Profile，开机前按出口自动把时区、Locale 与地区标签对齐到出口所在地，配合远端 DNS 真实复现跨网络/多环境下的桌面与 Web 应用行为。
- **团队可复用黄金镜像分发**：将浏览器、开发工具链与桌面客户端固化为本地 `qcow2` 母镜像，数秒拉起一致、干净、互不污染的新工作区。
- **安全研究与不可信软件隔离**：依托独立 VM 内核、L2 阻断宿主机内网访问、按需只读 SFTP 挂载与可关闭的剪贴板策略，在 Windows 本地建立严密隔离的测试实验室。

---

## 架构定位对比

| 能力维度 | **VMDesk** | 共享内核子系统 / 容器桌面 | 无头命令行 VM 工具 | 浏览器多开沙箱 | 传统重型桌面虚拟机 |
| :--- | :---: | :---: | :---: | :---: | :---: |
| 独立 Linux 内核 + 任意原生桌面软件 | ✅ | ⚠️ 共享宿主机内核 | ⚠️ 默认无桌面 GUI | ❌ 仅限浏览器 | ✅ |
| 免驱动每 VM 独立 L2 透明代理与双跳链路 | ✅ 原生内置 | ❌ 共享网络栈 | ❌ 需手动配环境变量 | ⚠️ 仅应用层代理 | ❌ 需手工搭网关机 |
| 出口联动身份（开机前自动匹配时区/语言）+ 运行态锁配置 + Kill Switch | ✅ 原生内置 | ❌ | ❌ | ⚠️ 仅应用层 | ❌ |
| 自动硬件画像一致性（MAC / SMBIOS / SSD） | ✅ 默认生成 | ❌ | ❌ | ⚠️ 仅 JS 层模拟 | ❌ 需手工修改配置 |
| 便携零污染打包 + `qcow2` 秒级模板固化 | ✅ | ⚠️ 依赖系统组件 | ✅ | ✅ 仅配置文件 | ⚠️ 体积庞大 |
| 原生 AI-First（`--json` CLI + REST + Skill） | ✅ 原生设计 | ⚠️ 零散脚本 | ⚠️ 仅基础命令 | ❌ | ❌ |

---

## 系统架构

```mermaid
flowchart TB
    UI["VMDesk Desktop Client (Electron + React + noVNC)\n多标签工作区 · 动态缩放桌面 · 线路池与测速 · 共享目录 · 剪贴板策略"]
    AI["AI Agent / Automation (vmdesk.exe --json)\n标准 Agent Skill · 稳定 JSON 输出 · 纯 Go SSH 执行"]

    DAEMON["vmdesk.exe Go Core Daemon (127.0.0.1:17890)\nQEMU/QMP 生命周期 · qcow2 CoW 模板 · Websockify · 沙箱 SFTP · 令牌剪贴板"]

    GW1["gVisor netstack #1 (10.88.0.1)\nARP/DHCP · 远端 TCP DNS · L2 禁 IPv6 · 屏蔽宿主机内网"]
    GW2["gVisor netstack #2 (10.88.0.1)\nARP/DHCP · 远端 TCP DNS · L2 禁 IPv6 · 屏蔽宿主机内网"]

    SB1["sing-box #1\nProfile A: 单跳直连出口 (exit-a)"]
    SB2["sing-box #2\nProfile B: 双跳链式 (relay-gw -> exit-b)"]

    VM1["Workspace A (Ubuntu 24.04)\n独立内核 · e1000e + SMBIOS · 完整桌面 · 独立共享盘"]
    VM2["Workspace B (Ubuntu 24.04)\n独立内核 · e1000e + SMBIOS · AI Sandbox · 独立共享盘"]

    UI -->|"HTTP REST + WebSocket"| DAEMON
    AI -->|"CLI --json / REST"| DAEMON
    DAEMON --> GW1
    DAEMON --> GW2
    GW1 <-->|"-netdev socket"| VM1
    GW2 <-->|"-netdev socket"| VM2
    GW1 --> SB1
    GW2 --> SB2
```

支持协议：**SOCKS5** · **HTTP / HTTPS** · **Shadowsocks** · **VLESS** · **VMess** · **Trojan** · **Hysteria2**（支持通过节点 `extra` 透传 Reality / WS / gRPC / uTLS 等 sing-box 高级字段）。

节点录入支持**单条分享链接识别**（`vless://` `vmess://` `ss://` `trojan://` `hysteria2://` `socks5://` `http(s)://`）与**机场订阅一键批量导入**（自动识别 Base64 链接列表 / Clash YAML / sing-box JSON，过滤"剩余流量 / 套餐到期"等伪节点，按国旗与地区名自动推断 `region`，可用 `--tag` 分组、`--prune` 刷新清理、`--profiles` 自动建线路），桌面端代理池同样提供订阅链接与文件导入入口。

---

## 快速开始

### 方式一：下载 Windows 发行版（开箱即用）

前往 [GitHub Releases](https://github.com/winterqin/VMDesk/releases) 获取预构建包（已捆绑便携 QEMU x86_64 + sing-box + Go 核心，零系统环境变量污染）：

- **`VMDesk-Setup-*-x64.exe`**：标准安装版（支持自选路径与卸载）
- **`VMDesk-Portable-*-x64.exe`**：单文件便携版（免安装，数据存于同目录 `VMDeskData`）
- **`VMDesk-Green-*-win-x64.zip`**：绿色免安装压缩包
- **`vmdesk-cli-*-windows-amd64.exe`**：独立 Go CLI 引擎

**首次使用 3 步**：
1. 打开 VMDesk，在左侧 **「母镜像」** 拉取官方纯净 `ubuntu-24.04`（自动校验 SHA256）。
2. 新建首个工作区并点击一键部署桌面（XFCE4 + TigerVNC + 中文字体 + Guest Agent）。
3. 装好所需浏览器或工具后关机并执行 **「固化为母镜像」**——后续新工作区均可秒级派生。

### 方式二：CLI 命令行（全局支持 `--json`）

```powershell
# 1. 环境体检（检测 QEMU、WHPX / BIOS VT-x、sing-box 与本地镜像）
vmdesk doctor --json

# 2. 拉取校验官方 Ubuntu 24.04 母镜像
vmdesk image pull ubuntu-24.04 --json

# 3. 基于母镜像秒级创建两个独立隔离工作区（固化桌面母镜像后可改为 --image ubuntu-24.04-desktop）
vmdesk vm create sandbox-a --image ubuntu-24.04 --cpus 4 --memory 4096 --tz UTC --region A --json
vmdesk vm create sandbox-b --image ubuntu-24.04 --cpus 4 --memory 4096 --tz America/New_York --region B --json

# 4. 启动工作区并通过内置 Go SSH 执行命令
vmdesk vm start sandbox-a --wait-ssh --json
vmdesk --json vm exec sandbox-a -- "uname -a && hostnamectl --static"
vmdesk vm stop sandbox-a --json

# 5. 录入代理节点、编排可复用双跳线路 Profile 并做端到端真实探测
vmdesk proxy node add relay-gw --role relay --type socks5 --server <RELAY_HOST> --port <PORT> --user <USER> --pass <PASS> --json
vmdesk proxy node add exit-a   --role exit  --type socks5 --server <EXIT_HOST>  --port <PORT> --user <USER> --pass <PASS> --json
# 或：一键导入机场订阅（Base64 / Clash / sing-box 均可）——订阅链接含访问令牌，仅存本机、切勿写入文档或提交
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --dry-run --json   # 先预览
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --profiles --json   # 再入库（每个节点自动建直连线路）
vmdesk proxy import --url <SUBSCRIPTION_URL> --tag airport --prune --json      # 之后刷新：同名更新、消失的节点清理（被线路/VM 引用的保留）
vmdesk proxy profile add route-a --relay relay-gw --exit exit-a --json
vmdesk proxy profile test route-a --json

# 6. 关机状态绑定线路（运行中严格锁定不可改）；启动前自动检测出口并匹配时区/语言/地区
vmdesk proxy set sandbox-a --profile route-a --kill-switch=true --json
vmdesk vm start sandbox-a --wait-ssh --json   # 返回 exit_sync: 出口 IP / 国家 / 时区 / Locale / 地区
vmdesk proxy status sandbox-a --json
vmdesk proxy test sandbox-a --json

# 7. 挂载宿主机目录、设置剪贴板隔离策略、固化自定义母镜像
vmdesk mount add sandbox-a E:\Project /mnt/host/project --ro --json
vmdesk clipboard set sandbox-a --mode host-to-guest --json
vmdesk vm stop sandbox-a --json
vmdesk vm commit-template sandbox-a --as ubuntu-24.04-toolchain --json
```

### 方式三：作为 AI Agent Skill 集成

本仓库提供标准 Agent Skill（[`skills/vmdesk/SKILL.md`](skills/vmdesk/SKILL.md) + [`references/cli-and-api.md`](skills/vmdesk/references/cli-and-api.md)），并已通过 [`.agents/skills.json`](.agents/skills.json) 支持仓库级自动发现：

```powershell
# 一键安装到支持 Agent Skills 规范的客户端
npx skills add winterqin/VMDesk

# 或手动复制到全局技能目录
Copy-Item -Recurse .\skills\vmdesk "$HOME\.gemini\config\skills\vmdesk"
```

安装后可直接让 AI 全自动完成：
> *“基于 `ubuntu-24.04-desktop` 创建隔离工作区 `agent-sandbox`，绑定代理线路 `route-a` 并开启 Kill Switch，以只读方式挂载当前项目目录，启动后确认网络隔离生效并在沙箱内跑测试。”*

---

## WHPX 硬件加速说明

VMDesk 默认采用 `accel=auto`，启动时自动通过 `WinHvPlatform.dll` 探测宿主机硬件虚拟化：
- **已开启 BIOS Intel VT-x / AMD-V + Windows 虚拟机监控程序平台**：自动启用 **WHPX 硬件加速**，冷启动约 8–12 秒，图形桌面与应用响应流畅。
- **未开启 BIOS VT-x / AMD-V**：自动降级 `tcg,thread=multi` 保证立即可用；在主板 BIOS 打开虚拟化后无需任何配置修改，下次启动自动切回 WHPX。

---

## 从源码构建与开发

环境要求：Windows 10/11 x64、Go 1.26+、Node.js 22+、pnpm 10+。

```powershell
# 编译 Go 核心引擎（CLI + Daemon）
cd core
go vet ./...
go test ./...
go build -o ..\bin\vmdesk.exe .\cmd\vmdesk

# 启动本地守护进程
..\bin\vmdesk.exe daemon --addr 127.0.0.1:17890

# 启动桌面客户端（开发模式）
cd ..\desktop
pnpm install
pnpm dev
```

---

## 路线图

- [x] **Stage 1**：QEMU + WHPX/TCG 自适应引擎、纯净镜像拉取校验、纯 Go ISO9660 `cloud-init`、硬件画像一致性与核心 CLI
- [x] **Stage 2**：Electron + React 多标签桌面端、内嵌 noVNC、一键 XFCE4 桌面部署、按 VM 沙箱 SFTP 与令牌剪贴板隔离
- [x] **Stage 3**：每 VM 独立 `gVisor netstack` L2 虚拟网关 + `sing-box` 单/双跳代理、Proxy Profile 端到端测速、开机前出口对齐 / 运行态锁定与 Kill Switch
- [ ] **Stage 4（规划中）**：远程 SSH 隧道跨机操控远端 VMDesk、每 VM 独立 WebSocket 音频流、QMP 内存快照秒级休眠唤醒与一键脱敏诊断包（欢迎在 [GitHub Issues](https://github.com/winterqin/VMDesk/issues) 追踪与建议）

---

## 文档与开源协议

- 📐 架构与模块索引：[docs/DESIGN.md](docs/DESIGN.md)
- 🧭 架构决策记录（ADR）：[docs/DECISIONS.md](docs/DECISIONS.md)
- 🔧 常见问题排障：[docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md)
- 📝 变更日志：[CHANGELOG.md](CHANGELOG.md)
- 🤖 AI Agent Skill 与接口手册：[skills/vmdesk/SKILL.md](skills/vmdesk/SKILL.md)
- 📄 本项目基于 [MIT License](LICENSE) 开源，欢迎提交 Issue、PR 或点一颗 ⭐ **Star** 支持持续演进！
