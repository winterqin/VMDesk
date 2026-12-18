# VMDesk 技术方案与分阶段架构设计

> **定位**：Windows 平台高自由度轻量隔离桌面工作区（类 Cage 体验，但不局限于浏览器——可在独立虚拟机内自由安装任意浏览器与各类 AI Desktop 应用）。
> 支持自定义母镜像持久化复用、多实例并行独立双层代理（直连出口 / 中转 → 出口）、宿主机目录挂载、剪贴板受控同步、硬件特征伪装与淡黄色护眼桌面客户端，全能力优先通过统一 CLI 暴露，便于人与 AI 协同运维。

---

## 1. 核心目标与约束

1. **真正独立的虚拟机隔离**：不采用 WSL2（避免多实例共享内核与网络栈导致 IP 串流）；采用 **QEMU + WHPX**（Windows Hypervisor Platform 硬件加速；在 BIOS VT-x 尚未开启时自动检测并允许临时回退 `tcg,thread=multi` 以便开发验证，开启 VT-x 后零改动自动启用 WHPX）。
2. **自定义母镜像与持久化复用**：
   - 基于官方纯净 Ubuntu 24.04 LTS Cloud Image，通过 `qcow2` **母盘（只读）+ 实例差分盘（Backing File）** 管理磁盘。
   - 用户可在任意实例内安装浏览器、AI Desktop 和自定义工具，重启完全保留；也可一键将某个实例固化（`commit-template`）为新的母镜像供后续秒级派生。
3. **双层网络代理与零泄漏隔离（每 VM 独立）**：
   - 支持同时运行多台 VM，分别走完全不同的地区出口（如 `vm-id` 走印尼、`vm-us` 走美国）。
   - 每台 VM 仅暴露一张隔离的虚拟网卡，通过本地 Socket 接入宿主机用户态虚拟网关（**gVisor netstack**），再由每 VM 独立的 **sing-box** 引擎路由出站：
     - **模式 A（直连出口）**：`VM → 宿主机虚拟网关 → 出口节点 → Internet`
     - **模式 B（中转 + 出口）**：`VM → 宿主机虚拟网关 → 中转节点(relay) → 出口节点(exit, detour=relay) → Internet`
   - **热切换零泄漏机制**：
     - 切换节点/模式时通过原子替换出站路由，默认开启 **Kill Switch**（代理不可用直接丢包，绝不回落宿主机真实网络）。
     - 切换瞬间主动断开该 VM 在网关层的所有旧 TCP/UDP/QUIC 长连接并清空 DNS 缓存，防止同会话出现双国 IP 漂移。
     - DNS 请求全部在网关层拦截并经由出口远端解析；VM 内默认禁用 IPv6。
4. **环境一致性与虚拟机特征伪装（防风控）**：
   - 按实例配置独立时区（如 `Asia/Jakarta`、`America/Los_Angeles`）与系统 Locale。
   - 硬件层伪装：默认提供 Intel 千兆网卡模型（`e1000e`）+ 真实厂商 OUI 固定随机 MAC（避开 QEMU 默认 `52:54:00`）、自定义 SMBIOS 主板/BIOS/序列号/UUID、自定义 NVMe/硬盘型号与序列号（移除 `QEMU` / `BOCHS` 字样）。
   - 数据隔离：不同 VM 挂载独立的宿主机共享子目录；剪贴板按 VM 独立策略控制（`off` / `host-to-guest` / `bidirectional`），严禁跨 VM 串通。
5. **淡黄色护眼桌面客户端**：
   - 采用 Electron + React/Vite 桌面壳，整体采用温润淡米黄护眼配色（低眩光纸质暖调），内嵌实时虚拟机桌面（noVNC Canvas，自适应分辨率），集成工作区管理、双层代理面板、共享目录管理、剪贴板开关与实时状态监控。
6. **AI-First CLI 设计**：
   - 核心引擎编译为单一 Go 二进制 `E:\VMDesk\bin\vmdesk.exe`，既是本地守护进程（`vmdesk daemon`），也是完整 CLI。
   - 所有命令支持 `--json` 结构化输出和稳定退出码，方便 AI Agent 自动化创建实例、安装软件、切换代理和验证防泄漏。

---

## 2. 总体架构

```text
┌─────────────────────────────────────────────────────────────────────────┐
│                    VMDesk Desktop Client (Electron)                     │
│   淡黄色护眼 UI · 多实例切换 · 内嵌 noVNC 画面 · 代理面板 · 挂载 · 剪贴板  │
└───────────────────────────────────┬─────────────────────────────────────┘
                                    │ HTTP REST + WebSocket (127.0.0.1:17890)
                                    ▼
┌─────────────────────────────────────────────────────────────────────────┐
│             vmdesk.exe (Go Core: CLI + Daemon 控制面/数据面)              │
│  ┌──────────────┐ ┌──────────────┐ ┌──────────────┐ ┌────────────────┐  │
│  │ VM 生命周期   │ │ 镜像与差分盘  │ │ VNC/WS 代理  │ │ 文件共享/剪贴板 │  │
│  │ (QEMU + QMP) │ │ (qcow2+ISO)  │ │ (Websockify) │ │ (WebDAV/Agent) │  │
│  └──────┬───────┘ └──────────────┘ └──────┬───────┘ └───────┬────────┘  │
│         │                                 │                 │           │
│  ┌──────┴─────────────────────────────────┴─────────────────┴────────┐  │
│  │           Per-VM 独立网络隔离层 (Stage 3 核心)                      │  │
│  │   VM-1 Socket ──► gVisor netstack #1 ──► sing-box #1 (印尼出口)    │  │
│  │   VM-2 Socket ──► gVisor netstack #2 ──► sing-box #2 (中转→美国)   │  │
│  └───────────────────────────────────────────────────────────────────┘  │
└───────────────────┬───────────────────────────────┬─────────────────────┘
                    │ QEMU + WHPX (独立进程)         │
                    ▼                               ▼
     ┌────────────────────────────┐   ┌────────────────────────────┐
     │     VM-1 (Ubuntu / 印尼)    │   │     VM-2 (Ubuntu / 美国)    │
     │  • 独立差分盘 disk.qcow2     │   │  • 独立差分盘 disk.qcow2     │
     │  • e1000e + SMBIOS 伪装     │   │  • e1000e + SMBIOS 伪装     │
     │  • XFCE + VNC + 任意浏览器  │   │  • XFCE + VNC + AI Desktop │
     │  • 独立挂载 / 剪贴板 Agent  │   │  • 独立挂载 / 剪贴板 Agent  │
     └────────────────────────────┘   └────────────────────────────┘
```

---

## 3. 目录结构规划 (`E:\VMDesk`)

```text
E:\VMDesk\
├── README.md                 # 使用说明与快速开始
├── AGENTS.md                 # AI Agent 操作规范与 CLI 速查
├── docs\
│   └── DESIGN.md             # 本文档
├── bin\
│   └── vmdesk.exe            # Go 核心 CLI & 守护进程
├── runtime\
│   ├── qemu\                 # 便携版 QEMU for Windows（隔离存放，不污染系统）
│   └── sing-box\             # sing-box 运行时（阶段 3）
├── images\                   # 只读母镜像库（.img / .qcow2）
├── instances\                # 各虚拟机实例（配置、差分盘、seed.iso、日志）
├── shared\                   # 按实例隔离的宿主机共享文件夹根目录
├── core\                     # Go 源码工程
│   ├── cmd\vmdesk\           # CLI 主入口
│   └── internal\
│       ├── config\           # 路径、全局配置、实例与代理数据模型
│       ├── doctor\           # 本机环境探测（QEMU、WHPX WinHvPlatform API、镜像）
│       ├── image\            # 镜像拉取、管理、差分盘创建与模板固化
│       ├── cloudinit\        # 纯 Go ISO9660 (cidata) 与 SSH 密钥生成
│       ├── qemu\             # QEMU 启动参数、硬件伪装、QMP 与生命周期控制
│       ├── vncproxy\         # RFB/VNC ↔ WebSocket 透明桥接
│       ├── share\            # 宿主机 ↔ VM 目录共享服务（内置 WebDAV + 自动挂载）
│       ├── clipboard\        # 宿主机 ↔ VM 剪贴板同步 API & Guest Agent
│       ├── netgw\            # 阶段 3：gVisor netstack 用户态 L2/L3/L4 虚拟网关
│       ├── proxy\            # 阶段 3：sing-box 双层代理、热切换、Kill Switch
│       └── api\              # Daemon HTTP/WS API
└── desktop\                  # 阶段 2：Electron + React + Vite 淡黄色护眼客户端
```

---

## 4. 分阶段实施路线

### 阶段 1：QEMU + WHPX 底座、纯净 Ubuntu 镜像与基础 CLI（已完成并真机验证）
- [x] 检测本机环境与 WHPX 能力（已实测当前系统已开启 Windows `HypervisorPlatform`，但 BIOS 中 `Intel VT-x` 当前为关闭状态；代码实现 `accel=auto`，VT-x 开启后自动启用 WHPX，当前阶段自动降级 `tcg,thread=multi` 保证立即可开发和真机验证）。
- [x] 部署便携版 QEMU 11.1.0 到 `E:\VMDesk\runtime\qemu\`。
- [x] 拉取纯净官方 Ubuntu 24.04 LTS Cloud Image 到 `E:\VMDesk\images\` 并通过 SHA256 校验。
- [x] 完成 Go 核心 `vmdesk.exe` 全套 CLI：
  - `vmdesk doctor [--json]`
  - `vmdesk image list|pull`
  - `vmdesk vm create|list|start|stop|delete|clone|exec|status|logs|provision-desktop|commit-template`
- [x] 实现纯 Go `cloud-init` ISO9660 + Rock Ridge 生成、SSH 密钥自动注入、硬件特征伪装（Intel `e1000e` + 真实 OUI MAC + 品牌 SMBIOS + 三星 SSD AHCI 型号）。
- [x] **阶段 1 验收证据**：成功启动 `ubuntu-base`，通过 `vmdesk vm exec` 真机验证 Ubuntu 24.04.5 LTS、DMI 品牌伪装、磁盘型号、Intel 网卡、禁用 IPv6 及联网。

### 阶段 2：淡黄色护眼桌面客户端 + Ubuntu 桌面环境 + 内嵌显示（已完成并真机验证）
- [x] 实现 `vmdesk vm provision-desktop <name>`（自动安装轻量 XFCE4、TigerVNC、文泉驿中文字体、SSHFS、XClip 及 VMDesk Guest Agent），并固化 `ubuntu-24.04-desktop.qcow2`（947 MB）可复用母镜像。
- [x] 在 `vmdesk daemon` 中完成 REST API、VNC WebSocket 代理、每 VM 独立沙箱 SFTP 共享服务端（自动挂载到 `/mnt/host`）及每 VM 令牌隔离的剪贴板同步通道。
- [x] 开发 `E:\VMDesk\desktop`（Electron + React + Vite）淡黄色护眼客户端，内嵌 `@novnc/novnc` 动态缩放画面与四合一右侧控制抽屉。
- [x] **阶段 2 验收证据**：实机验证 Windows ↔ Ubuntu 双向文件共享、UTF-8 中文剪贴板同步，并截屏确认暖黄色客户端内实时渲染 XFCE4 桌面（`docs/ui-preview-desktop.png`）。

### 阶段 3：独立双层网络代理（直连出口 / 中转 → 出口）与防泄漏加固（已完成并真机验证）
- [x] 实现每 VM 独立的 L2 用户态虚拟网关（`gVisor netstack` 对接 QEMU `-netdev socket`，内置 ARP/DHCP 下发 `10.88.0.2/24`、远端代理 DNS、L2 禁 IPv6、阻断宿主机内网访问与非代理 UDP）。
- [x] 集成 `sing-box` 1.14.10 内核，支持 SOCKS5 / HTTP / Shadowsocks / VLESS / VMess / Trojan / Hysteria2 节点与双层出站链路（直连出口 / `relay` → `exit` `detour`）。
- [x] 实现原子热切换 + Kill Switch + 强踢旧长连接 + 宿主机到 VM 运维端口安全转发（SSH / VNC / Agent）。
- [x] 打通桌面客户端“网络与代理面板”与 `vmdesk proxy` CLI 全套命令。

---

## 5. CLI 规范（AI 友好约定）

所有子命令遵循统一规范：
- 全局支持 `--json` 参数，输出标准 JSON（成功返回退出码 `0`，失败输出 `{"ok":false,"error":"..."}` 并返回非 0 退出码）。
- 全局支持 `--home <path>`（默认自动定位 `E:\VMDesk`）。
- 完整命令清单（分阶段逐步就绪）：

```bash
# 环境与镜像
vmdesk doctor --json
vmdesk image list --json
vmdesk image pull ubuntu-24.04 --json

# 实例生命周期
vmdesk vm create demo --image ubuntu-24.04 --cpus 4 --memory 4096 --tz Asia/Jakarta --locale en_US.UTF-8 --json
vmdesk vm list --json
vmdesk vm start demo --wait-ssh --json
vmdesk vm status demo --json
vmdesk vm exec demo -- uname -a
vmdesk vm stop demo --json
vmdesk vm clone demo demo-us --tz America/Los_Angeles --json
vmdesk vm delete demo --json

# 桌面安装与模板固化（阶段 2）
vmdesk vm provision-desktop demo --json
vmdesk vm commit-template demo --as ubuntu-24.04-desktop --json

# 文件共享与剪贴板（阶段 2）
vmdesk mount add demo E:\ShareFolder /mnt/host/work --json
vmdesk mount list demo --json
vmdesk clipboard set demo --mode bidirectional --json

# 双层网络代理（阶段 3）
vmdesk proxy node add hk-relay --type socks5 --server 1.2.3.4 --port 1080 --json
vmdesk proxy node add id-exit --type socks5 --server 5.6.7.8 --port 1080 --json
vmdesk proxy set demo --mode relay --relay hk-relay --exit id-exit --kill-switch --json
vmdesk proxy set demo --mode direct --exit id-exit --json
vmdesk proxy status demo --json
vmdesk proxy test demo --json

# 守护进程（桌面客户端后端）
vmdesk daemon --addr 127.0.0.1:17890
```
