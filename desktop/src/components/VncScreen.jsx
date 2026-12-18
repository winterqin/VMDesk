import React, { useEffect, useRef, useState } from 'react';
import RFB from '@novnc/novnc';
import { RefreshCw, Monitor, Sun, FileText } from 'lucide-react';
import { api } from '../api.js';

export default function VncScreen({
  vmName,
  target = 'desktop',
  desktopReady = true,
  bootSeconds = 0,
  reconnectNonce = 0,
  compact = false,
  onReadyRef,
  onShowLogs,
}) {
  const hostRef = useRef(null);
  const rfbRef = useRef(null);
  const [status, setStatus] = useState('connecting');
  const [message, setMessage] = useState('正在连接画面...');

  const waitingDesktop = target === 'desktop' && !desktopReady;

  useEffect(() => {
    if (waitingDesktop || !hostRef.current || !vmName) return;

    let disposed = false;
    setStatus('connecting');
    setMessage('正在建立图形画面通道...');

    const wsUrl = `${api.wsBase}/ws/vms/${encodeURIComponent(vmName)}/vnc?target=${encodeURIComponent(target)}`;

    let rfb;
    try {
      rfb = new RFB(hostRef.current, wsUrl, {
        credentials: { password: '' },
      });
      rfb.scaleViewport = true;
      rfb.resizeSession = target === 'desktop';
      rfb.showDotCursor = true;
      rfb.background = '#252018';
      rfb.focusOnClick = true;

      rfb.addEventListener('connect', () => {
        if (disposed) return;
        setStatus('connected');
        setMessage('');
      });

      rfb.addEventListener('disconnect', (e) => {
        if (disposed) return;
        setStatus('disconnected');
        setMessage(e?.detail?.clean ? '画面连接已断开' : '桌面通道暂未响应，点击重试即可重连');
      });

      rfbRef.current = rfb;
      if (onReadyRef) onReadyRef.current = rfb;
    } catch (err) {
      setStatus('disconnected');
      setMessage(String(err));
    }

    return () => {
      disposed = true;
      if (onReadyRef) onReadyRef.current = null;
      try {
        rfb?.disconnect();
      } catch (_) {}
      rfbRef.current = null;
    };
  }, [vmName, target, waitingDesktop, reconnectNonce]);

  return (
    <div className="vnc-frame" style={compact ? { borderRadius: 8 } : undefined}>
      <div ref={hostRef} className="vnc-canvas-host" />

      {waitingDesktop && (
        <div className="boot-splash">
          <div className="pulse-ring">
            <Sun size={28} />
          </div>
          <div style={{ fontSize: 16, fontWeight: 700 }}>正在启动 Ubuntu 桌面环境…</div>
          <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', maxWidth: 420 }}>
            系统正在引导并拉起 XFCE 桌面，就绪后将自动切入画面（已等待 <b>{bootSeconds} 秒</b>）。
          </div>
          <div style={{ display: 'flex', gap: 8, marginTop: 4 }}>
            {onShowLogs && (
              <button className="btn btn-sm" onClick={onShowLogs}>
                <FileText size={13} /> 在下方查看启动日志
              </button>
            )}
            <button
              className="btn btn-ghost btn-sm"
              onClick={() => window.dispatchEvent(new CustomEvent('vmdesk:force-connect-desktop'))}
            >
              <RefreshCw size={12} /> 立即尝试连接
            </button>
          </div>
        </div>
      )}

      {!waitingDesktop && status !== 'connected' && (
        <div className="boot-splash" style={{ background: 'rgba(37, 32, 24, 0.78)', color: '#FAF4E1' }}>
          <Monitor size={30} color="#F2C879" />
          <div style={{ fontSize: 14, fontWeight: 600 }}>
            {status === 'connecting' ? '正在连接图形画面...' : '画面暂未连接'}
          </div>
          <div style={{ fontSize: 12, color: '#D7CBB0', maxWidth: 340 }}>{message}</div>
          {status === 'disconnected' && (
            <button
              className="btn btn-primary btn-sm"
              onClick={() => window.dispatchEvent(new CustomEvent('vmdesk:reconnect-vnc'))}
            >
              <RefreshCw size={13} /> 重新连接
            </button>
          )}
        </div>
      )}
    </div>
  );
}
