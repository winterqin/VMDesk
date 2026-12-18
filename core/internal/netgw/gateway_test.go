package netgw

import (
	"encoding/binary"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vmdesk/internal/config"
)

type countingCloser struct {
	closed atomic.Int32
}

func (c *countingCloser) Close() error {
	c.closed.Add(1)
	return nil
}

func TestIsPrivateOrHostIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.1",
		"10.0.0.1",
		"10.88.0.1",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.0.1",
		"192.168.1.100",
		"169.254.169.254",
		"0.0.0.0",
		"::1",
		"2001:4860:4860::8888",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if !isPrivateOrHostIP(ip) {
			t.Errorf("expected %s to be blocked as private/host/non-IPv4", s)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"172.15.255.254",
		"172.32.0.1",
		"192.169.0.1",
		"203.0.113.10",
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if isPrivateOrHostIP(ip) {
			t.Errorf("expected public IPv4 %s to be allowed", s)
		}
	}
}

func TestGatewayIPv6DropAndHotSwitchPurgesConnections(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	mgr := NewManager(p, 17890)

	vm := &config.VMConfig{
		Name: "sandbox-net",
		Proxy: config.VMProxyConfig{
			Mode:       "system",
			BlockIPv6:  true,
			KillSwitch: true,
		},
	}
	gcfg := &config.GlobalConfig{
		ProxyNodes:    map[string]config.ProxyNode{},
		ProxyProfiles: map[string]config.ProxyProfile{},
	}

	port, gwIP, err := mgr.EnsureGateway(vm, gcfg)
	if err != nil {
		t.Fatalf("EnsureGateway failed: %v", err)
	}
	defer mgr.StopGateway(vm.Name)

	if port <= 0 || gwIP != "10.88.0.1" {
		t.Fatalf("unexpected gateway binding: port=%d ip=%s", port, gwIP)
	}

	// 1. Send a synthetic L2 IPv6 Ethernet frame (EtherType 0x86DD) and assert it is dropped
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial gateway qemu socket: %v", err)
	}
	defer conn.Close()

	ipv6Frame := make([]byte, 54)
	copy(ipv6Frame[0:6], gatewayMAC[:])
	copy(ipv6Frame[6:12], []byte{0x3c, 0x97, 0x0e, 0x11, 0x22, 0x33})
	binary.BigEndian.PutUint16(ipv6Frame[12:14], 0x86DD)

	var lenHdr [4]byte
	binary.BigEndian.PutUint32(lenHdr[:], uint32(len(ipv6Frame)))
	if _, err := conn.Write(lenHdr[:]); err != nil {
		t.Fatalf("write lenHdr: %v", err)
	}
	if _, err := conn.Write(ipv6Frame); err != nil {
		t.Fatalf("write ipv6Frame: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var dropped int64
	for time.Now().Before(deadline) {
		st := mgr.Stats(vm.Name)
		if v, ok := st["blocked_ipv6_pkts"].(int64); ok && v >= 1 {
			dropped = v
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if dropped < 1 {
		t.Fatalf("expected IPv6 L2 frame to increment blocked_ipv6_pkts, got %d", dropped)
	}

	// 2. Track mock active connections and verify HotSwitch atomically closes all of them
	mgr.mu.Lock()
	gw := mgr.gateways[vm.Name]
	mgr.mu.Unlock()

	c1, c2 := &countingCloser{}, &countingCloser{}
	gw.trackConn(c1)
	gw.trackConn(c2)

	// Exercise concurrent Stats reads during HotSwitch to validate race safety
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = mgr.Stats(vm.Name)
		}
	}()

	closedPairs, err := mgr.HotSwitch(vm, gcfg)
	wg.Wait()
	if err != nil {
		t.Fatalf("HotSwitch failed: %v", err)
	}
	if closedPairs != 1 || c1.closed.Load() != 1 || c2.closed.Load() != 1 {
		t.Fatalf("expected 1 closed pair and both handles closed, got pairs=%d c1=%d c2=%d",
			closedPairs, c1.closed.Load(), c2.closed.Load())
	}
}
