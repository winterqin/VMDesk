import React, { useEffect, useRef, useState } from 'react';
import RFB from '@novnc/novnc';
import { RefreshCw, Monitor, Sun, FileText } from 'lucide-react';
import { api } from '../api.js';

function applyDisplayToRFB(rfb, target, displayCfg) {
  if (!rfb) return;
  const scaleMode = displayCfg?.scale_mode || 'fit';
  const resMode = displayCfg?.resolution_mode || 'auto';
  const quality = displayCfg?.quality || 'balanced';

  rfb.scaleViewport = scaleMode !== 'native';
  rfb.resizeSession = target === 'desktop' && resMode !== 'fixed';
  rfb.showDotCursor = true;

  if (quality === 'fast') {
    rfb.qualityLevel = 3;
    rfb.compressionLevel = 6;
  } else if (quality === 'sharp') {
    rfb.qualityLevel = 9;
    rfb.compressionLevel = 0;
  } else {
    rfb.qualityLevel = 6;
    rfb.compressionLevel = 2;
  }
}

export default function VncScreen({
  vmName,
  target = 'desktop',
  desktopReady = true,
  bootSeconds = 0,
  displayCfg = null,
  reconnectNonce = 0,
  compact = false,
  onReadyRef,
  onShowLogs,
}) {
  const hostRef = useRef(null);
  const rfbRef = useRef(null);
  const displayCfgRef = useRef(displayCfg);
  displayCfgRef.current = displayCfg;
  const [status, setStatus] = useState('connecting');
  const [message, setMessage] = useState('正在连接画面...');

  const waitingDesktop = target === 'desktop' && !desktopReady;

  useEffect(() => {
    if (waitingDesktop || !hostRef.current || !vmName) return;

    let disposed = false;
    let rfb = null;
    let retryTimer = null;
    let autoRetries = 0;
    const MAX_AUTO_RETRIES = 2;

    const wsUrl = `${api.wsBase}/ws/vms/${encodeURIComponent(vmName)}/vnc?target=${encodeURIComponent(target)}`;

    const connect = () => {
      if (disposed || !hostRef.current) return;
      setStatus('connecting');
      setMessage(autoRetries > 0 ? `正在自动重连画面（第 ${autoRetries} 次）...` : '正在建立图形画面通道...');

      try {
        // 清理前一次 RFB 可能残留的 canvas 节点，避免同步刷新重连撞车
        hostRef.current.innerHTML = '';
        rfb = new RFB(hostRef.current, wsUrl, {
          credentials: { password: '' },
        });
        rfb.background = '#252018';
        rfb.focusOnClick = true;
        applyDisplayToRFB(rfb, target, displayCfgRef.current);

        rfb.addEventListener('connect', () => {
          if (disposed) return;
          autoRetries = 0;
          setStatus('connected');
          setMessage('');
        });

        rfb.addEventListener('disconnect', (e) => {
          if (disposed) return;
          rfb = null;
          rfbRef.current = null;
          if (onReadyRef) onReadyRef.current = null;

          if (!e?.detail?.clean && autoRetries < MAX_AUTO_RETRIES) {
            autoRetries += 1;
            const delayMs = autoRetries === 1 ? 500 : 1200;
            setStatus('connecting');
            setMessage(`画面连接抖动，${(delayMs / 1000).toFixed(1)} 秒后自动重连...`);
            retryTimer = setTimeout(connect, delayMs);
            return;
          }

          setStatus('disconnected');
          setMessage(e?.detail?.clean ? '画面连接已断开' : '桌面通道暂未响应，点击重试即可重连');
        });

        rfbRef.current = rfb;
        if (onReadyRef) onReadyRef.current = rfb;
      } catch (err) {
        setStatus('disconnected');
        setMessage(String(err));
      }
    };

    // 手动刷新（reconnectNonce > 0）时等待 120ms 让前一条 WebSocket/Canvas 彻底释放
    const initialDelay = reconnectNonce > 0 ? 120 : 0;
    if (initialDelay > 0) {
      setStatus('connecting');
      setMessage('正在刷新图形画面...');
      retryTimer = setTimeout(connect, initialDelay);
    } else {
      connect();
    }

    return () => {
      disposed = true;
      if (retryTimer) clearTimeout(retryTimer);
      if (onReadyRef) onReadyRef.current = null;
      try {
        rfb?.disconnect();
      } catch (_) {}
      rfb = null;
      rfbRef.current = null;
    };
  }, [vmName, target, waitingDesktop, reconnectNonce]);

  // 画质、缩放、自适应分辨率变化时无需重连，直接热更新 RFB 属性
  useEffect(() => {
    if (rfbRef.current) {
      applyDisplayToRFB(rfbRef.current, target, displayCfg);
    }
  }, [
    target,
    displayCfg?.scale_mode,
    displayCfg?.resolution_mode,
    displayCfg?.quality,
  ]);

  return (
    <div className="vnc-frame" style={compact ? { borderRadius: 8 } : undefined}>
      <div ref={hostRef} className="vnc-canvas-host" style={{ overflow: displayCfg?.scale_mode === 'native' ? 'auto' : 'hidden' }} />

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
