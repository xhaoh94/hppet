package core

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// 代理脚本导出：把配置转换成 Mihomo/Clash 的 EasyTier 出站扩展脚本。

type ipNetwork struct {
	host    string
	network string
	base    string
}

func parseAddress(value string, requirePrefix bool) (ipNetwork, error) {
	trimmed := strings.TrimSpace(value)
	segments := strings.Split(trimmed, "/")
	ip := ""
	if len(segments) > 0 {
		ip = segments[0]
	}
	prefix := ""
	if len(segments) > 1 {
		prefix = segments[1]
	} else if !requirePrefix {
		prefix = "24"
	}
	parts := strings.Split(ip, ".")
	if len(segments) > 2 || len(parts) != 4 || !validPrefix(prefix) || !allValidOctets(parts) {
		return ipNetwork{}, fmt.Errorf("请输入有效的 IPv4 网段（如 10.126.126.0/24），不支持默认路由或 IPv6")
	}
	bits, _ := strconv.Atoi(prefix)
	var raw uint32
	for _, part := range parts {
		n, _ := strconv.Atoi(part)
		raw = raw<<8 | uint32(n)
	}
	var mask uint32
	if bits == 32 {
		mask = 0xffffffff
	} else {
		mask = ^uint32(0) << (32 - bits)
	}
	baseRaw := raw & mask
	base := fmt.Sprintf("%d.%d.%d.%d", (baseRaw>>24)&255, (baseRaw>>16)&255, (baseRaw>>8)&255, baseRaw&255)
	return ipNetwork{
		host:    fmt.Sprintf("%s/%s", ip, prefix),
		network: fmt.Sprintf("%s/%s", base, prefix),
		base:    base,
	}, nil
}

func allValidOctets(parts []string) bool {
	for _, part := range parts {
		if !validOctet(part) {
			return false
		}
	}
	return true
}

func validOctet(part string) bool {
	if part == "" || len(part) > 3 {
		return false
	}
	if part != "0" && strings.HasPrefix(part, "0") {
		return false
	}
	for _, r := range part {
		if r < '0' || r > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(part)
	return err == nil && n <= 255
}

func validPrefix(prefix string) bool {
	if prefix == "" || len(prefix) > 2 || strings.HasPrefix(prefix, "0") {
		return false
	}
	for _, r := range prefix {
		if r < '0' || r > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(prefix)
	return err == nil && n >= 1 && n <= 32
}

// SuggestedNetwork 根据当前配置或实际 CIDR 推荐虚拟网段。
func SuggestedNetwork(profile Profile, activeCIDR string) string {
	value := ""
	if profile.UseDHCP {
		value = activeCIDR
	} else {
		value = profile.IPv4
	}
	if value == "" {
		return ""
	}
	addr, err := parseAddress(value, false)
	if err != nil {
		return ""
	}
	return addr.network
}

// SuggestedSubnets 从手动路由里挑出可代理的远端子网。
func SuggestedSubnets(profile Profile) string {
	lines := make([]string, 0, len(profile.ManualRoutes))
	for _, route := range profile.ManualRoutes {
		route = strings.TrimSpace(route)
		if route == "" || strings.Contains(route, ":") || strings.HasSuffix(route, "/0") {
			continue
		}
		lines = append(lines, route)
	}
	return strings.Join(lines, "\n")
}

// ScriptOptions 是导出脚本时的可调选项。
type ScriptOptions struct {
	Network  string
	Subnets  string
	MagicDNS bool
}

// JSONValue 保持导出字段的顺序与 serde_json 一致。
type proxyDef struct {
	Name                string   `json:"name"`
	Type                string   `json:"type"`
	InstanceName        string   `json:"instance-name"`
	NetworkName         string   `json:"network-name"`
	NetworkSecret       string   `json:"network-secret"`
	Hostname            string   `json:"hostname"`
	Peers               []string `json:"peers"`
	DHCP                bool     `json:"dhcp"`
	IPv4                string   `json:"ipv4,omitempty"`
	UDP                 bool     `json:"udp"`
	NoListener          bool     `json:"no-listener"`
	EnableEncryption    bool     `json:"enable-encryption"`
	EncryptionAlgorithm string   `json:"encryption-algorithm,omitempty"`
	PrivateMode         bool     `json:"private-mode"`
	LatencyFirst        bool     `json:"latency-first"`
	DisableP2P          bool     `json:"disable-p2p"`
	EnableKCPProxy      bool     `json:"enable-kcp-proxy"`
	DisableKCPInput     bool     `json:"disable-kcp-input"`
	EnableQUICProxy     bool     `json:"enable-quic-proxy"`
	DisableQUICInput    bool     `json:"disable-quic-input"`
	AcceptDNS           bool     `json:"accept-dns"`
}

func jsLiteral(value any) string {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ""
	}
	text := string(data)
	text = strings.ReplaceAll(text, "\u2028", "\\u2028")
	text = strings.ReplaceAll(text, "\u2029", "\\u2029")
	return text
}

func validPeerAddress(peer string) bool {
	lower := strings.ToLower(peer)
	for _, scheme := range []string{"tcp://", "udp://", "ws://", "wss://"} {
		if strings.HasPrefix(lower, scheme) {
			rest := peer[len(scheme):]
			if rest == "" {
				return false
			}
			first := rest[0]
			return first != ' ' && first != '\t' && first != '\n' && first != '/' && first != '?' && first != '#'
		}
	}
	return false
}

// BuildProxyScript 生成可粘贴到代理软件里的 EasyTier 出站脚本。
func BuildProxyScript(profile Profile, options ScriptOptions) (string, error) {
	if strings.TrimSpace(profile.NetworkName) == "" {
		return "", fmt.Errorf("请先填写网络名称")
	}
	peers := make([]string, 0, len(profile.Peers))
	for _, peer := range profile.Peers {
		peer = strings.TrimSpace(peer)
		if peer == "" {
			continue
		}
		dup := false
		for _, existing := range peers {
			if existing == peer {
				dup = true
				break
			}
		}
		if !dup {
			peers = append(peers, peer)
		}
	}
	if len(peers) == 0 {
		return "", fmt.Errorf("请先在组网配置中添加入口节点")
	}
	for _, peer := range peers {
		if !validPeerAddress(peer) {
			return "", fmt.Errorf("入口节点需要使用 tcp://、udp://、ws:// 或 wss:// 地址")
		}
	}
	if strings.TrimSpace(options.Network) == "" {
		return "", fmt.Errorf("请填写实际虚拟网段，不能从 DHCP 配置猜测网段")
	}
	network, err := parseAddress(options.Network, true)
	if err != nil {
		return "", err
	}
	var fixed *ipNetwork
	if !profile.UseDHCP {
		v, err := parseAddress(profile.IPv4, false)
		if err != nil {
			return "", err
		}
		fixed = &v
		if fixed.network != network.network {
			return "", fmt.Errorf("固定虚拟 IP 所在网段为 %s", fixed.network)
		}
	}
	routes := []string{network.network}
	seen := map[string]bool{network.network: true}
	for _, line := range strings.Split(options.Subnets, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		route, err := parseAddress(line, true)
		if err != nil {
			return "", err
		}
		if !seen[route.network] {
			seen[route.network] = true
			routes = append(routes, route.network)
		}
	}

	// 名称也用于 Mihomo 的规则和 et:// URL，不能直接拼入用户输入的配置名。
	var filtered strings.Builder
	for _, r := range profile.ID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			filtered.WriteRune(r)
		}
	}
	id := filtered.String()
	if len(id) > 32 {
		id = id[len(id)-32:]
	}
	id = strings.ToLower(id)
	name := "hppet-et-local"
	if id != "" {
		name = "hppet-et-" + id
	}

	hostname := strings.TrimSpace(profile.Hostname)
	if hostname == "" {
		hostname = "hppet-proxy"
	}
	proxy := proxyDef{
		Name:                name,
		Type:                "easytier",
		InstanceName:        name,
		NetworkName:         strings.TrimSpace(profile.NetworkName),
		NetworkSecret:       strings.TrimSpace(profile.NetworkSecret),
		Hostname:            hostname,
		Peers:               peers,
		DHCP:                profile.UseDHCP,
		UDP:                 true,
		NoListener:          true,
		EnableEncryption:    !profile.DisableEncryption,
		EncryptionAlgorithm: strings.TrimSpace(profile.EncryptionAlgo),
		PrivateMode:         profile.PrivateMode,
		LatencyFirst:        profile.LatencyFirst,
		DisableP2P:          profile.DisableP2P,
		EnableKCPProxy:      profile.EnableKCPProxy,
		DisableKCPInput:     profile.DisableKCPInput,
		EnableQUICProxy:     profile.EnableQUICProxy,
		DisableQUICInput:    profile.DisableQUICInput,
		AcceptDNS:           options.MagicDNS,
	}
	if fixed != nil {
		proxy.IPv4 = fixed.host
	}

	rules := make([]string, 0, len(routes)+1)
	if options.MagicDNS {
		rules = append(rules, fmt.Sprintf("DOMAIN-SUFFIX,et.net,%s", name))
	}
	for _, cidr := range routes {
		rules = append(rules, fmt.Sprintf("IP-CIDR,%s,%s,no-resolve", cidr, name))
	}

	var script strings.Builder
	script.WriteString("// hppdesk · EasyTier 代理扩展脚本。含网络密钥，请勿上传或公开分享。\n")
	script.WriteString("function main(config) {\n")
	script.WriteString("  const node = " + strings.ReplaceAll(jsLiteral(proxy), "\n", "\n  ") + ";\n")
	script.WriteString("  const routes = " + strings.ReplaceAll(jsLiteral(rules), "\n", "\n  ") + ";\n")
	script.WriteString("  const proxies = config.proxies || [];\n  const matches = p => p.name === node.name;\n  const ours = p => matches(p) && p.type === 'easytier' && p['instance-name'] === node.name;\n  if (proxies.some(p => matches(p) && !ours(p)) || (config['proxy-groups'] || []).some(matches)) {\n    throw new Error('hppet 出站名称与原配置冲突');\n  }\n  config.proxies = proxies.filter(p => !ours(p)).concat(node);\n  config.rules = routes.concat((config.rules || []).filter(r => !rules.includes(r)));")
	if options.MagicDNS {
		script.WriteString("\n  const dns = config.dns || (config.dns = {});\n  const policy = dns['nameserver-policy'] || (dns['nameserver-policy'] = {});\n  const resolver = 'et://' + node.name;\n  if (policy['+.et.net'] && policy['+.et.net'] !== resolver) {\n    throw new Error('原配置已指定 et.net 的 DNS，请先检查冲突');\n  }\n  dns.enable = true;\n  policy['+.et.net'] = resolver;")
	}
	script.WriteString("\n  return config;\n}\n")
	return script.String(), nil
}
