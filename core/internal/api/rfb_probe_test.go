package api

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
)

func startMockRFBServer(t *testing.T, handler func(net.Conn)) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				handler(conn)
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestProbeRFBPort_CleanRFB38None(t *testing.T) {
	completed := make(chan bool, 1)
	port := startMockRFBServer(t, func(c net.Conn) {
		_, _ = c.Write([]byte("RFB 003.008\n"))
		var clientVer [12]byte
		if _, err := io.ReadFull(c, clientVer[:]); err != nil {
			completed <- false
			return
		}
		// Offer SecurityType None (1)
		_, _ = c.Write([]byte{1, 1})
		var chosen [1]byte
		if _, err := io.ReadFull(c, chosen[:]); err != nil || chosen[0] != 1 {
			completed <- false
			return
		}
		// SecurityResult OK (0)
		_, _ = c.Write([]byte{0, 0, 0, 0})
		completed <- true
	})

	if !probeRFBPort(port) {
		t.Fatalf("expected clean RFB 3.8 None probe to succeed")
	}
	if ok := <-completed; !ok {
		t.Fatalf("expected probe to complete full RFB 3.8 security handshake without aborting")
	}
}

func TestProbeRFBPort_BlacklistedRFB33ReturnsFalse(t *testing.T) {
	port := startMockRFBServer(t, func(c net.Conn) {
		// TigerVNC blacklist payload: RFB 003.003\n + uint32(0) + reason length + message
		_, _ = c.Write([]byte("RFB 003.003\n"))
		var clientVer [12]byte
		_, _ = io.ReadFull(c, clientVer[:])
		msg := "Too many security failures"
		buf := make([]byte, 8+len(msg))
		binary.BigEndian.PutUint32(buf[0:4], 0)
		binary.BigEndian.PutUint32(buf[4:8], uint32(len(msg)))
		copy(buf[8:], msg)
		_, _ = c.Write(buf)
	})

	if probeRFBPort(port) {
		t.Fatalf("expected blacklisted RFB 3.3 server ('Too many security failures') to report ready=false")
	}
}

func TestProbeRFBPort_RejectedRFB38ReturnsFalse(t *testing.T) {
	port := startMockRFBServer(t, func(c net.Conn) {
		_, _ = c.Write([]byte("RFB 003.008\n"))
		var clientVer [12]byte
		_, _ = io.ReadFull(c, clientVer[:])
		// numTypes = 0 indicates server-side connection failure
		_, _ = c.Write([]byte{0})
	})

	if probeRFBPort(port) {
		t.Fatalf("expected rejected RFB 3.8 handshake (numTypes=0) to report ready=false")
	}
}
