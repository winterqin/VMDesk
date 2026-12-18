package proxy

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"vmdesk/internal/config"
)

// Runner 封装单台 VM 的代理出站内核（基于 sing-box 支持直连出口与中转→出口双层链路）。
type Runner struct {
	mu         sync.Mutex
	vmName     string
	mode       string // system | direct | relay
	killSwitch bool
	socksPort  int
	configPath string
	cmd        *exec.Cmd
	closed     bool
	relayName  string
	exitName   string
}

// StartRunner 根据 VM 的双层代理策略启动一个独立的 sing-box 实例（或直连系统模式）。
func StartRunner(p config.Paths, vm *config.VMConfig, gcfg *config.GlobalConfig) (*Runner, error) {
	mode := vm.Proxy.Mode
	relayName := vm.Proxy.RelayNode
	exitName := vm.Proxy.ExitNode
	if vm.Proxy.ProfileName != "" {
		if gcfg == nil {
			return nil, fmt.Errorf("global proxy config is nil")
		}
		prof, ok := gcfg.ProxyProfiles[vm.Proxy.ProfileName]
		if !ok {
			return nil, fmt.Errorf("proxy profile %q not found", vm.Proxy.ProfileName)
		}
		if prof.Mode != "direct" && prof.Mode != "relay" {
			return nil, fmt.Errorf("proxy profile %q has invalid mode %q", vm.Proxy.ProfileName, prof.Mode)
		}
		mode = prof.Mode
		relayName = prof.RelayNode
		exitName = prof.ExitNode
	}

	r := &Runner{
		vmName:     vm.Name,
		mode:       mode,
		killSwitch: vm.Proxy.KillSwitch,
		relayName:  relayName,
		exitName:   exitName,
	}
	if r.mode == "" || r.mode == "system" {
		r.mode = "system"
		return r, nil
	}
	if r.mode != "direct" && r.mode != "relay" {
		return nil, fmt.Errorf("unsupported proxy mode %q", r.mode)
	}
	if gcfg == nil {
		return nil, fmt.Errorf("global proxy config is nil")
	}

	if _, err := os.Stat(p.SingBoxBin()); err != nil {
		return nil, fmt.Errorf("sing-box binary not found at %s", p.SingBoxBin())
	}

	exitNode, ok := gcfg.ProxyNodes[exitName]
	if !ok {
		return nil, fmt.Errorf("exit proxy node %q not found", exitName)
	}

	var outbounds []map[string]any
	if r.mode == "relay" {
		relayNode, ok := gcfg.ProxyNodes[relayName]
		if !ok {
			return nil, fmt.Errorf("relay proxy node %q not found", relayName)
		}
		relayOut, err := buildSingBoxOutbound(relayNode, "relay", "")
		if err != nil {
			return nil, fmt.Errorf("relay node %q: %w", relayNode.Name, err)
		}
		exitOut, err := buildSingBoxOutbound(exitNode, "exit", "relay")
		if err != nil {
			return nil, fmt.Errorf("exit node %q: %w", exitNode.Name, err)
		}
		outbounds = append(outbounds, relayOut, exitOut)
	} else {
		exitOut, err := buildSingBoxOutbound(exitNode, "exit", "")
		if err != nil {
			return nil, fmt.Errorf("exit node %q: %w", exitNode.Name, err)
		}
		outbounds = append(outbounds, exitOut)
	}

	// 分配本地 sing-box SOCKS5 监听端口
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	r.socksPort = port

	sbCfg := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"inbounds": []map[string]any{
			{
				"type":        "socks",
				"tag":         "socks-in",
				"listen":      "127.0.0.1",
				"listen_port": port,
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"final": "exit",
		},
	}

	raw, err := json.MarshalIndent(sbCfg, "", "  ")
	if err != nil {
		return nil, err
	}
	cfgDir := p.VMDir(vm.Name)
	_ = os.MkdirAll(cfgDir, 0o755)
	r.configPath = filepath.Join(cfgDir, fmt.Sprintf("singbox-%d.json", port))
	if err := os.WriteFile(r.configPath, raw, 0o600); err != nil {
		return nil, err
	}

	logFile, _ := os.OpenFile(filepath.Join(cfgDir, "singbox.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	cmd := exec.Command(p.SingBoxBin(), "run", "-c", r.configPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000, HideWindow: true}
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		_ = os.Remove(r.configPath)
		return nil, fmt.Errorf("start sing-box failed: %w", err)
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	r.cmd = cmd

	// 等待 sing-box 本地端口就绪
	deadline := time.Now().Add(4 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 150*time.Millisecond)
		if derr == nil {
			_ = c.Close()
			ready = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		r.Close()
		logTail, _ := os.ReadFile(filepath.Join(cfgDir, "singbox.log"))
		return nil, fmt.Errorf("sing-box did not become ready on port %d: %s", port, string(logTail))
	}
	return r, nil
}

func (r *Runner) Mode() string      { return r.mode }
func (r *Runner) SocksPort() int    { return r.socksPort }
func (r *Runner) KillSwitch() bool  { return r.killSwitch }
func (r *Runner) RelayName() string { return r.relayName }
func (r *Runner) ExitName() string  { return r.exitName }

func (r *Runner) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
		_, _ = r.cmd.Process.Wait()
	}
	if r.configPath != "" {
		_ = os.Remove(r.configPath)
	}
}

// DialTCP 经由当前模式拨号：
// - system: 宿主机直连；
// - direct / relay: 严格走本地 sing-box SOCKS5（若开启 Kill Switch，失败绝不回落直连）。
func (r *Runner) DialTCP(ctx context.Context, addr string) (net.Conn, error) {
	if r == nil || r.mode == "system" {
		d := &net.Dialer{Timeout: 12 * time.Second}
		return d.DialContext(ctx, "tcp", addr)
	}

	conn, err := dialSOCKS5(ctx, fmt.Sprintf("127.0.0.1:%d", r.socksPort), addr)
	if err != nil {
		if r.killSwitch {
			return nil, fmt.Errorf("kill-switch blocked direct fallback (proxy dial error: %w)", err)
		}
		d := &net.Dialer{Timeout: 10 * time.Second}
		return d.DialContext(ctx, "tcp", addr)
	}
	return conn, nil
}

// ResolveDNSViaProxy 通过代理 TCP 隧道向远端公共 DNS（1.1.1.1:53 / 8.8.8.8:53）解析，杜绝宿主机本地 DNS 泄漏。
func (r *Runner) ResolveDNSViaProxy(ctx context.Context, dnsQuery []byte) ([]byte, error) {
	if len(dnsQuery) < 12 {
		return nil, errors.New("dns query too short")
	}
	servers := []string{"1.1.1.1:53", "8.8.8.8:53", "223.5.5.5:53"}
	if r != nil && r.mode != "system" {
		// 代理模式优先境外远端 DNS，避免污染与泄漏
		servers = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}

	var lastErr error
	for _, srv := range servers {
		conn, err := r.DialTCP(ctx, srv)
		if err != nil {
			lastErr = err
			continue
		}
		_ = conn.SetDeadline(time.Now().Add(6 * time.Second))
		frame := make([]byte, 2+len(dnsQuery))
		binary.BigEndian.PutUint16(frame[0:2], uint16(len(dnsQuery)))
		copy(frame[2:], dnsQuery)
		if _, err := conn.Write(frame); err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}
		respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if respLen <= 0 || respLen > 65535 {
			_ = conn.Close()
			lastErr = fmt.Errorf("invalid dns reply length %d", respLen)
			continue
		}
		resp := make([]byte, respLen)
		if _, err := io.ReadFull(conn, resp); err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}
		_ = conn.Close()
		return resp, nil
	}
	return nil, fmt.Errorf("remote dns failed: %w", lastErr)
}

func dialSOCKS5(ctx context.Context, proxyAddr, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, err
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return nil, fmt.Errorf("invalid target port %q", portStr)
	}

	d := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(12 * time.Second))

	// Greeting: VER=5, NMETHODS=1, NOAUTH=0
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var greet [2]byte
	if _, err := io.ReadFull(conn, greet[:]); err != nil || greet[0] != 0x05 || greet[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 greeting failed: %v", err)
	}

	// CONNECT request
	var req []byte
	req = append(req, 0x05, 0x01, 0x00)
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(req, 0x01)
			req = append(req, ip4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			_ = conn.Close()
			return nil, fmt.Errorf("hostname too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, host...)
	}
	req = append(req, byte(portNum>>8), byte(portNum&0xff))
	if _, err := conn.Write(req); err != nil {
		_ = conn.Close()
		return nil, err
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if hdr[0] != 0x05 || hdr[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect rejected with code 0x%02x", hdr[1])
	}
	// 消费 BND.ADDR + BND.PORT
	switch hdr[3] {
	case 0x01:
		_, err = io.ReadFull(conn, make([]byte, 4+2))
	case 0x04:
		_, err = io.ReadFull(conn, make([]byte, 16+2))
	case 0x03:
		var l [1]byte
		if _, err = io.ReadFull(conn, l[:]); err == nil {
			_, err = io.ReadFull(conn, make([]byte, int(l[0])+2))
		}
	default:
		err = fmt.Errorf("unknown socks5 atyp 0x%02x", hdr[3])
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func buildSingBoxOutbound(n config.ProxyNode, tag, detour string) (map[string]any, error) {
	out := map[string]any{
		"tag":         tag,
		"server":      n.Server,
		"server_port": n.Port,
	}
	if detour != "" {
		out["detour"] = detour
	}

	switch n.Type {
	case "socks5", "socks":
		out["type"] = "socks"
		out["version"] = "5"
		if n.Username != "" {
			out["username"] = n.Username
		}
		if n.Password != "" {
			out["password"] = n.Password
		}
	case "http", "https":
		out["type"] = "http"
		if n.Username != "" {
			out["username"] = n.Username
		}
		if n.Password != "" {
			out["password"] = n.Password
		}
		if n.TLS || n.Type == "https" {
			tlsObj := map[string]any{"enabled": true}
			if n.SNI != "" {
				tlsObj["server_name"] = n.SNI
			}
			out["tls"] = tlsObj
		}
	case "shadowsocks", "ss":
		out["type"] = "shadowsocks"
		method := n.Method
		if method == "" {
			method = "aes-256-gcm"
		}
		out["method"] = method
		out["password"] = n.Password
	case "vless":
		out["type"] = "vless"
		out["uuid"] = n.UUID
		if n.TLS {
			tlsObj := map[string]any{"enabled": true}
			if n.SNI != "" {
				tlsObj["server_name"] = n.SNI
			}
			out["tls"] = tlsObj
		}
	case "vmess":
		out["type"] = "vmess"
		out["uuid"] = n.UUID
		out["security"] = "auto"
		if n.TLS {
			tlsObj := map[string]any{"enabled": true}
			if n.SNI != "" {
				tlsObj["server_name"] = n.SNI
			}
			out["tls"] = tlsObj
		}
	case "trojan":
		out["type"] = "trojan"
		out["password"] = n.Password
		tlsObj := map[string]any{"enabled": true}
		if n.SNI != "" {
			tlsObj["server_name"] = n.SNI
		}
		out["tls"] = tlsObj
	case "hysteria2":
		out["type"] = "hysteria2"
		out["password"] = n.Password
		tlsObj := map[string]any{"enabled": true}
		if n.SNI != "" {
			tlsObj["server_name"] = n.SNI
		}
		out["tls"] = tlsObj
	case "direct":
		return map[string]any{"type": "direct", "tag": tag}, nil
	default:
		return nil, fmt.Errorf("unsupported proxy node type %q", n.Type)
	}

	// 允许通过 Extra 透传自定义 sing-box 高级字段（如 reality/ws/grpc/utls 等）
	for k, v := range n.Extra {
		if k != "tag" && k != "detour" {
			out[k] = v
		}
	}
	return out, nil
}

// TestProfile 启动临时 sing-box 实例真实跑通整条代理链路（单出口 或 中转→出口），
// 测量真实端到端 HTTPS 延迟并获取出口 IP、国家/城市、ISP 与归属时区。
func TestProfile(p config.Paths, prof config.ProxyProfile, gcfg *config.GlobalConfig) config.ProxyTestResult {
	res := config.ProxyTestResult{
		TestedAt: config.NowRFC3339(),
	}
	if prof.Mode != "direct" && prof.Mode != "relay" {
		res.Error = fmt.Sprintf("invalid proxy profile mode %q (expected direct or relay)", prof.Mode)
		return res
	}
	safeName := sanitizeProbeName(prof.Name)
	tmpVM := &config.VMConfig{
		Name: fmt.Sprintf("_probe_%s_%d", safeName, time.Now().UnixNano()),
		Proxy: config.VMProxyConfig{
			Mode:       prof.Mode,
			RelayNode:  prof.RelayNode,
			ExitNode:   prof.ExitNode,
			KillSwitch: true,
		},
	}
	defer os.RemoveAll(p.VMDir(tmpVM.Name))

	runner, err := StartRunner(p, tmpVM, gcfg)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer runner.Close()

	client := &http.Client{
		Timeout: 14 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return runner.DialTCP(ctx, addr)
			},
		},
	}

	endpoints := []string{
		"https://ipinfo.io/json",
		"http://ip-api.com/json",
	}
	var lastErr error
	for _, ep := range endpoints {
		start := time.Now()
		resp, err := client.Get(ep)
		elapsed := time.Since(start).Milliseconds()
		if err != nil {
			lastErr = err
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		_ = resp.Body.Close()
		if rerr != nil {
			lastErr = fmt.Errorf("read %s: %w", ep, rerr)
			continue
		}
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("http %d from %s", resp.StatusCode, ep)
			continue
		}
		var info map[string]any
		if json.Unmarshal(body, &info) == nil {
			str := func(keys ...string) string {
				for _, k := range keys {
					if v, ok := info[k].(string); ok && v != "" {
						return v
					}
				}
				return ""
			}
			if status, ok := info["status"].(string); ok && status == "fail" {
				lastErr = fmt.Errorf("probe API failed at %s: %s", ep, str("message"))
				continue
			}
			ip := str("ip", "query")
			if ip == "" {
				lastErr = fmt.Errorf("probe response missing egress IP from %s", ep)
				continue
			}
			res.OK = true
			res.LatencyMs = elapsed
			res.IP = ip
			res.Country = str("country", "countryCode")
			res.City = str("city", "regionName", "region")
			res.Org = str("org", "isp", "as")
			res.Timezone = str("timezone")
			return res
		}
		lastErr = fmt.Errorf("invalid JSON response from %s", ep)
	}
	if lastErr != nil {
		res.Error = lastErr.Error()
	} else {
		res.Error = "proxy chain test failed"
	}
	return res
}

func sanitizeProbeName(name string) string {
	out := make([]byte, 0, len(name))
	for i := 0; i < len(name) && len(out) < 32; i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return "profile"
	}
	return string(out)
}
