import React, { useEffect, useState } from 'react';
import {
  X,
  ArrowRight,
  Globe,
  FolderOpen,
  Plus,
  Trash2,
  RefreshCw,
  Shield,
  Copy,
  Layers,
  Eye,
  EyeOff,
  CheckCircle2,
  ExternalLink,
  Monitor,
  Zap,
  Cpu,
  Lock,
} from 'lucide-react';
import { api } from '../api.js';

const RES_PRESETS = [
  { label: '1024×640 极速', w: 1024, h: 640 },
  { label: '1280×720 720P', w: 1280, h: 720 },
  { label: '1280×800', w: 1280, h: 800 },
  { label: '1366×768 笔记本', w: 1366, h: 768 },
  { label: '1440×900', w: 1440, h: 900 },
  { label: '1920×1080 1080P', w: 1920, h: 1080 },
];

const TZ_PRESETS = [
  'UTC',
  'America/New_York',
  'America/Los_Angeles',
  'Europe/London',
  'Asia/Jakarta',
  'Asia/Singapore',
  'Asia/Tokyo',
  'Asia/Seoul',
];

const LOCALE_PRESETS = [
  'en_US.UTF-8',
  'en_GB.UTF-8',
  'id_ID.UTF-8',
  'en_SG.UTF-8',
  'ja_JP.UTF-8',
  'ko_KR.UTF-8',
  'zh_CN.UTF-8',
  'zh_TW.UTF-8',
  'de_DE.UTF-8',
  'fr_FR.UTF-8',
];

export default function WorkspaceDrawer({
  mode, // 'proxy' | 'display' | 'share' | 'settings'
  vm,
  proxyProfiles,
  onClose,
  onRefresh,
  onGoProxyPool,
  onDeleted,
  onCloned,
  notify,
}) {
  // 代理选择状态（'' = 系统直连，'__legacy__' = 未匹配线路的旧直连/双跳配置）
  const [selectedProfile, setSelectedProfile] = useState('');
  const [killSwitch, setKillSwitch] = useState(true);
  const [testingIP, setTestingIP] = useState(false);
  const [ipInfo, setIpInfo] = useState(null);
  const [ipRawError, setIpRawError] = useState('');

  // 显示与分辨率设置
  const [resMode, setResMode] = useState('auto');
  const [resW, setResW] = useState(1280);
  const [resH, setResH] = useState(720);
  const [quality, setQuality] = useState('balanced');
  const [scaleMode, setScaleMode] = useState('fit');
  const [optimizing, setOptimizing] = useState(false);

  // 硬件资源、时区、语言与地区
  const [cpus, setCpus] = useState(4);
  const [memoryMB, setMemoryMB] = useState(4096);
  const [timezone, setTimezone] = useState('UTC');
  const [locale, setLocale] = useState('en_US.UTF-8');
  const [regionTag, setRegionTag] = useState('');

  // 运维状态
  const [showPwd, setShowPwd] = useState(false);
  const [cloneName, setCloneName] = useState('');
  const [cloneTZ, setCloneTZ] = useState('America/New_York');
  const [cloneRegion, setCloneRegion] = useState('US');
  const [templateName, setTemplateName] = useState('ubuntu-24.04-custom');
  const [busy, setBusy] = useState(false);

  // 同步代理选择与 Kill Switch 状态（仅依赖 VM 代理与线路库，不重置未保存的硬件/克隆表单）
  useEffect(() => {
    if (!vm) return;
    const p = vm.config.proxy || {};
    if (!p.mode || p.mode === 'system') {
      setSelectedProfile('');
    } else if (p.profile_name && proxyProfiles?.[p.profile_name]) {
      setSelectedProfile(p.profile_name);
    } else {
      const matched = Object.values(proxyProfiles || {}).find(
        (prof) => prof.mode === p.mode && prof.exit_node === p.exit_node && (prof.relay_node || '') === (p.relay_node || '')
      );
      setSelectedProfile(matched?.name || '__legacy__');
    }
    setKillSwitch(p.kill_switch !== false);
  }, [
    vm?.name,
    vm?.config?.proxy?.profile_name,
    vm?.config?.proxy?.mode,
    vm?.config?.proxy?.exit_node,
    vm?.config?.proxy?.relay_node,
    vm?.config?.proxy?.kill_switch,
    proxyProfiles,
  ]);

  // 同步显示设置
  useEffect(() => {
    if (!vm) return;
    const d = vm.config.display || {};
    setResMode(d.resolution_mode || 'auto');
    setResW(d.width || 1280);
    setResH(d.height || 720);
    setQuality(d.quality || 'balanced');
    setScaleMode(d.scale_mode || 'fit');
  }, [
    vm?.name,
    vm?.config?.display?.resolution_mode,
    vm?.config?.display?.width,
    vm?.config?.display?.height,
    vm?.config?.display?.quality,
    vm?.config?.display?.scale_mode,
  ]);

  // 同步硬件/时区/语言/地区设置
  useEffect(() => {
    if (!vm) return;
    setCpus(vm.config.cpus || 4);
    setMemoryMB(vm.config.memory_mb || 4096);
    setTimezone(vm.config.timezone || 'UTC');
    setLocale(vm.config.locale || 'en_US.UTF-8');
    setRegionTag(vm.config.region_tag || '');
  }, [vm?.name, vm?.config?.cpus, vm?.config?.memory_mb, vm?.config?.timezone, vm?.config?.locale, vm?.config?.region_tag]);

  // 切换 VM 时重置克隆名与出口检测结果
  useEffect(() => {
    if (!vm) return;
    setCloneName(`${vm.name}-copy`);
    setIpInfo(null);
    setIpRawError('');
  }, [vm?.name]);

  if (!vm || !mode) return null;

  const profileList = Object.values(proxyProfiles || {}).sort((a, b) => a.name.localeCompare(b.name));
  const isRunning = vm.state === 'running';
  const boundProfile = selectedProfile ? proxyProfiles?.[selectedProfile] : null;
  const effectiveProxyMode = boundProfile?.mode || vm.config.proxy?.mode || 'system';
  // 仅 direct/relay 代理模式会在开机前检测出口并自动对齐时区/语言，系统直连不参与
  const autoMatchOnBoot = effectiveProxyMode === 'direct' || effectiveProxyMode === 'relay';

  async function applyProxyProfile(profName, nextKillSwitch = killSwitch) {
    if (isRunning) {
      notify('虚拟机运行中，已锁定代理/IP 与 Kill Switch，请先关机后再修改');
      return;
    }
    const prevProfile = selectedProfile;
    const prevKS = killSwitch;
    let payload;
    if (!profName) {
      payload = {
        profile_name: '',
        mode: 'system',
        relay_node: '',
        exit_node: '',
        kill_switch: nextKillSwitch,
        block_ipv6: vm.config.proxy?.block_ipv6 !== false,
        remote_dns: true,
      };
    } else if (profName === '__legacy__') {
      const cur = vm.config.proxy || {};
      payload = {
        profile_name: '',
        mode: cur.mode || 'direct',
        relay_node: cur.relay_node || '',
        exit_node: cur.exit_node || '',
        kill_switch: nextKillSwitch,
        block_ipv6: cur.block_ipv6 !== false,
        remote_dns: true,
      };
    } else {
      const prof = proxyProfiles?.[profName];
      if (!prof) {
        notify(`代理线路「${profName}」不存在或已被删除，请刷新代理池`);
        return;
      }
      payload = {
        profile_name: profName,
        mode: prof.mode,
        relay_node: prof.relay_node || '',
        exit_node: prof.exit_node,
        kill_switch: nextKillSwitch,
        block_ipv6: vm.config.proxy?.block_ipv6 !== false,
        remote_dns: true,
      };
    }

    setSelectedProfile(profName);
    setKillSwitch(nextKillSwitch);
    try {
      const res = await api.setVMProxy(vm.name, payload);
      await onRefresh();
      if (profName === prevProfile && nextKillSwitch !== prevKS) {
        notify(`Kill Switch 已${nextKillSwitch ? '开启' : '关闭'}`);
      } else {
        notify(
          profName
            ? `已切换至代理线路「${profName}」（下次开机前自动匹配出口时区与语言）`
            : '已切换为系统直连'
        );
      }
    } catch (err) {
      setSelectedProfile(prevProfile);
      setKillSwitch(prevKS);
      notify(`更新代理策略失败: ${err.message}`);
    }
  }

  async function runExitCheck() {
    setTestingIP(true);
    setIpInfo(null);
    setIpRawError('');
    try {
      const res = await api.testVMProxy(vm.name);
      if (!res.ok || !res.result) {
        setIpRawError(res.stderr || res.error || '无法连接出口检测接口（KillSwitch 生效或代理不可达）');
      } else {
        try {
          const parsed = JSON.parse(res.result);
          setIpInfo({
            ip: parsed.ip || parsed.query || '-',
            country: parsed.country || parsed.countryCode || '-',
            city: parsed.city || parsed.region || '-',
            org: parsed.org || parsed.isp || '-',
            tz: parsed.timezone || '-',
          });
        } catch {
          setIpRawError(res.result);
        }
      }
    } catch (err) {
      setIpRawError(err.message);
    } finally {
      setTestingIP(false);
    }
  }

  async function saveDisplay(overrides = {}) {
    const nextDisplay = {
      resolution_mode: overrides.resolution_mode ?? resMode,
      width: Number(overrides.width ?? resW),
      height: Number(overrides.height ?? resH),
      quality: overrides.quality ?? quality,
      scale_mode: overrides.scale_mode ?? scaleMode,
      performance_mode: vm.config.display?.performance_mode || false,
    };
    try {
      const res = await api.updateVMConfig(vm.name, { display: nextDisplay });
      await onRefresh();
      const liveText = res.applied_live?.length
        ? `（已实时生效：${res.applied_live.join(', ')}）`
        : res.live_warnings?.length
          ? `（已保存，实时生效提示：${res.live_warnings.join('; ')}）`
          : '（配置已保存）';
      notify(`显示设置已更新 ${liveText}`);
    } catch (err) {
      notify(`保存显示设置失败: ${err.message}`);
    }
  }

  async function handleOptimizeDesktop() {
    setOptimizing(true);
    try {
      await api.optimizeDesktop(vm.name);
      await onRefresh();
      notify('已关闭 XFCE 窗口阴影特效并写入 Firefox 流畅加速配置（重启 Firefox 后效果更佳）');
    } catch (err) {
      notify(`优化失败: ${err.message}`);
    } finally {
      setOptimizing(false);
    }
  }

  async function saveHardwareAndTZ() {
    if (isRunning) {
      notify('虚拟机运行中，已锁定算力、时区、语言与地区，请先关机后再修改');
      return;
    }
    try {
      await api.updateVMConfig(vm.name, {
        cpus: Number(cpus),
        memory_mb: Number(memoryMB),
        timezone,
        locale,
        region_tag: regionTag.trim().toUpperCase(),
      });
      await onRefresh();
      notify('算力、时区与语言配置已保存（下次启动时自动同步进系统）');
    } catch (err) {
      notify(`保存失败: ${err.message}`);
    }
  }

  async function handleAddMount() {
    let hostPath = null;
    if (window.vmdeskDesktop?.pickFolder) {
      hostPath = await window.vmdeskDesktop.pickFolder();
    } else {
      hostPath = window.prompt('请输入 Windows 本机目录路径：', `E:\\VMDesk\\shared\\${vm.name}`);
    }
    if (!hostPath) return;
    const base = hostPath.split(/[\\/]/).filter(Boolean).pop() || 'folder';
    try {
      await api.addMount(vm.name, {
        host_path: hostPath,
        guest_path: `/mnt/host/${base}`,
        read_only: false,
      });
      await onRefresh();
      notify(`已实时挂载 ${hostPath} → /mnt/host/${base}`);
    } catch (err) {
      notify(`挂载失败: ${err.message}`);
    }
  }

  async function handleClone() {
    if (vm.state === 'running') {
      notify('请先关机再克隆工作区');
      return;
    }
    setBusy(true);
    try {
      await api.cloneVM(vm.name, {
        dst_name: cloneName.trim(),
        timezone: cloneTZ,
        region_tag: cloneRegion,
      });
      await onRefresh();
      notify(`已克隆出独立新工作区 ${cloneName.trim()}（已生成全新硬件标识）`);
      onCloned?.(cloneName.trim());
    } catch (err) {
      notify(`克隆失败: ${err.message}`);
    } finally {
      setBusy(false);
    }
  }

  async function handleCommit() {
    if (vm.state === 'running') {
      notify('请先关机再固化母镜像');
      return;
    }
    setBusy(true);
    try {
      const res = await api.commitTemplate(vm.name, templateName.trim());
      await onRefresh();
      notify(`母镜像固化完成：${res.template_path}`);
    } catch (err) {
      notify(`固化失败: ${err.message}`);
    } finally {
      setBusy(false);
    }
  }

  const titleMap = {
    proxy: '选择代理线路',
    display: '显示分辨率与流畅度',
    share: '实时目录共享',
    settings: '算力、时区与实例管理',
  };

  const tzMismatch =
    ipInfo?.tz && ipInfo.tz !== '-' && vm.config.timezone && ipInfo.tz !== vm.config.timezone;

  return (
    <aside className="side-drawer">
      <div className="drawer-header">
        <span>{titleMap[mode]}</span>
        <button className="btn btn-ghost btn-sm" onClick={onClose}>
          <X size={15} />
        </button>
      </div>

      <div className="drawer-body">
        {/* 1) 选择全局已配置的代理线路（运行中严格锁定，仅启动前可修改） */}
        {mode === 'proxy' && (
          <>
            {isRunning && (
              <div
                className="list-row"
                style={{
                  borderColor: 'var(--amber)',
                  background: '#fdf4dc',
                  color: '#8f5d00',
                  fontSize: 12,
                  alignItems: 'flex-start',
                  gap: 8,
                }}
              >
                <Lock size={14} style={{ flexShrink: 0, marginTop: 2 }} />
                <span>
                  <b>运行中已锁定代理 / IP 配置</b>：为防止会话中途切换 IP 触发风控，请先关机后再更换线路或 Kill Switch。
                </span>
              </div>
            )}

            <div className="card-subtle" style={isRunning ? { opacity: 0.72 } : undefined}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span style={{ fontWeight: 700, fontSize: 12.5 }}>选择已配置的代理线路</span>
                <button className="btn btn-ghost btn-sm" onClick={onGoProxyPool}>
                  <ExternalLink size={12} /> 管理代理池
                </button>
              </div>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
                {/* 系统直连 */}
                <div
                  className="list-row"
                  style={{
                    cursor: isRunning ? 'not-allowed' : 'pointer',
                    borderColor: selectedProfile === '' ? 'var(--accent)' : undefined,
                    background: selectedProfile === '' ? '#fffaf0' : undefined,
                  }}
                  onClick={() => !isRunning && applyProxyProfile('')}
                >
                  <div>
                    <div style={{ fontWeight: 700, fontSize: 12.5 }}>系统直连（不走代理）</div>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>直接使用本机网络</div>
                  </div>
                  {selectedProfile === '' && <span className="pill amber">当前使用</span>}
                </div>

                {/* 全局配好的成品代理线路 */}
                {profileList.map((prof) => {
                  const active = selectedProfile === prof.name;
                  const lt = prof.last_test;
                  return (
                    <div
                      key={prof.name}
                      className="list-row"
                      style={{
                        cursor: isRunning ? 'not-allowed' : 'pointer',
                        flexDirection: 'column',
                        alignItems: 'stretch',
                        gap: 5,
                        borderColor: active ? 'var(--accent)' : undefined,
                        background: active ? '#fffaf0' : undefined,
                      }}
                      onClick={() => !isRunning && applyProxyProfile(prof.name)}
                    >
                      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                          <span style={{ fontWeight: 700, fontSize: 13 }}>{prof.name}</span>
                          {prof.region && <span className="pill amber">{prof.region}</span>}
                        </div>
                        {active ? (
                          <span className="pill green">当前使用</span>
                        ) : (
                          lt?.ok && <span className="pill">{lt.latency_ms} ms</span>
                        )}
                      </div>
                      <div style={{ fontSize: 11, color: 'var(--text-secondary)', display: 'flex', alignItems: 'center', gap: 4 }}>
                        {prof.mode === 'relay' ? (
                          <>
                            <span>{prof.relay_node}</span>
                            <ArrowRight size={10} />
                            <span>{prof.exit_node}</span>
                          </>
                        ) : (
                          <span>直连出口: {prof.exit_node}</span>
                        )}
                        {lt?.ok && lt.ip && <span className="mono" style={{ marginLeft: 'auto' }}>{lt.ip}</span>}
                      </div>
                    </div>
                  );
                })}

                {profileList.length === 0 && (
                  <div style={{ fontSize: 12, color: 'var(--text-muted)', padding: 6 }}>
                    代理池里还没有组合好的代理线路，请先点右上角「管理代理池」组合一条。
                  </div>
                )}
              </div>

              {selectedProfile === '__legacy__' && (
                <div className="list-row" style={{ borderColor: 'var(--accent)', background: '#fffaf0' }}>
                  <div style={{ fontSize: 12 }}>
                    <div style={{ fontWeight: 700 }}>自定义代理节点配置（未绑定线路名）</div>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                      {vm.config.proxy?.mode === 'relay'
                        ? `${vm.config.proxy?.relay_node} → ${vm.config.proxy?.exit_node}`
                        : `直连出口: ${vm.config.proxy?.exit_node}`}
                    </div>
                  </div>
                  <span className="pill green">当前使用</span>
                </div>
              )}

              <label style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12, cursor: isRunning ? 'not-allowed' : 'pointer', marginTop: 4 }}>
                <input
                  type="checkbox"
                  disabled={isRunning}
                  checked={killSwitch}
                  onChange={(e) => {
                    applyProxyProfile(selectedProfile, e.target.checked);
                  }}
                />
                启用 Kill Switch（代理断线立即阻断，绝不漏宿主机真实 IP）
              </label>
              <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                {autoMatchOnBoot
                  ? '每次开机前会自动检测所选代理出口 IP，并按出口国家自动匹配时区、语言与地区标签同步进系统。'
                  : '系统直连模式不检测出口、不自动匹配；选择代理线路后，每次开机前会自动按出口对齐时区、语言与地区标签。'}
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span style={{ fontWeight: 700, fontSize: 12.5 }}>从 VM 内部复测出口 IP</span>
                <button
                  className="btn btn-sm"
                  disabled={vm.state !== 'running' || testingIP}
                  onClick={runExitCheck}
                >
                  <Globe size={12} /> {testingIP ? '检测中...' : '立即检测'}
                </button>
              </div>

              {ipInfo && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 12 }}>
                  <div className="list-row" style={{ padding: '7px 10px' }}>
                    <span style={{ color: 'var(--text-muted)' }}>对外出口 IP</span>
                    <span className="mono" style={{ fontWeight: 700, color: 'var(--green)' }}>{ipInfo.ip}</span>
                  </div>
                  <div className="list-row" style={{ padding: '7px 10px' }}>
                    <span style={{ color: 'var(--text-muted)' }}>地区 / ISP</span>
                    <span style={{ textAlign: 'right', maxWidth: 190 }}>{ipInfo.country} · {ipInfo.city} · {ipInfo.org}</span>
                  </div>
                  <div className="list-row" style={{ padding: '7px 10px' }}>
                    <span style={{ color: 'var(--text-muted)' }}>时区匹配</span>
                    {tzMismatch ? (
                      <span className="pill amber">
                        {isRunning && <Lock size={11} />}
                        {autoMatchOnBoot
                          ? `${isRunning ? '已锁定（' : ''}下次开机自动匹配 ${ipInfo.tz}${isRunning ? '）' : ''}`
                          : '系统直连不自动匹配，请关机后手动设置'}
                      </span>
                    ) : (
                      <span className="pill green">
                        <CheckCircle2 size={11} /> 已对齐 ({vm.config.timezone})
                      </span>
                    )}
                  </div>
                </div>
              )}

              {ipRawError && (
                <div className="term-output mono" style={{ flex: 'none', maxHeight: 120 }}>
                  {ipRawError}
                </div>
              )}
            </div>
          </>
        )}

        {/* 2) 显示分辨率、画质与流畅度设置（全部实时生效） */}
        {mode === 'display' && (
          <>
            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Monitor size={14} color="var(--accent)" /> 屏幕分辨率（运行中实时切换）
              </div>

              <div className="seg-group" style={{ gridTemplateColumns: '1fr 1fr' }}>
                <button
                  className={`seg-btn ${resMode === 'auto' ? 'active' : ''}`}
                  onClick={() => {
                    setResMode('auto');
                    saveDisplay({ resolution_mode: 'auto' });
                  }}
                >
                  自适应窗口
                </button>
                <button
                  className={`seg-btn ${resMode === 'fixed' ? 'active' : ''}`}
                  onClick={() => {
                    setResMode('fixed');
                    saveDisplay({ resolution_mode: 'fixed', width: resW, height: resH });
                  }}
                >
                  固定像素尺寸
                </button>
              </div>

              {resMode === 'fixed' && (
                <>
                  <div className="preset-row">
                    {RES_PRESETS.map((p) => (
                      <button
                        key={p.label}
                        className={`radio-chip ${resW === p.w && resH === p.h ? 'active' : ''}`}
                        onClick={() => {
                          setResW(p.w);
                          setResH(p.h);
                          saveDisplay({ resolution_mode: 'fixed', width: p.w, height: p.h });
                        }}
                      >
                        {p.label}
                      </button>
                    ))}
                  </div>

                  <div className="row-2">
                    <div className="field">
                      <label>宽度 (px)</label>
                      <input
                        className="input mono"
                        type="number"
                        min={640}
                        max={3840}
                        step={2}
                        value={resW}
                        onChange={(e) => setResW(Number(e.target.value))}
                      />
                    </div>
                    <div className="field">
                      <label>高度 (px)</label>
                      <input
                        className="input mono"
                        type="number"
                        min={480}
                        max={2160}
                        step={2}
                        value={resH}
                        onChange={(e) => setResH(Number(e.target.value))}
                      />
                    </div>
                  </div>
                  <button
                    className="btn btn-primary btn-sm"
                    onClick={() => saveDisplay({ resolution_mode: 'fixed', width: resW, height: resH })}
                  >
                    立即应用 {resW} × {resH}
                  </button>
                </>
              )}
              <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                小提示：降低分辨率（如 1280×720）可减少一半以上软渲染像素，明显缓解画面卡顿；固定常见 PC 尺寸也更贴近真机屏幕指纹。
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5 }}>VNC 画质与缩放（免重连即时生效）</div>
              <div className="field">
                <label>画质档位</label>
                <div className="seg-group">
                  {[
                    { k: 'fast', label: '流畅优先' },
                    { k: 'balanced', label: '均衡' },
                    { k: 'sharp', label: '高清锐利' },
                  ].map((q) => (
                    <button
                      key={q.k}
                      className={`seg-btn ${quality === q.k ? 'active' : ''}`}
                      onClick={() => {
                        setQuality(q.k);
                        saveDisplay({ quality: q.k });
                      }}
                    >
                      {q.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="field">
                <label>画面缩放</label>
                <div className="seg-group" style={{ gridTemplateColumns: '1fr 1fr' }}>
                  <button
                    className={`seg-btn ${scaleMode === 'fit' ? 'active' : ''}`}
                    onClick={() => {
                      setScaleMode('fit');
                      saveDisplay({ scale_mode: 'fit' });
                    }}
                  >
                    自适应铺满
                  </button>
                  <button
                    className={`seg-btn ${scaleMode === 'native' ? 'active' : ''}`}
                    onClick={() => {
                      setScaleMode('native');
                      saveDisplay({ scale_mode: 'native' });
                    }}
                  >
                    1:1 原始像素
                  </button>
                </div>
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Zap size={14} color="var(--amber)" /> 桌面与浏览器流畅度优化
              </div>
              <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>
                一键关闭 XFCE 窗口透明阴影合成特效，并给 Firefox 写入面向 VNC 的无平滑滚动/动画配置，减少全屏重绘卡顿。
              </div>
              <button
                className="btn btn-primary btn-sm"
                disabled={vm.state !== 'running' || optimizing}
                onClick={handleOptimizeDesktop}
              >
                <Zap size={13} /> {optimizing ? '正在优化...' : vm.config.display?.performance_mode ? '重新应用桌面加速' : '一键开启桌面流畅加速'}
              </button>
            </div>
          </>
        )}

        {/* 3) 实时共享目录 */}
        {mode === 'share' && (
          <div className="card-subtle">
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <span style={{ fontWeight: 700, fontSize: 12.5 }}>已挂载本机目录</span>
              <button className="btn btn-primary btn-sm" onClick={handleAddMount}>
                <Plus size={12} /> 挂载文件夹
              </button>
            </div>
            <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>
              采用零缓存实时文件系统映射：Windows 与虚拟机两边改文件即时同步可见。
            </div>

            {(vm.config.mounts || []).map((m) => (
              <div key={m.id} className="list-row" style={{ alignItems: 'flex-start' }}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div className="mono" style={{ fontWeight: 700, fontSize: 12 }}>{m.guest_path}</div>
                  <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)', wordBreak: 'break-all', marginTop: 2 }}>
                    {m.host_path}
                  </div>
                </div>
                <div style={{ display: 'flex', gap: 4 }}>
                  <button
                    className="btn btn-sm"
                    title="在资源管理器打开"
                    onClick={() => window.vmdeskDesktop?.openPath?.(m.host_path)}
                  >
                    <FolderOpen size={12} />
                  </button>
                  <button
                    className="btn btn-danger btn-sm"
                    onClick={async () => {
                      await api.removeMount(vm.name, m.id);
                      await onRefresh();
                    }}
                  >
                    <Trash2 size={12} />
                  </button>
                </div>
              </div>
            ))}

            <button
              className="btn btn-sm"
              disabled={vm.state !== 'running'}
              onClick={async () => {
                await api.syncMounts(vm.name);
                notify('已向虚拟机同步最新挂载配置');
              }}
            >
              <RefreshCw size={12} /> 立即同步挂载
            </button>
          </div>
        )}

        {/* 4) 算力、时区、凭证、硬件伪装、克隆、固化 */}
        {mode === 'settings' && (
          <>
            <div className="card-subtle" style={isRunning ? { opacity: 0.78 } : undefined}>
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Cpu size={13} color="var(--accent)" /> 算力、时区与语言（仅关机前可改）
              </div>
              {isRunning && (
                <div style={{ fontSize: 11.5, color: '#8f5d00', display: 'flex', alignItems: 'center', gap: 5 }}>
                  <Lock size={12} /> 虚拟机运行中，算力、时区、语言与地区已锁定
                </div>
              )}
              <div className="row-2">
                <div className="field">
                  <label>CPU 核数</label>
                  <select className="select" disabled={isRunning} value={cpus} onChange={(e) => setCpus(Number(e.target.value))}>
                    {[2, 4, 6, 8, 10, 12].map((c) => (
                      <option key={c} value={c}>{c} 核</option>
                    ))}
                  </select>
                </div>
                <div className="field">
                  <label>内存大小</label>
                  <select className="select" disabled={isRunning} value={memoryMB} onChange={(e) => setMemoryMB(Number(e.target.value))}>
                    {[2048, 4096, 6144, 8192, 12288].map((m) => (
                      <option key={m} value={m}>{m / 1024} GB</option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="field">
                <label>系统时区（代理模式开机前将按出口自动匹配）</label>
                <select className="select" disabled={isRunning} value={timezone} onChange={(e) => setTimezone(e.target.value)}>
                  {TZ_PRESETS.map((tz) => (
                    <option key={tz} value={tz}>{tz}</option>
                  ))}
                  {!TZ_PRESETS.includes(timezone) && <option value={timezone}>{timezone}</option>}
                </select>
              </div>
              <div className="row-2">
                <div className="field">
                  <label>系统语言 (Locale)</label>
                  <select className="select" disabled={isRunning} value={locale} onChange={(e) => setLocale(e.target.value)}>
                    {LOCALE_PRESETS.map((loc) => (
                      <option key={loc} value={loc}>{loc}</option>
                    ))}
                    {!LOCALE_PRESETS.includes(locale) && <option value={locale}>{locale}</option>}
                  </select>
                </div>
                <div className="field">
                  <label>地区标签</label>
                  <input
                    className="input mono"
                    disabled={isRunning}
                    maxLength={16}
                    placeholder="如 US / ID"
                    value={regionTag}
                    onChange={(e) => setRegionTag(e.target.value)}
                  />
                </div>
              </div>
              <button className="btn btn-primary btn-sm" disabled={isRunning} onClick={() => saveHardwareAndTZ()}>
                {isRunning ? '请先关机后修改' : '保存算力、时区与语言'}
              </button>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5 }}>系统登录凭证</div>
              <div className="list-row" style={{ padding: '7px 10px' }}>
                <span style={{ color: 'var(--text-muted)' }}>用户名</span>
                <span className="mono" style={{ fontWeight: 700 }}>{vm.config.username || 'alex'}</span>
              </div>
              <div className="list-row" style={{ padding: '7px 10px' }}>
                <span style={{ color: 'var(--text-muted)' }}>登录密码</span>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span className="mono">{showPwd ? vm.config.password : '••••••••'}</span>
                  <button className="btn btn-ghost btn-sm" onClick={() => setShowPwd((v) => !v)}>
                    {showPwd ? <EyeOff size={12} /> : <Eye size={12} />}
                  </button>
                </div>
              </div>
              <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                终端输入 <span className="mono">sudo -i</span> 可免密切换为 root。
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Shield size={13} color="var(--green)" /> 硬件伪装指纹
              </div>
              <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', display: 'flex', flexDirection: 'column', gap: 3 }}>
                <div>主机名：<span className="mono">{vm.config.hostname}</span></div>
                <div>主板：{vm.config.hardware?.manufacturer} {vm.config.hardware?.product}</div>
                <div>网卡：<span className="mono">{vm.config.hardware?.nic_model} · {vm.config.hardware?.mac}</span></div>
                <div>硬盘：<span className="mono">Samsung SSD 870 · {vm.config.hardware?.disk_serial}</span></div>
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Copy size={13} color="var(--accent)" /> 克隆为新隔离工作区
              </div>
              <input className="input" value={cloneName} onChange={(e) => setCloneName(e.target.value)} placeholder="新工作区名称" />
              <div className="row-2">
                <input className="input" value={cloneTZ} onChange={(e) => setCloneTZ(e.target.value)} placeholder="时区" />
                <input className="input" value={cloneRegion} onChange={(e) => setCloneRegion(e.target.value)} placeholder="地区" />
              </div>
              <button className="btn btn-sm" disabled={vm.state === 'running' || busy} onClick={handleClone}>
                {vm.state === 'running' ? '请先关机后克隆' : '立即克隆（全新硬件指纹）'}
              </button>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Layers size={13} color="var(--accent)" /> 固化为母镜像模板
              </div>
              <input className="input mono" value={templateName} onChange={(e) => setTemplateName(e.target.value)} />
              <button className="btn btn-primary btn-sm" disabled={vm.state === 'running' || busy} onClick={handleCommit}>
                {vm.state === 'running' ? '请先关机后固化' : '固化到母镜像库'}
              </button>
            </div>

            <button
              className="btn btn-danger"
              onClick={async () => {
                if (!window.confirm(`确定彻底删除工作区 "${vm.name}"？（母镜像不受影响）`)) return;
                await api.deleteVM(vm.name, true);
                onDeleted?.(vm.name);
              }}
            >
              <Trash2 size={14} /> 删除此工作区
            </button>
          </>
        )}
      </div>
    </aside>
  );
}
