import React, { useState } from 'react';
import { X, Plus } from 'lucide-react';

const REGION_PRESETS = [
  { label: '印尼 (ID)', region: 'ID', tz: 'Asia/Jakarta', locale: 'en_US.UTF-8' },
  { label: '美国美西 (US)', region: 'US', tz: 'America/Los_Angeles', locale: 'en_US.UTF-8' },
  { label: '美国美东 (US)', region: 'US-E', tz: 'America/New_York', locale: 'en_US.UTF-8' },
  { label: '新加坡 (SG)', region: 'SG', tz: 'Asia/Singapore', locale: 'en_US.UTF-8' },
  { label: '日本 (JP)', region: 'JP', tz: 'Asia/Tokyo', locale: 'en_US.UTF-8' },
  { label: '英国 (UK)', region: 'UK', tz: 'Europe/London', locale: 'en_US.UTF-8' },
];

export default function CreateVmModal({ images, initialImage, onClose, onCreate }) {
  const defaultImg =
    initialImage ||
    images.find((i) => i.name.includes('desktop'))?.name ||
    images[0]?.name ||
    'ubuntu-24.04';
  const [name, setName] = useState('ubuntu-us');
  const [baseImage, setBaseImage] = useState(defaultImg);
  const [cpus, setCpus] = useState(4);
  const [memoryMB, setMemoryMB] = useState(4096);
  const [diskGB, setDiskGB] = useState(30);
  const [regionTag, setRegionTag] = useState('US');
  const [timezone, setTimezone] = useState('America/Los_Angeles');
  const [locale, setLocale] = useState('en_US.UTF-8');
  const [username, setUsername] = useState('alex');
  const [password, setPassword] = useState('alex1234');
  const [hostname, setHostname] = useState('');
  const [maskHW, setMaskHW] = useState(true);
  const [blockIPv6, setBlockIPv6] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [err, setErr] = useState('');

  async function submit(e) {
    e.preventDefault();
    setErr('');
    setSubmitting(true);
    try {
      await onCreate({
        name: name.trim(),
        base_image: baseImage,
        cpus: Number(cpus),
        memory_mb: Number(memoryMB),
        disk_size_gb: Number(diskGB),
        region_tag: regionTag,
        timezone,
        locale,
        username: username.trim() || 'alex',
        password: password || 'alex1234',
        hostname: hostname.trim(),
        mask_hw: maskHW,
        block_ipv6: blockIPv6,
      });
      onClose();
    } catch (ex) {
      setErr(ex.message || String(ex));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <form className="modal-card" onClick={(e) => e.stopPropagation()} onSubmit={submit}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <div style={{ fontSize: 16, fontWeight: 700 }}>新建隔离工作区</div>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            <X size={14} />
          </button>
        </div>

        <div className="row-2">
          <div className="field">
            <label>工作区名称（仅英文/数字/-）</label>
            <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
          </div>
          <div className="field">
            <label>母镜像模板</label>
            <select className="select" value={baseImage} onChange={(e) => setBaseImage(e.target.value)}>
              {images.map((img) => (
                <option key={img.name} value={img.name}>
                  {img.name} ({img.size_mb} MB)
                </option>
              ))}
              {images.length === 0 && <option value="ubuntu-24.04">ubuntu-24.04</option>}
            </select>
          </div>
        </div>

        <div className="field">
          <label>地区预设（自动对齐时区与环境）</label>
          <div className="preset-row">
            {REGION_PRESETS.map((p) => (
              <button
                type="button"
                key={p.label}
                className={`radio-chip ${timezone === p.tz ? 'active' : ''}`}
                onClick={() => {
                  setRegionTag(p.region);
                  setTimezone(p.tz);
                  setLocale(p.locale);
                }}
              >
                {p.label}
              </button>
            ))}
          </div>
        </div>

        <div className="row-2">
          <div className="field">
            <label>时区</label>
            <input className="input" value={timezone} onChange={(e) => setTimezone(e.target.value)} />
          </div>
          <div className="field">
            <label>地区标签</label>
            <input className="input" value={regionTag} onChange={(e) => setRegionTag(e.target.value)} />
          </div>
        </div>

        <div className="row-2">
          <div className="field">
            <label>CPU 核数 / 内存 (MB)</label>
            <div style={{ display: 'flex', gap: 6 }}>
              <input className="input" type="number" min={2} max={12} value={cpus} onChange={(e) => setCpus(e.target.value)} />
              <input className="input" type="number" min={2048} max={16384} step={512} value={memoryMB} onChange={(e) => setMemoryMB(e.target.value)} />
            </div>
          </div>
          <div className="field">
            <label>差分磁盘上限 (GB)</label>
            <input className="input" type="number" min={15} max={200} value={diskGB} onChange={(e) => setDiskGB(e.target.value)} />
          </div>
        </div>

        <div className="row-2">
          <div className="field">
            <label>Linux 用户名（避免暴露虚拟机字样）</label>
            <input className="input" value={username} onChange={(e) => setUsername(e.target.value)} placeholder="alex" />
          </div>
          <div className="field">
            <label>登录密码（sudo -i 免密切 root）</label>
            <input className="input" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="alex1234" />
          </div>
        </div>

        <div className="field">
          <label>系统主机名（留空自动生成随机 PC 名如 desktop-7k4m2a）</label>
          <input className="input" value={hostname} onChange={(e) => setHostname(e.target.value)} placeholder="留空自动生成" />
        </div>

        <div style={{ display: 'flex', gap: 16, fontSize: 12.5 }}>
          <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
            <input type="checkbox" checked={maskHW} onChange={(e) => setMaskHW(e.target.checked)} />
            开启硬件伪装（Intel 网卡 / 品牌主板 / 三星 SSD）
          </label>
          <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
            <input type="checkbox" checked={blockIPv6} onChange={(e) => setBlockIPv6(e.target.checked)} />
            禁用 IPv6 防泄漏
          </label>
        </div>

        {err && <div className="pill red" style={{ borderRadius: 8, padding: '6px 10px' }}>{err}</div>}

        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
          <button type="button" className="btn" onClick={onClose}>取消</button>
          <button type="submit" className="btn btn-primary" disabled={submitting}>
            <Plus size={14} /> {submitting ? '创建中...' : '创建工作区'}
          </button>
        </div>
      </form>
    </div>
  );
}
