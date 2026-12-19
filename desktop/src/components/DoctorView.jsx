import React, { useState } from 'react';
import {
  CheckCircle2,
  AlertTriangle,
  Cpu,
  Terminal,
  Copy,
  Check,
  RefreshCw,
} from 'lucide-react';

export default function DoctorView({ doctor, onRefresh }) {
  const [copied, setCopied] = useState('');

  function copy(k, txt) {
    if (window.vmdeskDesktop?.writeClipboard) {
      window.vmdeskDesktop.writeClipboard(txt);
    } else {
      navigator.clipboard?.writeText(txt);
    }
    setCopied(k);
    setTimeout(() => setCopied(''), 1500);
  }

  const cliList = [
    {
      k: 'doctor',
      title: '环境体检（JSON 输出）',
      cmd: `E:\\VMDesk\\bin\\vmdesk.exe doctor --json`,
    },
    {
      k: 'create',
      title: '基于桌面母镜像新建隔离工作区（自定义普通用户名）',
      cmd: `E:\\VMDesk\\bin\\vmdesk.exe vm create work-us --image ubuntu-24.04-desktop --user alex --tz America/Los_Angeles --region US --json`,
    },
    {
      k: 'exec',
      title: '远程在指定虚拟机内执行 Linux 命令（AI 装软件/排障）',
      cmd: `E:\\VMDesk\\bin\\vmdesk.exe vm exec work-us --json -- "uname -a && curl -s https://ipinfo.io/json"`,
    },
    {
      k: 'proxy',
      title: '关机后切换「中转 → 出口」双层代理（下次开机前自动匹配出口时区/语言）',
      cmd: `E:\\VMDesk\\bin\\vmdesk.exe proxy set work-us --mode relay --relay relay-a --exit exit-a --kill-switch --json`,
    },
  ];

  return (
    <div className="page-view">
      <div className="page-inner">
        <div className="page-header">
          <div>
            <div className="page-title">系统体检与加速指南</div>
            <div className="page-desc">检查虚拟化引擎、硬件加速（WHPX / BIOS VT-x）、代理内核与 AI 命令行接口状态。</div>
          </div>
          <button className="btn" onClick={onRefresh}>
            <RefreshCw size={13} /> 重新检测
          </button>
        </div>

        <div className="grid-3">
          <div className="card">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <span style={{ fontWeight: 700 }}>QEMU 虚拟化引擎</span>
              <CheckCircle2 size={17} color={doctor?.qemu_installed ? 'var(--green)' : 'var(--red)'} />
            </div>
            <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
              {doctor?.qemu_version || '未安装'}
            </div>
          </div>

          <div className="card">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <span style={{ fontWeight: 700 }}>WHPX 硬件加速</span>
              {doctor?.whpx_available ? (
                <CheckCircle2 size={17} color="var(--green)" />
              ) : (
                <AlertTriangle size={17} color="var(--amber)" />
              )}
            </div>
            <div style={{ fontSize: 12, color: doctor?.whpx_available ? 'var(--green)' : 'var(--amber)' }}>
              {doctor?.whpx_available ? '已激活硬件直通满速' : '当前为 TCG 软加速（BIOS VT-x 未开启）'}
            </div>
          </div>

          <div className="card">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <span style={{ fontWeight: 700 }}>sing-box 双层代理核</span>
              <CheckCircle2 size={17} color={doctor?.singbox_installed ? 'var(--green)' : 'var(--red)'} />
            </div>
            <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
              {doctor?.singbox_installed ? '已就绪（独立 gVisor 虚拟网关）' : '未安装'}
            </div>
          </div>
        </div>

        {/* 若 BIOS VT-x 未开启，给出清晰提速卡片 */}
        {doctor && !doctor.whpx_available && (
          <div className="card" style={{ borderColor: '#e2c588', background: '#fdf7e7' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 700, fontSize: 14, color: 'var(--amber)' }}>
              <Cpu size={18} /> 开启 BIOS Intel VT-x 后，启动与桌面流畅度可提速 5~10 倍
            </div>
            <div style={{ fontSize: 12.5, color: 'var(--text-primary)' }}>
              当前 Windows 的 <span className="mono">HypervisorPlatform</span> 已经开好，只需要重启电脑进主板 BIOS 把 CPU 虚拟化开关打开，
              之后无需修改 VMDesk 任何配置，下次开机就会自动切到 <b>WHPX 硬件加速</b>（冷启动约 8~12 秒）：
            </div>
            <div className="grid-3">
              <div className="card-subtle">
                <div style={{ fontWeight: 700 }}>第 1 步 · 进入 BIOS</div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                  重启电脑，开机亮屏时连续按 <span className="mono">Del</span> 或 <span className="mono">F2</span> 进入主板 BIOS。
                </div>
              </div>
              <div className="card-subtle">
                <div style={{ fontWeight: 700 }}>第 2 步 · 开启虚拟化</div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                  找到 <span className="mono">CPU Configuration / OC</span> → 将{' '}
                  <b>Intel Virtualization Technology (VT-x / VMX)</b> 设为 <b>Enabled</b>。
                </div>
              </div>
              <div className="card-subtle">
                <div style={{ fontWeight: 700 }}>第 3 步 · 保存重启</div>
                <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                  按 <span className="mono">F10</span> 保存退出进系统，回来点右上角「重新检测」显示绿勾即生效。
                </div>
              </div>
            </div>
          </div>
        )}

        {/* AI / 脚本自动化 CLI 速查 */}
        <div className="card">
          <div style={{ fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6 }}>
            <Terminal size={15} color="var(--accent)" /> AI 与自动化 CLI 接口速查（支持全局 --json）
          </div>
          <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
            你或 AI Agent 可直接通过命令行批量创建工作区、远程在虚拟机内安装软件、热切双层代理，无需手工点界面：
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {cliList.map((item) => (
              <div key={item.k} className="card-subtle" style={{ gap: 5 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span style={{ fontSize: 12, fontWeight: 600 }}>{item.title}</span>
                  <button className="btn btn-sm" onClick={() => copy(item.k, item.cmd)}>
                    {copied === item.k ? <Check size={12} /> : <Copy size={12} />} {copied === item.k ? '已复制' : '复制'}
                  </button>
                </div>
                <div className="term-output mono" style={{ flex: 'none', padding: '7px 10px' }}>
                  {item.cmd}
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
