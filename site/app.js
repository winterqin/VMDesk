(() => {
  const I18N = {
    zh: {
      pageTitle: 'VMDesk — Windows 本地硬件级隔离桌面工作区',
      'nav.showcase': '界面演示',
      'nav.usecases': '应用场景',
      'nav.architecture': '隔离架构',
      'nav.playground': 'CLI 试玩',
      'nav.compare': '方案对比',
      'nav.download': '下载发行版',
      'hero.badge': 'Open Source · QEMU + WHPX · Driverless L2 Gateway · AI-First',
      'hero.title': 'Windows 本地<span class="title-accent">硬件级隔离</span><br />Linux 桌面工作区',
      'hero.desc': '告别共享内核串流与受限浏览器沙箱。VMDesk 为每台虚拟机内置独立用户态 gVisor L2 网关、sing-box 双跳代理与黄金母镜像引擎——免驱动、零云端账单，兼顾图形工作台与 AI Agent 自动化编排。',
      'hero.ctaDownload': '下载 Windows 发行版',
      'hero.ctaGitHub': '前往 GitHub 仓库',
      'common.copy': '复制',
      'common.copyCmd': '复制命令',
      'common.copied': '已复制 ✓',
      'm1.label': '宿主机虚拟网卡驱动',
      'm1.sub': '纯用户态 gVisor L2 协议栈',
      'm2.label': '单一 Go 核心二进制',
      'm2.sub': 'CLI · Daemon · SSH · SFTP · ISO',
      'm3.label': '主流透明代理协议',
      'm3.sub': '直连 / 双跳链路 + Profile 探测',
      'm4.label': '本地闭环 · MIT 开源',
      'm4.sub': '无云端账单 · 无账号锁定',
      'showcase.eyebrow': 'INTERACTIVE WORKSPACE',
      'showcase.title': '像切换标签页一样，并行掌控多台完整桌面',
      'showcase.sub': '自动轮播展示核心界面，鼠标移至下方卡片即可瞬时切换视角，点击画面可无损放大查看全部细节。',
      'showcase.zoomHint': '点击无损全屏查看',
      'slide0.title': '多标签隔离桌面工作台',
      'slide0.desc': '完整呈现多实例标签切换、自适应 noVNC 实时画面与底部集成终端/串口日志，随时无缝接管任意虚拟机桌面。',
      'slide1.title': '单机双跳代理与控制抽屉',
      'slide1.desc': '右侧收纳每台 VM 独立的双跳代理出口对齐、Kill Switch 开关、独立 SFTP 目录挂载与剪贴板隔离策略，互不串扰。',
      'slide2.title': '克制有序的多工作区总览',
      'slide2.desc': '冷启动不擅自拉起任何虚拟机，清晰列出每台实例的算力配额、时区与当前出站路由，按需一键启动或克隆。',
      'uc.eyebrow': 'REAL-WORLD USE CASES',
      'uc.title': '为哪些高频工程场景而生？',
      'uc.sub': '不局限于单一浏览器，也不依赖云端账单——在本地 Windows 机器上构建可编程、可复用、零泄漏的桌面隔离基础设施。',
      'uc1.pill': '物理级隔离边界',
      'uc1.title': 'AI Agent 本地桌面执行沙箱',
      'uc1.desc': '为自主编码或 Computer-Use Agent 提供独立内核与完整图形桌面。Agent 可自由装包、操控浏览器、运行高风险脚本，结束后一键销毁或从只读母盘瞬时重开，宿主机文件与凭证零暴露。',
      'uc2.pill': '每实例独立路由',
      'uc2.title': '多网络 / 跨环境并行验证',
      'uc2.desc': '同时拉起多台桌面工作区，各自绑定独立代理线路 Profile，开机前按出口自动对齐时区与 Locale，配合远端 TCP DNS。验证跨区域 Web 与原生桌面软件表现，告别环境变量绕过与长连接串流。',
      'uc3.pill': '秒级派生复用',
      'uc3.title': '可复用黄金母镜像工厂',
      'uc3.desc': '在一台模板机内配齐团队所需的浏览器、IDE、AI Desktop 客户端与依赖环境，一条 commit-template 固化为只读 qcow2 母镜像，后续数秒派生任意多台干净副本。',
      'uc4.pill': '受控数据通道',
      'uc4.title': '不可信软件与安全研究实验室',
      'uc4.desc': '在完全隔离的 Linux 内核中评估陌生二进制、桌面应用与自动化脚本。网关层默认屏蔽宿主机内网访问，配合按 VM 独立只读 SFTP 共享盘与可关断剪贴板，守住本地边界。',
      'arch.eyebrow': 'DRIVERLESS L2 ISOLATION',
      'arch.title': '深入底层：免驱动每 VM 独立双跳网关',
      'arch.sub': '无需在 Windows 上安装虚拟网卡驱动或篡改全局路由表。切换下方模式，观察两台并发工作区如何在用户态 L2 层实现物理级零串流。',
      'arch.modeRelay': '双跳链式：中转 → 出口',
      'arch.modeDirect': '单跳直连出口',
      'arch.modeKS': '开机前出口对齐 + Kill Switch 熔断',
      'arch.gwMeta': '远端 TCP DNS · 禁 IPv6 · 断内网',
      'arch.protocols': '协议支持：',
      'eng1.title': '零驱动用户态 L2 协议栈',
      'eng1.desc': '直接承接 QEMU 以太网帧，在进程内用 gVisor netstack 完成 ARP/DHCP/TCP/UDP/DNS 转发，无需管理员权限或宿主机虚拟网卡驱动。',
      'eng2.title': '应用透明强制 · 杜绝绕过',
      'eng2.desc': '不依赖 Guest 内环境变量配置；任何浏览器、桌面软件或 CLI 发起的 TCP 与 DNS 请求都会在 L2 网关层强制走指定代理链路。',
      'eng3.title': '出口联动身份与运行态锁定',
      'eng3.desc': '每次开机前经本 VM 虚拟网关探测真实出口 IP，按出口时区与国家码自动匹配并持久化时区、Locale 与地区标签，SSH 就绪后幂等同步进 Guest；运行中锁定线路与身份配置（409），代理离线则 Kill Switch 直接熔断丢包。',
      'eng4.title': '硬件画像与存储解耦',
      'eng4.desc': '每实例固定生成真实 OUI MAC、消费级主板 SMBIOS、AHCI SSD 标识与随机主机名；磁盘采用 qcow2 Backing File 差分盘秒级克隆。',
      'pg.eyebrow': 'AI-FIRST AUTOMATION',
      'pg.title': '为脚本与 AI Agent 设计的单二进制 CLI',
      'pg.sub': '全局支持 --json 结构化输出、稳定退出码与纯 Go 内置 SSH 执行（不弹黑框）。点击下方命令，预览真实返回结构。',
      'pg.t1': '探测 WHPX 硬件虚拟化与运行环境',
      'pg.t2': '基于母盘派生并生成一致硬件画像',
      'pg.t3': '端到端真实探测双跳线路延迟与出口',
      'pg.t4': '关机绑定线路，开机前自动对齐出口时区/语言',
      'pg.t5': '将已配环境固化为只读黄金母镜像',
      'compare.eyebrow': 'ARCHITECTURAL POSITIONING',
      'compare.title': '与其他隔离架构的核心差异',
      'compare.sub': '从底层隔离边界、网络控制力与自动化友好度五个维度，看清 VMDesk 所填补的工程空白。',
      'cmp.col0': '工程维度',
      'cmp.col2': '共享内核子系统 / 容器',
      'cmp.col3': '无头命令行 VM 工具',
      'cmp.col4': '浏览器多开沙箱',
      'cmp.col5': '传统重型桌面虚拟机',
      'cmp.r1': '独立内核 + 任意原生桌面应用',
      'cmp.r1v': '✓ 完整桌面',
      'cmp.r1c2': '△ 共享内核',
      'cmp.r1c3': '△ 默认无头',
      'cmp.r1c4': '✕ 仅浏览器',
      'cmp.r2': '免驱动每 VM 独立 L2 网关 + 双跳代理',
      'cmp.r2v': '✓ 原生内置',
      'cmp.r2c2': '✕ 共享网络栈',
      'cmp.r2c3': '✕ 仅环境变量',
      'cmp.r2c4': '△ 仅应用层',
      'cmp.r2c5': '✕ 需手动组网',
      'cmp.r3': '出口联动身份（开机前自动对齐）+ 运行态锁配置 + Kill Switch',
      'cmp.r3v': '✓ 原生内置',
      'cmp.r3c4': '△ 易留旧连接',
      'cmp.r4': '硬件画像一致性（MAC / SMBIOS / SSD）',
      'cmp.r4v': '✓ 默认生成',
      'cmp.r4c4': '△ 仅 JS 层',
      'cmp.r4c5': '✕ 需手动改参',
      'cmp.r5': '便携零污染打包 + qcow2 秒级模板固化',
      'cmp.r5c2': '△ 依赖系统',
      'cmp.r5c4': '✓ 配置文件',
      'cmp.r5c5': '△ 体积庞大',
      'cmp.r6': 'AI-First（全局 --json CLI + REST + Skill）',
      'cmp.r6v': '✓ 原生设计',
      'cmp.r6c2': '△ 零散脚本',
      'cmp.r6c3': '△ 基础 CLI',
      'qs.eyebrow': 'GET STARTED',
      'qs.title': '三分钟跑通：开箱桌面端、CLI 或 AI Agent 接管',
      'qs.tabDesktop': '① Windows 预构建包',
      'qs.tabCli': '② 完整 CLI 工作流',
      'qs.tabSkill': '③ AI Agent Skill 接入',
      'qs.s1t': '下载零污染便携/安装版',
      'qs.s1d': '前往 GitHub Releases 获取 Setup 安装版、Portable 单文件便携版或绿色压缩包，已内置便携 QEMU x86_64 与 sing-box。',
      'qs.s2t': '一键拉取纯净 Ubuntu 镜像',
      'qs.s2d': '在左侧「母镜像」页拉取官方 Ubuntu 24.04（自动 SHA256 校验），创建首个实例并一键部署轻量 XFCE4 桌面。',
      'qs.s3t': '固化母盘 · 并行多线路工作区',
      'qs.s3d': '装好常用工具后固化为可复用母盘，数秒克隆多台实例，并在右侧抽屉为每台独立绑定单/双跳代理 Profile 与 Kill Switch。',
      'code.cli1': '# 1. 环境体检 & 拉取校验官方 Ubuntu 24.04 母镜像',
      'code.cli2': '# 2. 基于母盘秒级创建两个独立隔离桌面工作区',
      'code.cliProxy': '# 3. 导入订阅或分享链接；先用 --dry-run 预检，刷新时去掉 --dry-run 并加 --prune',
      'code.cli3': '# 4. 编排双跳代理线路 Profile、端到端测速，关机绑定后开机自动对齐出口时区/语言',
      'code.sk1': '# 仓库已内置 .agents/skills.json 自动发现；也可一键全局安装：',
      'code.sk2': '# 手动复制到本地全局技能目录：',
      'qs.promptLabel': '安装后可直接交给 AI 执行：',
      'qs.promptQuote': '“基于 ubuntu-24.04-desktop 创建隔离沙箱 agent-box，绑定代理线路 route-a 并开启 Kill Switch，以只读方式挂载当前项目目录，启动后确认网络隔离生效并在沙箱内运行测试。”',
      'qs.viewSkill': '阅读完整 SKILL.md 与 API 手册 →',
      'rm.eyebrow': 'ROADMAP',
      'rm.title': '透明演进路线',
      'rm1.t': 'QEMU + WHPX 底座',
      'rm1.d': 'WHPX/TCG 自动适配、纯 Go ISO9660 cloud-init、SHA256 镜像校验与硬件画像。',
      'rm2.t': '桌面工作台与边界隔离',
      'rm2.d': '多标签 noVNC 客户端、一键 XFCE4 桌面、按 VM 独立 SFTP 与令牌剪贴板。',
      'rm3.t': 'L2 网关与双跳代理',
      'rm3.d': '每 VM 独立 gVisor + sing-box、Profile 端到端测速、开机前出口自动对齐与 Kill Switch。',
      'rm4.t': '跨机隧道与秒级快照',
      'rm4.d': '纯 Go SSH 远程操控远端 VMDesk、WebSocket 独立音频流、QMP 内存快照唤醒。',
      'cta.title': '把真正的硬件级隔离桌面带回本地 Windows',
      'cta.desc': '完整源码、架构设计与自动化 Windows 构建流水线全部开源。欢迎下载体验、提交 Issue 或点一颗 Star。',
      'cta.btn1': '下载最新版本',
      'cta.btn2': '打开 GitHub 仓库',
      'footer.design': '架构文档',
      'footer.roadmap': '变更日志',
    },
    en: {
      pageTitle: 'VMDesk — Hardware-Isolated Local Linux Workspaces on Windows',
      'nav.showcase': 'Interface',
      'nav.usecases': 'Use Cases',
      'nav.architecture': 'Architecture',
      'nav.playground': 'CLI Playground',
      'nav.compare': 'Compare',
      'nav.download': 'Releases',
      'hero.badge': 'Open Source · QEMU + WHPX · Driverless L2 Gateway · AI-First',
      'hero.title': 'Hardware-Isolated <span class="title-accent">Local Linux</span><br />Desktops on Windows',
      'hero.desc': 'Move past shared-kernel subsystems and browser-only sandboxes. VMDesk pairs every VM with a driverless gVisor L2 gateway, sing-box dual-hop proxy, and qcow2 golden template engine—local-first, zero cloud bills, built for both humans and AI Agents.',
      'hero.ctaDownload': 'Download for Windows',
      'hero.ctaGitHub': 'Explore on GitHub',
      'common.copy': 'Copy',
      'common.copyCmd': 'Copy Command',
      'common.copied': 'Copied ✓',
      'm1.label': 'Host NIC Drivers Needed',
      'm1.sub': 'Pure userspace gVisor L2 stack',
      'm2.label': 'Single Go Core Binary',
      'm2.sub': 'CLI · Daemon · SSH · SFTP · ISO',
      'm3.label': 'Transparent Proxy Protocols',
      'm3.sub': 'Direct / Dual-Hop + Profile E2E Test',
      'm4.label': 'Local-First · MIT Licensed',
      'm4.sub': 'No Cloud Bills · No Lock-In',
      'showcase.eyebrow': 'INTERACTIVE WORKSPACE',
      'showcase.title': 'Control Multiple Isolated Desktops Like Tabs',
      'showcase.sub': 'Auto-advancing live screenshots—hover any card below to switch instantly, or click the screen to inspect at full native resolution.',
      'showcase.zoomHint': 'Click to inspect full resolution',
      'slide0.title': 'Multi-Tab Desktop Workspace',
      'slide0.desc': 'Switch live across isolated VMs with adaptive noVNC scaling, integrated bottom terminal, and real-time serial logs.',
      'slide1.title': 'Per-VM Proxy & Control Drawer',
      'slide1.desc': 'Align each boot to its egress location, toggle Kill Switch, manage sandboxed SFTP folders, and isolate clipboard per instance.',
      'slide2.title': 'Clean Workspace Overview',
      'slide2.desc': 'Never auto-boots VMs on startup—inspect CPU/RAM quotas, timezones, and egress routing at a glance before launching.',
      'uc.eyebrow': 'REAL-WORLD USE CASES',
      'uc.title': 'Built for High-Leverage Engineering Workflows',
      'uc.sub': 'Beyond single browsers and pricey cloud VMs—build programmable, repeatable, zero-leak desktop isolation right on Windows.',
      'uc1.pill': 'Hard VM Boundary',
      'uc1.title': 'Local AI Agent Desktop Sandboxes',
      'uc1.desc': 'Give autonomous coding and computer-use agents full Linux desktops with dedicated kernels. Install packages, browse, and execute untrusted scripts safely—then wipe or re-clone in seconds.',
      'uc2.pill': 'Per-VM Routing',
      'uc2.title': 'Multi-Network & Cross-Region QA',
      'uc2.desc': 'Run concurrent desktops bound to separate proxy profiles; each boot auto-aligns timezone and locale to the egress location alongside remote TCP DNS. Test geo-sensitive web and desktop apps with zero socket leakage.',
      'uc3.pill': 'Instant CoW Clones',
      'uc3.title': 'Reusable Golden Image Factory',
      'uc3.desc': 'Pre-bake browsers, IDEs, AI Desktop clients, and toolchains once, run commit-template to freeze a read-only qcow2 base, and spawn clean copies in seconds.',
      'uc4.pill': 'Controlled Boundaries',
      'uc4.title': 'Security & Untrusted Software Lab',
      'uc4.desc': 'Evaluate unfamiliar binaries and desktop tools inside isolated kernels with host-LAN blocking, read-only per-VM SFTP mounts, and disabled/one-way clipboard controls.',
      'arch.eyebrow': 'DRIVERLESS L2 ISOLATION',
      'arch.title': 'Under the Hood: Per-VM Userspace L2 Dual-Hop Gateway',
      'arch.sub': 'Zero host virtual NIC drivers or system routing-table hacks. Toggle modes below to inspect how concurrent VMs achieve zero cross-talk.',
      'arch.modeRelay': 'Dual-Hop: Relay → Exit',
      'arch.modeDirect': 'Direct Exit Node',
      'arch.modeKS': 'Pre-Boot Egress Alignment + Kill Switch',
      'arch.gwMeta': 'Remote TCP DNS · No IPv6 · LAN Blocked',
      'arch.protocols': 'Protocols:',
      'eng1.title': 'Driverless Userspace L2 Stack',
      'eng1.desc': 'Consumes QEMU Ethernet frames in-process via gVisor netstack for ARP, DHCP, TCP, UDP, and DNS—requiring zero admin privileges or host drivers.',
      'eng2.title': 'Transparent & Bypass-Proof',
      'eng2.desc': 'Never relies on guest env vars; every TCP connection and DNS lookup from any browser, desktop app, or CLI is enforced at the L2 gateway.',
      'eng3.title': 'Egress-Linked Identity & Runtime Lock',
      'eng3.desc': 'Every boot probes the real egress IP through the VM gateway and auto-matches timezone, locale, and region (persisted and idempotently synced into the Guest); route and identity stay locked while running (409), and Kill Switch fails closed if a proxy drops.',
      'eng4.title': 'Hardware Identity & CoW Storage',
      'eng4.desc': 'Persists real OUI MACs, consumer SMBIOS profiles, AHCI SSD strings, and random hostnames alongside fast qcow2 backing-file clones.',
      'pg.eyebrow': 'AI-FIRST AUTOMATION',
      'pg.title': 'Single-Binary CLI Built for Scripts & AI Agents',
      'pg.sub': 'Global --json output, deterministic exit codes, and built-in popup-free Go SSH. Click a command to inspect real structured responses.',
      'pg.t1': 'Probe WHPX virtualization & local runtime',
      'pg.t2': 'Clone from base template with hardware profile',
      'pg.t3': 'End-to-end sing-box chain latency & egress test',
      'pg.t4': 'Bind while stopped; pre-boot auto-align to egress timezone/locale',
      'pg.t5': 'Freeze customized VM into read-only base image',
      'compare.eyebrow': 'ARCHITECTURAL POSITIONING',
      'compare.title': 'How VMDesk Differs From Other Isolation Architectures',
      'compare.sub': 'Compare kernel boundaries, network enforcement, and automation readiness across common local isolation approaches.',
      'cmp.col0': 'Engineering Dimension',
      'cmp.col2': 'Shared-Kernel / Containers',
      'cmp.col3': 'Headless CLI VM Tools',
      'cmp.col4': 'Browser Sandboxes',
      'cmp.col5': 'Heavy Desktop Hypervisors',
      'cmp.r1': 'Dedicated kernel + arbitrary native desktop apps',
      'cmp.r1v': '✓ Full Desktop',
      'cmp.r1c2': '△ Shared Kernel',
      'cmp.r1c3': '△ Headless Default',
      'cmp.r1c4': '✕ Browser Only',
      'cmp.r2': 'Driverless per-VM L2 gateway + dual-hop proxy',
      'cmp.r2v': '✓ Built-in',
      'cmp.r2c2': '✕ Shared Stack',
      'cmp.r2c3': '✕ Env Vars Only',
      'cmp.r2c4': '△ App-Level Only',
      'cmp.r2c5': '✕ Manual Router VM',
      'cmp.r3': 'Egress-matched identity (pre-boot tz/locale) + runtime lock + Kill Switch',
      'cmp.r3v': '✓ Built-in',
      'cmp.r3c4': '△ Stale Sockets',
      'cmp.r4': 'Consistent hardware profile (MAC / SMBIOS / SSD)',
      'cmp.r4v': '✓ Automated',
      'cmp.r4c4': '△ JS Layer Only',
      'cmp.r4c5': '✕ Manual Hacks',
      'cmp.r5': 'Portable bundle + instant qcow2 template commit',
      'cmp.r5c2': '△ OS-Coupled',
      'cmp.r5c4': '✓ Profiles Only',
      'cmp.r5c5': '△ Heavy Clones',
      'cmp.r6': 'AI-First (global --json CLI + REST + Agent Skill)',
      'cmp.r6v': '✓ Native Design',
      'cmp.r6c2': '△ Ad-hoc Scripts',
      'cmp.r6c3': '△ Basic CLI',
      'qs.eyebrow': 'GET STARTED',
      'qs.title': 'Up and Running in 3 Minutes — GUI, CLI, or AI Agent',
      'qs.tabDesktop': '① Prebuilt Windows Release',
      'qs.tabCli': '② Full CLI Workflow',
      'qs.tabSkill': '③ AI Agent Skill',
      'qs.s1t': 'Download Portable or Installer Build',
      'qs.s1d': 'Grab Setup, single-file Portable, or Green ZIP from GitHub Releases—portable QEMU x86_64 and sing-box are bundled inside.',
      'qs.s2t': 'Pull Verified Ubuntu Base Image',
      'qs.s2d': 'Fetch official Ubuntu 24.04 with automatic SHA256 verification from Base Images, create your first VM, and deploy XFCE4 in one click.',
      'qs.s3t': 'Commit Golden Template & Multi-Route',
      'qs.s3d': 'Freeze your customized setup as a master template, clone workspaces in seconds, and bind per-VM Proxy Profiles with Kill Switch.',
      'code.cli1': '# 1. Check host virtualization & pull SHA256-verified Ubuntu 24.04 image',
      'code.cli2': '# 2. Spawn two isolated desktop workspaces from template in seconds',
      'code.cliProxy': '# 3. Import a subscription or share links; preview with --dry-run, then refresh with --prune',
      'code.cli3': '# 4. Compose dual-hop Proxy Profile, run E2E test, bind while stopped, then boot to auto-align',
      'code.sk1': '# Auto-discovered via .agents/skills.json in this repo, or install globally:',
      'code.sk2': '# Manual copy into local global skills directory:',
      'qs.promptLabel': 'Once installed, hand tasks straight to your AI Agent:',
      'qs.promptQuote': '"Create an isolated sandbox named agent-box from ubuntu-24.04-desktop, route it through profile route-a with Kill Switch enabled, mount this repo read-only, boot it, verify egress isolation, and run the test suite."',
      'qs.viewSkill': 'Read full SKILL.md & API Reference →',
      'rm.eyebrow': 'ROADMAP',
      'rm.title': 'Transparent Engineering Roadmap',
      'rm1.t': 'QEMU + WHPX Core',
      'rm1.d': 'WHPX/TCG auto-fallback, pure-Go ISO9660 cloud-init, SHA256 images & hardware profiles.',
      'rm2.t': 'Desktop & Data Boundaries',
      'rm2.d': 'Multi-tab noVNC client, one-click XFCE4, per-VM sandboxed SFTP & token clipboard.',
      'rm3.t': 'L2 Gateway & Dual-Hop Proxy',
      'rm3.d': 'Per-VM gVisor + sing-box, Profile E2E tests, pre-boot egress alignment & fail-closed Kill Switch.',
      'rm4.t': 'Remote SSH & Live Snapshots',
      'rm4.d': 'Pure-Go SSH tunnel to remote VMDesk hosts, WebSocket audio stream & QMP memory snapshots.',
      'cta.title': 'Bring Hardware-Isolated Desktops Back to Local Windows',
      'cta.desc': '100% open source with architecture docs and automated Windows CI releases. Try it out, open an issue, or star the repo.',
      'cta.btn1': 'Download Latest Release',
      'cta.btn2': 'Open GitHub Repo',
      'footer.design': 'Architecture',
      'footer.roadmap': 'Changelog',
    },
  };

  const SLIDES = [
    {
      src: 'assets/ui-preview-v2.png',
      titleZh: 'VMDesk — 多标签隔离桌面工作台 (noVNC + 集成终端)',
      titleEn: 'VMDesk — Multi-Tab Isolated Desktop (noVNC + Integrated Console)',
    },
    {
      src: 'assets/ui-preview-desktop.png',
      titleZh: 'VMDesk — 单机双跳代理出口对齐与控制抽屉',
      titleEn: 'VMDesk — Per-VM Dual-Hop Proxy, Egress Alignment & Control Drawer',
    },
    {
      src: 'assets/ui-preview-home.png',
      titleZh: 'VMDesk — 多实例工作区总览页',
      titleEn: 'VMDesk — Multi-Workspace Overview Home',
    },
  ];

  const ARCH_STATES = {
    zh: {
      relay: {
        sb1Badge: 'Relay → Exit',
        sb1Path: 'relay-gw → exit-node-a (detour)',
        sb1Meta: 'SOCKS5 / VLESS / Hysteria2',
        exit1Title: '独立公网出口 A',
        exit1Desc: '仅服务 sandbox-a 流量',
        exit1Status: '✓ Zero Cross-Leak',
        sb2Badge: 'Relay → Exit',
        sb2Path: 'relay-gw → exit-node-b (detour)',
        sb2Meta: 'Trojan / VMess / Shadowsocks',
        exit2Title: '独立公网出口 B',
        exit2Desc: '仅服务 sandbox-b 流量',
        exit2Status: '✓ Zero Cross-Leak',
        tag: '双跳链式',
        tagRed: false,
        blocked: false,
        text: '每台 VM 独享独立用户态 L2 网关与 sing-box 实例，出站先经中转节点再由目标出口节点（detour）访问外部网络；所有 DNS 均通过代理 TCP 隧道远端解析，两台工作区之间零共享状态。',
      },
      direct: {
        sb1Badge: 'Direct Exit',
        sb1Path: '单跳直连出口 exit-node-a',
        sb1Meta: '低延迟单跳 · 独立端口',
        exit1Title: '独立公网出口 A',
        exit1Desc: '独立 TCP 与远端 DNS 隧道',
        exit1Status: '✓ Direct Active',
        sb2Badge: 'Direct Exit',
        sb2Path: '单跳直连出口 exit-node-b',
        sb2Meta: '低延迟单跳 · 独立端口',
        exit2Title: '独立公网出口 B',
        exit2Desc: '独立 TCP 与远端 DNS 隧道',
        exit2Status: '✓ Direct Active',
        tag: '单跳直连',
        tagRed: false,
        blocked: false,
        text: '无需中转时可直接绑定单一出口节点：流量依然在每 VM 独立的 gVisor L2 网关层透明拦截，默认阻断 IPv6、屏蔽宿主机私有网段并强制远端 DNS 解析。',
      },
      killswitch: {
        sb1Badge: '开机前出口探测',
        sb1Path: '出口 IP → 匹配时区 / Locale / 地区',
        sb1Meta: 'exit_sync: SG · Asia/Singapore · en_SG.UTF-8',
        exit1Title: 'Guest 身份自动对齐',
        exit1Desc: 'timedatectl + locale 幂等同步 · 运行中锁定',
        exit1Status: '✓ Pre-Boot Aligned',
        sb2Badge: 'Kill Switch 熔断',
        sb2Path: '节点不可达 → 立即丢包断网',
        sb2Meta: '严禁回落宿主机真实网络',
        exit2Title: '出站安全拦截',
        exit2Desc: '宿主机真实 IP 与本地 DNS 零暴露',
        exit2Status: '✕ Host Fallback Blocked',
        tag: 'Fail-Closed 保护',
        tagRed: true,
        blocked: true,
        text: '每次开机前经本 VM 虚拟网关真实探测代理出口，按出口时区与 ISO-2 国家码自动匹配并持久化时区 / 语言 / 地区，SSH 就绪后幂等同步进 Guest；运行中一律锁定线路与身份配置（409），杜绝中途换 IP 触发风控；若代理故障，Kill Switch 自动熔断所有出站与 DNS，绝不回落到宿主机真实网卡。',
      },
    },
    en: {
      relay: {
        sb1Badge: 'Relay → Exit',
        sb1Path: 'relay-gw → exit-node-a (detour)',
        sb1Meta: 'SOCKS5 / VLESS / Hysteria2',
        exit1Title: 'Isolated Egress A',
        exit1Desc: 'Dedicated to sandbox-a',
        exit1Status: '✓ Zero Cross-Leak',
        sb2Badge: 'Relay → Exit',
        sb2Path: 'relay-gw → exit-node-b (detour)',
        sb2Meta: 'Trojan / VMess / Shadowsocks',
        exit2Title: 'Isolated Egress B',
        exit2Desc: 'Dedicated to sandbox-b',
        exit2Status: '✓ Zero Cross-Leak',
        tag: 'Dual-Hop Chain',
        tagRed: false,
        blocked: false,
        text: 'Each VM owns an isolated userspace L2 gateway and dedicated sing-box instance chaining Relay → Exit (detour). DNS resolves strictly over proxy TCP with zero shared state across workspaces.',
      },
      direct: {
        sb1Badge: 'Direct Exit',
        sb1Path: 'Single hop to exit-node-a',
        sb1Meta: 'Low latency · Dedicated port',
        exit1Title: 'Isolated Egress A',
        exit1Desc: 'Dedicated TCP & remote DNS',
        exit1Status: '✓ Direct Active',
        sb2Badge: 'Direct Exit',
        sb2Path: 'Single hop to exit-node-b',
        sb2Meta: 'Low latency · Dedicated port',
        exit2Title: 'Isolated Egress B',
        exit2Desc: 'Dedicated TCP & remote DNS',
        exit2Status: '✓ Direct Active',
        tag: 'Direct Exit',
        tagRed: false,
        blocked: false,
        text: 'Bind directly to an exit node when no relay is needed—still enforced transparently at the per-VM gVisor L2 gateway with IPv6 dropped, host LAN blocked, and remote proxy DNS.',
      },
      killswitch: {
        sb1Badge: 'Pre-Boot Egress Probe',
        sb1Path: 'Egress IP → matched timezone / locale / region',
        sb1Meta: 'exit_sync: SG · Asia/Singapore · en_SG.UTF-8',
        exit1Title: 'Guest Identity Aligned',
        exit1Desc: 'Idempotent timedatectl + locale sync · locked at runtime',
        exit1Status: '✓ Pre-Boot Aligned',
        sb2Badge: 'Kill Switch Active',
        sb2Path: 'Node unreachable → Fail-closed',
        sb2Meta: 'Host fallback strictly blocked',
        exit2Title: 'Egress Safely Dropped',
        exit2Desc: 'Host IP & local DNS stay hidden',
        exit2Status: '✕ Host Fallback Blocked',
        tag: 'Fail-Closed Guard',
        tagRed: true,
        blocked: true,
        text: 'Before every boot the VM\'s own gateway probes the real egress IP and auto-matches timezone, locale, and region tag—persisted to vm.json and idempotently synced into the Guest once SSH is ready. Route and identity stay locked while running (409) to prevent mid-session IP drift. If a proxy fails, Kill Switch fails closed rather than leaking to the host NIC.',
      },
    },
  };

  const PLAYGROUND = {
    doctor: {
      cmd: 'vmdesk doctor --json',
      json: {
        ok: true,
        doctor: {
          qemu_installed: true,
          qemu_version: 'QEMU emulator version 11.1.0',
          whpx_available: true,
          recommended_accel: 'whpx',
          singbox_installed: true,
          images: ['ubuntu-24.04-cloud.img', 'ubuntu-24.04-desktop.qcow2'],
          ready_for_stage1: true,
        },
      },
    },
    create: {
      cmd: 'vmdesk vm create sandbox-a --image ubuntu-24.04-desktop --cpus 4 --memory 4096 --tz UTC --json',
      json: {
        ok: true,
        vm: {
          name: 'sandbox-a',
          base_image: 'ubuntu-24.04-desktop.qcow2',
          cpus: 4,
          memory_mb: 4096,
          hostname: 'desktop-k8m4p2',
          timezone: 'UTC',
          hardware: {
            enabled: true,
            nic_model: 'e1000e',
            mac: '04:d9:f5:6a:21:9c',
            manufacturer: 'ASUSTeK COMPUTER INC.',
            product: 'PRIME B760M-A',
          },
          clipboard: { mode: 'bidirectional' },
        },
      },
    },
    profile: {
      cmd: 'vmdesk proxy profile test route-a --json',
      json: {
        ok: true,
        profile: 'route-a',
        result: {
          ok: true,
          latency_ms: 84,
          ip: '203.0.113.42',
          country: 'SG',
          city: 'Singapore',
          timezone: 'Asia/Singapore',
          tested_at: '2026-12-18T14:20:11Z',
        },
      },
    },
    hotswitch: {
      cmd: 'vmdesk vm start sandbox-a --wait-ssh --json',
      json: {
        ok: true,
        runtime: {
          pid: 41280,
          accel_used: 'whpx',
          ssh_port: 22200,
          vnc_port: 5901,
          desktop_vnc: 15900,
          network_mode: 'netgw',
        },
        exit_sync: {
          matched: true,
          changed: true,
          persisted: true,
          ip: '203.0.113.42',
          country: 'SG',
          city: 'Singapore',
          org: 'AS0 Example',
          timezone: 'Asia/Singapore',
          locale: 'en_SG.UTF-8',
          region: 'SG',
        },
      },
    },
    template: {
      cmd: 'vmdesk vm commit-template sandbox-a --as ubuntu-24.04-toolchain --json',
      json: {
        ok: true,
        template_path: 'E:\\VMDesk\\images\\ubuntu-24.04-toolchain.qcow2',
      },
    },
  };

  function readStoredLang() {
    try {
      return localStorage.getItem('vmdesk-lang') === 'en' ? 'en' : 'zh';
    } catch (_) {
      return 'zh';
    }
  }

  function writeStoredLang(lang) {
    try {
      localStorage.setItem('vmdesk-lang', lang);
    } catch (_) {}
  }

  let currentLang = readStoredLang();
  let currentSlide = 0;
  let currentArchMode = 'relay';
  let currentPg = 'doctor';

  // Auto-play carousel state
  const SLIDE_MS = 5500;
  const prefersReducedMotion =
    typeof window !== 'undefined' &&
    window.matchMedia &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  let slideElapsed = 0;
  let lastTick = performance.now();
  let isPaused = prefersReducedMotion;
  let slideSwapTimer = null;
  let slideFadeTimer = null;

  const langToggle = document.getElementById('langToggle');
  const stageWrapper = document.getElementById('stageWrapper');
  const stageTilt = document.getElementById('stageTilt');
  const stageViewport = document.getElementById('stageViewport');
  const stageImg = document.getElementById('stageImg');
  const stageTitle = document.getElementById('stageTitle');
  const stageCounter = document.getElementById('stageCounter');
  const deckCards = Array.from(document.querySelectorAll('.deck-card'));
  const lightbox = document.getElementById('lightbox');
  const lightboxImg = document.getElementById('lightboxImg');
  const lightboxTitle = document.getElementById('lightboxTitle');

  function formatJsonHtml(obj) {
    const raw = JSON.stringify(obj, null, 2)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;');
    return raw.replace(
      /("(\\u[a-zA-Z0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d+)?)/g,
      (match) => {
        if (/^"/.test(match)) {
          if (/:$/.test(match)) return `<span class="j-key">${match}</span>`;
          return `<span class="j-str">${match}</span>`;
        }
        if (/true|false|null/.test(match)) return `<span class="j-bool">${match}</span>`;
        return `<span class="j-num">${match}</span>`;
      }
    );
  }

  function applyI18n() {
    const dict = I18N[currentLang] || I18N.zh;
    document.documentElement.lang = currentLang === 'zh' ? 'zh-CN' : 'en';
    document.title = dict.pageTitle;
    langToggle.textContent = currentLang === 'zh' ? 'EN' : '中文';

    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const key = el.getAttribute('data-i18n');
      if (dict[key]) el.textContent = dict[key];
    });
    document.querySelectorAll('[data-i18n-html]').forEach((el) => {
      const key = el.getAttribute('data-i18n-html');
      if (dict[key]) el.innerHTML = dict[key];
    });

    updateSlideTitle();
    renderArchState();
  }

  function updateSlideTitle() {
    const s = SLIDES[currentSlide];
    if (!s) return;
    const t = currentLang === 'zh' ? s.titleZh : s.titleEn;
    stageTitle.textContent = t;
    stageCounter.textContent = `0${currentSlide + 1} / 0${SLIDES.length}`;
  }

  function setSlide(idx, resetTimer = true) {
    const next = (idx + SLIDES.length) % SLIDES.length;
    if (resetTimer) slideElapsed = 0;

    deckCards.forEach((card, i) => {
      card.classList.toggle('active', i === next);
      const fill = card.querySelector('.deck-progress-fill');
      if (fill && i !== next) fill.style.transform = 'scaleX(0)';
    });

    if (next !== currentSlide) {
      currentSlide = next;
      const slide = SLIDES[currentSlide];
      if (slideSwapTimer) clearTimeout(slideSwapTimer);
      if (slideFadeTimer) clearTimeout(slideFadeTimer);
      stageImg.classList.add('is-fading');
      slideSwapTimer = setTimeout(() => {
        stageImg.src = slide.src;
        stageImg.onload = () => stageImg.classList.remove('is-fading');
        slideFadeTimer = setTimeout(() => stageImg.classList.remove('is-fading'), 240);
      }, 100);
    }
    updateSlideTitle();
  }

  function tickCarousel(now) {
    if (prefersReducedMotion) return;
    const dt = Math.min(now - lastTick, 100);
    lastTick = now;

    if (!isPaused && lightbox.hidden) {
      slideElapsed += dt;
      const ratio = Math.min(slideElapsed / SLIDE_MS, 1);
      const activeFill = deckCards[currentSlide]?.querySelector('.deck-progress-fill');
      if (activeFill) activeFill.style.transform = `scaleX(${ratio})`;
      if (slideElapsed >= SLIDE_MS) {
        setSlide(currentSlide + 1, true);
      }
    }
    requestAnimationFrame(tickCarousel);
  }

  function renderArchState() {
    const state = (ARCH_STATES[currentLang] || ARCH_STATES.zh)[currentArchMode];
    if (!state) return;

    document.getElementById('sb1Badge').textContent = state.sb1Badge;
    document.getElementById('sb1Path').textContent = state.sb1Path;
    document.getElementById('sb1Meta').textContent = state.sb1Meta;
    document.getElementById('exit1Title').textContent = state.exit1Title;
    document.getElementById('exit1Desc').textContent = state.exit1Desc;
    document.getElementById('exit1Status').textContent = state.exit1Status;

    document.getElementById('sb2Badge').textContent = state.sb2Badge;
    document.getElementById('sb2Path').textContent = state.sb2Path;
    document.getElementById('sb2Meta').textContent = state.sb2Meta;
    document.getElementById('exit2Title').textContent = state.exit2Title;
    document.getElementById('exit2Desc').textContent = state.exit2Desc;
    document.getElementById('exit2Status').textContent = state.exit2Status;

    const sb2BadgeEl = document.getElementById('sb2Badge');
    const sb2NodeEl = document.getElementById('sb2Node');
    const exit2NodeEl = document.getElementById('exit2Node');
    const exitArrow2El = document.getElementById('exitArrow2');
    const expTagEl = document.getElementById('explainerTag');
    const expTextEl = document.getElementById('explainerText');

    sb2BadgeEl.className = `d-tag ${state.blocked ? 'tag-red' : 'tag-amber'}`;
    sb2NodeEl.classList.toggle('state-blocked', state.blocked);
    exit2NodeEl.classList.toggle('state-blocked', state.blocked);
    exitArrow2El.classList.toggle('is-blocked', state.blocked);

    expTagEl.textContent = state.tag;
    expTagEl.classList.toggle('is-red', state.tagRed);
    expTextEl.textContent = state.text;
  }

  function renderPlayground(key) {
    const item = PLAYGROUND[key];
    if (!item) return;
    currentPg = key;
    document.getElementById('pgCommand').textContent = item.cmd;
    document.getElementById('pgOutput').innerHTML = formatJsonHtml(item.json);
    document.querySelectorAll('.pg-item').forEach((btn) => {
      const active = btn.getAttribute('data-pg') === key;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-selected', String(active));
    });
  }

  function openLightbox() {
    const s = SLIDES[currentSlide];
    if (!s) return;
    lightboxImg.src = s.src;
    lightboxTitle.textContent = currentLang === 'zh' ? s.titleZh : s.titleEn;
    lightbox.hidden = false;
    document.body.style.overflow = 'hidden';
  }

  function closeLightbox() {
    lightbox.hidden = true;
    document.body.style.overflow = '';
  }

  // Hover-to-switch & pause auto-carousel
  stageWrapper.addEventListener('mouseenter', () => { isPaused = true; });
  stageWrapper.addEventListener('mouseleave', () => {
    isPaused = false;
    stageTilt.style.transform = '';
  });

  // Subtle 3D tilt on stage bezel
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  if (!reducedMotion) {
    stageTilt.addEventListener('mousemove', (e) => {
      const r = stageTilt.getBoundingClientRect();
      const px = (e.clientX - r.left) / r.width - 0.5;
      const py = (e.clientY - r.top) / r.height - 0.5;
      const rotY = (px * 3.6).toFixed(2);
      const rotX = (-py * 2.6).toFixed(2);
      stageTilt.style.transform = `rotateX(${rotX}deg) rotateY(${rotY}deg)`;
    });
    stageTilt.addEventListener('mouseleave', () => {
      stageTilt.style.transform = '';
    });
  }

  // Hover or click on deck cards switches slide immediately
  deckCards.forEach((card, idx) => {
    card.addEventListener('mouseenter', () => setSlide(idx, true));
    card.addEventListener('click', () => setSlide(idx, true));
  });

  document.getElementById('stagePrev').addEventListener('click', () => setSlide(currentSlide - 1, true));
  document.getElementById('stageNext').addEventListener('click', () => setSlide(currentSlide + 1, true));
  document.getElementById('stageZoom').addEventListener('click', openLightbox);
  stageViewport.addEventListener('click', openLightbox);
  stageViewport.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      openLightbox();
    }
  });
  document.getElementById('lightboxBackdrop').addEventListener('click', closeLightbox);
  document.getElementById('lightboxClose').addEventListener('click', closeLightbox);
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && !lightbox.hidden) closeLightbox();
  });

  // Spotlight radial highlight on use-case cards
  document.querySelectorAll('.spotlight-card').forEach((card) => {
    card.addEventListener('mousemove', (e) => {
      const r = card.getBoundingClientRect();
      card.style.setProperty('--mx', `${e.clientX - r.left}px`);
      card.style.setProperty('--my', `${e.clientY - r.top}px`);
    });
  });

  // Architecture mode toggles
  document.querySelectorAll('.dark-pill').forEach((btn) => {
    btn.addEventListener('click', () => {
      const mode = btn.getAttribute('data-mode');
      if (!mode || mode === currentArchMode) return;
      currentArchMode = mode;
      document.querySelectorAll('.dark-pill').forEach((b) => {
        const active = b === btn;
        b.classList.toggle('active', active);
        b.setAttribute('aria-selected', String(active));
      });
      renderArchState();
    });
  });

  // Playground tabs & copy
  document.querySelectorAll('.pg-item').forEach((btn) => {
    btn.addEventListener('click', () => renderPlayground(btn.getAttribute('data-pg')));
  });

  document.getElementById('pgCopyBtn').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    const item = PLAYGROUND[currentPg];
    if (!item) return;
    try {
      await navigator.clipboard.writeText(item.cmd);
      const dict = I18N[currentLang] || I18N.zh;
      btn.textContent = dict['common.copied'];
      setTimeout(() => {
        btn.textContent = (I18N[currentLang] || I18N.zh)['common.copyCmd'];
      }, 1800);
    } catch (_) {}
  });

  // Quick start tabs
  document.querySelectorAll('.qs-tab').forEach((btn) => {
    btn.addEventListener('click', () => {
      const target = btn.getAttribute('data-qs');
      document.querySelectorAll('.qs-tab').forEach((b) => {
        const active = b === btn;
        b.classList.toggle('active', active);
        b.setAttribute('aria-selected', String(active));
      });
      document.querySelectorAll('.qs-panel').forEach((panel) => {
        panel.classList.toggle('active', panel.id === `panel-${target}`);
      });
    });
  });

  // Generic copy buttons
  document.querySelectorAll('[data-copy]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const id = btn.getAttribute('data-copy');
      const el = document.getElementById(id);
      if (!el) return;
      try {
        await navigator.clipboard.writeText(el.innerText.trim());
        const dict = I18N[currentLang] || I18N.zh;
        const origKey = btn.getAttribute('data-i18n') || 'common.copy';
        btn.textContent = dict['common.copied'];
        setTimeout(() => {
          btn.textContent = (I18N[currentLang] || I18N.zh)[origKey];
        }, 1800);
      } catch (_) {}
    });
  });

  // Language toggle
  langToggle.addEventListener('click', () => {
    currentLang = currentLang === 'zh' ? 'en' : 'zh';
    writeStoredLang(currentLang);
    applyI18n();
  });

  // Init
  renderPlayground('doctor');
  applyI18n();
  if (!prefersReducedMotion) {
    requestAnimationFrame(tickCarousel);
  }
})();
