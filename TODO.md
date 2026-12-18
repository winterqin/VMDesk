# VMDesk 待办与后续规划 (TODO)

按优先级整理后续功能迭代清单，方便人与 AI 按模块逐步推进。

---

## P0 · 远程 SSH 主机管理（控制另一台安装 VMDesk 的机器）

**目标**：本机 VMDesk 客户端/CLI 通过加密 SSH 隧道连到另一台装有 VMDesk 的 Windows/Linux 机器，无缝操控对方的虚拟机、查看对方桌面（noVNC）、热切换对方代理、同步剪贴板与传文件，远端无需暴露公网端口。

- [ ] **底层 SSH 隧道引擎（后续开发）**
  - `core/internal/config/config.go`：增加 `RemoteHost` 配置结构（主机、端口、密钥/密码认证、远端 Daemon 端口、远端 OS 与二进制路径）
  - `core/internal/remote/ssh_tunnel.go`：纯 Go SSH 本地端口转发（`127.0.0.1:<localPort> → remote 127.0.0.1:17890`）、心跳保活、连通性与延迟检测、远端拉起守护进程
  - `core/internal/api/daemon.go`：新增 `/api/remotes` REST 接口与跨隧道共享文件浏览/上传/下载接口 `/api/vms/{name}/files`
- [ ] **CLI 远程指令扩展**
  - `vmdesk remote list | add | remove | test | connect | disconnect`
  - 全局 `--remote <主机名>` 参数（支持 `vmdesk --remote office-pc vm list/start/exec/proxy ...`）
- [ ] **桌面客户端「远程主机」界面与主机切换器**
  - 最左侧导航轨增加「远程主机」独立页（增删主机、密钥/密码配置、一键测试延迟与远端服务状态、一键远程启动服务、连接/断开）
  - 顶部增加「当前主机切换条」（本机 ↔ 任意已连接远程主机，带明显颜色区分防误操作）
  - 远程模式下，右侧「共享目录」抽屉内嵌文件列表，支持本机 ↔ 远端 VM 共享目录直接上传/下载
- [ ] **真机跨机联调验证**
  - 在两台机器间实测 SSH 隧道打开远程 Ubuntu XFCE 桌面、跨机剪贴板同步与文件收发

---

## P1 · 镜像、性能与体验打磨

- [ ] **重新制作无 `vmdesk` 痕迹的纯净桌面母镜像**
  - 基于新版 `cloudinit.go` + `provision.go`（默认用户 `alex`、随机 PC 主机名 `desktop-xxxxxx`、无 `vmdesk` 服务名、已禁用 `snapd` / `ModemManager`）重新固化 `ubuntu-24.04-desktop-clean.qcow2`
- [ ] **开启本机 BIOS Intel VT-x 后实测 WHPX 满速表现**
  - 验证 `-accel whpx,kernel-irqchip=off` 冷启动耗时（目标 8~12 秒）与浏览器/AI Desktop 流畅度
- [ ] **每 VM 独立音频流播放（方案 B：WebSocket 低延迟推流 + 单机静音开关）**
  - Ubuntu 内通过 PipeWire / PulseAudio 虚拟声卡捕获系统音频并编码为低延迟 Opus / PCM 流
  - 经由 `vmdesk daemon` WebSocket 通道推送到 Electron 客户端通过 Web Audio API 播放（兼容本机与未来远程 SSH 主机）
  - 底部状态栏增加按 VM 独立的 🔊 / 🔇 静音与音量控制开关（多开不互相干扰）
- [ ] **内存快照秒级休眠/唤醒（2~4 秒热恢复）**
  - 封装 QEMU QMP `savevm` / `loadvm`，支持暂停保存桌面现场与秒级恢复
- [ ] **启动后自动卸除 `seed.iso`（彻底移除 `sr0 QEMU DVD-ROM`）**
  - 首次 `cloud-init` 完成后在后续启动参数中不再挂载光驱，进一步提升硬件隐蔽性

---

## P2 · 代理与防风控增强

- [ ] **支持代理订阅链接批量导入与 Clash / sing-box 节点粘贴解析**
  - 支持 `vless://`、`vmess://`、`ss://`、`trojan://`、`hysteria2://` 完整分享链接解析
- [ ] **多台 VM 并行不同出口实机压测**
  - 同时启动印尼 + 美国两台桌面 VM，验证各自独立网关、独立剪贴板与独立共享目录零串流
- [ ] **可选 Windows Guest 镜像支持**
  - 为仅提供 Windows 版的 AI Desktop 预留精简 Windows 镜像模板与 RDP/noVNC 接入
