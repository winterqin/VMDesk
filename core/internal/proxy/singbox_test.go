package proxy

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vmdesk/internal/config"
)

// startMockSOCKS5 启动一个极简本地 SOCKS5 代理用于真机验证单层出口与双层中转->出口链路。
func startMockSOCKS5(t *testing.T, hits *atomic.Int32) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock socks5: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				var hdr [2]byte
				if _, err := io.ReadFull(conn, hdr[:]); err != nil || hdr[0] != 5 {
					return
				}
				methods := make([]byte, int(hdr[1]))
				if _, err := io.ReadFull(conn, methods); err != nil {
					return
				}
				_, _ = conn.Write([]byte{0x05, 0x00})

				var req [4]byte
				if _, err := io.ReadFull(conn, req[:]); err != nil || req[0] != 5 || req[1] != 1 {
					return
				}
				var host string
				switch req[3] {
				case 1:
					var ip [4]byte
					if _, err := io.ReadFull(conn, ip[:]); err != nil {
						return
					}
					host = net.IP(ip[:]).String()
				case 3:
					var l [1]byte
					if _, err := io.ReadFull(conn, l[:]); err != nil {
						return
					}
					b := make([]byte, int(l[0]))
					if _, err := io.ReadFull(conn, b); err != nil {
						return
					}
					host = string(b)
				case 4:
					var ip [16]byte
					if _, err := io.ReadFull(conn, ip[:]); err != nil {
						return
					}
					host = net.IP(ip[:]).String()
				default:
					return
				}
				var portBuf [2]byte
				if _, err := io.ReadFull(conn, portBuf[:]); err != nil {
					return
				}
				port := int(binary.BigEndian.Uint16(portBuf[:]))
				upstream, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)), 5*time.Second)
				if err != nil {
					_, _ = conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
					return
				}
				defer upstream.Close()
				hits.Add(1)
				_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
				go func() {
					_, _ = io.Copy(upstream, conn)
					_ = upstream.Close()
				}()
				_, _ = io.Copy(conn, upstream)
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
}

func TestSingBoxDualLayerAndKillSwitch(t *testing.T) {
	p := config.NewPaths(`E:\VMDesk`)
	if _, err := os.Stat(p.SingBoxBin()); err != nil {
		t.Skipf("sing-box binary not found: %v", err)
	}

	// 目标 HTTP 服务
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("VMDESK_PROXY_OK"))
	}))
	defer srv.Close()

	var relayHits, exitHits atomic.Int32
	relayPort, stopRelay := startMockSOCKS5(t, &relayHits)
	defer stopRelay()
	exitPort, stopExit := startMockSOCKS5(t, &exitHits)
	defer stopExit()

	gcfg := &config.GlobalConfig{
		ProxyNodes: map[string]config.ProxyNode{
			"hk-relay": {Name: "hk-relay", Type: "socks5", Server: "127.0.0.1", Port: relayPort},
			"id-exit":  {Name: "id-exit", Type: "socks5", Server: "127.0.0.1", Port: exitPort},
		},
	}

	// 1. 测试直连出口模式 (direct -> id-exit)
	vmDirect := &config.VMConfig{
		Name: "_test_proxy",
		Proxy: config.VMProxyConfig{
			Mode:       "direct",
			ExitNode:   "id-exit",
			KillSwitch: true,
		},
	}
	defer os.RemoveAll(p.VMDir("_test_proxy"))

	r1, err := StartRunner(p, vmDirect, gcfg)
	if err != nil {
		t.Fatalf("StartRunner direct failed: %v", err)
	}
	defer r1.Close()

	client1 := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return r1.DialTCP(ctx, addr)
			},
		},
	}
	resp, err := client1.Get(srv.URL)
	if err != nil {
		t.Fatalf("direct proxy http get failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "VMDESK_PROXY_OK" {
		t.Fatalf("unexpected body %q", string(body))
	}
	if relayHits.Load() != 0 || exitHits.Load() < 1 {
		t.Fatalf("expected relay=0 exit>=1, got relay=%d exit=%d", relayHits.Load(), exitHits.Load())
	}

	// 2. 测试双层链路 (relay: hk-relay -> id-exit)
	vmRelay := &config.VMConfig{
		Name: "_test_proxy",
		Proxy: config.VMProxyConfig{
			Mode:       "relay",
			RelayNode:  "hk-relay",
			ExitNode:   "id-exit",
			KillSwitch: true,
		},
	}
	r2, err := StartRunner(p, vmRelay, gcfg)
	if err != nil {
		t.Fatalf("StartRunner relay failed: %v", err)
	}
	defer r2.Close()

	beforeExit := exitHits.Load()
	client2 := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return r2.DialTCP(ctx, addr)
			},
		},
	}
	resp2, err := client2.Get(srv.URL)
	if err != nil {
		t.Fatalf("relay proxy http get failed: %v", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if string(body2) != "VMDESK_PROXY_OK" {
		t.Fatalf("unexpected relay body %q", string(body2))
	}
	if relayHits.Load() < 1 || exitHits.Load() <= beforeExit {
		t.Fatalf("expected traffic through BOTH relay and exit, got relay=%d exit=%d (before=%d)", relayHits.Load(), exitHits.Load(), beforeExit)
	}

	// 3. 测试 Kill Switch：关闭出口节点后必须阻断，绝不直连目标
	stopExit()
	_, err = client2.Get(srv.URL)
	if err == nil {
		t.Fatalf("expected kill-switch to block request when exit node is down, but got nil error!")
	}
}

func TestBuildSingBoxOutboundProtocolsAndDetour(t *testing.T) {
	cases := []struct {
		name      string
		node      config.ProxyNode
		detour    string
		wantType  string
		wantErr   bool
		checkFunc func(t *testing.T, out map[string]any)
	}{
		{
			name:     "socks5 with detour and extra protection",
			node:     config.ProxyNode{Type: "socks5", Server: "1.2.3.4", Port: 1080, Username: "u", Password: "p", Extra: map[string]any{"tag": "hijack", "detour": "hijack", "udp_over_tcp": true}},
			detour:   "relay",
			wantType: "socks",
			checkFunc: func(t *testing.T, out map[string]any) {
				if out["tag"] != "exit" || out["detour"] != "relay" {
					t.Fatalf("Extra must not override tag/detour: %+v", out)
				}
				if out["udp_over_tcp"] != true {
					t.Fatalf("expected Extra field passthrough, got %+v", out)
				}
			},
		},
		{
			name:     "shadowsocks default method",
			node:     config.ProxyNode{Type: "ss", Server: "1.2.3.4", Port: 8388, Password: "secret"},
			wantType: "shadowsocks",
			checkFunc: func(t *testing.T, out map[string]any) {
				if out["method"] != "aes-256-gcm" {
					t.Fatalf("expected default aes-256-gcm, got %v", out["method"])
				}
			},
		},
		{
			name:     "vless with TLS and SNI",
			node:     config.ProxyNode{Type: "vless", Server: "example.com", Port: 443, UUID: "11111111-1111-1111-1111-111111111111", TLS: true, SNI: "sni.example.com"},
			wantType: "vless",
			checkFunc: func(t *testing.T, out map[string]any) {
				tlsObj, ok := out["tls"].(map[string]any)
				if !ok || tlsObj["enabled"] != true || tlsObj["server_name"] != "sni.example.com" {
					t.Fatalf("unexpected tls object: %+v", out["tls"])
				}
			},
		},
		{
			name:     "trojan always enables tls",
			node:     config.ProxyNode{Type: "trojan", Server: "example.com", Port: 443, Password: "pw", SNI: "t.example.com"},
			wantType: "trojan",
			checkFunc: func(t *testing.T, out map[string]any) {
				tlsObj, ok := out["tls"].(map[string]any)
				if !ok || tlsObj["enabled"] != true || tlsObj["server_name"] != "t.example.com" {
					t.Fatalf("expected trojan tls enabled with SNI, got %+v", out["tls"])
				}
			},
		},
		{
			name:     "hysteria2",
			node:     config.ProxyNode{Type: "hysteria2", Server: "example.com", Port: 443, Password: "pw"},
			wantType: "hysteria2",
		},
		{
			name:     "direct",
			node:     config.ProxyNode{Type: "direct"},
			wantType: "direct",
		},
		{
			name:    "unsupported protocol",
			node:    config.ProxyNode{Type: "wireguard", Server: "1.2.3.4", Port: 51820},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := buildSingBoxOutbound(tc.node, "exit", tc.detour)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out["type"] != tc.wantType {
				t.Fatalf("type=%v, want %v", out["type"], tc.wantType)
			}
			if tc.checkFunc != nil {
				tc.checkFunc(t, out)
			}
		})
	}
}

func TestStartRunnerSystemModeAndNilConfigGuard(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	r, err := StartRunner(p, &config.VMConfig{Name: "vm1", Proxy: config.VMProxyConfig{Mode: "system"}}, nil)
	if err != nil {
		t.Fatalf("system mode StartRunner failed: %v", err)
	}
	defer r.Close()
	if r.Mode() != "system" {
		t.Fatalf("expected system mode, got %s", r.Mode())
	}

	// Non-system mode with nil global config must hit the explicit nil gcfg guard (before checking sing-box binary)
	_, err = StartRunner(p, &config.VMConfig{Name: "vm1", Proxy: config.VMProxyConfig{Mode: "direct", ExitNode: "e1"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "global proxy config") {
		t.Fatalf("expected nil global proxy config error, got: %v", err)
	}

	// Profile referencing invalid mode="system" must fail closed instead of routing direct
	badGcfg := &config.GlobalConfig{
		ProxyProfiles: map[string]config.ProxyProfile{
			"bad": {Name: "bad", Mode: "system"},
		},
	}
	if _, err := StartRunner(p, &config.VMConfig{Name: "vm1", Proxy: config.VMProxyConfig{ProfileName: "bad"}}, badGcfg); err == nil {
		t.Fatalf("expected error for profile with mode=system")
	}

	// TestProfile rejects invalid mode before launching sing-box
	if res := TestProfile(p, config.ProxyProfile{Name: "bad", Mode: "system"}, badGcfg); res.OK || res.Error == "" {
		t.Fatalf("expected TestProfile to reject mode=system, got %+v", res)
	}

	// Sanitize probe name prevents path traversal
	if got := sanitizeProbeName("../bad/profile?name"); got != "badprofilename" {
		t.Fatalf("unexpected sanitized probe name: %q", got)
	}
}
