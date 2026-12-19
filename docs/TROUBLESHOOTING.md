# VMDesk 排障手册 (Troubleshooting)

> 面向开发者与开源用户的常见问题自助排查指南。排查前请先执行 `vmdesk doctor --json` 获取宿主机环境体检结果。

---

## 1. 启动偏慢（约 30–50 秒）且 `doctor` 提示 `recommended_accel: tcg`

**原因**：Windows 已开启或未开启「Windows 虚拟机监控程序平台」，或主板 BIOS 中的 **Intel VT-x / AMD-V (SVM)** 未启用，VMDesk 自动降级为多线程软件模拟 `tcg,thread=multi`。

**处理步骤**：
1. 在 Windows 「启用或关闭 Windows 功能」中勾选 **Windows 虚拟机监控程序平台 (Windows Hypervisor Platform)** 并重启。
2. 进入主板 BIOS/UEFI（可在 Windows「设置 → 系统 → 恢复 → 高级启动 → 立即重新启动 → 疑难解答 → 高级选项 → UEFI 固件设置」直接进入）：
   - Intel 平台：开启 `Intel Virtualization Technology` / `VT-x` / `VMX`
   - AMD 平台：开启 `SVM Mode` / `AMD-V`
3. 保存重启后**无需修改任何 VMDesk 配置**，`vmdesk` 会在下次启动时自动探测并切换至 WHPX 硬件加速（冷启动可降至 ~8–12 秒）。

---

## 2. 虚拟机启动失败或一直等待 SSH 超时

**排查命令**：
```powershell
vmdesk vm status <name> --json
vmdesk vm logs <name> --type qemu --tail 80 --json
vmdesk vm logs <name> --type serial --tail 120 --json
```

**常见原因**：
- **母镜像未下载完整**：检查 `images/` 目录下是否存在 `.part` 残留文件，重新运行 `vmdesk image pull ubuntu-24.04 --json` 触发 SHA256 校验。
- **端口冲突或后台残留进程**：确认 `127.0.0.1:17890` 未被其他程序占用，必要时执行 `vmdesk vm stop <name> --force --json`。
- **首启 cloud-init 未完成**：TCG 模式下首次引导初始化耗时较长，观察 `serial` 日志直到出现 `login:` 提示符。
- **WHPX 内核启动异常**：若 `serial` 日志在开机数秒内出现 `AVX detected but unusable`、`invalid opcode` 或 `watchdog: BUG: soft lockup`，请确认已升级至修复 WHPX CPU 标志后的最新 `vmdesk.exe`（WHPX 下需使用 `-cpu qemu64,+ssse3,+sse4.1,+sse4.2,+popcnt,-svm`）。

---

## 3. 开启代理后无法访问网页（Kill Switch 生效）

**设计行为**：VMDesk 默认开启 **Fail-Closed Kill Switch**——当上游节点不可达、鉴权失败或 TLS 握手出错时，网关会直接丢弃流量而**绝不回落宿主机真实网络**。

**排查步骤**：
1. 运行端到端测试定位原因：
   ```powershell
   vmdesk proxy status <name> --json
   vmdesk proxy test <name> --json
   ```
2. 检查该实例的代理运行日志：`instances/<name>/singbox.log`。
3. 核对节点服务器地址、端口、协议类型与凭据；若使用双跳链路（`relay -> exit`），先单独测试中转节点是否可达。

---

## 4. 桌面画面黑屏或 noVNC 无法连接

1. 确认目标实例已安装桌面环境（或由桌面母镜像派生）；纯 Cloud Image 需先执行 `vmdesk vm provision-desktop <name> --json`。
2. 检查守护进程健康状态：`Invoke-RestMethod http://127.0.0.1:17890/api/health`。
3. 通过内置 SSH 检查 Guest 内 TigerVNC 服务状态：
   ```powershell
   vmdesk --json vm exec <name> -- "systemctl status display-vnc.service --no-pager || pgrep -af Xtigervnc"
   ```

---

## 5. 共享目录 `/mnt/host` 为空或不可写

1. 通过 `vmdesk mount list <name> --json` 确认挂载条目是否存在及 `read_only` 状态。
2. 若在 VM 运行期间通过 CLI 新增挂载，需通知 Daemon 立即同步：
   ```powershell
   Invoke-RestMethod -Method Post http://127.0.0.1:17890/api/vms/<name>/mounts/sync
   ```
3. 确认宿主机目标目录存在且未被安全软件拦截。

---

## 6. 开机后时区 / 语言未按出口对齐，或运行中改配置返回 409

**设计行为**：
- `direct` / `relay` 模式的实例每次开机前都会经本 VM 的虚拟网关真实探测出口 IP，并按出口时区与 ISO-2 国家码自动匹配 `timezone` / `locale` / `region_tag`，写入 `instances/<name>/vm.json`；SSH 就绪后幂等同步进 Guest（`timedatectl`、`/etc/default/locale`、`/etc/profile.d/99-vmdesk-locale.sh`、`~/.vnc/xstartup`），仅在值变化时重启一次桌面会话。`system`（系统直连）模式不探测、不自动匹配。
- 代理线路 / Kill Switch、时区、语言、地区标签与算力在运行或启动中一律返回 `409 Conflict`，属于预期锁定。

**排查步骤**：
1. 查看启动响应里是否返回 `exit_sync_warning`（探测失败或落盘失败会在此提示，配置保持原值不阻断开机）。
2. 在宿主机确认线路本身可用：`vmdesk proxy profile test <profile> --json`；出口探测依赖 `ipinfo.io` 与备用 `ip-api.com`，出口节点被这两家拒绝时会回退为沿用已有配置。
3. 若确需手动指定，请先 `vmdesk vm stop <name> --json`，再在客户端「设置」抽屉保存，或调用 REST API：
   ```powershell
   Invoke-RestMethod -Method Put -Uri http://127.0.0.1:17890/api/vms/<name>/config -ContentType 'application/json' `
     -Body '{"timezone":"UTC","locale":"en_US.UTF-8","region_tag":"US"}'
   ```
4. 在 Guest 内核对实际值：`vmdesk --json vm exec <name> -- "timedatectl show -p Timezone --value; grep ^LANG= /etc/default/locale"`。

---

## 7. 提交 Issue 前推荐附带的信息

请在提交 Bug Report 时提供（**切勿粘贴代理密码、节点密钥或 `config.json`**）：
- `vmdesk doctor --json` 输出
- 对应实例的 `vmdesk vm logs <name> --type qemu --tail 80` 与 `serial` 末尾日志
- 复现步骤与预期行为
