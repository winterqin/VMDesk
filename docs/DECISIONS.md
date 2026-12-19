# Architecture Decision Records (ADR)

本文档记录 VMDesk 关键工程决策及其背后原因，避免后续重构或跨会话开发时误将踩坑换来的设计改回坑里。

---

## ADR-001：采用 QEMU + WHPX/TCG 独立虚拟机，不基于共享内核子系统或容器

- **状态**：已采纳
- **背景**：容器与共享内核子系统共用宿主机内核与网络栈，多实例容易发生路由/DNS/会话串流，且难以流畅运行完整原生桌面软件与各类 AI Desktop 客户端。
- **决策**：基于便携 `QEMU x86_64` 运行完整独立 Linux Guest；默认 `accel=auto`，启动时通过 `WinHvPlatform.dll` 探测 `HypervisorPresent`，开启 Intel VT-x / AMD-V 时自动启用 `-accel whpx,kernel-irqchip=off`，未开启时自动降级 `-accel tcg,thread=multi` 保证开箱可跑。
- **注意**：
  - WHPX 必须携带 `kernel-irqchip=off`，以规避 Windows Hypervisor Platform 下的中断控制器兼容性问题。
  - WHPX 下固定使用 `-cpu qemu64,+ssse3,+sse4.1,+sse4.2,+popcnt,-svm`，**严禁暴露 `+avx`/`+avx2`**（QEMU WHPX 的 XSAVE/YMM 状态与 Linux 6.8 内核存在不匹配：`qemu64` 无 `xsave` 时暴露 AVX/AVX2 会导致 `raid6_pq` 等内核模块触发 `invalid opcode` 并在开机 3 秒内 `soft lockup` 死锁；即使强开 `xsave` 也会触发 `XSAVE consistency problem` 内核告警；关闭 `svm` 则避免 Intel 宿主机输出冗余特征告警）。

## ADR-002：每 VM 独立用户态 `gVisor netstack` L2 网关 + 独立 `sing-box`（免驱动）

- **状态**：已采纳
- **背景**：在宿主机安装虚拟网卡驱动（如 TUN/TAP）需要管理员权限、易污染宿主机全局路由表，且难以做到多台 VM 互不干扰的原子热切与断流隔离。
- **决策**：每台 VM 通过 QEMU `-netdev socket` 接入专属的 Go 用户态 `gVisor netstack`（固定网关 `10.88.0.1`，内置 ARP/DHCP 下发 `10.88.0.2/24`），再对接专属 `sing-box` 进程处理直连或双跳链路（`relay -> exit` `detour`）。
- **收益**：零管理员权限、零宿主机路由污染；在 L2 层直接丢弃 IPv6、屏蔽宿主机私有网段、强制 DNS 走远端代理 TCP、切换线路时原子替换出站并主动断开所有旧 TCP/UDP 长连接，默认 Fail-Closed Kill Switch。

## ADR-003：文件共享从 WebDAV 切换为每 VM 独立沙箱 SFTP + SSHFS

- **状态**：已采纳
- **背景**：早期规划采用 WebDAV，但在 Linux 桌面挂载下存在文件锁、权限语义与写入刷新兼容性问题。
- **决策**：在 Go Daemon 中为每台 VM 托管独立的受限 SFTP 服务端（仅开放该 VM 配置的宿主机挂载目录与只读/读写策略），Guest 内通过 `sshfs` 自动挂载到 `/mnt/host`，实现零跨 VM 目录越权。

## ADR-004：纯 Go 生成 ISO9660 `cloud-init` 种子盘，零外部镜像制作工具依赖

- **状态**：已采纳
- **背景**：Windows 宿主机默认没有 `genisoimage` / `mkisofs` / `cloud-localds`。
- **决策**：在 `core/internal/cloudinit/iso9660.go` 内用纯 Go 实现标准 ISO9660 + Rock Ridge (`cidata`) 镜像生成，并在首次引导自动注入 SSH 密钥、随机主机名、时区、Locale 与 IPv6 禁用策略。

## ADR-005：单一 Go 二进制 `vmdesk.exe` 统一承担 CLI、Daemon 与内置 SSH 客户端

- **状态**：已采纳
- **背景**：如果依赖外部 `ssh.exe` 或分散脚本，Windows 打包复杂、容易弹出控制台黑框，且难以供 AI Agent 稳定解析输出。
- **决策**：所有核心逻辑收敛至单一 `vmdesk.exe`，子进程统一附加 `CREATE_NO_WINDOW`，全局任意位置支持 `--json` 结构化输出，并提供 REST/WebSocket 供 Electron 客户端与自动化工具调用。

## ADR-006：硬件画像一致性默认持久化生成

- **状态**：已采纳
- **背景**：QEMU 默认 `52:54:00` MAC OUI、通用虚拟化 SMBIOS 与 QEMU 硬盘标识在多环境验证时容易触发异常检测。
- **决策**：创建实例时持久化生成独立硬件配置：Intel `e1000e` 网卡 + 真实厂商 OUI MAC、消费级主板/BIOS/UUID SMBIOS、标准存储型号与随机主机名 `desktop-xxxxxx`。

## ADR-007：双通道发版策略（`master` 滚动 `nightly` 预览版 + `v*.*.*` Tag 正式版）

- **状态**：已采纳
- **背景**：单人高频提交 PR 时，若每次合入 `master` 都发一个带递增 build 号的正式 Release，会导致 GitHub Releases 列表膨胀且版本号混乱。
- **决策**：合入 `master`（且非纯文档/运营改动）自动刷新单一滚动 `nightly` Prerelease；正式版本仅通过显式 `git tag vX.Y.Z` 或 `workflow_dispatch` 发布。

## ADR-008：运行态锁定代理与身份配置，改为开机前按真实出口自动对齐时区 / 语言 / 地区

- **状态**：已采纳（修订 ADR-002 中"运行中原子热切换"对外的产品表述）
- **背景**：ADR-002 的网关层具备运行中原子替换出站并踢断旧连接的能力，但实际使用中"运行中换线路"意味着同一桌面会话内出口 IP / 国家发生跳变，极易触发账号风控；同时固定的时区 / Locale / 地区标签与出口所在地不一致，本身就是一组互相矛盾的身份指纹。两者都源于"网络身份可在任意时刻被改动"。
- **决策**：
  - **运行态硬锁**：VM 运行或启动中，Daemon 对代理线路 / 出口 IP / Kill Switch、系统时区、Locale、地区标签、CPU 与内存的修改一律返回 `409 Conflict`，CLI `vmdesk proxy set` 与桌面端同步锁定；仅显示设置保留实时调整。`netgw.HotSwitch` 作为网关层能力保留（含并发测试），但不再暴露于 API。
  - **开机前出口对齐**：`direct` / `relay` 模式每次开机前，经**本 VM 自己的虚拟网关 Runner**（而非宿主机）真实探测出口 IP，按出口时区与 ISO-2 国家码自动匹配 `timezone` / `locale` / `region_tag` 并持久化到 `vm.json`；SSH 就绪后幂等同步进 Guest（`timedatectl`、`/etc/default/locale`、`/etc/profile.d/99-vmdesk-locale.sh`、`~/.vnc/xstartup`），仅在值实际变化时重启一次桌面会话。
  - **`system` 模式不对齐**：系统直连使用宿主机真实网络，不应把宿主机所在地泄露进 VM 身份，故不探测、不自动匹配。
- **注意**：
  - 探测端点为 `ipinfo.io`（主）与 `ip-api.com`（备），**每个端点独占剩余预算的等分时间片**（总预算 8s），避免主端点黑洞挂起耗尽预算；国家码优先取 `countryCode`，`country` 仅在恰为两位 ASCII 字母时采纳，全名一律丢弃，防止把 "United States" 误当地区码持久化。
  - 探测或落盘失败均**不阻断开机**，沿用已有配置并通过 `exit_sync_warning` 透出；启动失败时仅在新建成网关且 QEMU 确未运行时才清理网关，避免 WaitSSH 超时误拆运行中 VM 的网络栈。
  - CLI 在 daemon 不在线时走离线直启路径，不经过开机前探测与 Guest 同步；需要自动对齐时必须经 daemon 启动。
