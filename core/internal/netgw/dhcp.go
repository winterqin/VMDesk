package netgw

import (
	"encoding/binary"
	"net"
)

var (
	gatewayMAC = [6]byte{0x02, 0x56, 0x4d, 0x00, 0x00, 0x01}
	gatewayIP4 = [4]byte{10, 88, 0, 1}
	guestIP4   = [4]byte{10, 88, 0, 2}
	subnetMask = [4]byte{255, 255, 255, 0}
)

// buildARPReply 响应 Guest 对网关 IP (10.88.0.1) 的 ARP 请求。
func buildARPReply(frame []byte) ([]byte, bool) {
	if len(frame) < 42 {
		return nil, false
	}
	// ARP op == 1 (request), htype=1 (Ethernet), ptype=0x0800 (IPv4)
	if binary.BigEndian.Uint16(frame[14:16]) != 1 ||
		binary.BigEndian.Uint16(frame[16:18]) != 0x0800 ||
		binary.BigEndian.Uint16(frame[20:22]) != 1 {
		return nil, false
	}
	targetIP := frame[38:42]
	if targetIP[0] != gatewayIP4[0] || targetIP[1] != gatewayIP4[1] || targetIP[2] != gatewayIP4[2] || targetIP[3] != gatewayIP4[3] {
		return nil, false
	}

	reply := make([]byte, 42)
	copy(reply[0:6], frame[6:12])      // dst MAC = requester
	copy(reply[6:12], gatewayMAC[:])   // src MAC = gateway
	binary.BigEndian.PutUint16(reply[12:14], 0x0806)
	binary.BigEndian.PutUint16(reply[14:16], 1)      // Ethernet
	binary.BigEndian.PutUint16(reply[16:18], 0x0800) // IPv4
	reply[18] = 6
	reply[19] = 4
	binary.BigEndian.PutUint16(reply[20:22], 2) // ARP Reply
	copy(reply[22:28], gatewayMAC[:])           // sender MAC
	copy(reply[28:32], gatewayIP4[:])           // sender IP
	copy(reply[32:38], frame[22:28])            // target MAC
	copy(reply[38:42], frame[28:32])            // target IP
	return reply, true
}

// handleDHCPFrame 拦截 Guest 的 DHCP DISCOVER / REQUEST，下发固定私网 10.88.0.2/24 与网关/DNS 10.88.0.1。
func handleDHCPFrame(frame []byte) ([]byte, bool) {
	if len(frame) < 14+20+8+240 {
		return nil, false
	}
	ip := frame[14:]
	if ip[0]>>4 != 4 || ip[9] != 17 { // IPv4 + UDP
		return nil, false
	}
	ihl := int(ip[0]&0x0f) * 4
	if len(ip) < ihl+8+240 {
		return nil, false
	}
	udp := ip[ihl:]
	srcPort := binary.BigEndian.Uint16(udp[0:2])
	dstPort := binary.BigEndian.Uint16(udp[2:4])
	if srcPort != 68 || dstPort != 67 {
		return nil, false
	}

	dhcp := udp[8:]
	if dhcp[0] != 1 { // BOOTREQUEST
		return nil, false
	}
	// DHCP magic cookie 99.130.83.99
	if dhcp[236] != 99 || dhcp[237] != 130 || dhcp[238] != 83 || dhcp[239] != 99 {
		return nil, false
	}

	// 解析 Option 53 (DHCP Message Type)
	var msgType byte
	opts := dhcp[240:]
	for i := 0; i < len(opts); {
		code := opts[i]
		if code == 255 {
			break
		}
		if code == 0 {
			i++
			continue
		}
		if i+1 >= len(opts) {
			break
		}
		l := int(opts[i+1])
		if i+2+l > len(opts) {
			break
		}
		if code == 53 && l >= 1 {
			msgType = opts[i+2]
			break
		}
		i += 2 + l
	}

	var replyType byte
	switch msgType {
	case 1: // DHCPDISCOVER -> DHCPOFFER
		replyType = 2
	case 3: // DHCPREQUEST -> DHCPACK
		replyType = 5
	default:
		return nil, true // 其他 DHCP 包消费掉但不报错
	}

	// 构造 DHCP Reply 载荷 (BOOTREPLY)
	resp := make([]byte, 240, 320)
	resp[0] = 2 // BOOTREPLY
	resp[1] = 1 // Ethernet
	resp[2] = 6 // hlen
	copy(resp[4:8], dhcp[4:8])     // xid
	copy(resp[10:12], dhcp[10:12]) // flags
	copy(resp[16:20], guestIP4[:]) // yiaddr = 10.88.0.2
	copy(resp[20:24], gatewayIP4[:])
	copy(resp[28:44], dhcp[28:44]) // chaddr
	copy(resp[236:240], []byte{99, 130, 83, 99})

	// Options
	resp = append(resp, 53, 1, replyType)                              // Message Type
	resp = append(resp, 54, 4, gatewayIP4[0], gatewayIP4[1], gatewayIP4[2], gatewayIP4[3]) // Server ID
	resp = append(resp, 51, 4, 0x00, 0x01, 0x51, 0x80)                 // Lease = 86400s
	resp = append(resp, 1, 4, subnetMask[0], subnetMask[1], subnetMask[2], subnetMask[3])  // Subnet Mask
	resp = append(resp, 3, 4, gatewayIP4[0], gatewayIP4[1], gatewayIP4[2], gatewayIP4[3])  // Router
	resp = append(resp, 6, 4, gatewayIP4[0], gatewayIP4[1], gatewayIP4[2], gatewayIP4[3])  // DNS = Gateway
	resp = append(resp, 26, 2, 0x05, 0xDC)                             // MTU = 1500
	resp = append(resp, 255)                                           // End

	// 封装为完整 Ethernet + IPv4 + UDP 帧
	dstMAC := [6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	dstIP := [4]byte{255, 255, 255, 255}
	if binary.BigEndian.Uint16(dhcp[10:12])&0x8000 == 0 {
		copy(dstMAC[:], frame[6:12])
		dstIP = guestIP4
	}
	return buildUDPEthFrame(gatewayMAC, dstMAC, gatewayIP4, dstIP, 67, 68, resp), true
}

func buildUDPEthFrame(srcMAC, dstMAC [6]byte, srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte) []byte {
	udpLen := 8 + len(payload)
	ipLen := 20 + udpLen
	frame := make([]byte, 14+ipLen)

	// Ethernet
	copy(frame[0:6], dstMAC[:])
	copy(frame[6:12], srcMAC[:])
	binary.BigEndian.PutUint16(frame[12:14], 0x0800)

	// IPv4
	ip := frame[14 : 14+20]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(ipLen))
	ip[8] = 64 // TTL
	ip[9] = 17 // UDP
	copy(ip[12:16], srcIP[:])
	copy(ip[16:20], dstIP[:])
	binary.BigEndian.PutUint16(ip[10:12], ipv4Checksum(ip))

	// UDP
	udp := frame[14+20:]
	binary.BigEndian.PutUint16(udp[0:2], srcPort)
	binary.BigEndian.PutUint16(udp[2:4], dstPort)
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpLen))
	copy(udp[8:], payload)
	binary.BigEndian.PutUint16(udp[6:8], udpChecksum(srcIP, dstIP, udp))
	return frame
}

func ipv4Checksum(hdr []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(hdr); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(hdr[i : i+2]))
	}
	for (sum >> 16) != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func udpChecksum(srcIP, dstIP [4]byte, udp []byte) uint16 {
	var sum uint32
	sum += uint32(binary.BigEndian.Uint16(srcIP[0:2]))
	sum += uint32(binary.BigEndian.Uint16(srcIP[2:4]))
	sum += uint32(binary.BigEndian.Uint16(dstIP[0:2]))
	sum += uint32(binary.BigEndian.Uint16(dstIP[2:4]))
	sum += 17
	sum += uint32(len(udp))
	for i := 0; i+1 < len(udp); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(udp[i : i+2]))
	}
	if len(udp)%2 == 1 {
		sum += uint32(udp[len(udp)-1]) << 8
	}
	for (sum >> 16) != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	res := ^uint16(sum)
	if res == 0 {
		return 0xffff
	}
	return res
}

func isPrivateOrHostIP(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return true
	}
	if ip4[0] == 127 || ip4[0] == 10 || ip4[0] == 0 {
		return true
	}
	if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
		return true
	}
	if ip4[0] == 192 && ip4[1] == 168 {
		return true
	}
	if ip4[0] == 169 && ip4[1] == 254 {
		return true
	}
	return false
}
