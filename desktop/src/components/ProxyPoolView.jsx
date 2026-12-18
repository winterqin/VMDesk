import React, { useState } from 'react';
import {
  Plus,
  Trash2,
  Activity,
  ArrowRight,
  Wand2,
  Globe,
  ShieldCheck,
  Edit3,
} from 'lucide-react';
import { api } from '../api.js';

function parseProxyURL(raw) {
  const s = raw.trim();
  if (!s) return null;
  try {
    const normalized = /^[a-z0-9+.-]+:\/\//i.test(s) ? s : `socks5://${s}`;
    const u = new URL(normalized);
    const scheme = u.protocol.replace(':', '').toLowerCase();
    const typeMap = {
      socks: 'socks5',
      socks5: 'socks5',
      socks5h: 'socks5',
      http: 'http',
      https: 'http',
      ss: 'shadowsocks',
      vless: 'vless',
      vmess: 'vmess',
      trojan: 'trojan',
      hysteria2: 'hysteria2',
      hy2: 'hysteria2',
    };
    const type = typeMap[scheme] || 'socks5';
    const hashName = decodeURIComponent((u.hash || '').replace(/^#/, '')).trim();
    const safeName = (hashName || `${type}-${u.hostname.replace(/[^a-zA-Z0-9]/g, '')}`).slice(0, 28);
    return {
      name: safeName,
      type,
      server: u.hostname,
      port: Number(u.port) || (type === 'http' ? 8080 : 1080),
      username: decodeURIComponent(u.username || ''),
      password: decodeURIComponent(u.password || ''),
      uuid: type === 'vless' || type === 'vmess' ? decodeURIComponent(u.username || '') : '',
      tls: scheme === 'https' || u.searchParams.get('security') === 'tls',
      sni: u.searchParams.get('sni') || '',
    };
  } catch {
    return null;
  }
}

const EMPTY_FORM = {
  name: '',
  role: 'exit',
  type: 'socks5',
  server: '',
  port: 1080,
  username: '',
  password: '',
  uuid: '',
  method: 'aes-256-gcm',
  tls: false,
  sni: '',
  region: '',
  note: '',
};

export default function ProxyPoolView({ nodes, onRefresh, notify }) {
  const [form, setForm] = useState(EMPTY_FORM);
  const [showForm, setShowForm] = useState(false);
  const [quickUrl, setQuickUrl] = useState('');
  const [pings, setPings] = useState({});
  const [pinging, setPinging] = useState({});
  const [filterRole, setFilterRole] = useState('all');

  const nodeList = Object.values(nodes || {}).sort((a, b) => a.name.localeCompare(b.name));
  const relayCount = nodeList.filter((n) => n.role === 'relay').length;
  const exitCount = nodeList.filter((n) => n.role === 'exit' || !n.role || n.role === 'any').length;

  const filtered = nodeList.filter((n) => {
    if (filterRole === 'all') return true;
    const r = n.role || 'any';
    return r === filterRole;
  });

  function handleQuickParse() {
    const parsed = parseProxyURL(quickUrl);
    if (!parsed) {
      notify('未能识别链接格式，示例：socks5://user:pass@1.2.3.4:1080#印尼出口');
      return;
    }
    setForm((prev) => ({
      ...prev,
      ...parsed,
    }));
    setShowForm(true);
    notify('已自动识别并填入表单，请确认角色（中转/出口）后保存');
  }

  async function handleSave(e) {
    e.preventDefault();
    try {
      await api.saveProxyNode({
        ...form,
        name: form.name.trim(),
        server: form.server.trim(),
        port: Number(form.port),
      });
      await onRefresh();
      setForm(EMPTY_FORM);
      setQuickUrl('');
      setShowForm(false);
      notify(`节点 "${form.name.trim()}" 已保存到全局代理池`);
    } catch (err) {
      notify(`保存失败: ${err.message}`);
    }
  }

  async function handlePing(name) {
    setPinging((p) => ({ ...p, [name]: true }));
    try {
      const res = await api.pingProxyNode(name);
      setPings((p) => ({ ...p, [name]: res }));
    } catch (err) {
      setPings((p) => ({ ...p, [name]: { reachable: false, error: err.message } }));
    } finally {
      setPinging((p) => ({ ...p, [name]: false }));
    }
  }

  async function handlePingAll() {
    for (const n of nodeList) {
      handlePing(n.name);
    }
  }

  return (
    <div className="page-view">
      <div className="page-inner">
        <div className="page-header">
          <div>
            <div className="page-title">全局代理节点池</div>
            <div className="page-desc">
              在此统一管理你的「中转节点」与「出口节点」；回到任意虚拟机里直接下拉选用，支持多开独立出口与运行中热切换。
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            {nodeList.length > 0 && (
              <button className="btn" onClick={handlePingAll}>
                <Activity size={14} /> 全部测速
              </button>
            )}
            <button
              className="btn btn-primary"
              onClick={() => {
                setForm(EMPTY_FORM);
                setShowForm((v) => !v);
              }}
            >
              <Plus size={14} /> 新增节点
            </button>
          </div>
        </div>

        {/* 概览 + 链路图示 */}
        <div className="grid-3">
          <div className="card">
            <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>全局节点总数</div>
            <div style={{ fontSize: 24, fontWeight: 700 }}>{nodeList.length}</div>
            <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>一处维护，所有工作区共享调用</div>
          </div>
          <div className="card">
            <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>中转节点 (Relay)</div>
            <div style={{ fontSize: 24, fontWeight: 700, color: 'var(--blue)' }}>{relayCount}</div>
            <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>用于加速链路、转发至目标国出口</div>
          </div>
          <div className="card">
            <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>可用出口节点 (Exit)</div>
            <div style={{ fontSize: 24, fontWeight: 700, color: 'var(--green)' }}>{exitCount}</div>
            <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>决定虚拟机对外展示的真实国家 IP</div>
          </div>
        </div>

        <div className="chain-visual">
          <span className="chain-node">独立虚拟机 (10.88.0.2)</span>
          <ArrowRight size={14} color="var(--text-muted)" />
          <span className="chain-node relay">第一层：中转节点（可选）</span>
          <ArrowRight size={14} color="var(--text-muted)" />
          <span className="chain-node exit">第二层：目标国出口节点</span>
          <ArrowRight size={14} color="var(--text-muted)" />
          <span className="chain-node">目标网站（零 IP/DNS 泄漏）</span>
        </div>

        {/* 快速粘贴导入条 */}
        <div className="card" style={{ gap: 8 }}>
          <div style={{ fontSize: 12.5, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6 }}>
            <Wand2 size={14} color="var(--accent)" /> 快捷导入：粘贴代理链接自动识别
          </div>
          <div style={{ display: 'flex', gap: 8 }}>
            <input
              className="input mono"
              placeholder="粘贴例如 socks5://user:pass@1.2.3.4:1080#id-exit 或 http://..."
              value={quickUrl}
              onChange={(e) => setQuickUrl(e.target.value)}
            />
            <button className="btn btn-primary" onClick={handleQuickParse}>
              识别填充
            </button>
          </div>
        </div>

        {/* 新增/编辑表单 */}
        {showForm && (
          <form className="card" onSubmit={handleSave}>
            <div style={{ fontSize: 14, fontWeight: 700 }}>
              {form.created_at ? `编辑节点：${form.name}` : '添加新代理节点'}
            </div>
            <div className="grid-3">
              <div className="field">
                <label>节点名称（唯一标识）</label>
                <input
                  className="input"
                  placeholder="如 hk-relay 或 id-isp"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  required
                />
              </div>
              <div className="field">
                <label>节点角色</label>
                <select className="select" value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value })}>
                  <option value="exit">出口节点（Exit，决定最终 IP）</option>
                  <option value="relay">中转节点（Relay，第一跳加速）</option>
                  <option value="any">通用节点（中转/出口皆可选）</option>
                </select>
              </div>
              <div className="field">
                <label>协议类型</label>
                <select className="select" value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })}>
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
                <label>服务器地址 (IP / 域名)</label>
                <input
                  className="input mono"
                  placeholder="1.2.3.4"
                  value={form.server}
                  onChange={(e) => setForm({ ...form, server: e.target.value })}
                  required
                />
              </div>
              <div className="field">
                <label>端口</label>
                <input
                  className="input mono"
                  type="number"
                  value={form.port}
                  onChange={(e) => setForm({ ...form, port: e.target.value })}
                  required
                />
              </div>
              <div className="field">
                <label>国家/地区标签（便于识别）</label>
                <input
                  className="input"
                  placeholder="如 ID / US / HK / SG"
                  value={form.region}
                  onChange={(e) => setForm({ ...form, region: e.target.value })}
                />
              </div>
            </div>

            <div className="grid-3">
              {(form.type === 'vless' || form.type === 'vmess') ? (
                <div className="field">
                  <label>UUID</label>
                  <input
                    className="input mono"
                    value={form.uuid}
                    onChange={(e) => setForm({ ...form, uuid: e.target.value })}
                  />
                </div>
              ) : form.type === 'shadowsocks' ? (
                <div className="field">
                  <label>加密方式 (Cipher / Method)</label>
                  <input
                    className="input mono"
                    placeholder="2022-blake3-aes-256-gcm"
                    value={form.method}
                    onChange={(e) => setForm({ ...form, method: e.target.value })}
                  />
                </div>
              ) : (
                <div className="field">
                  <label>用户名（可选）</label>
                  <input
                    className="input"
                    value={form.username}
                    onChange={(e) => setForm({ ...form, username: e.target.value })}
                  />
                </div>
              )}
              <div className="field">
                <label>密码 / 密钥（可选）</label>
                <input
                  className="input"
                  type="password"
                  value={form.password}
                  onChange={(e) => setForm({ ...form, password: e.target.value })}
                />
              </div>
              <div className="field">
                <label>备注（可选）</label>
                <input
                  className="input"
                  placeholder="如 印尼静态家宽"
                  value={form.note}
                  onChange={(e) => setForm({ ...form, note: e.target.value })}
                />
              </div>
            </div>

            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
              <button type="button" className="btn" onClick={() => setShowForm(false)}>取消</button>
              <button type="submit" className="btn btn-primary">保存到代理池</button>
            </div>
          </form>
        )}

        {/* 节点列表 */}
        <div className="card">
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
            <div style={{ fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6 }}>
              <Globe size={15} color="var(--accent)" /> 节点列表 ({filtered.length})
            </div>
            <div style={{ display: 'flex', gap: 6 }}>
              {[
                { k: 'all', label: '全部' },
                { k: 'relay', label: '中转' },
                { k: 'exit', label: '出口' },
                { k: 'any', label: '通用' },
              ].map((f) => (
                <button
                  key={f.k}
                  className={`btn btn-sm ${filterRole === f.k ? 'btn-active' : 'btn-ghost'}`}
                  onClick={() => setFilterRole(f.k)}
                >
                  {f.label}
                </button>
              ))}
            </div>
          </div>

          {filtered.length === 0 ? (
            <div style={{ padding: '28px 12px', textAlign: 'center', color: 'var(--text-muted)' }}>
              暂无代理节点。点击右上角「新增节点」，或直接在上方粘贴 <span className="mono">socks5://...</span> 链接一键导入。
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {filtered.map((n) => {
                const ping = pings[n.name];
                const roleLabel = n.role === 'relay' ? '中转' : n.role === 'exit' ? '出口' : '通用';
                const roleTone = n.role === 'relay' ? 'blue' : n.role === 'exit' ? 'green' : 'amber';
                return (
                  <div key={n.name} className="list-row">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                      <span className={`pill ${roleTone}`}>{roleLabel}</span>
                      <div>
                        <div style={{ fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6 }}>
                          <span>{n.name}</span>
                          {n.region && <span className="pill">{n.region}</span>}
                          <span className="pill">{n.type.toUpperCase()}</span>
                        </div>
                        <div className="mono" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
                          {n.server}:{n.port} {n.note ? `· ${n.note}` : ''}
                        </div>
                      </div>
                    </div>

                    <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                      {ping && (
                        <span className={`pill ${ping.reachable ? 'green' : 'red'}`}>
                          {ping.reachable ? `${ping.latency_ms} ms` : '不可达'}
                        </span>
                      )}
                      <button
                        className="btn btn-sm"
                        disabled={pinging[n.name]}
                        onClick={() => handlePing(n.name)}
                      >
                        <Activity size={12} /> {pinging[n.name] ? '测速中...' : '测连通'}
                      </button>
                      <button
                        className="btn btn-sm"
                        onClick={() => {
                          setForm({ ...EMPTY_FORM, ...n });
                          setShowForm(true);
                        }}
                      >
                        <Edit3 size={12} />
                      </button>
                      <button
                        className="btn btn-danger btn-sm"
                        onClick={async () => {
                          await api.removeProxyNode(n.name);
                          await onRefresh();
                          notify(`已删除节点 ${n.name}`);
                        }}
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <div style={{ fontSize: 11.5, color: 'var(--text-muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
          <ShieldCheck size={13} color="var(--green)" />
          提示：代理凭证仅保存在本机 E:\VMDesk\config.json，所有虚拟机均通过宿主机独立虚拟网关出站，内部软件无法绕过。
        </div>
      </div>
    </div>
  );
}
