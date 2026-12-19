package proxy

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"vmdesk/internal/config"
)

// 订阅与分享链接导入：把机场订阅正文（Base64 链接列表 / Clash YAML / sing-box JSON）
// 或单条 vless:// vmess:// ss:// trojan:// hysteria2:// socks5:// http:// 分享链接
// 转换为 config.ProxyNode。sing-box 高级参数（transport / reality / utls / flow / plugin）
// 统一放进 Extra，由 buildSingBoxOutbound 原样透传。

const (
	// SubscriptionUserAgent 拉取订阅时默认使用的 UA；机场据此返回 Clash YAML（字段最全、结构最稳定）。
	SubscriptionUserAgent = "clash.meta/1.19.0"
	// subscriptionMaxBodyBytes 订阅正文体积上限（8 MiB，足够容纳数千节点）。
	subscriptionMaxBodyBytes = 8 << 20
	// maxNodeNameRunes 节点名最大字符数。
	maxNodeNameRunes = 64
	// maxImportTagLen 订阅标签最大长度。
	maxImportTagLen = 32
)

var (
	// ErrNotShareLink 表示输入不是可识别的分享链接。
	ErrNotShareLink = errors.New("not a share link")
	// errIgnoreEntry 表示列表中无需导入也无需报告的条目（如 sing-box 的 selector/urltest 出站）。
	errIgnoreEntry = errors.New("ignore entry")
	// errNotClash 表示输入不是 Clash 代理配置文档，ParseSubscription 应继续尝试其他格式。
	errNotClash = errors.New("not a Clash YAML document")

	shareLinkScheme = regexp.MustCompile(`(?i)^(socks5h|socks5|socks4|socks|https|http|ss|vmess|vless|trojan|hysteria2|hy2)://`)
	// infoEntryRe 匹配机场塞进节点列表里的套餐信息伪节点（"剩余流量：xx GB"、"套餐到期：..."）。
	infoEntryRe  = regexp.MustCompile(`(?i)(剩余|到期|过期|套餐|流量|重置|官网|公告|客服|续费|购买|订阅|邮箱|expire|traffic|reset|remaining|official|notice|channel|t\.me)`)
	urlInMessage = regexp.MustCompile(`(?i)https?://[^\s"']+`)
	asciiToken   = regexp.MustCompile(`[a-z0-9]+`)
	asciiWord    = regexp.MustCompile(`[A-Za-z0-9]+`)
	importTagRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	// 这些两字母国家码也是常见英文词，小写时只在明确的大写代码形式下命中。
	ambiguousRegionCodes = map[string]bool{
		"AT": true, "ID": true, "IT": true, "LA": true, "MY": true, "NO": true, "US": true,
	}
)

// ParsedSubscription 描述一次订阅 / 链接列表解析结果。
// Skipped 仅记录条目类别（scheme 或出站类型），绝不包含凭据或服务器地址。
type ParsedSubscription struct {
	Nodes       []config.ProxyNode `json:"nodes"`
	Skipped     []string           `json:"skipped,omitempty"`
	InfoEntries int                `json:"info_entries"`
}

// ---------------------------------------------------------------------------
// 分享链接
// ---------------------------------------------------------------------------

// ParseShareLink 解析单条分享链接为 ProxyNode（角色默认 exit）；无法识别时返回 ErrNotShareLink。
func ParseShareLink(raw string) (config.ProxyNode, error) {
	s := strings.TrimSpace(raw)
	m := shareLinkScheme.FindString(s)
	if m == "" {
		return config.ProxyNode{}, ErrNotShareLink
	}
	scheme := strings.ToLower(strings.TrimSuffix(m, "://"))
	payload := s[len(m):]

	// 手工拆 fragment 作为节点名，避免名称里出现非法 % 序列导致 url.Parse 整体失败。
	name := ""
	if idx := strings.LastIndex(payload, "#"); idx >= 0 {
		name = decodeFragment(payload[idx+1:])
		payload = payload[:idx]
	}

	var (
		node config.ProxyNode
		err  error
	)
	switch scheme {
	case "vmess":
		node, err = parseVMessLink(payload)
	case "ss":
		node, err = parseShadowsocksLink(payload)
	case "vless":
		node, err = parseVLESSLink(payload)
	case "trojan":
		node, err = parseTrojanLink(payload)
	case "hysteria2", "hy2":
		node, err = parseHysteria2Link(payload)
	case "socks5", "socks5h", "socks", "socks4":
		node, err = parseCredentialLink("socks5", scheme+"://"+payload, 1080)
	case "http", "https":
		defPort := 80
		if scheme == "https" {
			defPort = 443
		}
		node, err = parseCredentialLink("http", scheme+"://"+payload, defPort)
	default:
		return config.ProxyNode{}, ErrNotShareLink
	}
	if err != nil {
		return config.ProxyNode{}, fmt.Errorf("%s link: %w", scheme, err)
	}
	if name == "" {
		name = node.Name
	}
	node.Role = "exit"
	node.Name = CleanNodeName(name, node.Type, node.Server, node.Port)
	return node, nil
}

func parseVMessLink(payload string) (config.ProxyNode, error) {
	raw, err := decodeBase64Loose(payload)
	if err != nil {
		return config.ProxyNode{}, errors.New("invalid base64 payload")
	}
	var v struct {
		PS   string `json:"ps"`
		Add  string `json:"add"`
		Port any    `json:"port"`
		ID   string `json:"id"`
		AID  any    `json:"aid"`
		Scy  string `json:"scy"`
		Net  string `json:"net"`
		Host string `json:"host"`
		Path string `json:"path"`
		TLS  string `json:"tls"`
		SNI  string `json:"sni"`
		FP   string `json:"fp"`
		ALPN string `json:"alpn"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return config.ProxyNode{}, errors.New("invalid vmess json payload")
	}
	port := jsonInt(v.Port)
	if v.Add == "" || v.ID == "" || port <= 0 {
		return config.ProxyNode{}, errors.New("missing server, port or uuid")
	}
	node := config.ProxyNode{Type: "vmess", Name: v.PS, Server: v.Add, Port: port, UUID: v.ID}
	extra := map[string]any{}
	if tlsMode := strings.ToLower(v.TLS); tlsMode == "tls" || tlsMode == "reality" {
		node.TLS = true
		node.SNI = v.SNI
		extra["tls"] = buildTLSObject(v.SNI, v.FP, splitList(v.ALPN), false, false, "", "")
	}
	if v.Scy != "" && v.Scy != "auto" {
		extra["security"] = v.Scy
	}
	if aid := jsonInt(v.AID); aid > 0 {
		extra["alter_id"] = aid
	}
	if tr := transportFromParams(v.Net, v.Host, v.Path, ""); tr != nil {
		extra["transport"] = tr
	}
	if len(extra) > 0 {
		node.Extra = extra
	}
	return node, nil
}

func parseVLESSLink(payload string) (config.ProxyNode, error) {
	u, err := url.Parse("vless://" + payload)
	if err != nil {
		return config.ProxyNode{}, errors.New("malformed link")
	}
	node := config.ProxyNode{Type: "vless", Server: u.Hostname(), UUID: fullUserinfo(u)}
	if node.Server == "" || node.UUID == "" {
		return config.ProxyNode{}, errors.New("missing server or uuid")
	}
	if node.Port, err = urlPort(u, 443); err != nil {
		return config.ProxyNode{}, err
	}
	q := u.Query()
	extra := map[string]any{}
	if flow := q.Get("flow"); flow != "" {
		extra["flow"] = flow
	}
	if security := strings.ToLower(q.Get("security")); security != "" && security != "none" {
		node.TLS = true
		node.SNI = q.Get("sni")
		extra["tls"] = buildTLSObject(node.SNI, q.Get("fp"), splitList(q.Get("alpn")), tlsInsecure(q.Get("allowInsecure")),
			security == "reality", q.Get("pbk"), q.Get("sid"))
	}
	if tr := transportFromParams(q.Get("type"), q.Get("host"), q.Get("path"), q.Get("serviceName")); tr != nil {
		extra["transport"] = tr
	}
	if len(extra) > 0 {
		node.Extra = extra
	}
	return node, nil
}

func parseTrojanLink(payload string) (config.ProxyNode, error) {
	u, err := url.Parse("trojan://" + payload)
	if err != nil {
		return config.ProxyNode{}, errors.New("malformed link")
	}
	node := config.ProxyNode{Type: "trojan", Server: u.Hostname(), Password: fullUserinfo(u), TLS: true}
	if node.Server == "" || node.Password == "" {
		return config.ProxyNode{}, errors.New("missing server or password")
	}
	if node.Port, err = urlPort(u, 443); err != nil {
		return config.ProxyNode{}, err
	}
	q := u.Query()
	node.SNI = firstNonEmpty(q.Get("sni"), q.Get("peer"))
	extra := map[string]any{
		"tls": buildTLSObject(node.SNI, q.Get("fp"), splitList(q.Get("alpn")), tlsInsecure(q.Get("allowInsecure")), false, "", ""),
	}
	if tr := transportFromParams(q.Get("type"), q.Get("host"), q.Get("path"), q.Get("serviceName")); tr != nil {
		extra["transport"] = tr
	}
	node.Extra = extra
	return node, nil
}

func parseHysteria2Link(payload string) (config.ProxyNode, error) {
	u, err := url.Parse("hysteria2://" + payload)
	if err != nil {
		return config.ProxyNode{}, errors.New("malformed link")
	}
	node := config.ProxyNode{Type: "hysteria2", Server: u.Hostname(), Password: fullUserinfo(u), TLS: true}
	if node.Server == "" {
		return config.ProxyNode{}, errors.New("missing server")
	}
	if node.Port, err = urlPort(u, 443); err != nil {
		return config.ProxyNode{}, err
	}
	q := u.Query()
	node.SNI = firstNonEmpty(q.Get("sni"), q.Get("peer"))
	extra := map[string]any{
		"tls": buildTLSObject(node.SNI, "", splitList(q.Get("alpn")), tlsInsecure(q.Get("insecure")), false, "", ""),
	}
	if obfs := q.Get("obfs"); obfs != "" {
		ob := map[string]any{"type": obfs}
		if pw := q.Get("obfs-password"); pw != "" {
			ob["password"] = pw
		}
		extra["obfs"] = ob
	}
	node.Extra = extra
	return node, nil
}

// parseShadowsocksLink 兼容 SIP002（base64(method:password)@host:port）、明文 2022 系列加密方法
// 与旧版整体 base64（base64(method:password@host:port)）三种写法。
func parseShadowsocksLink(payload string) (config.ProxyNode, error) {
	if !strings.Contains(payload, "@") {
		raw, err := decodeBase64Loose(payload)
		if err != nil {
			return config.ProxyNode{}, errors.New("invalid base64 payload")
		}
		return parseShadowsocksLink(string(raw))
	}
	u, err := url.Parse("ss://" + payload)
	if err != nil {
		return config.ProxyNode{}, errors.New("malformed link")
	}
	method, password := "", ""
	if ui := fullUserinfo(u); ui != "" {
		if m, p, ok := splitOnce(ui, ":"); ok && m != "" && p != "" {
			method, password = m, p
		} else if raw, derr := decodeBase64Loose(ui); derr == nil {
			if m, p, ok := splitOnce(string(raw), ":"); ok {
				method, password = m, p
			}
		}
	}
	if method == "" || password == "" {
		return config.ProxyNode{}, errors.New("missing method or password")
	}
	node := config.ProxyNode{Type: "shadowsocks", Server: u.Hostname(), Method: method, Password: password}
	if node.Server == "" {
		return config.ProxyNode{}, errors.New("missing server")
	}
	if node.Port, err = urlPort(u, 8388); err != nil {
		return config.ProxyNode{}, err
	}
	if plugin := u.Query().Get("plugin"); plugin != "" {
		name, opts, _ := strings.Cut(plugin, ";")
		extra := map[string]any{"plugin": strings.ToLower(name)}
		if opts != "" {
			extra["plugin_opts"] = opts
		}
		node.Extra = extra
	}
	return node, nil
}

// parseCredentialLink 解析带可选 user:pass 的 socks5:// / http(s):// 链接。
func parseCredentialLink(nodeType, raw string, defPort int) (config.ProxyNode, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return config.ProxyNode{}, errors.New("malformed link")
	}
	node := config.ProxyNode{Type: nodeType, Server: u.Hostname()}
	if node.Server == "" {
		return config.ProxyNode{}, errors.New("missing server")
	}
	if node.Port, err = urlPort(u, defPort); err != nil {
		return config.ProxyNode{}, err
	}
	if user := u.User.Username(); user != "" {
		node.Username = user
	}
	if pass, ok := u.User.Password(); ok {
		node.Password = pass
	}
	if u.Scheme == "https" {
		node.TLS = true
		node.SNI = u.Query().Get("sni")
		node.Extra = map[string]any{"tls": buildTLSObject(node.SNI, "", splitList(u.Query().Get("alpn")), false, false, "", "")}
	}
	return node, nil
}

// ParseLinksText 解析多行分享链接文本。
func ParseLinksText(text string) (*ParsedSubscription, error) {
	res := &ParsedSubscription{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") {
			continue
		}
		// 订阅列表里的裸官网 / 公告链接（无端口、无凭据、无节点名）不是代理节点，直接跳过。
		if looksLikeAnnouncementLink(line) {
			res.Skipped = append(res.Skipped, describeUnparsed(line))
			continue
		}
		node, err := ParseShareLink(line)
		if err != nil {
			res.Skipped = append(res.Skipped, describeUnparsed(line))
			continue
		}
		if IsInfoEntry(node.Name) {
			res.InfoEntries++
			continue
		}
		res.Nodes = append(res.Nodes, node)
	}
	if len(res.Nodes) == 0 {
		return res, fmt.Errorf("no recognizable proxy links found (%d skipped, %d info entries)", len(res.Skipped), res.InfoEntries)
	}
	return res, nil
}

// IsInfoEntry 判断节点名是否为机场塞入的套餐信息伪节点。
func IsInfoEntry(name string) bool {
	return infoEntryRe.MatchString(name)
}

// looksLikeAnnouncementLink 判断 http(s) 链接是否只是公告 / 官网地址（无显式端口、无 userinfo、无 #节点名）。
func looksLikeAnnouncementLink(raw string) bool {
	m := shareLinkScheme.FindString(raw)
	if m == "" {
		return false
	}
	scheme := strings.ToLower(strings.TrimSuffix(m, "://"))
	if scheme != "http" && scheme != "https" {
		return false
	}
	rest := raw[len(m):]
	if strings.Contains(rest, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	return u.User == nil && u.Port() == ""
}

// ---------------------------------------------------------------------------
// 订阅正文：Base64 列表 / Clash YAML / sing-box JSON
// ---------------------------------------------------------------------------

// ParseSubscription 自动识别订阅正文格式并解析为节点列表。
func ParseSubscription(body []byte) (*ParsedSubscription, error) {
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if text == "" {
		return nil, errors.New("subscription body is empty")
	}
	if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
		nodes, skipped, err := ParseSingBoxOutbounds([]byte(text))
		if err != nil {
			return &ParsedSubscription{Skipped: skipped}, err
		}
		return collectProxyList(nodes, skipped)
	}
	if nodes, skipped, err := ParseClashProxies([]byte(text)); err == nil {
		return collectProxyList(nodes, skipped)
	} else if !errors.Is(err, errNotClash) {
		// 确认是 Clash 文档但没有可用节点：保留 skipped 明细，不再按链接文本回退。
		return &ParsedSubscription{Skipped: skipped}, err
	}
	if decoded, err := decodeBase64Loose(strings.Join(strings.Fields(text), "")); err == nil {
		if plain := string(decoded); strings.Contains(plain, "://") {
			return ParseLinksText(plain)
		}
	}
	if lower := strings.ToLower(text); strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype") {
		return nil, errors.New("subscription returned an HTML page instead of proxy nodes")
	}
	return ParseLinksText(text)
}

// ParseClashProxies 解析 Clash / mihomo 配置中的 proxies 列表。
func ParseClashProxies(data []byte) ([]config.ProxyNode, []string, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, errNotClash
	}
	raw, ok := doc["proxies"]
	if !ok {
		return nil, nil, errNotClash
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, nil, errNotClash
	}
	return convertProxyList(list, clashProxyToNode)
}

// ParseSingBoxOutbounds 解析 sing-box 配置中的 outbounds 为节点（selector/urltest/direct 等忽略）。
func ParseSingBoxOutbounds(data []byte) ([]config.ProxyNode, []string, error) {
	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("invalid sing-box JSON: %w", err)
	}
	if len(doc.Outbounds) == 0 {
		return nil, nil, errors.New("sing-box JSON has no outbounds")
	}
	list := make([]any, 0, len(doc.Outbounds))
	for _, ob := range doc.Outbounds {
		list = append(list, ob)
	}
	return convertProxyList(list, singboxOutboundToNode)
}

type proxyConverter func(map[string]any) (config.ProxyNode, error)

func convertProxyList(list []any, convert proxyConverter) ([]config.ProxyNode, []string, error) {
	var nodes []config.ProxyNode
	var skipped []string
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			skipped = append(skipped, "invalid entry")
			continue
		}
		node, err := convert(m)
		if err != nil {
			if errors.Is(err, errIgnoreEntry) {
				continue
			}
			skipped = append(skipped, describeSkippedEntry(m))
			continue
		}
		if node.Role == "" {
			node.Role = "exit"
		}
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil, skipped, fmt.Errorf("no importable proxies found (%d skipped)", len(skipped))
	}
	return nodes, skipped, nil
}

func collectProxyList(nodes []config.ProxyNode, skipped []string) (*ParsedSubscription, error) {
	res := &ParsedSubscription{Skipped: skipped}
	for _, n := range nodes {
		if IsInfoEntry(n.Name) {
			res.InfoEntries++
			continue
		}
		res.Nodes = append(res.Nodes, n)
	}
	if len(res.Nodes) == 0 {
		return res, fmt.Errorf("no importable proxies found (%d skipped, %d info entries)", len(res.Skipped), res.InfoEntries)
	}
	return res, nil
}

func clashProxyToNode(m map[string]any) (config.ProxyNode, error) {
	typ := strings.ToLower(yamlStr(m["type"]))
	switch typ {
	case "hy2":
		typ = "hysteria2"
	case "ss":
		typ = "shadowsocks"
	case "socks":
		typ = "socks5"
	case "shadowsocks", "vmess", "vless", "trojan", "hysteria2", "socks5", "http":
	default:
		return config.ProxyNode{}, fmt.Errorf("unsupported proxy type %q", typ)
	}
	server := yamlStr(m["server"])
	port := yamlInt(m["port"])
	if server == "" || port <= 0 {
		return config.ProxyNode{}, errors.New("missing server or port")
	}
	node := config.ProxyNode{
		Type:   typ,
		Server: server,
		Port:   port,
		Name:   CleanNodeName(yamlStr(m["name"]), typ, server, port),
	}
	extra := map[string]any{}
	skipVerify := truthy(m["skip-cert-verify"])
	alpn := yamlList(m["alpn"])

	switch typ {
	case "shadowsocks":
		node.Method = yamlStr(m["cipher"])
		node.Password = yamlStr(m["password"])
		if node.Method == "" || node.Password == "" {
			return config.ProxyNode{}, errors.New("missing cipher or password")
		}
		if plugin := yamlStr(m["plugin"]); plugin != "" {
			extra["plugin"] = plugin
			if opts := clashPluginOpts(plugin, m["plugin-opts"]); opts != "" {
				extra["plugin_opts"] = opts
			}
		}
	case "vmess":
		node.UUID = yamlStr(m["uuid"])
		if node.UUID == "" {
			return config.ProxyNode{}, errors.New("missing uuid")
		}
		if aid := yamlInt(m["alterId"]); aid > 0 {
			extra["alter_id"] = aid
		}
		if cipher := yamlStr(m["cipher"]); cipher != "" && cipher != "auto" {
			extra["security"] = cipher
		}
		if truthy(m["tls"]) {
			node.TLS = true
			node.SNI = yamlStr(m["servername"])
			extra["tls"] = buildTLSObject(node.SNI, yamlStr(m["client-fingerprint"]), alpn, skipVerify, false, "", "")
		}
	case "vless":
		node.UUID = yamlStr(m["uuid"])
		if node.UUID == "" {
			return config.ProxyNode{}, errors.New("missing uuid")
		}
		if flow := yamlStr(m["flow"]); flow != "" {
			extra["flow"] = flow
		}
		if truthy(m["tls"]) {
			node.TLS = true
			node.SNI = yamlStr(m["servername"])
			pbk, sid, reality := "", "", false
			if ro, ok := m["reality-opts"].(map[string]any); ok {
				reality = true
				pbk = yamlStr(ro["public-key"])
				sid = yamlStr(ro["short-id"])
			}
			extra["tls"] = buildTLSObject(node.SNI, yamlStr(m["client-fingerprint"]), alpn, skipVerify, reality, pbk, sid)
		}
	case "trojan":
		node.Password = yamlStr(m["password"])
		if node.Password == "" {
			return config.ProxyNode{}, errors.New("missing password")
		}
		node.TLS = true
		node.SNI = firstNonEmpty(yamlStr(m["sni"]), yamlStr(m["servername"]))
		extra["tls"] = buildTLSObject(node.SNI, yamlStr(m["client-fingerprint"]), alpn, skipVerify, false, "", "")
	case "hysteria2":
		node.Password = yamlStr(m["password"])
		node.TLS = true
		node.SNI = firstNonEmpty(yamlStr(m["sni"]), yamlStr(m["servername"]))
		extra["tls"] = buildTLSObject(node.SNI, "", alpn, skipVerify, false, "", "")
		if obfs := yamlStr(m["obfs"]); obfs != "" {
			ob := map[string]any{"type": obfs}
			if pw := yamlStr(m["obfs-password"]); pw != "" {
				ob["password"] = pw
			}
			extra["obfs"] = ob
		}
	case "socks5", "http":
		node.Username = yamlStr(m["username"])
		node.Password = yamlStr(m["password"])
		if typ == "http" && truthy(m["tls"]) {
			node.TLS = true
			node.SNI = yamlStr(m["sni"])
			extra["tls"] = buildTLSObject(node.SNI, "", alpn, skipVerify, false, "", "")
		}
	}
	if typ != "shadowsocks" {
		if tr := clashTransport(m); tr != nil {
			extra["transport"] = tr
		}
	}
	if len(extra) > 0 {
		node.Extra = extra
	}
	return node, nil
}

func singboxOutboundToNode(m map[string]any) (config.ProxyNode, error) {
	typ := strings.ToLower(yamlStr(m["type"]))
	switch typ {
	case "socks":
		typ = "socks5"
	case "shadowsocks", "vmess", "vless", "trojan", "hysteria2", "http":
	case "direct", "block", "dns", "selector", "urltest", "tun", "mixed", "resolver", "logic":
		return config.ProxyNode{}, errIgnoreEntry
	default:
		return config.ProxyNode{}, fmt.Errorf("unsupported outbound type %q", typ)
	}
	server := yamlStr(m["server"])
	port := yamlInt(m["server_port"])
	if server == "" || port <= 0 {
		return config.ProxyNode{}, errors.New("missing server or port")
	}
	node := config.ProxyNode{
		Type:     typ,
		Server:   server,
		Port:     port,
		Name:     CleanNodeName(yamlStr(m["tag"]), typ, server, port),
		UUID:     yamlStr(m["uuid"]),
		Password: yamlStr(m["password"]),
		Method:   yamlStr(m["method"]),
		Username: yamlStr(m["username"]),
	}
	if (typ == "vless" || typ == "vmess") && node.UUID == "" {
		return config.ProxyNode{}, errors.New("missing uuid")
	}
	if (typ == "trojan" || typ == "hysteria2" || typ == "shadowsocks") && node.Password == "" {
		return config.ProxyNode{}, errors.New("missing password")
	}
	if tls, ok := m["tls"].(map[string]any); ok && truthy(tls["enabled"]) {
		node.TLS = true
		node.SNI = yamlStr(tls["server_name"])
	}
	if typ == "trojan" || typ == "hysteria2" {
		node.TLS = true
	}
	for k, v := range m {
		switch k {
		case "type", "tag", "server", "server_port", "uuid", "password", "method", "username", "detour":
			continue
		}
		if node.Extra == nil {
			node.Extra = map[string]any{}
		}
		node.Extra[k] = v
	}
	return node, nil
}

func clashTransport(m map[string]any) map[string]any {
	switch strings.ToLower(yamlStr(m["network"])) {
	case "ws":
		host, path := "", ""
		if opts, ok := m["ws-opts"].(map[string]any); ok {
			path = yamlStr(opts["path"])
			if headers, ok := opts["headers"].(map[string]any); ok {
				host = firstNonEmpty(yamlStr(headers["Host"]), yamlStr(headers["host"]))
			}
		}
		return transportFromParams("ws", host, path, "")
	case "grpc":
		svc := ""
		if opts, ok := m["grpc-opts"].(map[string]any); ok {
			svc = yamlStr(opts["grpc-service-name"])
		}
		return transportFromParams("grpc", "", "", svc)
	case "h2", "http":
		optsKey := "h2-opts"
		if strings.ToLower(yamlStr(m["network"])) == "http" {
			optsKey = "http-opts"
		}
		path, host := "", ""
		if opts, ok := m[optsKey].(map[string]any); ok {
			path = yamlFirst(opts["path"])
			if optsKey == "http-opts" {
				if headers, ok := opts["headers"].(map[string]any); ok {
					for k, v := range headers {
						if strings.EqualFold(k, "host") {
							host = yamlFirst(v)
							break
						}
					}
				}
			} else {
				host = yamlFirst(opts["host"])
			}
		}
		return transportFromParams("http", host, path, "")
	}
	return nil
}

// clashPluginOpts 把 Clash plugin-opts 翻译成 sing-box 的 plugin_opts 语法。
// obfs-local 使用 obfs/obfs-host 键名；v2ray-plugin 的布尔项（tls/mux）在 sing-box 中必须是字符串 / 整数。
func clashPluginOpts(plugin string, v any) string {
	opts, ok := v.(map[string]any)
	if !ok || len(opts) == 0 {
		return ""
	}
	var parts []string
	switch strings.ToLower(plugin) {
	case "obfs-local", "simple-obfs", "obfs":
		if mode := yamlStr(opts["mode"]); mode != "" {
			parts = append(parts, "obfs="+mode)
		}
		if host := yamlStr(opts["host"]); host != "" {
			parts = append(parts, "obfs-host="+host)
		}
	case "v2ray-plugin":
		if mode := yamlStr(opts["mode"]); mode != "" {
			parts = append(parts, "mode="+mode)
		}
		if host := yamlStr(opts["host"]); host != "" {
			parts = append(parts, "host="+host)
		}
		if path := yamlStr(opts["path"]); path != "" {
			parts = append(parts, "path="+path)
		}
		if truthy(opts["tls"]) {
			parts = append(parts, "tls=true")
		}
		if truthy(opts["mux"]) {
			parts = append(parts, "mux=1")
		}
	default:
		for _, k := range []string{"mode", "host", "path"} {
			if val, exists := opts[k]; exists {
				parts = append(parts, k+"="+yamlStr(val))
			}
		}
	}
	return strings.Join(parts, ";")
}

// transportFromParams 把 v2rayN / Clash 风格传输参数转换为 sing-box transport 对象；不支持或 tcp 返回 nil。
func transportFromParams(network, host, path, serviceName string) map[string]any {
	switch strings.ToLower(network) {
	case "ws":
		tr := map[string]any{"type": "ws"}
		if path != "" {
			tr["path"] = path
		}
		if host != "" {
			tr["headers"] = map[string]any{"Host": host}
		}
		return tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if serviceName == "" {
			serviceName = path
		}
		if serviceName != "" {
			tr["service_name"] = serviceName
		}
		return tr
	case "http", "h2":
		tr := map[string]any{"type": "http"}
		if path != "" {
			tr["path"] = path
		}
		if host != "" {
			tr["host"] = []string{host}
		}
		return tr
	case "quic":
		return map[string]any{"type": "quic"}
	}
	return nil
}

// buildTLSObject 组装 sing-box tls 对象（utls / alpn / insecure / reality 按需填充）。
func buildTLSObject(sni, fingerprint string, alpn []string, insecure, reality bool, publicKey, shortID string) map[string]any {
	tlsObj := map[string]any{"enabled": true}
	if sni != "" {
		tlsObj["server_name"] = sni
	}
	if insecure {
		tlsObj["insecure"] = true
	}
	if len(alpn) > 0 {
		tlsObj["alpn"] = alpn
	}
	if fingerprint != "" {
		tlsObj["utls"] = map[string]any{"enabled": true, "fingerprint": fingerprint}
	}
	if reality {
		re := map[string]any{"enabled": true}
		if publicKey != "" {
			re["public_key"] = publicKey
		}
		if shortID != "" {
			re["short_id"] = shortID
		}
		tlsObj["reality"] = re
	}
	return tlsObj
}

// ---------------------------------------------------------------------------
// 拉取订阅
// ---------------------------------------------------------------------------

// FetchSubscription 下载订阅正文（限制超时与体积）；错误信息会抹掉 URL，避免访问令牌进入日志。
func FetchSubscription(rawURL string, timeout time.Duration, userAgent string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("subscription url must be an http(s) URL")
	}
	if userAgent == "" {
		userAgent = SubscriptionUserAgent
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid subscription url")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("subscription request failed: %s", urlInMessage.ReplaceAllString(err.Error(), "<url>"))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("subscription server returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, subscriptionMaxBodyBytes+1))
	if err != nil {
		return nil, errors.New("failed to read subscription body")
	}
	if len(body) > subscriptionMaxBodyBytes {
		return nil, errors.New("subscription body exceeds size limit")
	}
	return body, nil
}

// ---------------------------------------------------------------------------
// 节点名与地区推断
// ---------------------------------------------------------------------------

// CleanNodeName 规整节点名：折叠空白、剔除会破坏 URL 路径的字符，空则回退为 type-server-port。
func CleanNodeName(name, fallbackType, server string, port int) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '?' || r == '#' || r == '%' || unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		name = fmt.Sprintf("%s-%s-%d", fallbackType, server, port)
	}
	if utf8.RuneCountInString(name) > maxNodeNameRunes {
		name = string([]rune(name)[:maxNodeNameRunes])
	}
	return name
}

// GuessRegionFromName 根据节点名推断 ISO-2 地区码：优先识别国旗 emoji，其次匹配地区 / 城市关键词。
func GuessRegionFromName(name string) string {
	if code := flagEmojiRegion(name); code != "" {
		return code
	}
	lower := strings.ToLower(name)
	padded := " " + strings.Join(strings.Fields(lower), " ") + " "
	tokensLower := map[string]bool{}
	tokensExact := map[string]bool{}
	for _, t := range asciiWord.FindAllString(name, -1) {
		tokensExact[t] = true
	}
	for _, t := range asciiToken.FindAllString(lower, -1) {
		tokensLower[t] = true
	}
	for _, kw := range regionKeywords {
		key := strings.ToLower(kw.keyword)
		if strings.Contains(key, " ") {
			if strings.Contains(padded, " "+key+" ") {
				return kw.code
			}
			continue
		}
		// 有歧义的两字母代码按原样大写匹配，避免 "My" / "No" 误判；sg、hk 等无歧义代码仍兼容小写节点名。
		if isASCII(key) && len(key) == 2 {
			upper := strings.ToUpper(key)
			if ambiguousRegionCodes[upper] {
				if tokensExact[upper] {
					return kw.code
				}
				continue
			}
			if tokensLower[key] {
				return kw.code
			}
			continue
		}
		if tokensLower[key] {
			return kw.code
		}
	}
	// 中文关键词无单词边界，最后做子串匹配。
	for _, kw := range regionKeywords {
		if !isASCII(kw.keyword) && strings.Contains(lower, kw.keyword) {
			return kw.code
		}
	}
	return ""
}

// flagEmojiRegion 解析国旗 emoji（两个 Regional Indicator 字符）对应的 ISO-2 地区码。
func flagEmojiRegion(name string) string {
	const riBase = 0x1F1E6
	var code []rune
	for _, r := range name {
		if r >= riBase && r <= riBase+25 {
			code = append(code, r-riBase+'A')
			if len(code) == 2 {
				return string(code)
			}
			continue
		}
		code = code[:0]
	}
	return ""
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// regionKeywords 地区 / 城市关键词字典；全名在前、两字母代码在后以降低误判。
var regionKeywords = []struct {
	code, keyword string
}{
	{"HK", "香港"}, {"HK", "hong kong"}, {"HK", "hongkong"}, {"HK", "hk"},
	{"TW", "台湾"}, {"TW", "taiwan"}, {"TW", "taipei"}, {"TW", "tw"},
	{"JP", "日本"}, {"JP", "japan"}, {"JP", "tokyo"}, {"JP", "osaka"}, {"JP", "东京"}, {"JP", "大阪"}, {"JP", "jp"},
	{"KR", "韩国"}, {"KR", "korea"}, {"KR", "seoul"}, {"KR", "首尔"}, {"KR", "kr"},
	{"SG", "新加坡"}, {"SG", "singapore"}, {"SG", "狮城"}, {"SG", "sg"},
	{"US", "美国"}, {"US", "united states"}, {"US", "usa"}, {"US", "america"},
	{"US", "los angeles"}, {"US", "san jose"}, {"US", "seattle"}, {"US", "chicago"}, {"US", "dallas"},
	{"US", "washington"}, {"US", "new york"}, {"US", "phoenix"}, {"US", "atlanta"},
	{"US", "洛杉矶"}, {"US", "圣何塞"}, {"US", "硅谷"}, {"US", "西雅图"}, {"US", "芝加哥"}, {"US", "纽约"}, {"US", "凤凰城"}, {"US", "us"},
	{"GB", "英国"}, {"GB", "united kingdom"}, {"GB", "london"}, {"GB", "伦敦"}, {"GB", "uk"}, {"GB", "gb"},
	{"DE", "德国"}, {"DE", "germany"}, {"DE", "frankfurt"}, {"DE", "法兰克福"}, {"DE", "de"},
	{"FR", "法国"}, {"FR", "france"}, {"FR", "paris"}, {"FR", "巴黎"}, {"FR", "fr"},
	{"CA", "加拿大"}, {"CA", "canada"}, {"CA", "toronto"}, {"CA", "vancouver"}, {"CA", "ca"},
	{"AU", "澳大利亚"}, {"AU", "澳洲"}, {"AU", "australia"}, {"AU", "sydney"}, {"AU", "melbourne"}, {"AU", "au"},
	{"NZ", "新西兰"}, {"NZ", "new zealand"}, {"NZ", "auckland"}, {"NZ", "nz"},
	{"NL", "荷兰"}, {"NL", "netherlands"}, {"NL", "amsterdam"}, {"NL", "nl"},
	{"CH", "瑞士"}, {"CH", "switzerland"}, {"CH", "zurich"}, {"CH", "ch"},
	{"SE", "瑞典"}, {"SE", "sweden"}, {"SE", "stockholm"}, {"SE", "se"},
	{"IT", "意大利"}, {"IT", "italy"}, {"IT", "milan"}, {"IT", "rome"}, {"IT", "it"},
	{"ES", "西班牙"}, {"ES", "spain"}, {"ES", "madrid"}, {"ES", "es"},
	{"PT", "葡萄牙"}, {"PT", "portugal"}, {"PT", "lisbon"}, {"PT", "pt"},
	{"FI", "芬兰"}, {"FI", "finland"}, {"FI", "helsinki"}, {"FI", "fi"},
	{"PL", "波兰"}, {"PL", "poland"}, {"PL", "warsaw"}, {"PL", "pl"},
	{"AT", "奥地利"}, {"AT", "austria"}, {"AT", "vienna"}, {"AT", "at"},
	{"IE", "爱尔兰"}, {"IE", "ireland"}, {"IE", "dublin"}, {"IE", "ie"},
	{"NO", "挪威"}, {"NO", "norway"}, {"NO", "oslo"}, {"NO", "no"},
	{"DK", "丹麦"}, {"DK", "denmark"}, {"DK", "copenhagen"}, {"DK", "dk"},
	{"CZ", "捷克"}, {"CZ", "czech"}, {"CZ", "prague"},
	{"TR", "土耳其"}, {"TR", "turkey"}, {"TR", "turkiye"}, {"TR", "istanbul"}, {"TR", "tr"},
	{"RU", "俄罗斯"}, {"RU", "russia"}, {"RU", "moscow"}, {"RU", "ru"},
	{"UA", "乌克兰"}, {"UA", "ukraine"}, {"UA", "kyiv"},
	{"IN", "印度"}, {"IN", "india"}, {"IN", "mumbai"}, {"IN", "delhi"}, {"IN", "bangalore"},
	{"TH", "泰国"}, {"TH", "thailand"}, {"TH", "bangkok"}, {"TH", "曼谷"}, {"TH", "th"},
	{"VN", "越南"}, {"VN", "vietnam"}, {"VN", "hanoi"}, {"VN", "ho chi minh"}, {"VN", "vn"},
	{"MY", "马来西亚"}, {"MY", "malaysia"}, {"MY", "kuala lumpur"}, {"MY", "my"},
	{"ID", "indonesia"}, {"ID", "jakarta"}, {"ID", "雅加达"}, {"ID", "id"},
	{"PH", "philippines"}, {"PH", "manila"}, {"PH", "ph"},
	{"KH", "柬埔寨"}, {"KH", "cambodia"}, {"KH", "phnom penh"},
	{"MM", "缅甸"}, {"MM", "myanmar"},
	{"LA", "老挝"}, {"LA", "laos"},
	{"BD", "孟加拉"}, {"BD", "bangladesh"},
	{"PK", "巴基斯坦"}, {"PK", "pakistan"},
	{"AE", "阿联酋"}, {"AE", "united arab emirates"}, {"AE", "dubai"}, {"AE", "迪拜"}, {"AE", "uae"},
	{"SA", "沙特"}, {"SA", "saudi"}, {"SA", "saudi arabia"},
	{"EG", "埃及"}, {"EG", "egypt"},
	{"ZA", "南非"}, {"ZA", "south africa"}, {"ZA", "johannesburg"},
	{"MX", "墨西哥"}, {"MX", "mexico"}, {"MX", "mx"},
	{"BR", "巴西"}, {"BR", "brazil"}, {"BR", "sao paulo"}, {"BR", "br"},
	{"AR", "阿根廷"}, {"AR", "argentina"}, {"AR", "buenos aires"}, {"AR", "ar"},
	{"CL", "智利"}, {"CL", "chile"}, {"CL", "santiago"},
	{"PE", "秘鲁"}, {"PE", "peru"},
	{"CO", "哥伦比亚"}, {"CO", "colombia"},
	{"UY", "乌拉圭"}, {"UY", "uruguay"},
}

// ---------------------------------------------------------------------------
// 合并进全局配置
// ---------------------------------------------------------------------------

// ImportOptions 控制批量导入行为。
type ImportOptions struct {
	Role     string // 可选：强制角色 relay | exit | any；空则保留（新节点默认 exit）
	Tag      string // 可选：节点名前缀 "<tag>-"
	Region   string // 可选：强制地区标签；空则按节点名推断
	Note     string // 可选：备注（仅在节点无备注时写入）
	Prune    bool   // 删除同前缀、不在本次批次且未被引用的旧节点（订阅刷新），需要 Tag
	Profiles bool   // 为每个新节点创建同名 direct 线路
}

// ImportSummary 汇总导入结果。
type ImportSummary struct {
	Added           []string           `json:"added"`
	Updated         []string           `json:"updated"`
	Pruned          []string           `json:"pruned"`
	PruneKept       []string           `json:"prune_kept,omitempty"`
	ProfilesCreated []string           `json:"profiles_created,omitempty"`
	Skipped         []string           `json:"skipped,omitempty"`
	InfoEntries     int                `json:"info_entries"`
	Nodes           []config.ProxyNode `json:"nodes"`
}

// ValidateImportTag 校验订阅标签（作为节点名前缀使用）。
func ValidateImportTag(tag string) error {
	if !importTagRe.MatchString(tag) {
		return fmt.Errorf("invalid tag %q: use 1..%d chars of letters, digits, '-' or '_'", tag, maxImportTagLen)
	}
	return nil
}

// ApplyImportedNodes 把解析出的节点合并进全局配置：同名覆盖、批内去重、可选前缀与刷新清理。
// vms 用于阻止清理仍被 VM 直接引用的节点；调用方负责持久化。
func ApplyImportedNodes(gcfg *config.GlobalConfig, vms []*config.VMConfig, parsed *ParsedSubscription, opts ImportOptions) (*ImportSummary, error) {
	if parsed == nil || len(parsed.Nodes) == 0 {
		return nil, errors.New("no nodes to import")
	}
	if opts.Tag != "" {
		if err := ValidateImportTag(opts.Tag); err != nil {
			return nil, err
		}
	}
	switch opts.Role {
	case "", "relay", "exit", "any":
	default:
		return nil, fmt.Errorf("invalid role %q (expected exit, relay or any)", opts.Role)
	}
	opts.Region = strings.ToUpper(strings.TrimSpace(opts.Region))
	if !config.IsSafeRegionTag(opts.Region) {
		return nil, fmt.Errorf("invalid region tag %q", opts.Region)
	}
	prefix := ""
	if opts.Tag != "" {
		prefix = opts.Tag + "-"
	}
	now := config.NowRFC3339()

	// 第一轮：确定最终名称（前缀 + 批内去重）。
	seen := map[string]bool{}
	nodes := make([]config.ProxyNode, 0, len(parsed.Nodes))
	for _, n := range parsed.Nodes {
		n.Name = CleanNodeName(prefix+n.Name, n.Type, n.Server, n.Port)
		base := n.Name
		for k := 2; seen[n.Name]; k++ {
			n.Name = fmt.Sprintf("%s (%d)", base, k)
		}
		seen[n.Name] = true
		nodes = append(nodes, n)
	}
	summary := &ImportSummary{Skipped: parsed.Skipped, InfoEntries: parsed.InfoEntries}

	// 刷新清理：仅删除同前缀、不在新批次、且未被任何线路 / VM 引用的旧节点。
	if opts.Prune {
		if prefix == "" {
			return nil, errors.New("prune requires a tag")
		}
		for name := range gcfg.ProxyNodes {
			if !strings.HasPrefix(name, prefix) || seen[name] {
				continue
			}
			if nodeReferencedBy(gcfg, vms, name) != "" {
				summary.PruneKept = append(summary.PruneKept, name)
				continue
			}
			delete(gcfg.ProxyNodes, name)
			summary.Pruned = append(summary.Pruned, name)
		}
	}

	for _, n := range nodes {
		existing, existed := gcfg.ProxyNodes[n.Name]
		if existed {
			n.CreatedAt = existing.CreatedAt
			if n.Note == "" {
				n.Note = existing.Note
			}
			// 刷新订阅时保留用户手动改过的角色与地区标签（解析器给出的 exit 只是新节点的默认值）。
			if opts.Role == "" {
				n.Role = existing.Role
			}
			if opts.Region == "" && existing.Region != "" {
				n.Region = existing.Region
			}
			summary.Updated = append(summary.Updated, n.Name)
		} else {
			n.CreatedAt = now
			n.Note = opts.Note
			summary.Added = append(summary.Added, n.Name)
		}
		if n.Role == "" {
			n.Role = "exit"
		}
		if opts.Role != "" {
			n.Role = opts.Role
		}
		if opts.Region != "" {
			n.Region = opts.Region
		} else if n.Region == "" {
			n.Region = GuessRegionFromName(n.Name)
		}
		gcfg.ProxyNodes[n.Name] = n
		summary.Nodes = append(summary.Nodes, n)

		if opts.Profiles {
			if _, exists := gcfg.ProxyProfiles[n.Name]; !exists && config.ValidateProxyProfileName(n.Name) == nil {
				gcfg.ProxyProfiles[n.Name] = config.ProxyProfile{
					Name:      n.Name,
					Mode:      "direct",
					ExitNode:  n.Name,
					Region:    n.Region,
					Note:      "订阅导入自动创建",
					CreatedAt: now,
				}
				summary.ProfilesCreated = append(summary.ProfilesCreated, n.Name)
			}
		}
	}
	sort.Strings(summary.Added)
	sort.Strings(summary.Updated)
	sort.Strings(summary.Pruned)
	sort.Strings(summary.PruneKept)
	return summary, nil
}

// nodeReferencedBy 返回引用该节点的线路或 VM 名称（无引用返回空串）。
func nodeReferencedBy(gcfg *config.GlobalConfig, vms []*config.VMConfig, name string) string {
	for _, prof := range gcfg.ProxyProfiles {
		if prof.ExitNode == name || prof.RelayNode == name {
			return "profile " + prof.Name
		}
	}
	for _, vm := range vms {
		if vm == nil || vm.Proxy.ProfileName != "" {
			continue
		}
		if vm.Proxy.ExitNode == name || vm.Proxy.RelayNode == name {
			return "vm " + vm.Name
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// 小工具
// ---------------------------------------------------------------------------

func decodeFragment(f string) string {
	if decoded, err := url.PathUnescape(f); err == nil {
		return decoded
	}
	return f
}

// fullUserinfo 返回解码后的完整 userinfo（username 或 username:password），避免 trojan / ss 密码含 ':' 时被截断。
func fullUserinfo(u *url.URL) string {
	user := u.User.Username()
	if pass, ok := u.User.Password(); ok {
		return user + ":" + pass
	}
	return user
}

func urlPort(u *url.URL, def int) (int, error) {
	p := u.Port()
	if p == "" {
		return def, nil
	}
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 || n > 65535 {
		return 0, fmt.Errorf("invalid port %q", p)
	}
	return n, nil
}

func decodeBase64Loose(s string) ([]byte, error) {
	s = strings.Join(strings.Fields(s), "")
	if s == "" {
		return nil, errors.New("empty base64")
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if out, err := enc.DecodeString(s); err == nil {
			return out, nil
		}
	}
	return nil, errors.New("invalid base64")
}

func splitOnce(s, sep string) (string, string, bool) {
	if idx := strings.Index(s, sep); idx >= 0 {
		return s[:idx], s[idx+1:], true
	}
	return "", "", false
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func jsonInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	case json.Number:
		n, _ := t.Int64()
		return int(n)
	}
	return 0
}

func yamlInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case uint64:
		return int(t)
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	}
	return 0
}

func yamlStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

// yamlList 把 YAML 列表（如 alpn: [h2, http/1.1]）、逗号分隔字符串或标量统一转换为字符串切片。
func yamlList(v any) []string {
	switch t := v.(type) {
	case []any:
		var out []string
		for _, item := range t {
			if s := yamlStr(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	case string:
		return splitList(t)
	}
	return nil
}

// yamlFirst 取列表首元素或标量本身（Clash 的 path / host 既可能是字符串也可能是单元素列表）。
func yamlFirst(v any) string {
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			if s := yamlStr(item); s != "" {
				return s
			}
		}
	case []string:
		for _, item := range t {
			if item != "" {
				return item
			}
		}
	default:
		return yamlStr(v)
	}
	return ""
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s == "true" || s == "1" || s == "yes"
	case int:
		return t != 0
	}
	return false
}

func tlsInsecure(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "1" || s == "true" || s == "yes"
}

func describeUnparsed(line string) string {
	if m := shareLinkScheme.FindString(line); m != "" {
		return strings.ToLower(strings.TrimSuffix(m, "://"))
	}
	if scheme, _, ok := strings.Cut(line, "://"); ok && !strings.ContainsAny(scheme, " \t") {
		return strings.ToLower(scheme)
	}
	return "unrecognized"
}

func describeSkippedEntry(m map[string]any) string {
	if t := strings.ToLower(yamlStr(m["type"])); t != "" {
		return "unsupported " + t
	}
	return "invalid entry"
}
