const API_BASE =
  (typeof window !== 'undefined' && window.vmdeskDesktop?.apiBase) ||
  'http://127.0.0.1:17890';

const WS_BASE =
  (typeof window !== 'undefined' && window.vmdeskDesktop?.wsBase) ||
  'ws://127.0.0.1:17890';

async function req(path, options = {}) {
  const res = await fetch(`${API_BASE}${path}`, {
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
    ...options,
  });
  const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
  if (!res.ok || data.ok === false) {
    throw new Error(data.error || `Request failed (${res.status})`);
  }
  return data;
}

export const api = {
  apiBase: API_BASE,
  wsBase: WS_BASE,
  health: () => req('/api/health'),
  doctor: () => req('/api/doctor'),
  listImages: () => req('/api/images'),
  pullImage: (alias = 'ubuntu-24.04', force = false) =>
    req('/api/images/pull', { method: 'POST', body: JSON.stringify({ alias, force }) }),
  listVMs: () => req('/api/vms'),
  getVM: (name) => req(`/api/vms/${encodeURIComponent(name)}`),
  createVM: (payload) => req('/api/vms', { method: 'POST', body: JSON.stringify(payload) }),
  startVM: (name, payload = {}) =>
    req(`/api/vms/${encodeURIComponent(name)}/start`, { method: 'POST', body: JSON.stringify(payload) }),
  stopVM: (name, force = false) =>
    req(`/api/vms/${encodeURIComponent(name)}/stop`, { method: 'POST', body: JSON.stringify({ force }) }),
  cloneVM: (name, payload) =>
    req(`/api/vms/${encodeURIComponent(name)}/clone`, { method: 'POST', body: JSON.stringify(payload) }),
  deleteVM: (name, force = false) =>
    req(`/api/vms/${encodeURIComponent(name)}?force=${force}`, { method: 'DELETE' }),
  updateVMConfig: (name, payload) =>
    req(`/api/vms/${encodeURIComponent(name)}/config`, { method: 'PUT', body: JSON.stringify(payload) }),
  optimizeDesktop: (name) =>
    req(`/api/vms/${encodeURIComponent(name)}/optimize-desktop`, { method: 'POST' }),
  execVM: (name, command, timeout = 180) =>
    req(`/api/vms/${encodeURIComponent(name)}/exec`, {
      method: 'POST',
      body: JSON.stringify({ command, timeout }),
    }),
  getLogs: (name, type = 'serial') =>
    req(`/api/vms/${encodeURIComponent(name)}/logs?type=${type}`),
  provisionDesktop: (name) =>
    req(`/api/vms/${encodeURIComponent(name)}/provision-desktop`, { method: 'POST' }),
  commitTemplate: (name, as) =>
    req(`/api/vms/${encodeURIComponent(name)}/commit-template`, {
      method: 'POST',
      body: JSON.stringify({ as }),
    }),
  getJob: (id) => req(`/api/jobs/${encodeURIComponent(id)}`),
  addMount: (name, payload) =>
    req(`/api/vms/${encodeURIComponent(name)}/mounts`, { method: 'POST', body: JSON.stringify(payload) }),
  removeMount: (name, id) =>
    req(`/api/vms/${encodeURIComponent(name)}/mounts/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  syncMounts: (name) =>
    req(`/api/vms/${encodeURIComponent(name)}/mounts/sync`, { method: 'POST' }),
  getClipboard: (name) => req(`/api/vms/${encodeURIComponent(name)}/clipboard`),
  setClipboardText: (name, text) =>
    req(`/api/vms/${encodeURIComponent(name)}/clipboard`, {
      method: 'POST',
      body: JSON.stringify({ text }),
    }),
  setClipboardMode: (name, mode) =>
    req(`/api/vms/${encodeURIComponent(name)}/clipboard/mode`, {
      method: 'PUT',
      body: JSON.stringify({ mode }),
    }),
  // 底层节点库
  listProxyNodes: () => req('/api/proxy/nodes'),
  parseProxyLink: (link) =>
    req('/api/proxy/nodes/parse', { method: 'POST', body: JSON.stringify({ link }) }),
  importProxySubscription: (payload) =>
    req('/api/proxy/subscription', { method: 'POST', body: JSON.stringify(payload) }),
  saveProxyNode: (node) =>
    req('/api/proxy/nodes', { method: 'POST', body: JSON.stringify(node) }),
  removeProxyNode: (name) =>
    req(`/api/proxy/nodes/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  // 组合后的代理线路（1个出口 或 1个中转+1个出口）
  listProxyProfiles: () => req('/api/proxy/profiles'),
  saveProxyProfile: (prof) =>
    req('/api/proxy/profiles', { method: 'POST', body: JSON.stringify(prof) }),
  removeProxyProfile: (name) =>
    req(`/api/proxy/profiles/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  testProxyProfile: (name) =>
    req(`/api/proxy/profiles/${encodeURIComponent(name)}/test`, { method: 'POST' }),

  setVMProxy: (name, proxyCfg) =>
    req(`/api/vms/${encodeURIComponent(name)}/proxy`, {
      method: 'PUT',
      body: JSON.stringify(proxyCfg),
    }),
  testVMProxy: (name) =>
    req(`/api/vms/${encodeURIComponent(name)}/proxy/test`, { method: 'POST' }),
  vncReady: (name) =>
    req(`/api/vms/${encodeURIComponent(name)}/vnc-ready`),
};
