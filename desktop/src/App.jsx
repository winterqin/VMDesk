import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Sun,
  Home,
  Monitor,
  Globe,
  Layers,
  Activity,
  Plus,
  Play,
  Square,
  RefreshCw,
  Shield,
  FolderOpen,
  Sliders,
  Download,
  PanelLeftClose,
  PanelLeftOpen,
  X,
  Cpu,
} from 'lucide-react';
import { api } from './api.js';
import VncScreen from './components/VncScreen.jsx';
import CreateVmModal from './components/CreateVmModal.jsx';
import ProxyPoolView from './components/ProxyPoolView.jsx';
import ImagesView from './components/ImagesView.jsx';
import DoctorView from './components/DoctorView.jsx';
import BottomConsole from './components/BottomConsole.jsx';
import WorkspaceDrawer from './components/WorkspaceDrawer.jsx';

export default function App() {
  const [navSection, setNavSection] = useState('vms'); // vms | proxies | images | doctor
  const [treeOpen, setTreeOpen] = useState(true);
  const [drawerMode, setDrawerMode] = useState(null); // null | proxy | display | share | settings

  const [doctor, setDoctor] = useState(null);
  const [images, setImages] = useState([]);
  const [vms, setVms] = useState([]);
  const [proxyNodes, setProxyNodes] = useState({});
  const [proxyProfiles, setProxyProfiles] = useState({});

  // VMware 风格顶部多标签页：默认停留在「主页」总览，完全由用户手动选择要打开/启动的 VM
  const [openTabs, setOpenTabs] = useState([]);
  const [selectedName, setSelectedName] = useState(''); // '' 表示停在「主页」总览

  // 上下分栏之底部控制台
  const [consoleOpen, setConsoleOpen] = useState(false);
  const [consoleTab, setConsoleTab] = useState('terminal'); // terminal | logs | vga

  // 桌面就绪检测与开机计时
  const [desktopReadyMap, setDesktopReadyMap] = useState({});
  const [gatewayDetached, setGatewayDetached] = useState(false);
  const [bootSeconds, setBootSeconds] = useState(0);
  const [reconnectNonce, setReconnectNonce] = useState(0);

  // 新建弹窗 & 任务提示
  const [createModalImg, setCreateModalImg] = useState(null); // null=关, ''=默认, 'xxx.qcow2'=指定模板
  const [busyMsg, setBusyMsg] = useState('');
  const [toast, setToast] = useState('');
  const [provJob, setProvJob] = useState(null);

  const rfbRef = useRef(null);
  const lastHostClipRef = useRef('');
  const lastGuestSeqRef = useRef(0);

  const selectedVM = vms.find((v) => v.name === selectedName) || null;
  const runningCount = vms.filter((v) => v.state === 'running').length;

  const notify = useCallback((msg) => {
    setToast(msg);
    setTimeout(() => setToast((cur) => (cur === msg ? '' : cur)), 4200);
  }, []);

  const selectVM = useCallback((name) => {
    if (!name) return;
    setSelectedName(name);
    setOpenTabs((tabs) => (tabs.includes(name) ? tabs : [...tabs, name]));
    setNavSection('vms');
  }, []);

  const closeTab = useCallback(
    (name, e) => {
      e?.stopPropagation();
      setOpenTabs((tabs) => {
        const next = tabs.filter((t) => t !== name);
        if (selectedName === name) {
          setSelectedName(next[next.length - 1] || '');
        }
        return next;
      });
    },
    [selectedName]
  );

  const refreshAll = useCallback(async () => {
    try {
      const [docRes, imgRes, vmRes, nodeRes, profRes] = await Promise.all([
        api.doctor(),
        api.listImages(),
        api.listVMs(),
        api.listProxyNodes(),
        api.listProxyProfiles().catch(() => ({ profiles: {} })),
      ]);
      setDoctor(docRes.doctor);
      setImages(imgRes.images || []);
      const list = vmRes.vms || [];
      setVms(list);
      setProxyNodes(nodeRes.nodes || {});
      setProxyProfiles(profRes.profiles || {});

      setOpenTabs((tabs) => tabs.filter((t) => list.some((v) => v.name === t)));
      setSelectedName((cur) => (cur && list.some((v) => v.name === cur) ? cur : ''));
      // 同步清理已关机/异常退出 VM 的桌面就绪缓存，防止外部 CLI 重启后跳过 /vnc-ready 探测
      setDesktopReadyMap((prev) => {
        let changed = false;
        const next = { ...prev };
        for (const v of list) {
          if (v.state !== 'running' && next[v.name]) {
            next[v.name] = false;
            changed = true;
          }
        }
        return changed ? next : prev;
      });
    } catch (_) {}
  }, []);

  useEffect(() => {
    refreshAll();
    const timer = setInterval(refreshAll, 4000);
    const onReconn = () => setReconnectNonce((n) => n + 1);
    const onForceDesktop = () => {
      setDesktopReadyMap((prev) => ({ ...prev, [selectedName]: true }));
      setReconnectNonce((n) => n + 1);
    };
    window.addEventListener('vmdesk:reconnect-vnc', onReconn);
    window.addEventListener('vmdesk:force-connect-desktop', onForceDesktop);
    return () => {
      clearInterval(timer);
      window.removeEventListener('vmdesk:reconnect-vnc', onReconn);
      window.removeEventListener('vmdesk:force-connect-desktop', onForceDesktop);
    };
  }, [refreshAll, selectedName]);

  // 检测当前选中 VM 桌面 (5901) 与虚拟网关是否就绪
  const isSelectedDesktopReady = Boolean(desktopReadyMap[selectedName]);
  useEffect(() => {
    if (!selectedVM || selectedVM.state !== 'running') {
      setBootSeconds(0);
      setGatewayDetached(false);
      if (selectedVM?.name) {
        setDesktopReadyMap((prev) =>
          prev[selectedVM.name] ? { ...prev, [selectedVM.name]: false } : prev
        );
      }
      return;
    }
    let stopped = false;
    const probe = async () => {
      try {
        // 桌面已就绪后不再重复探测 VNC 端口，避免无意义连接与 TIME_WAIT 堆积
        const [vRes, dRes] = await Promise.all([
          isSelectedDesktopReady ? Promise.resolve(null) : api.vncReady(selectedVM.name),
          api.getVM(selectedVM.name).catch(() => null),
        ]);
        if (stopped) return;
        const netMode = dRes?.status?.runtime?.network_mode;
        const gwActive = dRes?.gateway?.active;
        if (netMode === 'netgw' && gwActive === false) {
          setGatewayDetached(true);
        } else {
          setGatewayDetached(false);
        }
        if (vRes) {
          setDesktopReadyMap((prev) => {
            if (prev[selectedVM.name] === vRes.desktop_ready) return prev;
            if (vRes.desktop_ready) setReconnectNonce((n) => n + 1);
            return { ...prev, [selectedVM.name]: vRes.desktop_ready };
          });
        }
      } catch (err) {
        if (!stopped && String(err?.message || '').includes('unknown vm action')) {
          setDesktopReadyMap((prev) => ({ ...prev, [selectedVM.name]: true }));
        }
      }
    };
    probe();
    const tProbe = setInterval(probe, isSelectedDesktopReady ? 5000 : 2200);
    const tSec = isSelectedDesktopReady
      ? null
      : setInterval(() => {
          setBootSeconds((s) => s + 1);
        }, 1000);
    return () => {
      stopped = true;
      clearInterval(tProbe);
      if (tSec) clearInterval(tSec);
    };
  }, [selectedVM?.name, selectedVM?.state, isSelectedDesktopReady]);

  // 轮询桌面安装任务
  useEffect(() => {
    if (!provJob || provJob.state !== 'running') return;
    const t = setInterval(async () => {
      try {
        const res = await api.getJob(provJob.id);
        setProvJob(res.job);
        if (res.job.state !== 'running') {
          refreshAll();
          if (res.job.state === 'done') {
            notify(`工作区 ${res.job.vm} 桌面安装完成，正在自动切入画面`);
            setDesktopReadyMap((p) => ({ ...p, [res.job.vm]: true }));
            setReconnectNonce((n) => n + 1);
          } else {
            notify(`桌面安装失败: ${res.job.error}`);
          }
        }
      } catch (_) {}
    }, 3000);
    return () => clearInterval(t);
  }, [provJob, refreshAll, notify]);

  // Electron 本机剪贴板 ↔ 当前选中 VM 实时同步
  useEffect(() => {
    if (!selectedVM || selectedVM.state !== 'running') return;
    const mode = selectedVM.config.clipboard?.mode || 'bidirectional';
    if (mode === 'off') return;
    const bridge = window.vmdeskDesktop;
    const timer = setInterval(async () => {
      try {
        if (bridge?.readClipboard) {
          const curHost = await bridge.readClipboard();
          if (curHost && curHost !== lastHostClipRef.current) {
            lastHostClipRef.current = curHost;
            await api.setClipboardText(selectedVM.name, curHost);
          }
        }
        const res = await api.getClipboard(selectedVM.name);
        if (
          mode === 'bidirectional' &&
          res.entry?.source === 'guest' &&
          res.entry?.seq > lastGuestSeqRef.current &&
          res.entry?.text
        ) {
          lastGuestSeqRef.current = res.entry.seq;
          lastHostClipRef.current = res.entry.text;
          if (bridge?.writeClipboard) {
            await bridge.writeClipboard(res.entry.text);
          }
        }
      } catch (_) {}
    }, 900);
    return () => clearInterval(timer);
  }, [selectedVM?.name, selectedVM?.state, selectedVM?.config?.clipboard?.mode]);

  async function handleStart(name) {
    const target = vms.find((v) => v.name === name);
    const willProbeExit =
      !!target?.config?.proxy?.profile_name ||
      ['direct', 'relay'].includes(target?.config?.proxy?.mode);
    setBusyMsg(willProbeExit ? `正在启动 ${name}（开机前检测出口并对齐时区/语言）...` : `正在启动 ${name}...`);
    setBootSeconds(0);
    setDesktopReadyMap((p) => ({ ...p, [name]: false }));
    try {
      const res = await api.startVM(name, { wait_ssh: false });
      await refreshAll();
      setReconnectNonce((n) => n + 1);
      if (res?.exit_sync_warning) {
        notify(`${res.exit_sync_warning}，正在启动 ${name}`);
      } else if (res?.exit_sync?.matched) {
        const es = res.exit_sync;
        notify(`已按出口 ${es.ip}${es.country ? ` (${es.country})` : ''} 自动匹配时区 ${es.timezone} · 语言 ${es.locale}，正在启动桌面`);
      } else {
        notify(`已启动 ${name}，桌面就绪后将自动显示`);
      }
    } catch (err) {
      notify(`启动失败: ${err.message}`);
    } finally {
      setBusyMsg('');
    }
  }

  async function handleStop(name) {
    setBusyMsg(`正在关闭 ${name}...`);
    try {
      await api.stopVM(name, false);
      setDesktopReadyMap((p) => ({ ...p, [name]: false }));
      await refreshAll();
      notify(`已关机 ${name}`);
    } catch (err) {
      notify(`关机失败: ${err.message}`);
    } finally {
      setBusyMsg('');
    }
  }

  async function handleCycleClipboard() {
    if (!selectedVM) return;
    const order = ['bidirectional', 'host-to-guest', 'off'];
    const cur = selectedVM.config.clipboard?.mode || 'bidirectional';
    const next = order[(order.indexOf(cur) + 1) % order.length];
    const labels = { bidirectional: '双向同步', 'host-to-guest': '仅本机 → 虚拟机', off: '完全隔离（已关闭）' };
    try {
      await api.setClipboardMode(selectedVM.name, next);
      await refreshAll();
      notify(`剪贴板已切换为：${labels[next]}`);
    } catch (err) {
      notify(`切换失败: ${err.message}`);
    }
  }

  function toggleDrawer(targetMode) {
    setDrawerMode((cur) => (cur === targetMode ? null : targetMode));
  }

  function proxyLabelOf(vm) {
    const p = vm?.config?.proxy || {};
    if (p.mode !== 'system' && p.profile_name) return p.profile_name;
    if (p.mode === 'relay') return `${p.relay_node || '?'} → ${p.exit_node || '?'}`;
    if (p.mode === 'direct') return `出口: ${p.exit_node || '?'}`;
    return '系统直连';
  }

  return (
    <div className="shell">
      {/* 最左侧 64px 暖燕麦色导航轨 */}
      <nav className="nav-rail">
        <div className="rail-logo" title="VMDesk 轻量隔离桌面工作区">
          <Sun size={21} strokeWidth={2.2} />
        </div>

        <button
          className={`rail-btn ${navSection === 'vms' ? 'active' : ''}`}
          onClick={() => setNavSection('vms')}
          title="工作区（虚拟机列表与桌面）"
        >
          <Monitor size={19} />
          <span>工作区</span>
          {runningCount > 0 && <span className="rail-badge">{runningCount}</span>}
        </button>

        <button
          className={`rail-btn ${navSection === 'proxies' ? 'active' : ''}`}
          onClick={() => setNavSection('proxies')}
          title="全局代理节点池（中转与出口）"
        >
          <Globe size={19} />
          <span>代理池</span>
        </button>

        <button
          className={`rail-btn ${navSection === 'images' ? 'active' : ''}`}
          onClick={() => setNavSection('images')}
          title="母镜像模板库"
        >
          <Layers size={19} />
          <span>母镜像</span>
        </button>

        <div style={{ flex: 1 }} />

        <button
          className={`rail-btn ${navSection === 'doctor' ? 'active' : ''}`}
          onClick={() => setNavSection('doctor')}
          title="系统体检、WHPX 加速指南与 AI CLI"
        >
          <Activity size={19} />
          <span>体检</span>
          {doctor && !doctor.whpx_available && <span className="rail-badge warn">!</span>}
        </button>
      </nav>

      {/* 页面 1：工作区（VMware 风格：可折叠设备树 + 顶部多标签 + 超大桌面 + 底部可折叠控制台） */}
      {navSection === 'vms' && (
        <>
          {treeOpen && (
            <aside className="vm-tree">
              <div className="tree-header">
                <span className="tree-title">我的工作区 ({vms.length})</span>
                <button
                  className="btn btn-primary btn-sm"
                  onClick={() => setCreateModalImg('')}
                  title="新建隔离工作区"
                >
                  <Plus size={13} /> 新建
                </button>
              </div>

              <div className="tree-list">
                {vms.map((vm) => (
                  <div
                    key={vm.name}
                    className={`tree-item ${vm.name === selectedName ? 'selected' : ''}`}
                    onClick={() => selectVM(vm.name)}
                  >
                    <div className="tree-item-top">
                      <div className="tree-item-name">
                        <span className={`dot ${vm.state}`} />
                        <span>{vm.name}</span>
                      </div>
                      {vm.config.region_tag && (
                        <span className="pill amber">{vm.config.region_tag}</span>
                      )}
                    </div>
                    <div className="tree-item-sub">
                      <span>{vm.config.cpus}C/{Math.round(vm.config.memory_mb / 1024)}G</span>
                      <span>·</span>
                      <span style={{ color: vm.config.proxy?.mode && vm.config.proxy.mode !== 'system' ? 'var(--green)' : undefined }}>
                        {proxyLabelOf(vm)}
                      </span>
                    </div>
                  </div>
                ))}

                {vms.length === 0 && (
                  <div style={{ padding: 20, textAlign: 'center', color: 'var(--text-muted)', fontSize: 12 }}>
                    还没有工作区，点右上角「新建」即可创建你的第一个隔离桌面。
                  </div>
                )}
              </div>
            </aside>
          )}

          <div className="stage-col">
            {/* VMware 同款顶部多标签页 */}
            <div className="tab-strip">
              <button
                className="btn btn-ghost btn-sm"
                style={{ marginBottom: 3, marginRight: 2 }}
                onClick={() => setTreeOpen((v) => !v)}
                title={treeOpen ? '收起工作区列表（更大桌面视野）' : '展开工作区列表'}
              >
                {treeOpen ? <PanelLeftClose size={14} /> : <PanelLeftOpen size={14} />}
              </button>

              {/* VMware 固定首标签：主页总览（手动选择启动任意 VM） */}
              <div
                className={`vm-tab ${selectedName === '' ? 'active' : ''}`}
                onClick={() => {
                  setSelectedName('');
                  setDrawerMode(null);
                }}
              >
                <Home size={13} />
                <span>主页</span>
              </div>

              {openTabs.map((tName) => {
                const tvm = vms.find((v) => v.name === tName);
                if (!tvm) return null;
                return (
                  <div
                    key={tName}
                    className={`vm-tab ${tName === selectedName ? 'active' : ''}`}
                    onClick={() => setSelectedName(tName)}
                  >
                    <span className={`dot ${tvm.state}`} />
                    <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {tName}
                    </span>
                    {tvm.config.region_tag && (
                      <span style={{ fontSize: 10, color: 'var(--amber)', fontWeight: 700 }}>
                        {tvm.config.region_tag}
                      </span>
                    )}
                    <button className="tab-close" onClick={(e) => closeTab(tName, e)}>
                      <X size={11} />
                    </button>
                  </div>
                );
              })}

              <button
                className="btn btn-ghost btn-sm"
                style={{ marginBottom: 3 }}
                onClick={() => setCreateModalImg('')}
                title="新建工作区"
              >
                <Plus size={13} />
              </button>
            </div>

            {/* 极简顶部工具栏（仅在选中某台 VM 标签页时显示，主页保持清爽） */}
            {selectedVM && (
              <header className="toolbar">
                <div className="toolbar-group">
                  {selectedVM.state !== 'running' ? (
                    <button
                      className="btn btn-green btn-sm"
                      onClick={() => handleStart(selectedVM.name)}
                      disabled={!!busyMsg}
                    >
                      <Play size={13} /> 启动
                    </button>
                  ) : (
                    <>
                      <button
                        className="btn btn-danger btn-sm"
                        onClick={() => handleStop(selectedVM.name)}
                        disabled={!!busyMsg}
                      >
                        <Square size={12} /> 关机
                      </button>
                      <button
                        className="btn btn-sm"
                        onClick={() => setReconnectNonce((n) => n + 1)}
                        title="重新连接桌面画面"
                      >
                        <RefreshCw size={12} /> 刷新画面
                      </button>
                      <button
                        className="btn btn-sm"
                        onClick={() => rfbRef.current?.sendCtrlAltDel?.()}
                      >
                        Ctrl+Alt+Del
                      </button>
                      {!selectedVM.config.desktop_installed && (
                        <button
                          className="btn btn-primary btn-sm"
                          onClick={async () => {
                            const res = await api.provisionDesktop(selectedVM.name);
                            setProvJob(res.job);
                            notify(`开始为 ${selectedVM.name} 安装桌面环境`);
                          }}
                          disabled={provJob?.state === 'running'}
                        >
                          <Download size={12} /> {provJob?.state === 'running' ? '正在装桌面...' : '一键装桌面'}
                        </button>
                      )}
                    </>
                  )}
                </div>

                <div className="toolbar-group">
                  <button
                    className={`btn btn-sm ${drawerMode === 'proxy' ? 'btn-active' : ''}`}
                    onClick={() => toggleDrawer('proxy')}
                  >
                    <Shield size={13} /> 代理线路
                  </button>
                  <button
                    className={`btn btn-sm ${drawerMode === 'display' ? 'btn-active' : ''}`}
                    onClick={() => toggleDrawer('display')}
                  >
                    <Monitor size={13} /> 显示分辨率
                  </button>
                  <button
                    className={`btn btn-sm ${drawerMode === 'share' ? 'btn-active' : ''}`}
                    onClick={() => toggleDrawer('share')}
                  >
                    <FolderOpen size={13} /> 共享目录
                  </button>
                  <button
                    className={`btn btn-sm ${drawerMode === 'settings' ? 'btn-active' : ''}`}
                    onClick={() => toggleDrawer('settings')}
                  >
                    <Sliders size={13} /> 实例设置
                  </button>
                </div>
              </header>
            )}

            {/* 中间核心区域：上下分栏（上桌面 + 下可折叠控制台）+ 右侧按需滑出抽屉 */}
            <div className="center-row">
              <div className="split-vertical">
                <main className="desktop-stage">
                  {selectedVM && selectedVM.state === 'running' && gatewayDetached ? (
                    <div className="stopped-stage">
                      <div style={{ fontSize: 17, fontWeight: 700, color: 'var(--amber)' }}>
                        该工作区的虚拟网关已断开（后台服务曾重启）
                      </div>
                      <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', maxWidth: 460 }}>
                        虚拟机进程仍在运行，但旧的虚拟网络通道已随上次关闭窗口断开，因此桌面和网络暂时无法接入。点击下方按钮一键重启即可立刻恢复：
                      </div>
                      <button
                        className="btn btn-primary"
                        disabled={!!busyMsg}
                        onClick={async () => {
                          await handleStop(selectedVM.name);
                          await handleStart(selectedVM.name);
                        }}
                      >
                        <RefreshCw size={14} /> 一键重启恢复桌面与网络
                      </button>
                    </div>
                  ) : selectedVM && selectedVM.state === 'running' ? (
                    <VncScreen
                      vmName={selectedVM.name}
                      target={selectedVM.config.desktop_installed ? 'desktop' : 'console'}
                      desktopReady={selectedVM.config.desktop_installed ? isSelectedDesktopReady : true}
                      bootSeconds={bootSeconds}
                      displayCfg={selectedVM.config.display}
                      reconnectNonce={reconnectNonce}
                      onReadyRef={rfbRef}
                      onShowLogs={() => {
                        setConsoleOpen(true);
                        setConsoleTab('logs');
                      }}
                    />
                  ) : selectedVM ? (
                    <div className="stopped-stage">
                      <div
                        style={{
                          width: 56,
                          height: 56,
                          borderRadius: 16,
                          background: 'var(--accent-soft)',
                          color: 'var(--accent)',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                        }}
                      >
                        <Monitor size={28} />
                      </div>
                      <div style={{ fontSize: 19, fontWeight: 700 }}>{selectedVM.name}</div>
                      <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', maxWidth: 460 }}>
                        独立隔离桌面工作区 · 可自由安装任意浏览器与 AI Desktop，所有软件和登录状态永久保留。
                      </div>

                      <div className="summary-grid">
                        <div className="metric-card">
                          <div className="metric-label">网络与出口</div>
                          <div className="metric-val">{proxyLabelOf(selectedVM)}</div>
                        </div>
                        <div className="metric-card">
                          <div className="metric-label">系统时区与用户</div>
                          <div className="metric-val">
                            {selectedVM.config.timezone} · <span className="mono">{selectedVM.config.username || 'alex'}</span>
                          </div>
                        </div>
                        <div className="metric-card">
                          <div className="metric-label">硬件伪装</div>
                          <div className="metric-val">
                            {selectedVM.config.hardware?.product || '标准'} · {selectedVM.config.hardware?.nic_model}
                          </div>
                        </div>
                      </div>

                      <div style={{ display: 'flex', gap: 10, marginTop: 6 }}>
                        <button
                          className="btn btn-green"
                          style={{ padding: '9px 22px', fontSize: 13.5 }}
                          onClick={() => handleStart(selectedVM.name)}
                          disabled={!!busyMsg}
                        >
                          <Play size={15} /> 启动工作区
                        </button>
                        <button className="btn" onClick={() => toggleDrawer('proxy')}>
                          <Shield size={14} /> 选择代理出口
                        </button>
                      </div>

                      {doctor && !doctor.whpx_available && (
                        <button
                          className="status-chip amber"
                          style={{ marginTop: 4 }}
                          onClick={() => setNavSection('doctor')}
                        >
                          <Cpu size={12} /> 检测到 BIOS VT-x 未开启，点击查看 3 步提速指南（开机提速 5 倍）
                        </button>
                      )}
                    </div>
                  ) : (
                    <div className="page-view" style={{ padding: '18px 20px' }}>
                      <div className="page-inner" style={{ maxWidth: 960 }}>
                        <div className="page-header">
                          <div>
                            <div className="page-title">工作区主页</div>
                            <div className="page-desc">
                              打开 VMDesk 不会自动启动任何虚拟机。点击下方任意工作区卡片，手动选择启动或进入桌面。
                            </div>
                          </div>
                          <button className="btn btn-primary" onClick={() => setCreateModalImg('')}>
                            <Plus size={14} /> 新建隔离工作区
                          </button>
                        </div>

                        {vms.length === 0 ? (
                          <div className="card" style={{ alignItems: 'center', padding: 40, textAlign: 'center' }}>
                            <Sun size={36} color="var(--accent)" />
                            <div style={{ fontSize: 16, fontWeight: 700 }}>还没有创建工作区</div>
                            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                              点击右上角「新建隔离工作区」，可一键基于带桌面母镜像创建不同国家出口的独立环境。
                            </div>
                          </div>
                        ) : (
                          <div className="grid-2">
                            {vms.map((vm) => (
                              <div key={vm.name} className="card" style={{ gap: 10 }}>
                                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                                    <span className={`dot ${vm.state}`} />
                                    <span style={{ fontSize: 15, fontWeight: 700 }}>{vm.name}</span>
                                    {vm.config.region_tag && (
                                      <span className="pill amber">{vm.config.region_tag}</span>
                                    )}
                                  </div>
                                  <span className={`pill ${vm.state === 'running' ? 'green' : ''}`}>
                                    {vm.state === 'running' ? '运行中' : '已停止'}
                                  </span>
                                </div>

                                <div style={{ fontSize: 12, color: 'var(--text-secondary)', display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                                  <span>{vm.config.cpus}C / {Math.round(vm.config.memory_mb / 1024)}GB</span>
                                  <span>·</span>
                                  <span>时区: {vm.config.timezone}</span>
                                  <span>·</span>
                                  <span>代理: {proxyLabelOf(vm)}</span>
                                </div>

                                <div style={{ display: 'flex', gap: 8, marginTop: 2 }}>
                                  {vm.state === 'running' ? (
                                    <>
                                      <button className="btn btn-primary btn-sm" onClick={() => selectVM(vm.name)}>
                                        <Monitor size={13} /> 进入桌面
                                      </button>
                                      <button className="btn btn-danger btn-sm" onClick={() => handleStop(vm.name)}>
                                        <Square size={12} /> 关机
                                      </button>
                                    </>
                                  ) : (
                                    <>
                                      <button
                                        className="btn btn-green btn-sm"
                                        disabled={!!busyMsg}
                                        onClick={async () => {
                                          selectVM(vm.name);
                                          await handleStart(vm.name);
                                        }}
                                      >
                                        <Play size={13} /> 启动并打开
                                      </button>
                                      <button className="btn btn-sm" onClick={() => selectVM(vm.name)}>
                                        查看配置
                                      </button>
                                    </>
                                  )}
                                </div>
                              </div>
                            ))}
                          </div>
                        )}
                      </div>
                    </div>
                  )}
                </main>

                {/* 底部可折叠控制台 + 34px 常驻安全仪表盘（仅在进入具体 VM 标签时显示） */}
                {selectedVM && (
                  <BottomConsole
                    vm={selectedVM}
                    open={consoleOpen}
                    onToggleOpen={() => setConsoleOpen((o) => !o)}
                    activeTab={consoleTab}
                    onChangeTab={setConsoleTab}
                    proxyLabel={proxyLabelOf(selectedVM)}
                    onOpenDrawer={toggleDrawer}
                    onCycleClipboard={handleCycleClipboard}
                  />
                )}
              </div>

              {/* 右侧按需滑出的轻量抽屉（平时收起，把 90% 画面留给桌面） */}
              {drawerMode && (
                <WorkspaceDrawer
                  mode={drawerMode}
                  vm={selectedVM}
                  proxyProfiles={proxyProfiles}
                  onClose={() => setDrawerMode(null)}
                  onRefresh={refreshAll}
                  onGoProxyPool={() => {
                    setDrawerMode(null);
                    setNavSection('proxies');
                  }}
                  onDeleted={(name) => {
                    setDrawerMode(null);
                    closeTab(name);
                    refreshAll();
                  }}
                  onCloned={(newName) => {
                    setDrawerMode(null);
                    selectVM(newName);
                  }}
                  notify={notify}
                />
              )}
            </div>
          </div>
        </>
      )}

      {/* 页面 2：全局代理池（成品代理线路 + 底层节点库） */}
      {navSection === 'proxies' && (
        <ProxyPoolView
          nodes={proxyNodes}
          profiles={proxyProfiles}
          onRefresh={refreshAll}
          notify={notify}
        />
      )}

      {/* 页面 3：母镜像模板库（独立菜单页） */}
      {navSection === 'images' && (
        <ImagesView
          images={images}
          onRefresh={refreshAll}
          notify={notify}
          onCreateFromImage={(imgName) => {
            setCreateModalImg(imgName);
          }}
        />
      )}

      {/* 页面 4：系统体检与加速指南 */}
      {navSection === 'doctor' && <DoctorView doctor={doctor} onRefresh={refreshAll} />}

      {/* 悬浮柔和消息条 */}
      {(busyMsg || toast || provJob?.state === 'running') && (
        <div className="toast-float">
          <span>
            {busyMsg ||
              (provJob?.state === 'running' ? `正在为 ${provJob.vm} 安装轻量桌面环境...` : toast)}
          </span>
        </div>
      )}

      {/* 新建工作区弹窗 */}
      {createModalImg !== null && (
        <CreateVmModal
          images={images}
          initialImage={createModalImg}
          onClose={() => setCreateModalImg(null)}
          onCreate={async (payload) => {
            await api.createVM(payload);
            await refreshAll();
            selectVM(payload.name);
            notify(`已创建工作区 ${payload.name}`);
          }}
        />
      )}
    </div>
  );
}
