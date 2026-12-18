package vncproxy

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  64 * 1024,
	WriteBufferSize: 64 * 1024,
	Subprotocols:    []string{"binary"},
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// BridgeWebSocket 将 noVNC WebSocket 连接透明桥接到本地 VNC TCP 端口。
// 优先尝试 primaryPort（如 Guest 桌面 TigerVNC），不通时自动回退到 fallbackPort（QEMU 硬件控制台 VNC）。
func BridgeWebSocket(w http.ResponseWriter, r *http.Request, primaryPort, fallbackPort int) {
	var tcpConn net.Conn
	var err error

	if primaryPort > 0 {
		tcpConn, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", primaryPort), 1200*time.Millisecond)
		if err == nil {
			if tc, ok := tcpConn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			// 验证 VNC 确实处于活跃监听且有 RFB 握手，避免 QEMU hostfwd 接受 TCP 后立刻 EOF
			_ = tcpConn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			banner := make([]byte, 12)
			n, rerr := io.ReadFull(tcpConn, banner)
			_ = tcpConn.SetReadDeadline(time.Time{})
			if rerr != nil || n < 4 || string(banner[:3]) != "RFB" {
				_ = tcpConn.Close()
				tcpConn = nil
			} else {
				// 拿到握手头，升级 WS 后先发给浏览器
				serveWithBanner(w, r, tcpConn, banner[:n])
				return
			}
		}
	}

	if tcpConn == nil && fallbackPort > 0 {
		tcpConn, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", fallbackPort), 2*time.Second)
		if err != nil {
			http.Error(w, fmt.Sprintf("vnc target unavailable: %v", err), http.StatusBadGateway)
			return
		}
		if tc, ok := tcpConn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		serveWithBanner(w, r, tcpConn, nil)
		return
	}

	http.Error(w, "no active vnc endpoint for vm", http.StatusBadGateway)
}

func serveWithBanner(w http.ResponseWriter, r *http.Request, tcpConn net.Conn, initial []byte) {
	defer tcpConn.Close()
	wsConn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer wsConn.Close()

	if len(initial) > 0 {
		if err := wsConn.WriteMessage(websocket.BinaryMessage, initial); err != nil {
			return
		}
	}

	errCh := make(chan error, 2)

	// TCP -> WebSocket
	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, err := tcpConn.Read(buf)
			if n > 0 {
				if werr := wsConn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					errCh <- werr
					return
				}
			}
			if err != nil {
				errCh <- err
				return
			}
		}
	}()

	// WebSocket -> TCP
	go func() {
		for {
			msgType, payload, err := wsConn.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			if msgType != websocket.BinaryMessage && msgType != websocket.TextMessage {
				continue
			}
			if len(payload) > 0 {
				if _, werr := tcpConn.Write(payload); werr != nil {
					errCh <- werr
					return
				}
			}
		}
	}()

	<-errCh
}
