# VMDesk 系统架构与模块说明

> **定位**：Windows 平台本地硬件级隔离 Linux 桌面工作区。
> 基于 **QEMU + WHPX/TCG**、免驱动的 **每 VM 独立 `gVisor netstack` L2 网关 + `sing-box` 双跳代理**、**`qcow2` Copy-on-Write 黄金母镜像工厂**、**硬件画像一致性** 与 **AI-First 单二进制 CLI & Daemon**，让单台 Windows 电脑并行运行多台独立网络出口的完整 Linux 桌面工作区。

---

## 1. 核心设计目标

1. **真正独立的虚拟机隔离**：不依赖共享内核子系统或容器，避免宿主机与多实例之间的内核及网络栈耦合；采用 `QEMU + WHPX`（自动探测 BIOS Intel VT-x / AMD-V，未开启时优雅降级 `tcg,thread=multi`）。
2. **自定义母镜像与持久化复用**：基于 SHA256 校验的官方 Ubuntu 24.04 Cloud Image，以只读母盘 + `qcow2` 差分盘管理实例磁盘；装好桌面、浏览器或工具链后可通过 `commit-template` 固化为新的可复用母镜像。
3. **免驱动每 VM 独立 L2 网关与双跳代理**：
   - 每台 VM 仅暴露一张隔离虚拟网卡，通过 QEMU `-netdev socket` 接入宿主机用户态 **gVisor netstack**，再由独立 **sing-box** 引擎出站：
     - **直连出口**：`VM -> gVisor 网关 -> 出口节点 -> Internet`
     - **双跳链式**：`VM -> gVisor 网关 -> 中转节点 (relay) -> 出口节点 (exit, detour=relay) -> Internet`
   - **出口一致性与运行态锁定**：代理线路 / 出口 IP、Kill Switch、时区、Locale、地区标签与算力仅关机前可修改（运行或启动中返回 `409 Conflict`），杜绝中途换 IP 触发风控；每次开机前经本 VM 虚拟网关真实探测出口 IP，按出口时区与 ISO-2 国家码自动匹配并持久化时区 / 语言 / 地区标签，SSH 就绪后幂等同步进 Guest（仅在值变化时重启桌面会话）。
   - **防泄漏机制**：默认开启 **Fail-Closed Kill Switch**、**远端代理 TCP DNS**、**L2 丢弃 IPv6** 与**宿主机私有网段阻断**；网关层在切换出站实例时同步强制断开全部旧 TCP/UDP 长连接。
4. **硬件画像一致性与受控数据边界**：每实例持久化生成 Intel `e1000e` + 真实厂商 OUI MAC、消费级主板/BIOS/UUID SMBIOS、标准存储标识与随机主机名 `desktop-xxxxxx`；提供按 VM 独立沙箱 SFTP 共享目录与三档令牌剪贴板策略（`off` / `host-to-guest` / `bidirectional`）。
5. **AI-First 单二进制控制面**：单一 `vmdesk.exe` 统一提供 `--json` CLI、内置无黑框 Go SSH 与 HTTP/WebSocket Daemon，供桌面客户端与 AI Agent 协同运维。

---

## 2. 总体架构

```text
┌─────────────────────────────────────────────────────────────────────────┐
│                    VMDesk Desktop Client (Electron + React)             │
│    多标签工作区 · 内嵌自适应 noVNC · 代理线路池 · 共享目录 · 剪贴板策略   │
└───────────────────────────────────┬─────────────────────────────────────┘
                                    │ HTTP REST + WebSocket (127.0.0.1:17890)
                                    ▼
┌─────────────────────────────────────────────────────────────────────────┐
│             vmdesk.exe (Go Core: CLI + Daemon 控制面 / 数据面)           │
│  ┌──────────────┐ ┌──────────────┐ ┌──────────────┐ ┌────────────────┐  │
│  │ VM 生命周期   │ │ 镜像与差分盘  │ │ VNC/WS 代理  │ │ SFTP / 剪贴板   │  │
│  │ (QEMU + QMP) │ │ (qcow2+ISO)  │ │ (Websockify) │ │ (按 VM 沙箱)   │  │
│  └──────┬───────┘ └──────────────┘ └──────┬───────┘ └───────┬────────┘  │
│         │                                 │                 │           │
│  ┌──────┴─────────────────────────────────┴─────────────────┴────────┐  │
│  │                 Per-VM 独立用户态 L2 隔离网络层                     │  │
│  │   VM-A Socket ──► gVisor netstack #1 ──► sing-box #1 (Profile A)  │  │
│  │   VM-B Socket ──► gVisor netstack #2 ──► sing-box #2 (Profile B)  │  │
│  └───────────────────────────────────────────────────────────────────┘  │
└───────────────────┬───────────────────────────────┬─────────────────────┘
                    │ QEMU + WHPX (独立进程)         │
                    ▼                               ▼
     ┌────────────────────────────┐   ┌────────────────────────────┐
     │     Workspace A (Ubuntu)   │   │     Workspace B (Ubuntu)   │
     │  • 独立差分盘 disk.qcow2    │   │  • 独立差分盘 disk.qcow2    │
     │  • e1000e + SMBIOS 画像    │   │  • e1000e + SMBIOS 画像    │
     │  • XFCE + VNC + 任意应用   │   │  • XFCE + VNC + AI Sandbox │
     │  • 独立 SFTP / 剪贴板边界  │   │  • 独立 SFTP / 剪贴板边界  │
     └────────────────────────────┘   └────────────────────────────┘
```

---

## 3. 代码模块索引

| 路径 | 职责 |
| :--- | :--- |
| `core/cmd/vmdesk/main.go` | 统一 CLI 入口（全局 `--json` / `--home`）与 Daemon 启动 |
| `core/internal/config/` | 路径解析、全局配置、代理节点/线路与 VM 配置模型 |
| `core/internal/doctor/` | 宿主机体检（QEMU、`WinHvPlatform.dll` WHPX、sing-box、镜像） |
| `core/internal/image/` | 官方 Ubuntu 镜像拉取、SHA256 校验、`qcow2` 差分盘与 `commit-template` |
| `core/internal/cloudinit/` | 纯 Go ISO9660 + Rock Ridge (`cidata`) 种子盘与 SSH 密钥生成 |
| `core/internal/qemu/` | QEMU 命令行构建、硬件画像参数、QMP 控制与进程生命周期 |
| `core/internal/desktop/` | 一键安装轻量 XFCE4 + TigerVNC + 中文字体 + Guest Agent |
| `core/internal/netgw/` | 每 VM 独立 `gVisor netstack` L2 虚拟网关、ARP/DHCP、远端 DNS 与内网隔离 |
| `core/internal/proxy/` | `sing-box` 配置生成、单/双跳代理启动、代理订阅与分享链接解析导入、端到端测速与出口探测（ISO-2 国家码 / 时区，含国家 → Locale 匹配） |
| `core/internal/share/` | 按 VM 独立沙箱 SFTP 服务与 Guest `sshfs` 挂载同步 |
| `core/internal/clipboard/` | 按 VM 令牌隔离的三档剪贴板中继通道 |
| `core/internal/vncproxy/` | RFB/VNC <-> WebSocket 透明代理桥接 |
| `core/internal/api/` | Daemon HTTP REST & WebSocket API 服务 |
| `desktop/` | Electron + React + Vite 多标签桌面客户端与打包配置 |
| `scripts/` | 打包编排、Worktree 管理、文档红线检查与真机 QA 冒烟验证脚本 |

---

## 4. 关联文档

- 架构决策记录：[docs/DECISIONS.md](DECISIONS.md)
- 常见排障指南：[docs/TROUBLESHOOTING.md](TROUBLESHOOTING.md)
- 变更日志：[CHANGELOG.md](../CHANGELOG.md)
