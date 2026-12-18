# AGENTS.md — VMDesk 开发与操作约定

本目录为 `E:\VMDesk`（Windows 轻量隔离虚拟机与桌面工作区项目）。

## 核心原则

1. **优先使用 `vmdesk.exe` CLI**：所有实例管理、镜像操作、代理切换、文件挂载与剪贴板配置均通过 `E:\VMDesk\bin\vmdesk.exe` 执行，自动化调用务必附加 `--json` 解析结果，不要手改 `instances\<name>\run.json`。
2. **端口与进程隔离**：运行时 QEMU 与依赖工具统一放在 `E:\VMDesk\runtime\`，不依赖或污染系统全局环境变量；所有子进程均带 `CREATE_NO_WINDOW`，SSH 命令执行走纯 Go 内置 SSH 客户端（不拉起外部 cmd/ssh.exe）。
3. **WHPX 加速策略**：`accel` 默认 `auto`，启动时自动检测 `WinHvPlatform.dll` (`WHvGetCapability(HypervisorPresent)`)；若 BIOS Intel VT-x 未开启则自动降级 `tcg,thread=multi` 并在输出与 UI 中明确提示。
4. **真机证据优先**：每次改动后端、QEMU 参数、桌面客户端或网络代理，必须实机启动验证并检查日志（`instances\<name>\serial.log`、`qemu.log`）。
5. **敏感信息保护**：代理节点密码/密钥仅保存在本地配置目录（不提交、不写入文档或示例日志）。

## 常用编译与测试命令

```powershell
# 编译 Go 核心 CLI / Daemon
cd E:\VMDesk\core
go build -o E:\VMDesk\bin\vmdesk.exe .\cmd\vmdesk

# 环境体检
E:\VMDesk\bin\vmdesk.exe doctor --json

# 启动守护进程
E:\VMDesk\bin\vmdesk.exe daemon --addr 127.0.0.1:17890

# 启动桌面客户端（开发模式）
cd E:\VMDesk\desktop
pnpm dev
```
