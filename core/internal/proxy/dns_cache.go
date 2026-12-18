package proxy

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	dnsTypeAAAA      = 28
	dnsClassIN       = 1
	dnsCacheMaxItems = 2048
	dnsCacheMinTTL   = 30 * time.Second
	dnsCacheMaxTTL   = 10 * time.Minute
	dnsNegCacheTTL   = 15 * time.Second
	dnsPoolMaxIdle   = 4
	dnsPoolIdleTTL   = 15 * time.Second
)

type dnsCacheEntry struct {
	resp      []byte
	expiresAt time.Time
}

type dnsInflightCall struct {
	done chan struct{}
	resp []byte
	err  error
}

type idleDNSConn struct {
	conn     net.Conn
	server   string
	lastUsed time.Time
}

// dnsCache 为单台 VM 提供进程内 DNS TTL 缓存与并发去重（singleflight），
// 显著降低双跳代理下的 DNS 延迟并减少宿主机 TIME_WAIT 短连接消耗。
type dnsCache struct {
	mu       sync.Mutex
	entries  map[string]dnsCacheEntry
	inflight map[string]*dnsInflightCall
}

func newDNSCache() *dnsCache {
	return &dnsCache{
		entries:  make(map[string]dnsCacheEntry, 128),
		inflight: make(map[string]*dnsInflightCall),
	}
}

func (c *dnsCache) get(key string, now time.Time) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	if now.After(ent.expiresAt) {
		delete(c.entries, key)
		return nil, false
	}
	return ent.resp, true
}

func (c *dnsCache) set(key string, resp []byte, ttl time.Duration, now time.Time) {
	if ttl <= 0 || len(resp) < 12 {
		return
	}
	stored := append([]byte(nil), resp...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= dnsCacheMaxItems {
		// 先清理过期条目；若仍满则淘汰最早过期的一项
		for k, v := range c.entries {
			if now.After(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= dnsCacheMaxItems {
			var oldestKey string
			var oldestExp time.Time
			for k, v := range c.entries {
				if oldestKey == "" || v.expiresAt.Before(oldestExp) {
					oldestKey = k
					oldestExp = v.expiresAt
				}
			}
			if oldestKey != "" {
				delete(c.entries, oldestKey)
			}
		}
	}
	c.entries[key] = dnsCacheEntry{
		resp:      stored,
		expiresAt: now.Add(ttl),
	}
}

func (c *dnsCache) do(key string, fn func() ([]byte, error)) ([]byte, error) {
	now := time.Now()

	c.mu.Lock()
	if ent, ok := c.entries[key]; ok {
		if !now.After(ent.expiresAt) {
			c.mu.Unlock()
			return ent.resp, nil
		}
		delete(c.entries, key)
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		return call.resp, call.err
	}
	call := &dnsInflightCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	var (
		resp []byte
		err  error
		done bool
	)
	defer func() {
		if !done {
			call.err = errors.New("dns upstream resolver panicked")
		} else {
			call.resp = resp
			call.err = err
		}
		// 先移除 inflight 条目再唤醒等待者，避免失败后新请求搭上旧失败 call 的便车；同时防止 panic 造成永久死锁
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(call.done)
	}()

	resp, err = fn()
	done = true
	if err == nil && len(resp) >= 12 {
		if ttl := extractDNSCacheTTL(resp); ttl > 0 {
			c.set(key, resp, ttl, time.Now())
		}
	}
	return resp, err
}

func patchDNSID(resp, query []byte) []byte {
	out := append([]byte(nil), resp...)
	if len(out) >= 2 && len(query) >= 2 {
		out[0] = query[0]
		out[1] = query[1]
	}
	return out
}

// parseDNSQuestion 解析标准单问题 DNS 请求，返回规范化缓存键、qtype、qclass 以及问题段结束偏移。
func parseDNSQuestion(msg []byte) (key string, qtype uint16, qclass uint16, qEnd int, ok bool) {
	if len(msg) < 17 {
		return "", 0, 0, 0, false
	}
	// 必须是标准查询报文 (QR=0 且 Opcode=0) 且仅含 1 个问题
	if msg[2]&0x80 != 0 || msg[2]&0x78 != 0 {
		return "", 0, 0, 0, false
	}
	if binary.BigEndian.Uint16(msg[4:6]) != 1 {
		return "", 0, 0, 0, false
	}
	off := 12
	var labels []string
	for {
		if off >= len(msg) {
			return "", 0, 0, 0, false
		}
		l := int(msg[off])
		off++
		if l == 0 {
			break
		}
		// 查询段不应含压缩指针，且单个标签 <= 63 字节
		if l&0xc0 != 0 || l > 63 || off+l > len(msg) {
			return "", 0, 0, 0, false
		}
		labels = append(labels, strings.ToLower(string(msg[off:off+l])))
		off += l
		if len(labels) > 128 {
			return "", 0, 0, 0, false
		}
	}
	if off+4 > len(msg) {
		return "", 0, 0, 0, false
	}
	qtype = binary.BigEndian.Uint16(msg[off : off+2])
	qclass = binary.BigEndian.Uint16(msg[off+2 : off+4])
	qEnd = off + 4
	qname := strings.Join(labels, ".")
	key = fmt.Sprintf("%s|%d|%d", qname, qtype, qclass)
	return key, qtype, qclass, qEnd, true
}

// buildEmptyNoErrorDNSReply 为禁用 IPv6 时的 AAAA 请求构造标准 NOERROR 空应答，避免经双跳代理白等超时。
func buildEmptyNoErrorDNSReply(query []byte, qEnd int) []byte {
	if len(query) < qEnd || qEnd < 12 {
		return nil
	}
	resp := make([]byte, qEnd)
	copy(resp, query[:qEnd])
	// Flags: QR=1, 保留 Opcode & RD, 清 AA/TC; RA=1, RCODE=0 (NOERROR)
	resp[2] = 0x80 | (query[2] & 0x79)
	resp[3] = 0x80
	// QDCOUNT=1, ANCOUNT=0, NSCOUNT=0, ARCOUNT=0
	binary.BigEndian.PutUint16(resp[4:6], 1)
	binary.BigEndian.PutUint16(resp[6:8], 0)
	binary.BigEndian.PutUint16(resp[8:10], 0)
	binary.BigEndian.PutUint16(resp[10:12], 0)
	return resp
}

// skipDNSName 跳过 DNS 响应中的域名（支持 RFC 1035 压缩指针）。
func skipDNSName(msg []byte, off int) (int, bool) {
	for steps := 0; steps < 128; steps++ {
		if off >= len(msg) {
			return 0, false
		}
		l := int(msg[off])
		if l == 0 {
			return off + 1, true
		}
		if l&0xc0 == 0xc0 {
			if off+2 > len(msg) {
				return 0, false
			}
			return off + 2, true
		}
		if l&0xc0 != 0 || off+1+l > len(msg) {
			return 0, false
		}
		off += 1 + l
	}
	return 0, false
}

// extractDNSCacheTTL 从上游 DNS 响应提取可安全缓存的 TTL（失败/截断不缓存）。
func extractDNSCacheTTL(resp []byte) time.Duration {
	if len(resp) < 12 {
		return 0
	}
	// 截断报文 (TC=1) 不缓存
	if resp[2]&0x02 != 0 {
		return 0
	}
	rcode := resp[3] & 0x0f
	if rcode == 3 { // NXDOMAIN
		return dnsNegCacheTTL
	}
	if rcode != 0 { // SERVFAIL / REFUSED / FORMERR 等不缓存
		return 0
	}
	qdCount := int(binary.BigEndian.Uint16(resp[4:6]))
	anCount := int(binary.BigEndian.Uint16(resp[6:8]))
	if anCount == 0 {
		// NODATA（例如合法域名无对应记录类型）短缓存
		return dnsCacheMinTTL
	}

	off := 12
	for i := 0; i < qdCount; i++ {
		var ok bool
		off, ok = skipDNSName(resp, off)
		if !ok || off+4 > len(resp) {
			return 0
		}
		off += 4
	}

	var minTTL uint32
	hasTTL := false
	for i := 0; i < anCount; i++ {
		var ok bool
		off, ok = skipDNSName(resp, off)
		if !ok || off+10 > len(resp) {
			return 0
		}
		ttl := binary.BigEndian.Uint32(resp[off+4 : off+8])
		rdLen := int(binary.BigEndian.Uint16(resp[off+8 : off+10]))
		off += 10 + rdLen
		if off > len(resp) {
			return 0
		}
		if !hasTTL || ttl < minTTL {
			minTTL = ttl
			hasTTL = true
		}
	}
	if !hasTTL {
		return dnsCacheMinTTL
	}
	d := time.Duration(minTTL) * time.Second
	if d < dnsCacheMinTTL {
		return dnsCacheMinTTL
	}
	if d > dnsCacheMaxTTL {
		return dnsCacheMaxTTL
	}
	return d
}

func exchangeTCPDNS(conn net.Conn, dnsQuery []byte, timeout time.Duration) ([]byte, error) {
	if len(dnsQuery) < 12 || len(dnsQuery) > 65535 {
		return nil, fmt.Errorf("invalid dns query length %d", len(dnsQuery))
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	frame := make([]byte, 2+len(dnsQuery))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(dnsQuery)))
	copy(frame[2:], dnsQuery)
	if _, err := conn.Write(frame); err != nil {
		return nil, err
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return nil, err
	}
	respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	if respLen < 12 || respLen > 65535 {
		return nil, fmt.Errorf("invalid dns reply length %d", respLen)
	}
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return nil, err
	}
	// 校验 TxID 一致，防止复用 TCP 长连接出现错帧污染缓存或连接池
	if resp[0] != dnsQuery[0] || resp[1] != dnsQuery[1] {
		return nil, fmt.Errorf("dns txid mismatch: got 0x%02x%02x want 0x%02x%02x", resp[0], resp[1], dnsQuery[0], dnsQuery[1])
	}
	return resp, nil
}

func (r *Runner) popIdleDNSConn() (net.Conn, string, bool) {
	r.dnsPoolMu.Lock()
	defer r.dnsPoolMu.Unlock()
	if r.dnsPoolClosed {
		return nil, "", false
	}
	now := time.Now()
	for len(r.dnsPool) > 0 {
		last := r.dnsPool[len(r.dnsPool)-1]
		r.dnsPool = r.dnsPool[:len(r.dnsPool)-1]
		if now.Sub(last.lastUsed) <= dnsPoolIdleTTL {
			return last.conn, last.server, true
		}
		_ = last.conn.Close()
	}
	return nil, "", false
}

func (r *Runner) putIdleDNSConn(conn net.Conn, server string) {
	if conn == nil {
		return
	}
	r.dnsPoolMu.Lock()
	if r.dnsPoolClosed || len(r.dnsPool) >= dnsPoolMaxIdle {
		r.dnsPoolMu.Unlock()
		_ = conn.Close()
		return
	}
	r.dnsPool = append(r.dnsPool, idleDNSConn{
		conn:     conn,
		server:   server,
		lastUsed: time.Now(),
	})
	r.dnsPoolMu.Unlock()
}

func (r *Runner) closeDNSConns() {
	r.dnsPoolMu.Lock()
	r.dnsPoolClosed = true
	conns := r.dnsPool
	r.dnsPool = nil
	r.dnsPoolMu.Unlock()
	for _, item := range conns {
		_ = item.conn.Close()
	}
}

func (r *Runner) resolveDNSUpstream(ctx context.Context, dnsQuery []byte) ([]byte, error) {
	if len(dnsQuery) < 12 {
		return nil, errors.New("dns query too short")
	}
	// 1) 优先复用已有 Keep-Alive TCP DNS 连接（RFC 7766），短超时避免黑洞连接拖满 6s UDP 窗口
	if r != nil {
		if pooledConn, srv, ok := r.popIdleDNSConn(); ok {
			resp, err := exchangeTCPDNS(pooledConn, dnsQuery, 2500*time.Millisecond)
			if err == nil {
				r.putIdleDNSConn(pooledConn, srv)
				return resp, nil
			}
			_ = pooledConn.Close()
		}
	}

	// 2) 回退新建到远端 DNS 的 TCP 隧道（成功后再放入连接池供后续查询复用）
	servers := []string{"1.1.1.1:53", "8.8.8.8:53", "223.5.5.5:53"}
	if r != nil && r.mode != "system" {
		servers = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}

	var lastErr error
	for _, srv := range servers {
		conn, err := r.DialTCP(ctx, srv)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := exchangeTCPDNS(conn, dnsQuery, 6*time.Second)
		if err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}
		if r != nil {
			r.putIdleDNSConn(conn, srv)
		} else {
			_ = conn.Close()
		}
		return resp, nil
	}
	return nil, fmt.Errorf("remote dns failed: %w", lastErr)
}
