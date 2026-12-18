package proxy

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func buildTestDNSQuery(id uint16, name string, qtype uint16) []byte {
	buf := make([]byte, 12)
	binary.BigEndian.PutUint16(buf[0:2], id)
	buf[2] = 0x01 // RD=1
	binary.BigEndian.PutUint16(buf[4:6], 1)
	for _, label := range strings.Split(name, ".") {
		if label == "" {
			continue
		}
		buf = append(buf, byte(len(label)))
		buf = append(buf, label...)
	}
	buf = append(buf, 0x00)
	var tail [4]byte
	binary.BigEndian.PutUint16(tail[0:2], qtype)
	binary.BigEndian.PutUint16(tail[2:4], dnsClassIN)
	buf = append(buf, tail[:]...)
	return buf
}

func buildTestDNSAnswer(query []byte, rcode byte, ttl uint32, ip4 [4]byte, withAnswer bool) []byte {
	resp := make([]byte, len(query))
	copy(resp, query)
	resp[2] = 0x81 // QR=1, RD=1
	resp[3] = 0x80 | (rcode & 0x0f)
	if !withAnswer {
		binary.BigEndian.PutUint16(resp[6:8], 0)
		return resp
	}
	binary.BigEndian.PutUint16(resp[6:8], 1)
	// Pointer to offset 12 (0xC00C), Type A (1), Class IN (1), TTL, RDLEN=4, IPv4
	rr := make([]byte, 16)
	rr[0] = 0xc0
	rr[1] = 0x0c
	binary.BigEndian.PutUint16(rr[2:4], 1)
	binary.BigEndian.PutUint16(rr[4:6], dnsClassIN)
	binary.BigEndian.PutUint32(rr[6:10], ttl)
	binary.BigEndian.PutUint16(rr[10:12], 4)
	copy(rr[12:16], ip4[:])
	return append(resp, rr...)
}

func TestParseDNSQuestionAndSyntheticAAAA(t *testing.T) {
	q := buildTestDNSQuery(0x1234, "Api.Anthropic.COM", dnsTypeAAAA)
	key, qtype, qclass, qEnd, ok := parseDNSQuestion(q)
	if !ok {
		t.Fatalf("expected valid DNS question")
	}
	if key != "api.anthropic.com|28|1" || qtype != dnsTypeAAAA || qclass != dnsClassIN || qEnd != len(q) {
		t.Fatalf("unexpected parse result: key=%q qtype=%d qclass=%d qEnd=%d", key, qtype, qclass, qEnd)
	}

	// Runner with blockIPv6=true should answer AAAA locally with NOERROR/0 answers without dialing upstream
	r := &Runner{
		mode:       "relay",
		killSwitch: true,
		blockIPv6:  true,
		socksPort:  1, // unreachable port; must never be dialed
		dnsCache:   newDNSCache(),
	}
	reply, err := r.ResolveDNSViaProxy(context.Background(), q)
	if err != nil {
		t.Fatalf("expected synthetic AAAA reply without upstream dial, got err: %v", err)
	}
	if binary.BigEndian.Uint16(reply[0:2]) != 0x1234 {
		t.Fatalf("expected txid 0x1234, got 0x%x", binary.BigEndian.Uint16(reply[0:2]))
	}
	if reply[2]&0x80 == 0 || reply[3]&0x0f != 0 {
		t.Fatalf("expected QR=1 and RCODE=0, got flags 0x%02x 0x%02x", reply[2], reply[3])
	}
	if binary.BigEndian.Uint16(reply[6:8]) != 0 {
		t.Fatalf("expected ANCOUNT=0")
	}
}

func TestExtractDNSCacheTTL(t *testing.T) {
	q := buildTestDNSQuery(0x0001, "example.com", 1)

	if got := extractDNSCacheTTL(buildTestDNSAnswer(q, 0, 5, [4]byte{1, 2, 3, 4}, true)); got != dnsCacheMinTTL {
		t.Fatalf("expected min clamp %v, got %v", dnsCacheMinTTL, got)
	}
	if got := extractDNSCacheTTL(buildTestDNSAnswer(q, 0, 120, [4]byte{1, 2, 3, 4}, true)); got != 120*time.Second {
		t.Fatalf("expected 120s, got %v", got)
	}
	if got := extractDNSCacheTTL(buildTestDNSAnswer(q, 0, 86400, [4]byte{1, 2, 3, 4}, true)); got != dnsCacheMaxTTL {
		t.Fatalf("expected max clamp %v, got %v", dnsCacheMaxTTL, got)
	}
	if got := extractDNSCacheTTL(buildTestDNSAnswer(q, 3, 0, [4]byte{}, false)); got != dnsNegCacheTTL {
		t.Fatalf("expected NXDOMAIN neg ttl %v, got %v", dnsNegCacheTTL, got)
	}
	if got := extractDNSCacheTTL(buildTestDNSAnswer(q, 2, 0, [4]byte{}, false)); got != 0 {
		t.Fatalf("expected SERVFAIL not cached (0), got %v", got)
	}
	tcResp := buildTestDNSAnswer(q, 0, 120, [4]byte{1, 2, 3, 4}, true)
	tcResp[2] |= 0x02 // TC=1
	if got := extractDNSCacheTTL(tcResp); got != 0 {
		t.Fatalf("expected truncated response not cached (0), got %v", got)
	}
}

func TestDNSCacheSingleflightAndIDPatching(t *testing.T) {
	cache := newDNSCache()
	var upstreamCalls atomic.Int32
	baseQuery := buildTestDNSQuery(0xAAAA, "modeldial.com", 1)
	key, _, _, _, ok := parseDNSQuestion(baseQuery)
	if !ok {
		t.Fatal("parse failed")
	}

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		txid := uint16(0x1000 + i)
		q := buildTestDNSQuery(txid, "modeldial.com", 1)
		go func() {
			defer wg.Done()
			resp, err := cache.do(key, func() ([]byte, error) {
				upstreamCalls.Add(1)
				time.Sleep(40 * time.Millisecond)
				return buildTestDNSAnswer(q, 0, 120, [4]byte{104, 21, 30, 67}, true), nil
			})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			patched := patchDNSID(resp, q)
			if binary.BigEndian.Uint16(patched[0:2]) != txid {
				t.Errorf("expected txid 0x%x, got 0x%x", txid, binary.BigEndian.Uint16(patched[0:2]))
			}
		}()
	}
	wg.Wait()

	if calls := upstreamCalls.Load(); calls != 1 {
		t.Fatalf("expected exactly 1 upstream DNS call across %d concurrent queries, got %d", workers, calls)
	}
}

func TestTCPDNSPoolReuse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var accepts atomic.Int32
	var queries atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepts.Add(1)
			go func(conn net.Conn) {
				defer conn.Close()
				for {
					var lb [2]byte
					if _, err := io.ReadFull(conn, lb[:]); err != nil {
						return
					}
					n := int(binary.BigEndian.Uint16(lb[:]))
					q := make([]byte, n)
					if _, err := io.ReadFull(conn, q); err != nil {
						return
					}
					queries.Add(1)
					ans := buildTestDNSAnswer(q, 0, 60, [4]byte{9, 9, 9, 9}, true)
					frame := make([]byte, 2+len(ans))
					binary.BigEndian.PutUint16(frame[0:2], uint16(len(ans)))
					copy(frame[2:], ans)
					if _, err := conn.Write(frame); err != nil {
						return
					}
				}
			}(c)
		}
	}()

	r := &Runner{dnsCache: newDNSCache()}
	defer r.Close()

	// Seed pool with one live connection to our mock TCP DNS server and issue 3 sequential queries
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r.putIdleDNSConn(conn, ln.Addr().String())

	for i := 0; i < 3; i++ {
		q := buildTestDNSQuery(uint16(0x2000+i), "sub"+string(rune('a'+i))+".example.com", 1)
		pooled, srv, ok := r.popIdleDNSConn()
		if !ok {
			t.Fatalf("expected pooled DNS conn on iteration %d", i)
		}
		resp, err := exchangeTCPDNS(pooled, q, 2*time.Second)
		if err != nil {
			t.Fatalf("exchangeTCPDNS failed on iteration %d: %v", i, err)
		}
		if binary.BigEndian.Uint16(resp[0:2]) != uint16(0x2000+i) {
			t.Fatalf("unexpected txid on iteration %d", i)
		}
		r.putIdleDNSConn(pooled, srv)
	}

	if accepts.Load() != 1 || queries.Load() != 3 {
		t.Fatalf("expected 1 TCP accept and 3 reused DNS queries, got accepts=%d queries=%d", accepts.Load(), queries.Load())
	}
}

func TestDNSPoolClosePreventsLeak(t *testing.T) {
	r := &Runner{dnsCache: newDNSCache()}
	c1, c2 := net.Pipe()
	defer c2.Close()

	r.Close()
	r.putIdleDNSConn(c1, "1.1.1.1:53")

	r.dnsPoolMu.Lock()
	poolLen := len(r.dnsPool)
	r.dnsPoolMu.Unlock()
	if poolLen != 0 {
		t.Fatalf("expected closed runner pool to stay empty, got %d", poolLen)
	}
	// c1 must have been closed immediately; writing from c2 should fail
	_ = c2.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := c2.Write([]byte("ping")); err == nil {
		t.Fatalf("expected c1 to be closed after putIdleDNSConn on closed Runner")
	}
}

func TestExchangeTCPDNS_RejectsTxIDMismatch(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	q := buildTestDNSQuery(0x1111, "example.com", 1)
	go func() {
		var lb [2]byte
		_, _ = io.ReadFull(c2, lb[:])
		req := make([]byte, int(binary.BigEndian.Uint16(lb[:])))
		_, _ = io.ReadFull(c2, req)
		wrong := buildTestDNSAnswer(buildTestDNSQuery(0x9999, "example.com", 1), 0, 60, [4]byte{1, 1, 1, 1}, true)
		frame := make([]byte, 2+len(wrong))
		binary.BigEndian.PutUint16(frame[0:2], uint16(len(wrong)))
		copy(frame[2:], wrong)
		_, _ = c2.Write(frame)
	}()

	if _, err := exchangeTCPDNS(c1, q, 2*time.Second); err == nil {
		t.Fatalf("expected TxID mismatch error")
	}
}

func TestDNSCache_PanicDoesNotDeadlockAndOpcodeFilter(t *testing.T) {
	// Non-standard opcode (e.g., UPDATE = 5) must be rejected by parseDNSQuestion
	upd := buildTestDNSQuery(0x3333, "example.com", 1)
	upd[2] |= 5 << 3
	if _, _, _, _, ok := parseDNSQuestion(upd); ok {
		t.Fatalf("expected non-QUERY opcode to be rejected")
	}

	cache := newDNSCache()
	q := buildTestDNSQuery(0x4444, "panic-test.example", 1)
	key, _, _, _, ok := parseDNSQuestion(q)
	if !ok {
		t.Fatal("parse failed")
	}

	func() {
		defer func() { _ = recover() }()
		_, _ = cache.do(key, func() ([]byte, error) {
			panic("boom")
		})
	}()

	// Subsequent query must NOT deadlock and must invoke fn cleanly
	resp, err := cache.do(key, func() ([]byte, error) {
		return buildTestDNSAnswer(q, 0, 60, [4]byte{8, 8, 8, 8}, true), nil
	})
	if err != nil || len(resp) < 12 {
		t.Fatalf("expected recovery after panic, got err=%v len=%d", err, len(resp))
	}
}

