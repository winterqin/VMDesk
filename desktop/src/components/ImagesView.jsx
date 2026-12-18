import React, { useState } from 'react';
import { Layers, Plus, HardDrive, Sparkles, Download } from 'lucide-react';
import { api } from '../api.js';

export default function ImagesView({ images, onCreateFromImage, onRefresh, notify }) {
  const [pulling, setPulling] = useState(false);

  async function handlePull(alias) {
    setPulling(true);
    notify?.(`正在下载官方纯净镜像 ${alias}（约 580 MB，含 SHA256 校验，请稍候）...`);
    try {
      await api.pullImage(alias, false);
      await onRefresh?.();
      notify?.(`镜像 ${alias} 下载完成！现在可以直接基于它新建工作区`);
    } catch (err) {
      notify?.(`镜像下载失败: ${err.message}`);
    } finally {
      setPulling(false);
    }
  }

  return (
    <div className="page-view">
      <div className="page-inner">
        <div className="page-header">
          <div>
            <div className="page-title">母镜像模板库</div>
            <div className="page-desc">
              基于只读母镜像秒级派生任意数量的独立工作区（写时复制差分盘）。在任意工作区装好常用软件后，可一键「固化为新母镜像」永久复用。
            </div>
          </div>
          <button
            className="btn btn-primary"
            disabled={pulling}
            onClick={() => handlePull('ubuntu-24.04')}
          >
            <Download size={14} /> {pulling ? '正在下载 Ubuntu 24.04...' : '下载官方 Ubuntu 24.04'}
          </button>
        </div>

        {(!images || images.length === 0) && (
          <div className="card" style={{ alignItems: 'center', padding: 36, textAlign: 'center' }}>
            <Layers size={34} color="var(--accent)" />
            <div style={{ fontSize: 16, fontWeight: 700 }}>本地暂无系统母镜像</div>
            <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', maxWidth: 440 }}>
              首次使用请先下载约 580 MB 的官方纯净 Ubuntu 24.04 镜像（自动优先高速镜像源并校验完整性），之后即可秒级创建任意多个隔离工作区。
            </div>
            <button
              className="btn btn-primary"
              disabled={pulling}
              onClick={() => handlePull('ubuntu-24.04')}
            >
              <Download size={14} /> {pulling ? '正在下载中，请稍候...' : '一键下载 Ubuntu 24.04 母镜像'}
            </button>
          </div>
        )}

        <div className="grid-2">
          {(images || []).map((img) => {
            const isDesktop = img.name.toLowerCase().includes('desktop');
            return (
              <div key={img.name} className="card">
                <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 10 }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                    <div
                      style={{
                        width: 40,
                        height: 40,
                        borderRadius: 11,
                        background: isDesktop ? 'var(--green-soft)' : 'var(--accent-soft)',
                        color: isDesktop ? 'var(--green)' : 'var(--accent)',
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                      }}
                    >
                      {isDesktop ? <Sparkles size={20} /> : <Layers size={20} />}
                    </div>
                    <div>
                      <div style={{ fontWeight: 700, fontSize: 14 }}>{img.name}</div>
                      <div style={{ display: 'flex', gap: 6, marginTop: 4 }}>
                        <span className={`pill ${isDesktop ? 'green' : 'amber'}`}>
                          {isDesktop ? '预装 XFCE 桌面 · 推荐' : '纯净系统母镜像'}
                        </span>
                        <span className="pill">
                          <HardDrive size={10} /> {img.size_mb} MB
                        </span>
                      </div>
                    </div>
                  </div>
                </div>

                <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                  {isDesktop
                    ? '已内置轻量 XFCE4 桌面、中文字体、实时共享挂载与剪贴板服务，基于它新建工作区开机直接进桌面。'
                    : '官方纯净 Ubuntu 24.04 Cloud 镜像，适合从零定制全新纯净环境（无历史用户残留）。'}
                </div>

                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 4 }}>
                  <span className="mono" style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                    {img.path}
                  </span>
                  <button className="btn btn-primary btn-sm" onClick={() => onCreateFromImage(img.name)}>
                    <Plus size={13} /> 以此新建工作区
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
