# VMDesk

Windows 本地硬件级隔离 Linux 桌面工作区（QEMU + WHPX/TCG 自适应加速 · 免驱动每 VM 独立 `gVisor netstack` L2 网关与 `sing-box` 双跳代理 · `qcow2` 黄金母镜像工厂 · AI-First `--json` CLI）。

## 目录与文档

- 架构与模块索引：[docs/DESIGN.md](docs/DESIGN.md)
- 架构决策记录：[docs/DECISIONS.md](docs/DECISIONS.md)
- 常见问题排障：[docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md)
- 变更日志：[CHANGELOG.md](CHANGELOG.md)
- 一键启动客户端：[启动VMDesk.cmd](启动VMDesk.cmd)
- 桌面实机截图：[docs/ui-preview-v2.png](docs/ui-preview-v2.png)

## 已完成阶段

- [x] **阶段 1**：便携部署 QEMU x86_64、拉取校验纯净 Ubuntu 24.04 Cloud Image、纯 Go 生成 cloud-init ISO9660、完成硬件画像一致性（Intel `e1000e` 网卡 + 真实 OUI MAC + 品牌 SMBIOS + 标准 SSD 标识）与统一 `vmdesk.exe` CLI。
- [x] **阶段 2**：Electron + React 多标签桌面客户端，内置 `@novnc/novnc` 动态缩放画面、一键部署轻量 XFCE4 + TigerVNC + 中文字体 + 独立沙箱 SFTP 挂载与令牌隔离剪贴板，支持固化可复用桌面母镜像。
- [x] **阶段 3**：每 VM 独立用户态 L2 虚拟网关（`gVisor netstack` + 内置 ARP/DHCP + 远端代理 TCP DNS + L2 禁 IPv6 + 宿主机内网隔离）与 `sing-box` 单/双跳代理（直连出口 / 中转 → 出口），支持运行中原子热切换、强踢旧连接与 Fail-Closed Kill Switch。

## 快速上手

### 1. 打开桌面客户端
双击 **`启动VMDesk.cmd`**（自动检测并拉起后台守护进程 `vmdesk.exe daemon`）。

### 2. 常用 CLI 命令（全局支持 `--json`）

```powershell
# 环境诊断（检查 QEMU、WHPX / BIOS VT-x、sing-box 与镜像）
vmdesk doctor --json

# 查看已有母镜像
vmdesk image list --json

# 基于桌面母镜像秒级创建两个独立隔离工作区
vmdesk vm create sandbox-a --image ubuntu-24.04-desktop --cpus 4 --memory 4096 --tz UTC --region A --json
vmdesk vm create sandbox-b --image ubuntu-24.04-desktop --cpus 4 --memory 4096 --tz America/New_York --region B --json

# 启动工作区并通过内置 Go SSH 执行命令
vmdesk vm start sandbox-a --wait-ssh --json
vmdesk --json vm exec sandbox-a -- "uname -a"

# 录入中转与出口节点（支持 socks5/http/shadowsocks/vless/vmess/trojan/hysteria2）
vmdesk proxy node add relay-gw --type socks5 --server <RELAY_HOST> --port <PORT> --user <USER> --pass <PASS> --json
vmdesk proxy node add exit-a   --type socks5 --server <EXIT_HOST>  --port <PORT> --user <USER> --pass <PASS> --json

# 运行中热切换代理，自动断开旧连接并启用 Kill Switch
vmdesk proxy set sandbox-a --mode relay --relay relay-gw --exit exit-a --kill-switch --json
vmdesk proxy status sandbox-a --json
vmdesk proxy test sandbox-a --json

# 宿主机目录挂载与剪贴板策略
vmdesk mount add sandbox-a E:\Project /mnt/host/project --ro --json
vmdesk clipboard set sandbox-a --mode host-to-guest --json

# 固化为新的可复用母镜像（需先关机）
vmdesk vm stop sandbox-a --json
vmdesk vm commit-template sandbox-a --as ubuntu-24.04-toolchain --json
```

## 关于 WHPX 硬件加速

VMDesk 默认采用 `accel=auto`：
- 若主板 BIOS 已开启 **Intel VT-x / AMD-V** 且 Windows 已启用 **Windows 虚拟机监控程序平台**，自动使用 **WHPX 硬件加速**（冷启动约 8–12 秒）。
- 若未开启，则自动回退 `tcg,thread=multi` 保证开箱可用；开启 BIOS 虚拟化后无需修改配置，下次启动自动切回 WHPX。
