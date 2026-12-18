package netgw

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestBuildARPReplyAndDHCP(t *testing.T) {
	// 1. 测试 ARP Request -> Reply
	req := make([]byte, 42)
	copy(req[0:6], []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	copy(req[6:12], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff})
	binary.BigEndian.PutUint16(req[12:14], 0x0806)
	binary.BigEndian.PutUint16(req[14:16], 1)
	binary.BigEndian.PutUint16(req[16:18], 0x0800)
	req[18], req[19] = 6, 4
	binary.BigEndian.PutUint16(req[20:22], 1)
	copy(req[22:28], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff})
	copy(req[28:32], guestIP4[:])
	copy(req[38:42], gatewayIP4[:])

	reply, ok := buildARPReply(req)
	if !ok || len(reply) != 42 {
		t.Fatalf("expected valid ARP reply, got ok=%v len=%d", ok, len(reply))
	}
	if binary.BigEndian.Uint16(reply[20:22]) != 2 {
		t.Fatalf("expected ARP op=2")
	}

	// 2. 测试 DHCP DISCOVER -> DHCPOFFER (10.88.0.2)
	dhcp := make([]byte, 245)
	dhcp[0] = 1
	dhcp[1] = 1
	dhcp[2] = 6
	copy(dhcp[4:8], []byte{1, 2, 3, 4})
	copy(dhcp[28:34], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff})
	copy(dhcp[236:240], []byte{99, 130, 83, 99})
	copy(dhcp[240:244], []byte{53, 1, 1, 255}) // DHCPDISCOVER
	frame := buildUDPEthFrame(
		[6]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff},
		[6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		[4]byte{0, 0, 0, 0},
		[4]byte{255, 255, 255, 255},
		68, 67, dhcp,
	)
	offer, handled := handleDHCPFrame(frame)
	if !handled || len(offer) < 14+20+8+240 {
		t.Fatalf("expected DHCP offer frame, handled=%v len=%d", handled, len(offer))
	}
	yiaddr := offer[14+20+8+16 : 14+20+8+20]
	if !net.IP(yiaddr).Equal(net.IP(guestIP4[:])) {
		t.Fatalf("expected offered IP 10.88.0.2, got %s", net.IP(yiaddr))
	}

	// 3. 测试私网/宿主机地址隔离判断
	if !isPrivateOrHostIP(net.ParseIP("127.0.0.1")) || !isPrivateOrHostIP(net.ParseIP("192.168.1.1")) {
		t.Fatalf("private IPs must be blocked")
	}
	if isPrivateOrHostIP(net.ParseIP("1.1.1.1")) {
		t.Fatalf("public IP 1.1.1.1 should not be treated as private")
	}
}
