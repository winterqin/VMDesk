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
  AlertTriangle,
  ExternalLink,
} from 'lucide-react';
import { api } from '../api.js';

export default function WorkspaceDrawer({
  mode, // 'proxy' | 'share' | 'settings'
  vm,
  proxyNodes,
  onClose,
  onRefresh,
  onGoProxyPool,
  onDeleted,
  onCloned,
  notify,
}) {
  const [proxyMode, setProxyMode] = useState('system');
  const [relayNode, setRelayNode] = useState('');
  const [exitNode, setExitNode] = useState('');
  const [killSwitch, setKillSwitch] = useState(true);
  const [testingIP, setTestingIP] = useState(false);
  const [ipInfo, setIpInfo] = useState(null);
  const [ipRawError, setIpRawError] = useState('');

  const [showPwd, setShowPwd] = useState(false);
  const [cloneName, setCloneName] = useState('');
  const [cloneTZ, setCloneTZ] = useState('America/Los_Angeles');
  const [cloneRegion, setCloneRegion] = useState('US');
  const [templateName, setTemplateName] = useState('ubuntu-24.04-custom');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!vm) return;
    const p = vm.config.proxy || {};
    setProxyMode(p.mode || 'system');
    setRelayNode(p.relay_node || '');
    setExitNode(p.exit_node || '');
    setKillSwitch(p.kill_switch !== false);
    setCloneName(`${vm.name}-copy`);
    setIpInfo(null);
    setIpRawError('');
  }, [vm?.name]);

  if (!vm || !mode) return null;

  const allNodes = Object.values(proxyNodes || {}).sort((a, b) => a.name.localeCompare(b.name));
  const relayOptions = allNodes.filter((n) => !n.role || n.role === 'relay' || n.role === 'any');
  const exitOptions = allNodes.filter((n) => !n.role || n.role === 'exit' || n.role === 'any');

  async function applyProxy() {
    try {
      const res = await api.setVMProxy(vm.name, {
        mode: proxyMode,
        relay_node: proxyMode === 'relay' ? relayNode : '',
        exit_node: proxyMode === 'system' ? '' : exitNode,
        kill_switch: killSwitch,
        block_ipv6: vm.config.proxy?.block_ipv6 !== false,
        remote_dns: true,
      });
      await onRefresh();
      notify(`代理已生效（断开旧连接 ${res.closed_old_connections || 0} 条，零串流）`);
    } catch (err) {
      notify(`切换失败: ${err.message}`);
    }
  }

  async function runExitCheck() {
    setTestingIP(true);
    setIpInfo(null);
    setIpRawError('');
    try {
      const res = await api.testVMProxy(vm.name);
      if (!res.ok || !res.result) {
        setIpRawError(res.stderr || res.error || '无法连接出口检测接口（若开启了 KillSwitch 且代理不可达，属正常防泄漏拦截）');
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
    proxy: '网络与双层代理',
    share: '实时目录共享',
    settings: '实例信息与运维',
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
        {/* 1) 代理选择（仅引用全局代理池） */}
        {mode === 'proxy' && (
          <>
            <div className="chain-visual" style={{ fontSize: 11.5, padding: 10 }}>
              <span className="chain-node">{vm.name}</span>
              <ArrowRight size={12} color="var(--text-muted)" />
              {proxyMode === 'relay' && (
                <>
                  <span className="chain-node relay">{relayNode || '未选中转'}</span>
                  <ArrowRight size={12} color="var(--text-muted)" />
                </>
              )}
              <span className="chain-node exit">
                {proxyMode === 'system' ? '宿主机直连' : exitNode || '未选出口'}
              </span>
            </div>

            <div className="card-subtle">
              <div className="seg-group">
                {[
                  { k: 'system', label: '系统直连' },
                  { k: 'direct', label: '直连出口' },
                  { k: 'relay', label: '中转 → 出口' },
                ].map((m) => (
                  <button
                    key={m.k}
                    className={`seg-btn ${proxyMode === m.k ? 'active' : ''}`}
                    onClick={() => setProxyMode(m.k)}
                  >
                    {m.label}
                  </button>
                ))}
              </div>

              {proxyMode === 'relay' && (
                <div className="field">
                  <label>第一层：中转节点</label>
                  <select className="select" value={relayNode} onChange={(e) => setRelayNode(e.target.value)}>
                    <option value="">-- 从全局代理池选择中转 --</option>
                    {relayOptions.map((n) => (
                      <option key={n.name} value={n.name}>
                        {n.name} ({n.region || n.type} · {n.server}:{n.port})
                      </option>
                    ))}
                  </select>
                </div>
              )}

              {(proxyMode === 'direct' || proxyMode === 'relay') && (
                <div className="field">
                  <label>{proxyMode === 'relay' ? '第二层：出口节点' : '出口节点'}</label>
                  <select className="select" value={exitNode} onChange={(e) => setExitNode(e.target.value)}>
                    <option value="">-- 从全局代理池选择出口 --</option>
                    {exitOptions.map((n) => (
                      <option key={n.name} value={n.name}>
                        {n.name} ({n.region || n.type} · {n.server}:{n.port})
                      </option>
                    ))}
                  </select>
                </div>
              )}

              {allNodes.length === 0 && proxyMode !== 'system' && (
                <div style={{ fontSize: 11.5, color: 'var(--amber)' }}>
                  全局代理池还是空的，请先到左侧「代理池」添加你的中转/出口节点。
                </div>
              )}

              <label style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12, cursor: 'pointer' }}>
                <input
                  type="checkbox"
                  checked={killSwitch}
                  onChange={(e) => setKillSwitch(e.target.checked)}
                />
                启用 Kill Switch（代理断线立即阻断，绝不漏真实 IP）
              </label>

              <div style={{ display: 'flex', gap: 8 }}>
                <button className="btn btn-primary" style={{ flex: 1 }} onClick={applyProxy}>
                  应用 / 实时热切
                </button>
                <button className="btn" onClick={onGoProxyPool} title="前往全局代理池管理节点">
                  <ExternalLink size={13} /> 代理池
                </button>
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span style={{ fontWeight: 700, fontSize: 12.5 }}>出口 IP 与防泄漏体检</span>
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
                    <span style={{ color: 'var(--text-muted)' }}>当前出口 IP</span>
                    <span className="mono" style={{ fontWeight: 700, color: 'var(--green)' }}>{ipInfo.ip}</span>
                  </div>
                  <div className="list-row" style={{ padding: '7px 10px' }}>
                    <span style={{ color: 'var(--text-muted)' }}>国家 / 城市</span>
                    <span>{ipInfo.country} · {ipInfo.city}</span>
                  </div>
                  <div className="list-row" style={{ padding: '7px 10px' }}>
                    <span style={{ color: 'var(--text-muted)' }}>运营商 / ISP</span>
                    <span style={{ textAlign: 'right', maxWidth: 180 }}>{ipInfo.org}</span>
                  </div>
                  <div className="list-row" style={{ padding: '7px 10px' }}>
                    <span style={{ color: 'var(--text-muted)' }}>时区一致性</span>
                    {tzMismatch ? (
                      <span className="pill amber" title={`IP 时区 ${ipInfo.tz}，VM 时区 ${vm.config.timezone}`}>
                        <AlertTriangle size={11} /> 出口 {ipInfo.tz}
                      </span>
                    ) : (
                      <span className="pill green">
                        <CheckCircle2 size={11} /> 一致
                      </span>
                    )}
                  </div>
                </div>
              )}

              {ipRawError && (
                <div className="term-output mono" style={{ flex: 'none', maxHeight: 130 }}>
                  {ipRawError}
                </div>
              )}

              {!ipInfo && !ipRawError && (
                <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                  点击「立即检测」将从虚拟机内部真实发起请求，验证当前展示给外部网站的出口 IP、ISP 与时区一致性。
                </div>
              )}
            </div>
          </>
        )}

        {/* 2) 实时共享目录 */}
        {mode === 'share' && (
          <>
            <div className="card-subtle">
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span style={{ fontWeight: 700, fontSize: 12.5 }}>已挂载本机目录</span>
                <button className="btn btn-primary btn-sm" onClick={handleAddMount}>
                  <Plus size={12} /> 挂载文件夹
                </button>
              </div>
              <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>
                采用实时文件系统映射（非定时拷贝）：你在 Windows 或虚拟机里任意一边新建/编辑文件，另一边立即同步可见。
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
                      title="在 Windows 资源管理器打开"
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
                  notify('已向虚拟机推送最新挂载配置');
                }}
              >
                <RefreshCw size={12} /> 立即同步挂载
              </button>
            </div>
          </>
        )}

        {/* 3) 实例信息、账号、硬件伪装、克隆、固化母镜像 */}
        {mode === 'settings' && (
          <>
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
                Root 账户默认锁定（安全策略）；在终端输入 <span className="mono">sudo -i</span> 可免密切换为 root。
              </div>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Shield size={13} color="var(--green)" /> 硬件伪装指纹（固定不变）
              </div>
              <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', display: 'flex', flexDirection: 'column', gap: 4 }}>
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
              <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                保留当前装好的全部软件，但自动生成全新的独立 MAC、主板序列号和独立共享目录（防止多号关联）。
              </div>
              <input className="input" value={cloneName} onChange={(e) => setCloneName(e.target.value)} placeholder="新工作区名称" />
              <div className="row-2">
                <input className="input" value={cloneTZ} onChange={(e) => setCloneTZ(e.target.value)} placeholder="时区" />
                <input className="input" value={cloneRegion} onChange={(e) => setCloneRegion(e.target.value)} placeholder="地区标签" />
              </div>
              <button className="btn btn-sm" disabled={vm.state === 'running' || busy} onClick={handleClone}>
                {vm.state === 'running' ? '请先关机后克隆' : '立即克隆工作区'}
              </button>
            </div>

            <div className="card-subtle">
              <div style={{ fontWeight: 700, fontSize: 12.5, display: 'flex', alignItems: 'center', gap: 6 }}>
                <Layers size={13} color="var(--accent)" /> 固化为只读母镜像模板
              </div>
              <input
                className="input mono"
                value={templateName}
                onChange={(e) => setTemplateName(e.target.value)}
                placeholder="新母镜像名"
              />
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
