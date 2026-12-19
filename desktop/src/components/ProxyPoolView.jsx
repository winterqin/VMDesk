import React, { useRef, useState } from 'react';
import {
  Plus,
  Trash2,
  Activity,
  ArrowRight,
  Wand2,
  Globe,
  ShieldCheck,
  Edit3,
  Link2,
  Server,
  CheckCircle2,
  AlertCircle,
  Download,
  Upload,
} from 'lucide-react';
import { api } from '../api.js';

const EMPTY_NODE = {
  name: '',
  role: 'exit',
  type: 'socks5',
  server: '',
  port: 1080,
  username: '',
  password: '',
  uuid: '',
  method: '2022-blake3-aes-256-gcm',
  tls: false,
  sni: '',
  region: '',
  note: '',
};

const EMPTY_PROFILE = {
  name: '',
  mode: 'relay', // relay | direct
  relay_node: '',
  exit_node: '',
  region: '',
  note: '',
};

export default function ProxyPoolView({ nodes, profiles, onRefresh, notify }) {
  const [nodeForm, setNodeForm] = useState(EMPTY_NODE);
  const [showNodeForm, setShowNodeForm] = useState(false);
  const [quickUrl, setQuickUrl] = useState('');
  const [nodeFilter, setNodeFilter] = useState('all');
  const [subUrl, setSubUrl] = useState('');
  const [subTag, setSubTag] = useState('');
  const [importing, setImporting] = useState(false);
  const fileInputRef = useRef(null);

  const [profForm, setProfForm] = useState(EMPTY_PROFILE);
  const [showProfForm, setShowProfForm] = useState(false);
  const [testingMap, setTestingMap] = useState({});
  const [testingAll, setTestingAll] = useState(false);

  const nodeList = Object.values(nodes || {}).sort((a, b) => a.name.localeCompare(b.name));
  const profileList = Object.values(profiles || {}).sort((a, b) => a.name.localeCompare(b.name));

  const relayNodes = nodeList.filter((n) => n.role === 'relay' || !n.role || n.role === 'any');
  const exitNodes = nodeList.filter((n) => n.role === 'exit' || !n.role || n.role === 'any');

  const filteredNodes = nodeList.filter((n) => {
    if (nodeFilter === 'all') return true;
    const role = n.role || 'any';
    return role === nodeFilter || role === 'any';
  });

  // 分享链接解析统一交给 daemon（支持 vless / vmess / ss / trojan / hysteria2 / socks5 / http 及 reality、ws、grpc 等高级参数）。
  async function handleQuickParse() {
    if (!quickUrl.trim()) return;
    try {
      const res = await api.parseProxyLink(quickUrl.trim());
      const { role, created_at, extra, ...formFields } = res.node;
      // 从干净的默认表单开始，避免编辑态残留的 tls / sni / 密码等字段串到新识别的节点上。
      setNodeForm({ ...EMPTY_NODE, ...formFields, extra: extra || undefined });
      setShowNodeForm(true);
      notify(`已识别节点 "${formFields.name || formFields.server}" 并填入表单，请确认节点角色（中转/出口）后保存`);
    } catch (err) {
      notify(`识别失败: ${err.message}`);
    }
  }

  async function runSubscriptionImport(payload, label) {
    setImporting(true);
    try {
      const res = await api.importProxySubscription(payload);
      const s = res.summary || {};
      const parts = [`新增 ${s.added?.length || 0}`, `更新 ${s.updated?.length || 0}`];
      if (s.pruned?.length) parts.push(`清理 ${s.pruned.length}`);
      const info = s.info_entries ? `，已过滤 ${s.info_entries} 条套餐信息` : '';
      const skipped = s.skipped?.length ? `，跳过 ${s.skipped.length} 条不支持的条目` : '';
      notify(`${label}完成：共 ${s.nodes?.length || 0} 个节点（${parts.join(' / ')}）${info}${skipped}`);
      setSubUrl('');
      await onRefresh();
    } catch (err) {
      notify(`${label}失败: ${err.message}`);
    } finally {
      setImporting(false);
    }
  }

  function handleImportFile(e) {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => runSubscriptionImport({ content: String(reader.result || ''), tag: subTag.trim() }, '订阅文件导入');
    reader.onerror = () => notify('读取订阅文件失败');
    reader.readAsText(file);
  }

  async function handleSaveNode(e) {
    e.preventDefault();
    try {
      await api.saveProxyNode({
        ...nodeForm,
        name: nodeForm.name.trim(),
        server: nodeForm.server.trim(),
        port: Number(nodeForm.port),
      });
      await onRefresh();
      setNodeForm(EMPTY_NODE);
      setQuickUrl('');
      setShowNodeForm(false);
      notify(`底层节点 "${nodeForm.name.trim()}" 已保存`);
    } catch (err) {
      notify(`保存节点失败: ${err.message}`);
    }
  }

  async function handleSaveProfile(e) {
    e.preventDefault();
    try {
      await api.saveProxyProfile({
        ...profForm,
        name: profForm.name.trim(),
        relay_node: profForm.mode === 'relay' ? profForm.relay_node : '',
      });
      await onRefresh();
      setProfForm(EMPTY_PROFILE);
      setShowProfForm(false);
      notify(`代理线路 "${profForm.name.trim()}" 已创建，可直接测速并分配给虚拟机`);
    } catch (err) {
      notify(`保存代理线路失败: ${err.message}`);
    }
  }

  async function handleTestProfile(name) {
    setTestingMap((m) => ({ ...m, [name]: true }));
    try {
      const res = await api.testProxyProfile(name);
      await onRefresh();
      if (res.result?.ok) {
        notify(`线路 "${name}" 通畅：${res.result.latency_ms} ms · ${res.result.ip} (${res.result.country})`);
      } else {
        notify(`线路 "${name}" 测速失败：${res.result?.error || '超时'}`);
      }
    } catch (err) {
      notify(`测速失败: ${err.message}`);
    } finally {
      setTestingMap((m) => ({ ...m, [name]: false }));
    }
  }

  async function handleTestAllProfiles() {
    if (testingAll) return;
    setTestingAll(true);
    try {
      for (const p of profileList) {
        await handleTestProfile(p.name);
      }
    } finally {
      setTestingAll(false);
    }
  }

  return (
    <div className="page-view">
      <div className="page-inner">
        <div className="page-header">
          <div>
            <div className="page-title">代理池与链路测速</div>
            <div className="page-desc">
              先在下方录入「中转节点」与「出口节点」，再在上方组合成成品「代理线路」（单出口 或 中转→出口）并做真实全链路测速；虚拟机里直接选用配好的代理即可。
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            {profileList.length > 0 && (
              <button className="btn" disabled={testingAll} onClick={handleTestAllProfiles}>
                <Activity size={14} /> {testingAll ? '批量测速中...' : '全部链路测速'}
              </button>
            )}
            <button
              className="btn btn-primary"
              onClick={() => {
                setProfForm({
                  ...EMPTY_PROFILE,
                  relay_node: relayNodes[0]?.name || '',
                  exit_node: exitNodes[0]?.name || '',
                });
                setShowProfForm((v) => !v);
              }}
            >
              <Link2 size={14} /> 组合新代理
            </button>
          </div>
        </div>

        {/* 一、成品代理线路（主区块：中转+出口 或 单出口 + 真实全链路测速） */}
        <div className="card">
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
            <div style={{ fontWeight: 700, fontSize: 14, display: 'flex', alignItems: 'center', gap: 6 }}>
              <Globe size={16} color="var(--accent)" /> 已配置代理线路 ({profileList.length})
            </div>
            <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
              真实经由 sing-box 穿透测速，返回端到端延迟与真实出口 IP
            </span>
          </div>

          {showProfForm && (
            <form className="card-subtle" onSubmit={handleSaveProfile}>
              <div style={{ fontWeight: 700, fontSize: 13 }}>
                {profForm.created_at ? `编辑代理线路：${profForm.name}` : '组合一条新的代理线路'}
              </div>

              <div className="grid-3">
                <div className="field">
                  <label>代理名称</label>
                  <input
                    className="input"
                    placeholder="例如 route-a / route-us-dual"
                    value={profForm.name}
                    onChange={(e) => setProfForm({ ...profForm, name: e.target.value })}
                    required
                  />
                </div>
                <div className="field">
                  <label>链路结构</label>
                  <select
                    className="select"
                    value={profForm.mode}
                    onChange={(e) => setProfForm({ ...profForm, mode: e.target.value })}
                  >
                    <option value="relay">双层链路（中转节点 → 出口节点）</option>
                    <option value="direct">单层链路（直连出口节点）</option>
                  </select>
                </div>
                <div className="field">
                  <label>地区标签（可选）</label>
                  <input
                    className="input"
                    placeholder="如 US / EU / SG"
                    value={profForm.region}
                    onChange={(e) => setProfForm({ ...profForm, region: e.target.value })}
                  />
                </div>
              </div>

              <div className="grid-2">
                {profForm.mode === 'relay' && (
                  <div className="field">
                    <label>第一层：选择中转节点</label>
                    <select
                      className="select"
                      value={profForm.relay_node}
                      onChange={(e) => setProfForm({ ...profForm, relay_node: e.target.value })}
                      required
                    >
                      <option value="">-- 选择中转节点 --</option>
                      {relayNodes.map((n) => (
                        <option key={n.name} value={n.name}>
                          {n.name} ({n.type} · {n.server}:{n.port})
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                <div className="field">
                  <label>{profForm.mode === 'relay' ? '第二层：选择出口节点' : '选择出口节点'}</label>
                  <select
                    className="select"
                    value={profForm.exit_node}
                    onChange={(e) => setProfForm({ ...profForm, exit_node: e.target.value })}
                    required
                  >
                    <option value="">-- 选择出口节点 --</option>
                    {exitNodes.map((n) => (
                      <option key={n.name} value={n.name}>
                        {n.name} ({n.type} · {n.server}:{n.port})
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div className="field">
                <label>备注（可选）</label>
                <input
                  className="input"
                  placeholder="例如：双跳测试线路 / 跨区域验证环境"
                  value={profForm.note}
                  onChange={(e) => setProfForm({ ...profForm, note: e.target.value })}
                />
              </div>

              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                <button type="button" className="btn btn-sm" onClick={() => setShowProfForm(false)}>取消</button>
                <button type="submit" className="btn btn-primary btn-sm">保存代理线路</button>
              </div>
            </form>
          )}

          {profileList.length === 0 ? (
            <div style={{ padding: '24px 12px', textAlign: 'center', color: 'var(--text-muted)' }}>
              还没有组合好的代理线路。点击右上角「组合新代理」，把下面的中转节点和出口节点配成一条代理即可测速与分配给 VM。
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {profileList.map((prof) => {
                const lt = prof.last_test;
                const isTesting = Boolean(testingMap[prof.name]);
                return (
                  <div
                    key={prof.name}
                    className="list-row"
                    style={{ flexDirection: 'column', alignItems: 'stretch', gap: 8, padding: '12px 14px' }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                        <span style={{ fontWeight: 700, fontSize: 14 }}>{prof.name}</span>
                        {prof.region && <span className="pill amber">{prof.region}</span>}
                        <span className={`pill ${prof.mode === 'relay' ? 'blue' : 'green'}`}>
                          {prof.mode === 'relay' ? '双层中转' : '单层出口'}
                        </span>
                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 12 }}>
                          {prof.mode === 'relay' && (
                            <>
                              <span className="chain-node relay" style={{ padding: '2px 7px', fontSize: 11 }}>
                                中转: {prof.relay_node}
                              </span>
                              <ArrowRight size={12} color="var(--text-muted)" />
                            </>
                          )}
                          <span className="chain-node exit" style={{ padding: '2px 7px', fontSize: 11 }}>
                            出口: {prof.exit_node}
                          </span>
                        </span>
                      </div>

                      <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                        <button
                          className="btn btn-primary btn-sm"
                          disabled={isTesting}
                          onClick={() => handleTestProfile(prof.name)}
                        >
                          <Activity size={12} /> {isTesting ? '全链路测速中...' : '链路测速'}
                        </button>
                        <button
                          className="btn btn-sm"
                          onClick={() => {
                            const { last_test: _ignored, ...editable } = prof;
                            setProfForm({ ...EMPTY_PROFILE, ...editable });
                            setShowProfForm(true);
                          }}
                        >
                          <Edit3 size={12} />
                        </button>
                        <button
                          className="btn btn-danger btn-sm"
                          onClick={async () => {
                            try {
                              await api.removeProxyProfile(prof.name);
                              await onRefresh();
                              notify(`已删除代理线路 ${prof.name}`);
                            } catch (err) {
                              notify(`删除代理线路失败: ${err.message}`);
                            }
                          }}
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>

                    {/* 测速结果展示行 */}
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 8,
                        fontSize: 11.5,
                        color: 'var(--text-secondary)',
                        paddingTop: 6,
                        borderTop: '1px dashed var(--border-soft)',
                      }}
                    >
                      {lt ? (
                        lt.ok ? (
                          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                            <span className="pill green">
                              <CheckCircle2 size={11} /> {lt.latency_ms} ms
                            </span>
                            <span className="mono" style={{ fontWeight: 700, color: 'var(--text-primary)' }}>
                              {lt.ip}
                            </span>
                            <span>{lt.country} · {lt.city}</span>
                            <span style={{ color: 'var(--text-muted)' }}>{lt.org}</span>
                            {lt.timezone && <span className="pill">时区: {lt.timezone}</span>}
                          </div>
                        ) : (
                          <div style={{ display: 'flex', alignItems: 'center', gap: 6, color: 'var(--red)' }}>
                            <AlertCircle size={13} /> 链路不可用：{lt.error}
                          </div>
                        )
                      ) : (
                        <span style={{ color: 'var(--text-muted)' }}>
                          {prof.note || '尚未测速，点击右侧「链路测速」验证端到端延迟与真实出口 IP。'}
                        </span>
                      )}
                      {lt?.tested_at && (
                        <span style={{ fontSize: 10.5, color: 'var(--text-muted)', flexShrink: 0 }}>
                          {lt.tested_at.slice(11, 19)}
                        </span>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        {/* 二、底层节点库（原料：中转节点 / 出口节点） */}
        <div className="card">
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
            <div style={{ fontWeight: 700, fontSize: 14, display: 'flex', alignItems: 'center', gap: 6 }}>
              <Server size={15} color="var(--text-secondary)" /> 底层节点库 ({nodeList.length})
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              {[
                { k: 'all', label: '全部' },
                { k: 'relay', label: '中转节点' },
                { k: 'exit', label: '出口节点' },
              ].map((f) => (
                <button
                  key={f.k}
                  className={`btn btn-sm ${nodeFilter === f.k ? 'btn-active' : 'btn-ghost'}`}
                  onClick={() => setNodeFilter(f.k)}
                >
                  {f.label}
                </button>
              ))}
              <button
                className="btn btn-sm"
                onClick={() => {
                  setNodeForm(EMPTY_NODE);
                  setShowNodeForm((v) => !v);
                }}
              >
                <Plus size={13} /> 添加底层节点
              </button>
            </div>
          </div>

          {/* 粘贴链接快速识别 / 订阅批量导入（Base64 链接列表、Clash YAML、sing-box JSON 均可） */}
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <input
              className="input mono"
              style={{ flex: '2 1 280px' }}
              placeholder="快捷识别节点：粘贴 vless:// vmess:// ss:// trojan:// hysteria2:// socks5:// 分享链接"
              value={quickUrl}
              onChange={(e) => setQuickUrl(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && handleQuickParse()}
            />
            <button className="btn btn-sm" onClick={handleQuickParse} disabled={!quickUrl.trim()}>
              <Wand2 size={12} /> 识别填充
            </button>
            <input
              className="input mono"
              style={{ flex: '2 1 280px' }}
              placeholder="订阅导入：粘贴机场订阅链接（自动识别 Base64 / Clash / sing-box 格式）"
              value={subUrl}
              onChange={(e) => setSubUrl(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && subUrl.trim() && !importing && runSubscriptionImport({ url: subUrl.trim(), tag: subTag.trim() }, '订阅导入')}
            />
            <input
              className="input"
              style={{ flex: '0 1 140px' }}
              placeholder="节点名前缀（可选）"
              value={subTag}
              onChange={(e) => setSubTag(e.target.value)}
            />
            <button
              className="btn btn-sm"
              disabled={importing || !subUrl.trim()}
              onClick={() => runSubscriptionImport({ url: subUrl.trim(), tag: subTag.trim() }, '订阅导入')}
            >
              <Download size={12} /> {importing ? '导入中…' : '导入订阅'}
            </button>
            <button className="btn btn-sm btn-ghost" disabled={importing} onClick={() => fileInputRef.current?.click()}>
              <Upload size={12} /> 导入文件
            </button>
            <input
              ref={fileInputRef}
              type="file"
              accept=".yaml,.yml,.json,.txt"
              style={{ display: 'none' }}
              onChange={handleImportFile}
            />
          </div>

          {showNodeForm && (
            <form className="card-subtle" onSubmit={handleSaveNode}>
              <div style={{ fontSize: 13, fontWeight: 700 }}>
                {nodeForm.created_at ? `编辑节点：${nodeForm.name}` : '添加底层节点（中转 / 出口）'}
              </div>
              <div className="grid-3">
                <div className="field">
                  <label>节点名称</label>
                  <input
                    className="input"
                    placeholder="如 relay-gw / exit-a"
                    value={nodeForm.name}
                    onChange={(e) => setNodeForm({ ...nodeForm, name: e.target.value })}
                    required
                  />
                </div>
                <div className="field">
                  <label>节点角色</label>
                  <select className="select" value={nodeForm.role} onChange={(e) => setNodeForm({ ...nodeForm, role: e.target.value })}>
                    <option value="exit">出口节点 (Exit)</option>
                    <option value="relay">中转节点 (Relay)</option>
                    <option value="any">通用节点</option>
                  </select>
                </div>
                <div className="field">
                  <label>协议</label>
                  <select className="select" value={nodeForm.type} onChange={(e) => setNodeForm({ ...nodeForm, type: e.target.value })}>
                    <option value="socks5">SOCKS5</option>
                    <option value="http">HTTP / HTTPS</option>
                    <option value="shadowsocks">Shadowsocks</option>
                    <option value="vless">VLESS</option>
                    <option value="vmess">VMess</option>
                    <option value="trojan">Trojan</option>
                    <option value="hysteria2">Hysteria2</option>
                  </select>
                </div>
              </div>

              <div className="grid-3">
                <div className="field">
                  <label>服务器地址</label>
                  <input
                    className="input mono"
                    value={nodeForm.server}
                    onChange={(e) => setNodeForm({ ...nodeForm, server: e.target.value })}
                    required
                  />
                </div>
                <div className="field">
                  <label>端口</label>
                  <input
                    className="input mono"
                    type="number"
                    value={nodeForm.port}
                    onChange={(e) => setNodeForm({ ...nodeForm, port: e.target.value })}
                    required
                  />
                </div>
                <div className="field">
                  <label>地区标签</label>
                  <input
                    className="input"
                    placeholder="US / EU / SG"
                    value={nodeForm.region}
                    onChange={(e) => setNodeForm({ ...nodeForm, region: e.target.value })}
                  />
                </div>
              </div>

              <div className="grid-3">
                {(nodeForm.type === 'vless' || nodeForm.type === 'vmess') ? (
                  <div className="field">
                    <label>UUID</label>
                    <input className="input mono" value={nodeForm.uuid} onChange={(e) => setNodeForm({ ...nodeForm, uuid: e.target.value })} />
                  </div>
                ) : nodeForm.type === 'shadowsocks' ? (
                  <div className="field">
                    <label>加密方式 (Method)</label>
                    <input className="input mono" value={nodeForm.method} onChange={(e) => setNodeForm({ ...nodeForm, method: e.target.value })} />
                  </div>
                ) : (
                  <div className="field">
                    <label>用户名（可选）</label>
                    <input className="input" value={nodeForm.username} onChange={(e) => setNodeForm({ ...nodeForm, username: e.target.value })} />
                  </div>
                )}
                <div className="field">
                  <label>密码 / 密钥</label>
                  <input className="input" type="password" value={nodeForm.password} onChange={(e) => setNodeForm({ ...nodeForm, password: e.target.value })} />
                </div>
                <div className="field">
                  <label>备注</label>
                  <input className="input" value={nodeForm.note} onChange={(e) => setNodeForm({ ...nodeForm, note: e.target.value })} />
                </div>
              </div>

              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                <button type="button" className="btn btn-sm" onClick={() => setShowNodeForm(false)}>取消</button>
                <button type="submit" className="btn btn-primary btn-sm">保存节点</button>
              </div>
            </form>
          )}

          <div className="grid-2">
            {filteredNodes.map((n) => {
              const roleLabel = n.role === 'relay' ? '中转' : n.role === 'exit' ? '出口' : '通用';
              const roleTone = n.role === 'relay' ? 'blue' : n.role === 'exit' ? 'green' : 'amber';
              return (
                <div key={n.name} className="list-row">
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6 }}>
                      <span className={`pill ${roleTone}`}>{roleLabel}</span>
                      <span>{n.name}</span>
                      {n.region && <span className="pill">{n.region}</span>}
                    </div>
                    <div className="mono" style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 3 }}>
                      {n.type} · {n.server}:{n.port}
                    </div>
                  </div>
                  <div style={{ display: 'flex', gap: 4 }}>
                    <button
                      className="btn btn-sm"
                      onClick={() => {
                        setNodeForm({ ...EMPTY_NODE, ...n });
                        setShowNodeForm(true);
                      }}
                    >
                      <Edit3 size={12} />
                    </button>
                    <button
                      className="btn btn-danger btn-sm"
                      onClick={async () => {
                        try {
                          await api.removeProxyNode(n.name);
                          await onRefresh();
                          notify(`已删除底层节点 ${n.name}`);
                        } catch (err) {
                          notify(`删除节点失败: ${err.message}`);
                        }
                      }}
                    >
                      <Trash2 size={12} />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>

        <div style={{ fontSize: 11.5, color: 'var(--text-muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
          <ShieldCheck size={13} color="var(--green)" />
          说明：单独测试海外出口节点常受本机网络/TUN 干扰；将中转与出口组合成「代理线路」后点「链路测速」，可得到真实的端到端延迟与对外 IP。
        </div>
      </div>
    </div>
  );
}
