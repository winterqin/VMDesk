# VMDesk

Windows 轻量隔离虚拟机工作区（QEMU 11.1 + WHPX/TCG 自动适配 + 淡黄色护眼桌面客户端 + 每 VM 独立 `gVisor netstack` / `sing-box` 双层代理网关 + AI-Friendly CLI）。

## 目录与文档

- 完整架构方案：[docs/DESIGN.md](docs/DESIGN.md)
- 后续待办清单：[TODO.md](TODO.md)
- AI Agent 协作约定：[AGENTS.md](AGENTS.md)
- 一键启动客户端：[启动VMDesk.cmd](启动VMDesk.cmd)
- 桌面实机截图：[docs/ui-preview-v2.png](docs/ui-preview-v2.png)

## 已完成阶段

- [x] **阶段 1**：便携部署 QEMU 11.1.0、拉取校验纯净 Ubuntu 24.04 Cloud Image、纯 Go 生成 cloud-init ISO9660、完成硬件特征伪装（Intel `e1000e` 网卡 + 真实 OUI MAC + 品牌 SMBIOS + 三星 SSD 型号）、完成 `vmdesk.exe` CLI 并实机启动验证。
- [x] **阶段 2**：开发淡黄色护眼风格 Electron + React 桌面客户端，内置 `@novnc/novnc` 动态缩放画面、在 Ubuntu 内安装轻量 XFCE4 + TigerVNC + 中文字体 + 独立 SFTP 挂载与 UTF-8 中文剪贴板 Agent，并固化为 `ubuntu-24.04-desktop.qcow2` 可复用母镜像。
- [x] **阶段 3**：实现每 VM 独立的用户态 L2 虚拟网关（`gVisor netstack` + 内置 ARP/DHCP + 远端代理 DNS + L2 禁 IPv6 + 宿主机内网隔离）与 `sing-box` 双层链式代理（直连出口 / 中转 → 出口），支持运行中原子热切换、强踢旧连接与 Kill Switch。

## 快速上手

### 1. 打开淡黄色护眼桌面客户端
双击 **`E:\VMDesk\启动VMDesk.cmd`**（会自动检测并拉起后台守护进程 `vmdesk.exe daemon`）。

### 2. 常用 CLI 命令（全部支持 `--json`，适合人机与 AI 协同）

```powershell
# 环境诊断（检查 QEMU、WHPX / BIOS VT-x、sing-box 与镜像）
E:\VMDesk\bin\vmdesk.exe doctor --json

# 查看已有母镜像（含纯净镜像与已固化桌面母镜像）
E:\VMDesk\bin\vmdesk.exe image list

# 基于带桌面母镜像秒级创建“印尼”与“美国”两个独立隔离工作区
E:\VMDesk\bin\vmdesk.exe vm create work-id --image ubuntu-24.04-desktop --cpus 4 --memory 4096 --tz Asia/Jakarta --region ID --json
E:\VMDesk\bin\vmdesk.exe vm create work-us --image ubuntu-24.04-desktop --cpus 4 --memory 4096 --tz America/Los_Angeles --region US --json

# 启动工作区
E:\VMDesk\bin\vmdesk.exe vm start work-id --wait-ssh --json

# 在工作区内执行命令（例如自动安装浏览器或 AI Desktop）
E:\VMDesk\bin\vmdesk.exe vm exec work-id -- "uname -a"

# 录入中转节点与出口节点（支持 socks5/http/shadowsocks/vless/vmess/trojan/hysteria2）
E:\VMDesk\bin\vmdesk.exe proxy node add hk-relay --type socks5 --server <中转IP> --port <端口> --user <用户> --pass <密码> --region HK --json
E:\VMDesk\bin\vmdesk.exe proxy node add id-exit  --type socks5 --server <印尼IP> --port <端口> --user <用户> --pass <密码> --region ID --json

# 运行中热切换代理（直连出口 / 中转→出口），自动断开旧连接并启用 Kill Switch
E:\VMDesk\bin\vmdesk.exe proxy set work-id --mode direct --exit id-exit --kill-switch --json
E:\VMDesk\bin\vmdesk.exe proxy set work-id --mode relay --relay hk-relay --exit id-exit --kill-switch --json
E:\VMDesk\bin\vmdesk.exe proxy status work-id --json
E:\VMDesk\bin\vmdesk.exe proxy test work-id --json

# 宿主机目录挂载与剪贴板策略
E:\VMDesk\bin\vmdesk.exe mount add work-id E:\MyProject /mnt/host/project --json
E:\VMDesk\bin\vmdesk.exe clipboard set work-id --mode bidirectional --json

# 将装好自定义软件的 VM 固化为新的母镜像（需先关机）
E:\VMDesk\bin\vmdesk.exe vm stop work-id
E:\VMDesk\bin\vmdesk.exe vm commit-template work-id --as ubuntu-24.04-ai-ready --json
```

## 关于 WHPX 硬件加速的重要提示

若 Windows 已启用 `HypervisorPlatform`，但主板 BIOS 固件中 **Intel VT-x / AMD-V** 处于关闭状态：
- `vmdesk` 会自动回退 `tcg,thread=multi` 确保开箱即用；
- 建议重启进入主板 BIOS 开启 **Intel VT-x / AMD-V（Virtualization Technology）**，开启后无需修改任何配置，`vmdesk` 会自动检测并切换为 **WHPX 硬件加速**（冷启动可从 ~40 秒降至 ~10 秒，桌面流畅度大幅提升）。
