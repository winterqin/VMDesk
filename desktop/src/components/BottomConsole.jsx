import React, { useEffect, useRef, useState } from 'react';
import {
  ChevronUp,
  ChevronDown,
  Terminal,
  FileText,
  Monitor,
  Shield,
  FolderOpen,
  Clipboard,
  Cpu,
  Send,
  Trash2,
  RefreshCw,
} from 'lucide-react';
import { api } from '../api.js';
import VncScreen from './VncScreen.jsx';

const QUICK_COMMANDS = [
  {
    label: '查出口 IP',
    cmd: 'curl -fsS --max-time 8 https://ipinfo.io/json || curl -fsS --max-time 8 http://ip-api.com/json',
  },
  {
    label: '查共享目录',
    cmd: 'ls -la /mnt/host && mount | grep sshfs || true',
  },
  {
    label: '查硬件伪装',
    cmd: 'cat /sys/class/dmi/id/sys_vendor /sys/class/dmi/id/product_name && lsblk -o NAME,SIZE,MODEL,SERIAL && ip -brief addr',
  },
  {
    label: '一键装 Chrome',
    cmd: 'wget -qO /tmp/chrome.deb https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb && sudo apt-get update -qq && sudo apt-get install -y /tmp/chrome.deb && rm -f /tmp/chrome.deb && google-chrome --version',
  },
];

export default function BottomConsole({
  vm,
  open,
  onToggleOpen,
  activeTab,
  onChangeTab,
  proxyLabel,
  onOpenDrawer,
  onCycleClipboard,
}) {
  const [height, setHeight] = useState(235);
  const [cmdInput, setCmdInput] = useState('');
  const [runningCmd, setRunningCmd] = useState(false);
  const [termLog, setTermLog] = useState('');
  const [serialLog, setSerialLog] = useState('');
  const termEndRef = useRef(null);
  const draggingRef = useRef(false);

  // 拖拽调整底部控制台高度
  useEffect(() => {
    function onMove(e) {
      if (!draggingRef.current) return;
      const next = Math.min(500, Math.max(150, window.innerHeight - e.clientY - 34));
      setHeight(next);
    }
    function onUp() {
      draggingRef.current = false;
    }
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
    return () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
  }, []);

  // 展开“启动日志”时定时拉取最新串口日志
  useEffect(() => {
    if (!open || activeTab !== 'logs' || !vm) return;
    let stop = false;
    const load = async () => {
      try {
        const res = await api.getLogs(vm.name, 'serial');
        if (!stop) setSerialLog(res.content || '（暂无启动日志）');
      } catch (_) {}
    };
    load();
    const t = setInterval(load, 2500);
    return () => {
      stop = true;
      clearInterval(t);
    };
  }, [open, activeTab, vm?.name, vm?.state]);

  async function runCmd(commandText) {
    const c = (commandText ?? cmdInput).trim();
    if (!c || !vm || vm.state !== 'running') return;
    setRunningCmd(true);
    setTermLog((prev) => `${prev ? prev + '\n' : ''}$ ${c}\n`);
    if (commandText === undefined) setCmdInput('');
    try {
      const res = await api.execVM(vm.name, c, 300);
      const out = [res.stdout, res.stderr, res.error].filter(Boolean).join('\n').trim() || '(执行完成，无输出)';
      setTermLog((prev) => `${prev}${out}\n`);
    } catch (err) {
      setTermLog((prev) => `${prev}[错误] ${err.message}\n`);
    } finally {
      setRunningCmd(false);
      setTimeout(() => termEndRef.current?.scrollIntoView({ behavior: 'smooth' }), 50);
    }
  }

  const clipMode = vm?.config?.clipboard?.mode || 'bidirectional';
  const clipText =
    clipMode === 'bidirectional' ? '剪贴板: 双向' : clipMode === 'host-to-guest' ? '剪贴板: 仅本机→VM' : '剪贴板: 已隔离';
  const clipTone = clipMode === 'off' ? 'amber' : 'green';
  const accelUsed = vm?.runtime?.accel_used || vm?.config?.accel || 'auto';
  const mountCount = vm?.config?.mounts?.length || 0;

  return (
    <div className="bottom-dock">
      {open && (
        <div
          className="resize-grip"
          title="上下拖拽调整控制台高度"
          onMouseDown={() => {
            draggingRef.current = true;
          }}
        />
      )}

      {/* 展开后的控制台抽屉 */}
      {open && vm && (
        <div className="console-drawer" style={{ height }}>
          <div className="console-tabs">
            <div style={{ display: 'flex', gap: 4 }}>
              <button
                className={`console-tab-btn ${activeTab === 'terminal' ? 'active' : ''}`}
                onClick={() => onChangeTab('terminal')}
              >
                <Terminal size={13} /> 快捷终端
              </button>
              <button
                className={`console-tab-btn ${activeTab === 'logs' ? 'active' : ''}`}
                onClick={() => onChangeTab('logs')}
              >
                <FileText size={13} /> 启动日志
              </button>
              <button
                className={`console-tab-btn ${activeTab === 'vga' ? 'active' : ''}`}
                onClick={() => onChangeTab('vga')}
              >
                <Monitor size={13} /> 原生 VGA 控制台
              </button>
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              {activeTab === 'terminal' &&
                QUICK_COMMANDS.map((q) => (
                  <button
                    key={q.label}
                    className="btn btn-sm"
                    disabled={vm.state !== 'running' || runningCmd}
                    onClick={() => runCmd(q.cmd)}
                  >
                    {q.label}
                  </button>
                ))}
              {activeTab === 'terminal' && termLog && (
                <button className="btn btn-ghost btn-sm" onClick={() => setTermLog('')} title="清空输出">
                  <Trash2 size={12} />
                </button>
              )}
              {activeTab === 'logs' && (
                <button
                  className="btn btn-ghost btn-sm"
                  onClick={async () => {
                    const res = await api.getLogs(vm.name, 'serial');
                    setSerialLog(res.content || '');
                  }}
                >
                  <RefreshCw size={12} /> 刷新
                </button>
              )}
            </div>
          </div>

          {activeTab === 'terminal' && (
            <div className="console-body">
              <div className="term-output mono">
                {termLog ||
                  `# 已连接 ${vm.name}（用户: ${vm.config.username || 'alex'}，sudo -i 免密切 root）。\n# 在下方输入任意 Linux 命令按回车执行，或点击上方快捷按钮一键检测/安装软件。`}
                <div ref={termEndRef} />
              </div>
              <form
                className="term-input-row"
                onSubmit={(e) => {
                  e.preventDefault();
                  runCmd();
                }}
              >
                <input
                  className="input mono"
                  placeholder={vm.state === 'running' ? '输入 Linux 命令按回车执行，例如 ls -la /mnt/host ...' : '请先启动工作区后再执行命令'}
                  value={cmdInput}
                  disabled={vm.state !== 'running' || runningCmd}
                  onChange={(e) => setCmdInput(e.target.value)}
                />
                <button
                  type="submit"
                  className="btn btn-primary btn-sm"
                  disabled={vm.state !== 'running' || runningCmd || !cmdInput.trim()}
                >
                  <Send size={12} /> {runningCmd ? '执行中' : '运行'}
                </button>
              </form>
            </div>
          )}

          {activeTab === 'logs' && (
            <div className="console-body">
              <pre className="term-output mono">{serialLog || '暂无串口启动日志。'}</pre>
            </div>
          )}

          {activeTab === 'vga' && (
            <div className="console-body" style={{ padding: 6 }}>
              {vm.state === 'running' ? (
                <VncScreen vmName={vm.name} target="console" compact />
              ) : (
                <div style={{ padding: 24, textAlign: 'center', color: 'var(--text-muted)' }}>
                  工作区未运行，启动后可在此查看底层 BIOS / tty1 硬件控制台。
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* 34px 常驻安全仪表盘底栏 */}
      <div className="status-bar">
        <div className="status-group">
          <button className="status-chip" onClick={onToggleOpen}>
            {open ? <ChevronDown size={13} /> : <ChevronUp size={13} />}
            <span>{open ? '收起控制台' : '展开控制台 / 终端'}</span>
          </button>
          {vm && (
            <span style={{ color: 'var(--text-muted)', fontSize: 11.5 }}>
              {vm.state === 'running' ? `● ${vm.name} 运行中` : `○ ${vm.name} 已停止`}
              {vm.config?.timezone ? ` · ${vm.config.timezone}` : ''}
            </span>
          )}
        </div>

        {vm && (
          <div className="status-group">
            <button
              className={`status-chip ${vm.config?.proxy?.mode && vm.config.proxy.mode !== 'system' ? 'green' : ''}`}
              onClick={() => onOpenDrawer('proxy')}
              title="点击切换代理出口"
            >
              <Shield size={12} /> {proxyLabel}
            </button>
            <button
              className="status-chip"
              onClick={() => onOpenDrawer('share')}
              title="点击管理实时共享目录"
            >
              <FolderOpen size={12} /> 共享目录 ({mountCount})
            </button>
            <button
              className={`status-chip ${clipTone}`}
              onClick={onCycleClipboard}
              title="点击一键切换剪贴板模式：双向同步 → 仅本机→VM → 完全隔离"
            >
              <Clipboard size={12} /> {clipText}
            </button>
            <span
              className={`status-chip ${accelUsed === 'whpx' ? 'green' : 'amber'}`}
              style={{ cursor: 'default' }}
              title={accelUsed === 'whpx' ? 'WHPX 硬件加速已启用' : '当前为 TCG 软加速，开启 BIOS VT-x 后自动满速'}
            >
              <Cpu size={12} /> {accelUsed.toUpperCase()}
            </span>
          </div>
        )}
      </div>
    </div>
  );
}
