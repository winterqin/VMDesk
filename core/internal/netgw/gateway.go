package netgw

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"

	"vmdesk/internal/config"
	"vmdesk/internal/proxy"
)

const nicID = tcpip.NICID(1)

// Manager 管理所有运行中 VM 的独立用户态 L2 虚拟网关与双层代理实例。
type Manager struct {
	paths   config.Paths
	apiPort int
	mu      sync.Mutex
	gateways map[string]*VMGateway
}

func NewManager(p config.Paths, apiPort int) *Manager {
	if apiPort <= 0 {
		apiPort = 17890
	}
	return &Manager{
		paths:    p,
		apiPort:  apiPort,
		gateways: map[string]*VMGateway{},
	}
}

func (m *Manager) EnsureGateway(vm *config.VMConfig, gcfg *config.GlobalConfig) (int, string, error) {
	m.mu.Lock()
	if existing, ok := m.gateways[vm.Name]; ok {
		m.mu.Unlock()
		return existing.listenPort, "10.88.0.1", nil
	}
	m.mu.Unlock()

	runner, err := proxy.StartRunner(m.paths, vm, gcfg)
	if err != nil {
		return 0, "", err
	}

	gw, err := newVMGateway(vm.Name, m.apiPort, vm.Proxy.BlockIPv6, runner)
	if err != nil {
		runner.Close()
		return 0, "", err
	}

	m.mu.Lock()
	m.gateways[vm.Name] = gw
	m.mu.Unlock()
	return gw.listenPort, "10.88.0.1", nil
}

func (m *Manager) SetSharePort(vmName string, sharePort int) {
	m.mu.Lock()
	gw := m.gateways[vmName]
	m.mu.Unlock()
	if gw != nil {
		gw.sharePort.Store(int32(sharePort))
	}
}

func (m *Manager) BindHostForwards(vmName string, sshPort, desktopVNC, agentPort int) error {
	m.mu.Lock()
	gw := m.gateways[vmName]
	m.mu.Unlock()
	if gw == nil {
		return nil
	}
	return gw.bindHostForwards(sshPort, desktopVNC, agentPort)
}

// HotSwitch 原子切换指定 VM 的代理配置（直连出口 / 中转→出口），并强制断开全部旧长连接以防双国 IP 漂移。
func (m *Manager) HotSwitch(vm *config.VMConfig, gcfg *config.GlobalConfig) (int, error) {
	m.mu.Lock()
	gw := m.gateways[vm.Name]
	m.mu.Unlock()
	if gw == nil {
		return 0, nil
	}

	newRunner, err := proxy.StartRunner(m.paths, vm, gcfg)
	if err != nil {
		return 0, err
	}

	gw.blockIPv6.Store(vm.Proxy.BlockIPv6)
	oldRunner := gw.runner.Swap(newRunner)
	closedCount := gw.closeAllActiveConns()
	if oldRunner != nil {
		oldRunner.Close()
	}
	return closedCount, nil
}

func (m *Manager) StopGateway(vmName string) {
	m.mu.Lock()
	gw, ok := m.gateways[vmName]
	if ok {
		delete(m.gateways, vmName)
	}
	m.mu.Unlock()
	if gw != nil {
		gw.Close()
	}
}

// ProbeExit 使用指定 VM 已创建的虚拟网关 Runner 真实探测出口 IP、国家与归属时区（启动前自动对齐使用）。
func (m *Manager) ProbeExit(vmName string) (config.ProxyTestResult, error) {
	m.mu.Lock()
	gw := m.gateways[vmName]
	m.mu.Unlock()
	if gw == nil {
		return config.ProxyTestResult{}, fmt.Errorf("gateway for %q not initialized", vmName)
	}
	r := gw.runner.Load()
	if r == nil {
		return config.ProxyTestResult{}, fmt.Errorf("proxy runner for %q not initialized", vmName)
	}
	res := proxy.ProbeRunnerExitCtx(r, 8*time.Second, false)
	if !res.OK {
		return res, fmt.Errorf("%s", res.Error)
	}
	return res, nil
}

func (m *Manager) Stats(vmName string) map[string]any {
	m.mu.Lock()
	gw := m.gateways[vmName]
	m.mu.Unlock()
	if gw == nil {
		return map[string]any{"active": false}
	}
	r := gw.runner.Load()
	mode, relay, exit := "system", "", ""
	ks := false
	if r != nil {
		mode = r.Mode()
		relay = r.RelayName()
		exit = r.ExitName()
		ks = r.KillSwitch()
	}
	gw.connsMu.Lock()
	activeCount := len(gw.activeConns)
	gw.connsMu.Unlock()

	return map[string]any{
		"active":            true,
		"gateway_ip":        "10.88.0.1",
		"guest_ip":          "10.88.0.2",
		"listen_port":       gw.listenPort,
		"mode":              mode,
		"relay":             relay,
		"exit":              exit,
		"kill_switch":       ks,
		"active_conns":      activeCount,
		"total_tcp_proxied": gw.totalTCP.Load(),
		"total_dns_proxied": gw.totalDNS.Load(),
		"blocked_lan_conns": gw.blockedLAN.Load(),
		"blocked_udp_conns": gw.blockedUDP.Load(),
		"blocked_ipv6_pkts": gw.blockedIPv6.Load(),
	}
}

// VMGateway 为单台 VM 运行独立的用户态 gVisor TCP/IP 协议栈与 L2 以太网接入。
type VMGateway struct {
	vmName     string
	apiPort    int
	listenPort int
	listener   net.Listener
	ctx        context.Context
	cancel     context.CancelFunc

	stack *stack.Stack
	ep    *channel.Endpoint

	runner    atomic.Pointer[proxy.Runner]
	sharePort atomic.Int32
	blockIPv6 atomic.Bool

	guestMACMu sync.RWMutex
	guestMAC   [6]byte
	hasMAC     bool

	qemuConnMu sync.Mutex
	qemuConn   net.Conn

	fwdMu      sync.Mutex
	fwdListeners []net.Listener

	connsMu     sync.Mutex
	activeConns map[io.Closer]struct{}

	totalTCP    atomic.Int64
	totalDNS    atomic.Int64
	blockedLAN  atomic.Int64
	blockedUDP  atomic.Int64
	blockedIPv6 atomic.Int64
}

func newVMGateway(vmName string, apiPort int, blockIPv6 bool, runner *proxy.Runner) (*VMGateway, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	gw := &VMGateway{
		vmName:      vmName,
		apiPort:     apiPort,
		listenPort:  ln.Addr().(*net.TCPAddr).Port,
		listener:    ln,
		ctx:         ctx,
		cancel:      cancel,
		activeConns: map[io.Closer]struct{}{},
	}
	gw.runner.Store(runner)
	gw.blockIPv6.Store(blockIPv6)

	if err := gw.initNetstack(); err != nil {
		cancel()
		_ = ln.Close()
		return nil, err
	}

	go gw.acceptQEMULoop()
	go gw.egressLoop()
	return gw, nil
}

func (gw *VMGateway) initNetstack() error {
	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4},
	})
	ep := channel.New(4096, 1500, "")
	if err := s.CreateNIC(nicID, ep); err != nil {
		return fmt.Errorf("create netstack NIC: %s", err)
	}
	// 开启 gVisor TCP SACK 与自动接收缓冲调节，提升 200-400ms 高 BDP 代理链路的吞吐与尾延迟表现
	sack := tcpip.TCPSACKEnabled(true)
	_ = s.SetTransportProtocolOption(tcp.ProtocolNumber, &sack)
	modRecv := tcpip.TCPModerateReceiveBufferOption(true)
	_ = s.SetTransportProtocolOption(tcp.ProtocolNumber, &modRecv)
	if err := s.AddProtocolAddress(nicID, tcpip.ProtocolAddress{
		Protocol: ipv4.ProtocolNumber,
		AddressWithPrefix: tcpip.AddressWithPrefix{
			Address:   tcpip.AddrFrom4(gatewayIP4),
			PrefixLen: 24,
		},
	}, stack.AddressProperties{}); err != nil {
		return fmt.Errorf("add gateway ip: %s", err)
	}
	if err := s.SetPromiscuousMode(nicID, true); err != nil {
		return fmt.Errorf("set promiscuous: %s", err)
	}
	if err := s.SetSpoofing(nicID, true); err != nil {
		return fmt.Errorf("set spoofing: %s", err)
	}
	s.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         nicID,
		},
	})

	// TCP 透明转发器：拦截所有 VM 发起的 TCP 连接（2MB 接收窗口适配高延迟代理链路）
	tcpFwd := tcp.NewForwarder(s, 2*1024*1024, 1024, gw.handleTCPForward)
	s.SetTransportProtocolHandler(tcp.ProtocolNumber, tcpFwd.HandlePacket)

	// UDP 透明转发器：10.88.0.1:53 走远端代理 DNS，其他未代理 UDP 阻断以防 WebRTC/QUIC 泄漏
	udpFwd := udp.NewForwarder(s, gw.handleUDPForward)
	s.SetTransportProtocolHandler(udp.ProtocolNumber, udpFwd.HandlePacket)

	gw.stack = s
	gw.ep = ep
	return nil
}

func (gw *VMGateway) acceptQEMULoop() {
	for {
		conn, err := gw.listener.Accept()
		if err != nil {
			select {
			case <-gw.ctx.Done():
				return
			default:
				continue
			}
		}
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		gw.qemuConnMu.Lock()
		if gw.qemuConn != nil {
			_ = gw.qemuConn.Close()
		}
		gw.qemuConn = conn
		gw.qemuConnMu.Unlock()

		gw.readQEMUFrames(conn)
	}
}

func (gw *VMGateway) writeQEMUFrame(frame []byte) {
	pkt := make([]byte, 4+len(frame))
	binary.BigEndian.PutUint32(pkt[0:4], uint32(len(frame)))
	copy(pkt[4:], frame)

	gw.qemuConnMu.Lock()
	conn := gw.qemuConn
	if conn == nil {
		gw.qemuConnMu.Unlock()
		return
	}
	// 单次 Write 发送 [4B长度头+帧体]，避免 Windows loopback 上拆包触发 Delayed-ACK
	_, _ = conn.Write(pkt)
	gw.qemuConnMu.Unlock()
}

func (gw *VMGateway) readQEMUFrames(conn net.Conn) {
	defer conn.Close()
	var lenHdr [4]byte
	for {
		if _, err := io.ReadFull(conn, lenHdr[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(lenHdr[:])
		if n == 0 || n > 65535 {
			return
		}
		frame := make([]byte, n)
		if _, err := io.ReadFull(conn, frame); err != nil {
			return
		}
		if len(frame) < 14 {
			continue
		}

		// 记录 Guest 网卡 MAC，供回包封装 L2 帧头
		gw.guestMACMu.Lock()
		copy(gw.guestMAC[:], frame[6:12])
		gw.hasMAC = true
		gw.guestMACMu.Unlock()

		ethType := binary.BigEndian.Uint16(frame[12:14])
		switch ethType {
		case 0x0806: // ARP
			if reply, ok := buildARPReply(frame); ok {
				gw.writeQEMUFrame(reply)
			}
		case 0x86DD: // IPv6
			if gw.blockIPv6.Load() {
				gw.blockedIPv6.Add(1)
				continue
			}
		case 0x0800: // IPv4
			if reply, handled := handleDHCPFrame(frame); handled {
				if len(reply) > 0 {
					gw.writeQEMUFrame(reply)
				}
				continue
			}
			// 剥离 14 字节以太网帧头，将纯 IPv4 包注入 gVisor netstack
			pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
				Payload: buffer.MakeWithData(frame[14:]),
			})
			gw.ep.InjectInbound(ipv4.ProtocolNumber, pkt)
			pkt.DecRef()
		}
	}
}

func (gw *VMGateway) egressLoop() {
	for {
		pkt := gw.ep.ReadContext(gw.ctx)
		if pkt == nil {
			return
		}
		v := pkt.ToView()
		ipBytes := v.AsSlice()
		pkt.DecRef()
		if len(ipBytes) == 0 {
			v.Release()
			continue
		}

		gw.guestMACMu.RLock()
		hasMAC := gw.hasMAC
		dstMAC := gw.guestMAC
		gw.guestMACMu.RUnlock()
		if !hasMAC {
			dstMAC = [6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
		}

		frame := make([]byte, 14+len(ipBytes))
		copy(frame[0:6], dstMAC[:])
		copy(frame[6:12], gatewayMAC[:])
		binary.BigEndian.PutUint16(frame[12:14], 0x0800)
		copy(frame[14:], ipBytes)
		v.Release()

		gw.writeQEMUFrame(frame)
	}
}

func (gw *VMGateway) handleTCPForward(r *tcp.ForwarderRequest) {
	id := r.ID()
	dstIP := net.IP(id.LocalAddress.AsSlice())
	dstPort := int(id.LocalPort)
	targetAddr := net.JoinHostPort(dstIP.String(), fmt.Sprintf("%d", dstPort))

	// 检查是否是发往虚拟网关自身控制端口 (10.88.0.1) 的连接
	isGatewayIP := dstIP.Equal(net.IP(gatewayIP4[:]))
	if isGatewayIP {
		sharePort := int(gw.sharePort.Load())
		if dstPort == gw.apiPort || (sharePort > 0 && dstPort == sharePort) {
			gw.bridgeHostControlTCP(r, fmt.Sprintf("127.0.0.1:%d", dstPort))
			return
		}
		if dstPort == 53 {
			gw.bridgeTCPDNS(r)
			return
		}
		gw.blockedLAN.Add(1)
		r.Complete(true)
		return
	}

	// 严格禁止访问宿主机局域网与回环地址（防止 VM 探测内网/宿主机服务）
	if isPrivateOrHostIP(dstIP) {
		gw.blockedLAN.Add(1)
		r.Complete(true)
		return
	}

	runner := gw.runner.Load()
	dialCtx, cancel := context.WithTimeout(gw.ctx, 12*time.Second)
	defer cancel()
	upstream, err := runner.DialTCP(dialCtx, targetAddr)
	if err != nil {
		r.Complete(true)
		return
	}

	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		_ = upstream.Close()
		r.Complete(true)
		return
	}
	r.Complete(false)

	guestConn := gonet.NewTCPConn(&wq, ep)
	gw.totalTCP.Add(1)

	gw.trackConn(guestConn)
	gw.trackConn(upstream)

	go func() {
		defer gw.untrackAndClose(guestConn)
		defer gw.untrackAndClose(upstream)

		done := make(chan struct{}, 2)
		go func() {
			_, _ = io.Copy(upstream, guestConn)
			done <- struct{}{}
		}()
		go func() {
			_, _ = io.Copy(guestConn, upstream)
			done <- struct{}{}
		}()
		<-done
	}()
}

func (gw *VMGateway) bridgeHostControlTCP(r *tcp.ForwarderRequest, hostAddr string) {
	upstream, err := net.DialTimeout("tcp", hostAddr, 3*time.Second)
	if err != nil {
		r.Complete(true)
		return
	}
	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		_ = upstream.Close()
		r.Complete(true)
		return
	}
	r.Complete(false)
	guestConn := gonet.NewTCPConn(&wq, ep)
	go func() {
		defer guestConn.Close()
		defer upstream.Close()
		done := make(chan struct{}, 2)
		go func() { _, _ = io.Copy(upstream, guestConn); done <- struct{}{} }()
		go func() { _, _ = io.Copy(guestConn, upstream); done <- struct{}{} }()
		<-done
	}()
}

func (gw *VMGateway) bridgeTCPDNS(r *tcp.ForwarderRequest) {
	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		r.Complete(true)
		return
	}
	r.Complete(false)
	conn := gonet.NewTCPConn(&wq, ep)
	go func() {
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
		var lenBuf [2]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(lenBuf[:]))
		if n <= 0 || n > 4096 {
			return
		}
		q := make([]byte, n)
		if _, err := io.ReadFull(conn, q); err != nil {
			return
		}
		gw.totalDNS.Add(1)
		resp, err := gw.runner.Load().ResolveDNSViaProxy(gw.ctx, q)
		if err != nil {
			return
		}
		out := make([]byte, 2+len(resp))
		binary.BigEndian.PutUint16(out[0:2], uint16(len(resp)))
		copy(out[2:], resp)
		_, _ = conn.Write(out)
	}()
}

func (gw *VMGateway) handleUDPForward(r *udp.ForwarderRequest) {
	id := r.ID()
	dstIP := net.IP(id.LocalAddress.AsSlice())
	dstPort := int(id.LocalPort)

	// 仅接管网关 10.88.0.1:53 DNS 请求并通过代理远端解析；阻断其他裸 UDP（防 WebRTC/QUIC 泄漏）
	if !(dstIP.Equal(net.IP(gatewayIP4[:])) && dstPort == 53) {
		gw.blockedUDP.Add(1)
		return
	}

	var wq waiter.Queue
	ep, err := r.CreateEndpoint(&wq)
	if err != nil {
		return
	}
	uconn := gonet.NewUDPConn(&wq, ep)
	go func() {
		defer uconn.Close()
		_ = uconn.SetDeadline(time.Now().Add(6 * time.Second))
		buf := make([]byte, 4096)
		n, err := uconn.Read(buf)
		if err != nil || n < 12 {
			return
		}
		gw.totalDNS.Add(1)
		resp, err := gw.runner.Load().ResolveDNSViaProxy(gw.ctx, buf[:n])
		if err != nil {
			return
		}
		_, _ = uconn.Write(resp)
	}()
}

// bindHostForwards 在宿主机 127.0.0.1 监听 SSH / Desktop VNC / Guest Agent 端口并安全接入 VM 内部 10.88.0.2。
func (gw *VMGateway) bindHostForwards(sshPort, desktopVNC, agentPort int) error {
	gw.fwdMu.Lock()
	for _, ln := range gw.fwdListeners {
		_ = ln.Close()
	}
	gw.fwdListeners = nil
	gw.fwdMu.Unlock()

	pairs := [][2]int{
		{sshPort, 22},
		{desktopVNC, 5901},
		{agentPort, 17900},
	}
	for _, pair := range pairs {
		hostP, guestP := pair[0], pair[1]
		if hostP <= 0 {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", hostP))
		if err != nil {
			return fmt.Errorf("bind host forward 127.0.0.1:%d -> guest:%d: %w", hostP, guestP, err)
		}
		gw.fwdMu.Lock()
		gw.fwdListeners = append(gw.fwdListeners, ln)
		gw.fwdMu.Unlock()

		go gw.serveHostForward(ln, uint16(guestP))
	}
	return nil
}

func (gw *VMGateway) serveHostForward(ln net.Listener, guestPort uint16) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		go func(hostConn net.Conn) {
			defer hostConn.Close()
			dst := tcpip.FullAddress{
				NIC:  nicID,
				Addr: tcpip.AddrFrom4(guestIP4),
				Port: guestPort,
			}
			guestConn, err := gonet.DialTCP(gw.stack, dst, ipv4.ProtocolNumber)
			if err != nil {
				return
			}
			defer guestConn.Close()
			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(guestConn, hostConn); done <- struct{}{} }()
			go func() { _, _ = io.Copy(hostConn, guestConn); done <- struct{}{} }()
			<-done
		}(c)
	}
}

func (gw *VMGateway) trackConn(c io.Closer) {
	gw.connsMu.Lock()
	gw.activeConns[c] = struct{}{}
	gw.connsMu.Unlock()
}

func (gw *VMGateway) untrackAndClose(c io.Closer) {
	gw.connsMu.Lock()
	delete(gw.activeConns, c)
	gw.connsMu.Unlock()
	_ = c.Close()
}

func (gw *VMGateway) closeAllActiveConns() int {
	gw.connsMu.Lock()
	conns := make([]io.Closer, 0, len(gw.activeConns))
	for c := range gw.activeConns {
		conns = append(conns, c)
	}
	gw.activeConns = map[io.Closer]struct{}{}
	gw.connsMu.Unlock()

	for _, c := range conns {
		_ = c.Close()
	}
	return len(conns) / 2 // 每条连接追踪了 guest + upstream 两个句柄
}

func (gw *VMGateway) Close() {
	gw.cancel()
	_ = gw.listener.Close()

	gw.fwdMu.Lock()
	for _, ln := range gw.fwdListeners {
		_ = ln.Close()
	}
	gw.fwdListeners = nil
	gw.fwdMu.Unlock()

	gw.qemuConnMu.Lock()
	if gw.qemuConn != nil {
		_ = gw.qemuConn.Close()
		gw.qemuConn = nil
	}
	gw.qemuConnMu.Unlock()

	gw.closeAllActiveConns()
	if r := gw.runner.Swap(nil); r != nil {
		r.Close()
	}
	if gw.stack != nil {
		gw.stack.Close()
	}
}
