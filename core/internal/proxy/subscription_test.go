package proxy

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vmdesk/internal/config"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func b64url(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func TestParseShareLinkTrojan(t *testing.T) {
	link := "trojan://pw-trojan-1@example.net:443?allowInsecure=1&peer=sni.example.net&sni=sni.example.net#node-a"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.Type != "trojan" || node.Server != "example.net" || node.Port != 443 {
		t.Fatalf("unexpected node: %+v", node)
	}
	if node.Password != "pw-trojan-1" || node.SNI != "sni.example.net" || !node.TLS {
		t.Fatalf("unexpected credentials/tls: %+v", node)
	}
	if node.Role != "exit" || node.Name != "node-a" {
		t.Fatalf("unexpected role/name: %q %q", node.Role, node.Name)
	}
	tlsObj, ok := node.Extra["tls"].(map[string]any)
	if !ok || tlsObj["enabled"] != true || tlsObj["insecure"] != true || tlsObj["server_name"] != "sni.example.net" {
		t.Fatalf("unexpected tls extra: %#v", node.Extra)
	}
}

func TestParseShareLinkTrojanPeerFallback(t *testing.T) {
	link := "trojan://pw2@example.net:8443?peer=peer.example.net#node-peer"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.SNI != "peer.example.net" || node.Port != 8443 {
		t.Fatalf("peer fallback failed: %+v", node)
	}
}

func TestParseShareLinkVLESSReality(t *testing.T) {
	link := "vless://11111111-2222-3333-4444-555555555555@198.51.100.7:443?encryption=none&security=reality" +
		"&sni=www.example.com&fp=chrome&pbk=PUBKEY-B64&sid=abcd&type=ws&host=cdn.example.com&path=%2Fws&flow=xtls-rprx-vision#node-reality"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.Type != "vless" || node.UUID != "11111111-2222-3333-4444-555555555555" || !node.TLS || node.SNI != "www.example.com" {
		t.Fatalf("unexpected vless node: %+v", node)
	}
	if node.Extra["flow"] != "xtls-rprx-vision" {
		t.Fatalf("flow not mapped: %#v", node.Extra)
	}
	tlsObj := node.Extra["tls"].(map[string]any)
	reality, ok := tlsObj["reality"].(map[string]any)
	if !ok || reality["public_key"] != "PUBKEY-B64" || reality["short_id"] != "abcd" {
		t.Fatalf("reality not mapped: %#v", tlsObj)
	}
	if utls, ok := tlsObj["utls"].(map[string]any); !ok || utls["fingerprint"] != "chrome" {
		t.Fatalf("utls not mapped: %#v", tlsObj)
	}
	tr, ok := node.Extra["transport"].(map[string]any)
	if !ok || tr["type"] != "ws" || tr["path"] != "/ws" {
		t.Fatalf("transport not mapped: %#v", node.Extra)
	}
	if headers, ok := tr["headers"].(map[string]any); !ok || headers["Host"] != "cdn.example.com" {
		t.Fatalf("ws host header not mapped: %#v", tr)
	}
}

func TestParseShareLinkVLESSNoTLS(t *testing.T) {
	link := "vless://uuid-1@203.0.113.8:80?encryption=none&security=none#plain"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.TLS || node.Port != 80 || node.Extra != nil {
		t.Fatalf("expected plaintext vless without extras: %+v", node)
	}
}

func TestParseShareLinkVMess(t *testing.T) {
	payload := `{"v":"2","ps":"node-vmess","add":"203.0.113.5","port":"8443","id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",` +
		`"aid":"0","scy":"auto","net":"ws","type":"none","host":"ws.example.com","path":"/ray","tls":"tls","sni":"ws.example.com"}`
	node, err := ParseShareLink("vmess://" + b64(payload))
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.Type != "vmess" || node.Server != "203.0.113.5" || node.Port != 8443 || node.UUID == "" {
		t.Fatalf("unexpected vmess node: %+v", node)
	}
	if !node.TLS || node.SNI != "ws.example.com" || node.Name != "node-vmess" {
		t.Fatalf("unexpected vmess tls/name: %+v", node)
	}
	tr, ok := node.Extra["transport"].(map[string]any)
	if !ok || tr["type"] != "ws" || tr["path"] != "/ray" {
		t.Fatalf("vmess transport not mapped: %#v", node.Extra)
	}
	if _, has := node.Extra["security"]; has {
		t.Fatalf("auto cipher should not be forced: %#v", node.Extra)
	}
}

func TestParseShareLinkShadowsocksSIP002(t *testing.T) {
	link := "ss://" + b64url("aes-256-gcm:pw123") + "@203.0.113.9:8388#ss-sip002"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.Type != "shadowsocks" || node.Method != "aes-256-gcm" || node.Password != "pw123" || node.Port != 8388 {
		t.Fatalf("unexpected ss node: %+v", node)
	}
}

func TestParseShareLinkShadowsocksLegacyAnd2022(t *testing.T) {
	legacy := "ss://" + b64("chacha20-ietf-poly1305:pw456@203.0.113.10:8389") + "#ss-legacy"
	node, err := ParseShareLink(legacy)
	if err != nil {
		t.Fatalf("legacy ParseShareLink: %v", err)
	}
	if node.Method != "chacha20-ietf-poly1305" || node.Password != "pw456" || node.Server != "203.0.113.10" || node.Port != 8389 {
		t.Fatalf("unexpected legacy ss node: %+v", node)
	}

	plain2022 := "ss://2022-blake3-aes-256-gcm:ZmFrZS0yMDIyLXBzay0wMDAx@203.0.113.11:443#ss-2022"
	node, err = ParseShareLink(plain2022)
	if err != nil {
		t.Fatalf("2022 ParseShareLink: %v", err)
	}
	if node.Method != "2022-blake3-aes-256-gcm" || node.Password != "ZmFrZS0yMDIyLXBzay0wMDAx" {
		t.Fatalf("unexpected 2022 ss node: %+v", node)
	}
}

func TestParseShareLinkShadowsocksPlugin(t *testing.T) {
	link := "ss://" + b64url("aes-128-gcm:pw789") + "@203.0.113.13:443?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dcdn.example.com#ss-obfs"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.Extra["plugin"] != "obfs-local" || node.Extra["plugin_opts"] != "obfs=http;obfs-host=cdn.example.com" {
		t.Fatalf("plugin not mapped: %#v", node.Extra)
	}
}

func TestParseShareLinkHysteria2(t *testing.T) {
	link := "hysteria2://hy2pass@203.0.113.12:443?sni=hy.example.com&insecure=1&obfs=salamander&obfs-password=obfspw"
	node, err := ParseShareLink(link)
	if err != nil {
		t.Fatalf("ParseShareLink: %v", err)
	}
	if node.Type != "hysteria2" || node.Password != "hy2pass" || node.SNI != "hy.example.com" || !node.TLS {
		t.Fatalf("unexpected hysteria2 node: %+v", node)
	}
	obfs, ok := node.Extra["obfs"].(map[string]any)
	if !ok || obfs["type"] != "salamander" || obfs["password"] != "obfspw" {
		t.Fatalf("obfs not mapped: %#v", node.Extra)
	}
	if tlsObj, ok := node.Extra["tls"].(map[string]any); !ok || tlsObj["insecure"] != true {
		t.Fatalf("insecure not mapped: %#v", node.Extra)
	}
}

func TestParseShareLinkSocksAndHTTP(t *testing.T) {
	node, err := ParseShareLink("socks5://user-a:pw-a@203.0.113.20:1080#socks-a")
	if err != nil {
		t.Fatalf("ParseShareLink socks5: %v", err)
	}
	if node.Type != "socks5" || node.Username != "user-a" || node.Password != "pw-a" || node.Port != 1080 {
		t.Fatalf("unexpected socks5 node: %+v", node)
	}

	node, err = ParseShareLink("https://u:p@203.0.113.21:8443?sni=web.example.com#http-tls")
	if err != nil {
		t.Fatalf("ParseShareLink https: %v", err)
	}
	if node.Type != "http" || !node.TLS || node.SNI != "web.example.com" || node.Port != 8443 {
		t.Fatalf("unexpected https node: %+v", node)
	}

	node, err = ParseShareLink("https://u:p@203.0.113.22?sni=default.example.com#http-default")
	if err != nil {
		t.Fatalf("ParseShareLink https default port: %v", err)
	}
	if node.Type != "http" || !node.TLS || node.Port != 443 {
		t.Fatalf("https without a port must default to 443: %+v", node)
	}
}

func TestParseShareLinkUnsupported(t *testing.T) {
	if _, err := ParseShareLink("ssr://abcdef"); !errors.Is(err, ErrNotShareLink) {
		t.Fatalf("expected ErrNotShareLink, got %v", err)
	}
	if _, err := ParseShareLink("not a link"); !errors.Is(err, ErrNotShareLink) {
		t.Fatalf("expected ErrNotShareLink, got %v", err)
	}
}

func TestParseSubscriptionBase64LinksWithInfoEntries(t *testing.T) {
	lines := []string{
		"trojan://pw-info@example.net:443#剩余流量：12.3%20GB",
		"trojan://pw-info@example.net:443#套餐到期：2027-01-01",
		"trojan://pw-1@node1.example.net:443?allowInsecure=1&sni=n1.example.net#%F0%9F%87%AD%F0%9F%87%B0%7C%E9%A6%99%E6%B8%AF-01",
		"trojan://pw-2@node2.example.net:443?sni=n2.example.net#日本-02",
	}
	parsed, err := ParseSubscription([]byte(b64(strings.Join(lines, "\n"))))
	if err != nil {
		t.Fatalf("ParseSubscription: %v", err)
	}
	if len(parsed.Nodes) != 2 || parsed.InfoEntries != 2 || len(parsed.Skipped) != 0 {
		t.Fatalf("unexpected parsed counts: nodes=%d info=%d skipped=%v", len(parsed.Nodes), parsed.InfoEntries, parsed.Skipped)
	}
	if parsed.Nodes[0].Name != "🇭🇰|香港-01" {
		t.Fatalf("fragment name not decoded: %q", parsed.Nodes[0].Name)
	}
}

func TestParseSubscriptionMarksUnparsedSchemes(t *testing.T) {
	body := "hysteria2://hy2pass@203.0.113.12:443#hy-ok\nssr://not-supported\ngarbage-line\n"
	parsed, err := ParseSubscription([]byte(body))
	if err != nil {
		t.Fatalf("ParseSubscription: %v", err)
	}
	if len(parsed.Nodes) != 1 || parsed.Nodes[0].Type != "hysteria2" {
		t.Fatalf("unexpected nodes: %+v", parsed.Nodes)
	}
	if len(parsed.Skipped) != 2 || parsed.Skipped[0] != "ssr" || parsed.Skipped[1] != "unrecognized" {
		t.Fatalf("unexpected skipped descriptors: %v", parsed.Skipped)
	}
}

func TestParseClashProxies(t *testing.T) {
	yamlDoc := `
proxies:
  - name: ss-1
    type: ss
    server: 203.0.113.30
    port: 8388
    cipher: aes-256-gcm
    password: pw-ss
    plugin: obfs-local
    plugin-opts:
      mode: http
      host: cdn.example.com
  - name: vmess-ws
    type: vmess
    server: 203.0.113.31
    port: 443
    uuid: aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee
    alterId: 0
    cipher: auto
    tls: true
    servername: ws.example.com
    alpn:
      - h2
      - http/1.1
    network: ws
    ws-opts:
      path: /ray
      headers:
        Host: ws.example.com
  - name: trojan-1
    type: trojan
    server: 203.0.113.32
    port: 443
    password: pw-trojan
    sni: t.example.com
    skip-cert-verify: true
  - name: vless-reality
    type: vless
    server: 203.0.113.33
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    servername: www.example.com
    flow: xtls-rprx-vision
    client-fingerprint: chrome
    reality-opts:
      public-key: PUBKEY-B64
      short-id: abcd
    network: grpc
    grpc-opts:
      grpc-service-name: svc-1
  - name: unsupported-ssr
    type: ssr
    server: 203.0.113.34
    port: 443
`
	parsed, err := ParseSubscription([]byte(yamlDoc))
	if err != nil {
		t.Fatalf("ParseSubscription: %v", err)
	}
	if len(parsed.Nodes) != 4 {
		t.Fatalf("expected 4 nodes, got %d", len(parsed.Nodes))
	}
	if len(parsed.Skipped) != 1 || parsed.Skipped[0] != "unsupported ssr" {
		t.Fatalf("unexpected skipped: %v", parsed.Skipped)
	}
	for _, n := range parsed.Nodes {
		if n.Role != "exit" {
			t.Fatalf("node %q role not defaulted: %q", n.Name, n.Role)
		}
	}
	ss := parsed.Nodes[0]
	if ss.Type != "shadowsocks" || ss.Method != "aes-256-gcm" || ss.Extra["plugin"] != "obfs-local" || ss.Extra["plugin_opts"] != "obfs=http;obfs-host=cdn.example.com" {
		t.Fatalf("unexpected ss node: %+v", ss)
	}
	vm := parsed.Nodes[1]
	if vm.Type != "vmess" || !vm.TLS || vm.SNI != "ws.example.com" || vm.Extra["transport"] == nil {
		t.Fatalf("unexpected vmess node: %+v", vm)
	}
	if tlsObj, ok := vm.Extra["tls"].(map[string]any); !ok || len(tlsObj["alpn"].([]string)) != 2 || tlsObj["alpn"].([]string)[0] != "h2" {
		t.Fatalf("alpn list not preserved: %#v", vm.Extra)
	}
	if _, has := vm.Extra["security"]; has {
		t.Fatalf("auto cipher should not be forced: %#v", vm.Extra)
	}
	tj := parsed.Nodes[2]
	if tlsObj, ok := tj.Extra["tls"].(map[string]any); !ok || tlsObj["insecure"] != true || tlsObj["server_name"] != "t.example.com" {
		t.Fatalf("trojan tls not mapped: %#v", tj.Extra)
	}
	vl := parsed.Nodes[3]
	tlsObj := vl.Extra["tls"].(map[string]any)
	if reality, ok := tlsObj["reality"].(map[string]any); !ok || reality["public_key"] != "PUBKEY-B64" || reality["short_id"] != "abcd" {
		t.Fatalf("reality not mapped: %#v", tlsObj)
	}
	tr := vl.Extra["transport"].(map[string]any)
	if tr["type"] != "grpc" || tr["service_name"] != "svc-1" {
		t.Fatalf("grpc transport not mapped: %#v", tr)
	}
}

func TestParseClashHTTPTransportAndV2RayPlugin(t *testing.T) {
	yamlDoc := `
proxies:
  - name: ss-v2
    type: ss
    server: 203.0.113.50
    port: 443
    cipher: aes-256-gcm
    password: pw-v2
    plugin: v2ray-plugin
    plugin-opts:
      mode: websocket
      host: cdn.example.com
      path: /ws
      tls: true
      mux: true
  - name: vmess-http
    type: vmess
    server: 203.0.113.51
    port: 443
    uuid: aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee
    alterId: 0
    cipher: auto
    tls: true
    servername: h.example.com
    alpn: [h2, http/1.1]
    network: http
    http-opts:
      path:
        - /api
      headers:
        Host:
          - edge.example.com
`
	parsed, err := ParseSubscription([]byte(yamlDoc))
	if err != nil {
		t.Fatalf("ParseSubscription: %v", err)
	}
	if len(parsed.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(parsed.Nodes))
	}
	if got := parsed.Nodes[0].Extra["plugin_opts"]; got != "mode=websocket;host=cdn.example.com;path=/ws;tls=true;mux=1" {
		t.Fatalf("unexpected v2ray-plugin options: %v", got)
	}
	transport, ok := parsed.Nodes[1].Extra["transport"].(map[string]any)
	hosts, hostsOK := transport["host"].([]string)
	if !ok || !hostsOK || transport["type"] != "http" || len(hosts) != 1 || hosts[0] != "edge.example.com" || transport["path"] != "/api" {
		t.Fatalf("http-opts not mapped: %#v", parsed.Nodes[1].Extra)
	}
	tlsObj, ok := parsed.Nodes[1].Extra["tls"].(map[string]any)
	if !ok || len(tlsObj["alpn"].([]string)) != 2 || tlsObj["alpn"].([]string)[1] != "http/1.1" {
		t.Fatalf("alpn list not preserved: %#v", parsed.Nodes[1].Extra)
	}
}

func TestParseSubscriptionClashAllSkippedKeepsDetail(t *testing.T) {
	yamlDoc := `
proxies:
  - name: ssr-only
    type: ssr
    server: 203.0.113.60
    port: 443
`
	parsed, err := ParseSubscription([]byte(yamlDoc))
	if err == nil {
		t.Fatalf("expected an error when Clash contains no importable proxies")
	}
	if parsed == nil || len(parsed.Skipped) != 1 || parsed.Skipped[0] != "unsupported ssr" {
		t.Fatalf("Clash skip detail lost: parsed=%+v err=%v", parsed, err)
	}
}

func TestParseLinksTextSkipsAnnouncementURL(t *testing.T) {
	parsed, err := ParseLinksText("https://provider.example.com/notice\n" +
		"trojan://pw-a@node.example.net:443#JP-01\n")
	if err != nil {
		t.Fatalf("ParseLinksText: %v", err)
	}
	if len(parsed.Nodes) != 1 || parsed.Nodes[0].Name != "JP-01" || len(parsed.Skipped) != 1 {
		t.Fatalf("announcement URL should be skipped: nodes=%d skipped=%v", len(parsed.Nodes), parsed.Skipped)
	}
}

func TestParseSingBoxOutbounds(t *testing.T) {
	doc := `{"outbounds":[
		{"type":"selector","tag":"proxy","outbounds":["vless-a"]},
		{"type":"direct","tag":"direct"},
		{"type":"vless","tag":"vless-a","server":"203.0.113.40","server_port":443,
		 "uuid":"11111111-2222-3333-4444-555555555555","flow":"xtls-rprx-vision",
		 "tls":{"enabled":true,"server_name":"www.example.com","utls":{"enabled":true,"fingerprint":"chrome"}},
		 "transport":{"type":"ws","path":"/ws","headers":{"Host":"cdn.example.com"}}},
		{"type":"shadowsocks","tag":"ss-a","server":"203.0.113.41","server_port":8388,"method":"aes-256-gcm","password":"pw-ss"}
	]}`
	parsed, err := ParseSubscription([]byte(doc))
	if err != nil {
		t.Fatalf("ParseSubscription: %v", err)
	}
	if len(parsed.Nodes) != 2 || len(parsed.Skipped) != 0 {
		t.Fatalf("unexpected parsed: nodes=%d skipped=%v", len(parsed.Nodes), parsed.Skipped)
	}
	vl := parsed.Nodes[0]
	if vl.Type != "vless" || !vl.TLS || vl.SNI != "www.example.com" || vl.Extra["flow"] != "xtls-rprx-vision" {
		t.Fatalf("unexpected vless node: %+v", vl)
	}
	if tr, ok := vl.Extra["transport"].(map[string]any); !ok || tr["type"] != "ws" {
		t.Fatalf("sing-box transport not preserved: %#v", vl.Extra)
	}
	ss := parsed.Nodes[1]
	if ss.Type != "shadowsocks" || ss.Method != "aes-256-gcm" || ss.Password != "pw-ss" {
		t.Fatalf("unexpected ss node: %+v", ss)
	}
}

func TestParseSubscriptionHTMLRejected(t *testing.T) {
	if _, err := ParseSubscription([]byte("<!DOCTYPE html><html><body>login required</body></html>")); err == nil ||
		!strings.Contains(err.Error(), "HTML") {
		t.Fatalf("expected HTML error, got %v", err)
	}
}

func TestParseSubscriptionEmpty(t *testing.T) {
	if _, err := ParseSubscription([]byte("   \n")); err == nil {
		t.Fatalf("expected error for empty body")
	}
}

func TestIsInfoEntry(t *testing.T) {
	for _, name := range []string{"剩余流量：49.31 GB", "套餐到期：长期有效", "距离下次重置：3 天", "Expire: 2027-01-01"} {
		if !IsInfoEntry(name) {
			t.Fatalf("expected info entry: %q", name)
		}
	}
	for _, name := range []string{"🇭🇰|香港-中转 01", "US-LosAngeles-01", "node-a"} {
		if IsInfoEntry(name) {
			t.Fatalf("unexpected info entry: %q", name)
		}
	}
}

func TestGuessRegionFromName(t *testing.T) {
	cases := map[string]string{
		"🇭🇰|香港-中转 01":    "HK",
		"🇦🇪|阿联酋-IEPL 01": "AE",
		"🇦🇺|澳洲 IEPL 01":  "AU",
		"🇯🇵 东京 01":       "JP",
		"US-01":          "US",
		"premium-SG-01":  "SG",
		"sg-01":          "SG",
		"hk-01":          "HK",
		"Tokyo Premium":  "JP",
		"Hong Kong 02":   "HK",
		"node-a":         "",
		"My Node 1":      "",
		"Node No.1":      "",
	}
	for name, want := range cases {
		if got := GuessRegionFromName(name); got != want {
			t.Fatalf("GuessRegionFromName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestYAMLFirstPreservesScalarCommas(t *testing.T) {
	if got := yamlFirst("/ws?a=1,2"); got != "/ws?a=1,2" {
		t.Fatalf("scalar was split on comma: %q", got)
	}
	if got := yamlFirst([]any{"/api", "/other"}); got != "/api" {
		t.Fatalf("first list item not returned: %q", got)
	}
}

func TestCleanNodeName(t *testing.T) {
	if got := CleanNodeName("  a / b?c#d%e  ", "trojan", "host", 443); got != "a bcde" {
		t.Fatalf("unexpected cleaned name: %q", got)
	}
	if got := CleanNodeName("", "trojan", "host.example.net", 443); got != "trojan-host.example.net-443" {
		t.Fatalf("unexpected fallback name: %q", got)
	}
}

func TestApplyImportedNodes(t *testing.T) {
	gcfg := &config.GlobalConfig{
		ProxyNodes:    map[string]config.ProxyNode{},
		ProxyProfiles: map[string]config.ProxyProfile{},
	}
	// 上一次带 tag 导入留下的节点：其中一个已被线路引用，角色被手动改为 relay。
	gcfg.ProxyNodes["sub-🇸🇬|新加坡-01"] = config.ProxyNode{Name: "sub-🇸🇬|新加坡-01", Type: "trojan", Server: "old.example.net", Port: 443, Role: "relay", Region: "US", CreatedAt: "2026-01-01T00:00:00+08:00"}
	gcfg.ProxyNodes["manual-a"] = config.ProxyNode{Name: "manual-a", Type: "socks5", Server: "m.example.net", Port: 1080, CreatedAt: "2026-01-01T00:00:00+08:00"}
	gcfg.ProxyProfiles["p-old"] = config.ProxyProfile{Name: "p-old", Mode: "direct", ExitNode: "sub-🇸🇬|新加坡-01"}

	parsed := &ParsedSubscription{
		Nodes: []config.ProxyNode{
			{Name: "🇭🇰|香港-01", Type: "trojan", Server: "a.example.net", Port: 443, Password: "pw1", TLS: true},
			{Name: "🇭🇰|香港-01", Type: "trojan", Server: "b.example.net", Port: 443, Password: "pw2", TLS: true},
			{Name: "🇸🇬|新加坡-01", Type: "trojan", Server: "new.example.net", Port: 443, Password: "pw3", TLS: true, Role: "exit", Region: "SG"},
		},
		InfoEntries: 2,
	}

	summary, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Tag: "sub", Prune: true})
	if err != nil {
		t.Fatalf("ApplyImportedNodes: %v", err)
	}
	if len(summary.Added) != 2 || len(summary.Updated) != 1 {
		t.Fatalf("unexpected added/updated: %v / %v", summary.Added, summary.Updated)
	}
	if _, ok := gcfg.ProxyNodes["sub-🇭🇰|香港-01"]; !ok {
		t.Fatalf("tagged node missing; got %v", summary.Added)
	}
	if _, ok := gcfg.ProxyNodes["sub-🇭🇰|香港-01 (2)"]; !ok {
		t.Fatalf("deduplicated node missing: %v", summary.Added)
	}
	if n := gcfg.ProxyNodes["sub-🇭🇰|香港-01"]; n.Region != "HK" || n.Role != "exit" {
		t.Fatalf("region/role not applied: %+v", n)
	}
	if _, ok := gcfg.ProxyNodes["manual-a"]; !ok {
		t.Fatalf("untagged node must not be pruned")
	}
	if n := gcfg.ProxyNodes["sub-🇸🇬|新加坡-01"]; n.Server != "new.example.net" || n.Role != "relay" || n.Region != "US" || n.CreatedAt != "2026-01-01T00:00:00+08:00" {
		t.Fatalf("existing node not refreshed in place: %+v", n)
	}
	if summary.InfoEntries != 2 {
		t.Fatalf("info entries not propagated: %d", summary.InfoEntries)
	}
	if len(summary.Pruned) != 0 {
		t.Fatalf("first refresh must not prune fresh nodes: %v", summary.Pruned)
	}

	// 同批次再次导入并自动建线路：已存在的节点不应重复建线路。
	summaryProfiles, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Tag: "sub", Profiles: true})
	if err != nil {
		t.Fatalf("ApplyImportedNodes with profiles: %v", err)
	}
	if len(summaryProfiles.ProfilesCreated) != 3 {
		t.Fatalf("expected 3 auto profiles, got %v", summaryProfiles.ProfilesCreated)
	}
	if prof := gcfg.ProxyProfiles["sub-🇭🇰|香港-01"]; prof.Mode != "direct" || prof.ExitNode != "sub-🇭🇰|香港-01" {
		t.Fatalf("unexpected auto profile: %+v", prof)
	}
	// 自动建出的线路会阻止 --prune 删除这些节点（防止把在用线路指向的节点删掉）。
	summaryKeep, err := ApplyImportedNodes(gcfg, nil, &ParsedSubscription{Nodes: []config.ProxyNode{{Name: "🇯🇵|日本-01", Type: "trojan", Server: "c.example.net", Port: 443, Password: "pw4", TLS: true}}}, ImportOptions{Tag: "sub", Prune: true})
	if err != nil {
		t.Fatalf("ApplyImportedNodes keep pass: %v", err)
	}
	if len(summaryKeep.Pruned) != 0 || len(summaryKeep.PruneKept) != 3 {
		t.Fatalf("profile-referenced nodes must be kept: pruned=%v kept=%v", summaryKeep.Pruned, summaryKeep.PruneKept)
	}
	if n := gcfg.ProxyNodes["sub-🇯🇵|日本-01"]; n.Region != "JP" {
		t.Fatalf("region not guessed from name: %q", n.Region)
	}

	// 删除自动线路后，仅保留被 p-old 引用的新加坡节点，其余带前缀旧节点应被清理。
	delete(gcfg.ProxyProfiles, "sub-🇭🇰|香港-01")
	delete(gcfg.ProxyProfiles, "sub-🇭🇰|香港-01 (2)")
	delete(gcfg.ProxyProfiles, "sub-🇸🇬|新加坡-01")
	summary2, err := ApplyImportedNodes(gcfg, nil, parsed2OnlyJapan(), ImportOptions{Tag: "sub", Prune: true})
	if err != nil {
		t.Fatalf("ApplyImportedNodes second pass: %v", err)
	}
	if len(summary2.Pruned) != 2 || summary2.Pruned[0] != "sub-🇭🇰|香港-01" || summary2.Pruned[1] != "sub-🇭🇰|香港-01 (2)" {
		t.Fatalf("expected stale node pruned, got %v", summary2.Pruned)
	}
	if len(summary2.PruneKept) != 1 || summary2.PruneKept[0] != "sub-🇸🇬|新加坡-01" {
		t.Fatalf("expected profile-referenced node kept, got %v", summary2.PruneKept)
	}
	if _, ok := gcfg.ProxyNodes["sub-🇸🇬|新加坡-01"]; !ok {
		t.Fatalf("profile-referenced node was pruned")
	}
	if _, ok := gcfg.ProxyNodes["sub-🇭🇰|香港-01"]; ok {
		t.Fatalf("stale node was not pruned")
	}
}

func TestApplyImportedNodesPreservesParsedRegionWhenExistingEmpty(t *testing.T) {
	gcfg := &config.GlobalConfig{
		ProxyNodes:    map[string]config.ProxyNode{"sub-node": {Name: "sub-node", Role: "relay"}},
		ProxyProfiles: map[string]config.ProxyProfile{},
	}
	parsed := &ParsedSubscription{Nodes: []config.ProxyNode{{
		Name: "node", Type: "trojan", Server: "a.example.net", Port: 443, Password: "pw", Role: "exit", Region: "JP",
	}}}
	if _, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Tag: "sub"}); err != nil {
		t.Fatalf("ApplyImportedNodes: %v", err)
	}
	if n := gcfg.ProxyNodes["sub-node"]; n.Region != "JP" || n.Role != "relay" {
		t.Fatalf("parsed region should survive when existing region is empty: %+v", n)
	}
}

func parsed2OnlyJapan() *ParsedSubscription {
	return &ParsedSubscription{Nodes: []config.ProxyNode{{Name: "🇯🇵|日本-01", Type: "trojan", Server: "c.example.net", Port: 443, Password: "pw4", TLS: true}}}
}

func TestApplyImportedNodesPruneRequiresTag(t *testing.T) {
	gcfg := &config.GlobalConfig{ProxyNodes: map[string]config.ProxyNode{}, ProxyProfiles: map[string]config.ProxyProfile{}}
	parsed := &ParsedSubscription{Nodes: []config.ProxyNode{{Name: "n1", Type: "trojan", Server: "a.example.net", Port: 443, Password: "pw"}}}
	if _, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Prune: true}); err == nil {
		t.Fatalf("expected prune-without-tag error")
	}
}

func TestApplyImportedNodesVMReferenceBlocksPrune(t *testing.T) {
	gcfg := &config.GlobalConfig{ProxyNodes: map[string]config.ProxyNode{}, ProxyProfiles: map[string]config.ProxyProfile{}}
	gcfg.ProxyNodes["sub-vm-only"] = config.ProxyNode{Name: "sub-vm-only", Type: "trojan", Server: "x.example.net", Port: 443}
	vms := []*config.VMConfig{{Name: "vm-a", Proxy: config.VMProxyConfig{ExitNode: "sub-vm-only"}}}
	parsed := &ParsedSubscription{Nodes: []config.ProxyNode{{Name: "fresh", Type: "trojan", Server: "a.example.net", Port: 443, Password: "pw"}}}
	summary, err := ApplyImportedNodes(gcfg, vms, parsed, ImportOptions{Tag: "sub", Prune: true})
	if err != nil {
		t.Fatalf("ApplyImportedNodes: %v", err)
	}
	if len(summary.Pruned) != 0 || len(summary.PruneKept) != 1 {
		t.Fatalf("vm-referenced node should be kept: pruned=%v kept=%v", summary.Pruned, summary.PruneKept)
	}
}

func TestApplyImportedNodesRejectsBadOptions(t *testing.T) {
	gcfg := &config.GlobalConfig{ProxyNodes: map[string]config.ProxyNode{}, ProxyProfiles: map[string]config.ProxyProfile{}}
	parsed := &ParsedSubscription{Nodes: []config.ProxyNode{{Name: "n1", Type: "trojan", Server: "a.example.net", Port: 443, Password: "pw"}}}
	if _, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Tag: "bad tag"}); err == nil {
		t.Fatalf("expected invalid tag error")
	}
	if _, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Role: "nope"}); err == nil {
		t.Fatalf("expected invalid role error")
	}
	if _, err := ApplyImportedNodes(gcfg, nil, parsed, ImportOptions{Region: "bad region"}); err == nil {
		t.Fatalf("expected invalid region error")
	}
	if _, err := ApplyImportedNodes(gcfg, nil, &ParsedSubscription{}, ImportOptions{}); err == nil {
		t.Fatalf("expected no-nodes error")
	}
}

func TestFetchSubscription(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("payload-" + r.URL.Query().Get("token")))
	}))
	defer srv.Close()

	body, err := FetchSubscription(srv.URL+"/sub?token=abc", 5*time.Second, "")
	if err != nil {
		t.Fatalf("FetchSubscription: %v", err)
	}
	if string(body) != "payload-abc" {
		t.Fatalf("unexpected body: %q", body)
	}
	if gotUA != SubscriptionUserAgent {
		t.Fatalf("unexpected default UA: %q", gotUA)
	}

	if _, err := FetchSubscription(srv.URL, 5*time.Second, "custom-ua/1.0"); err != nil {
		t.Fatalf("FetchSubscription custom UA: %v", err)
	}
	if gotUA != "custom-ua/1.0" {
		t.Fatalf("custom UA not used: %q", gotUA)
	}
}

func TestFetchSubscriptionErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()
	if _, err := FetchSubscription(srv.URL+"/sub?token=SECRET-TOKEN", 5*time.Second, ""); err == nil ||
		!strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("expected HTTP 404 error, got %v", err)
	}

	// 连接失败时的错误信息不得泄漏订阅 URL 中的令牌。
	_, err := FetchSubscription("http://127.0.0.1:1/subscription?token=SECRET-TOKEN", 3*time.Second, "")
	if err == nil {
		t.Fatalf("expected connection error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("error leaked subscription token: %v", err)
	}

	if _, err := FetchSubscription("file:///etc/passwd", 3*time.Second, ""); err == nil {
		t.Fatalf("expected scheme error for file://")
	}
}

func TestValidateImportTag(t *testing.T) {
	for _, ok := range []string{"sub", "sakura-1", "a_b", strings.Repeat("x", 32)} {
		if err := ValidateImportTag(ok); err != nil {
			t.Fatalf("ValidateImportTag(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "has space", "a/b", "中文", strings.Repeat("x", 33)} {
		if err := ValidateImportTag(bad); err == nil {
			t.Fatalf("ValidateImportTag(%q) should fail", bad)
		}
	}
}
