package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"hppet/modules/androidbridge"
)

// ---------------- Android 内核 ---------------- //

// Android 内核随主包内嵌（见 embedded_android.go），不再提供在线下载。

// InstalledAndroidPath 是某个版本 JNI 内核保存路径：<数据目录>/kernels/<版本>/<abi>/libeasytier_android_jni.so。
func InstalledAndroidPath(dataDir, version string) string {
	return filepath.Join(dataDir, "kernels", version, androidABI(), "libeasytier_android_jni.so")
}

// AndroidABI 返回当前设备对应的 Android ABI 名。
func AndroidABI() string { return androidABI() }

func androidABI() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64-v8a"
	case "arm":
		return "armeabi-v7a"
	case "amd64":
		return "x86_64"
	case "386":
		return "x86"
	default:
		return "arm64-v8a"
	}
}

func androidVersionParts(version string) (major, minor, patch uint32, ok bool) {
	core := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if cut := strings.IndexAny(core, "-+"); cut >= 0 {
		core = core[:cut]
	}
	parts := strings.Split(core, ".")
	if len(parts) < 2 {
		return 0, 0, 0, false
	}
	majorV, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	minorV, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	var patchV uint64
	if len(parts) > 2 {
		patchV, err = strconv.ParseUint(parts[2], 10, 32)
		if err != nil {
			patchV = 0
		}
	}
	return uint32(majorV), uint32(minorV), uint32(patchV), true
}

// ListAndroidKernels 已移除：内核改为随主包内嵌。
// ---------------- Android VPN 配置（TOML）与 payload ---------------- //

// AndroidVpnStatus 是 Android VPN 服务组件返回的会话状态。
type AndroidVpnStatus struct {
	Running   bool   `json:"running"`
	Recovery  string `json:"recovery"`
	ProfileID string `json:"profileId"`
	IPv4      string `json:"ipv4"`
}

// HasSession 报告是否存在连接或等待恢复的会话。
func (s AndroidVpnStatus) HasSession() bool { return s.Running || s.Recovery != "" }

type androidPeerCfg struct {
	URI string
}

type androidProxyNetworkCfg struct {
	CIDR       string
	MappedCIDR string
}

type androidPortForwardCfg struct {
	BindAddr string
	DstAddr  string
	Proto    string
}

type androidFlagsCfg struct {
	NoTun                   *bool
	EnableEncryption        *bool
	EnableIPv6              *bool
	MTU                     *uint32
	LatencyFirst            *bool
	EnableExitNode          *bool
	UseSmoltcp              *bool
	RelayNetworkWhitelist   string
	DisableP2P              *bool
	RelayAllPeerRPC         *bool
	DisableUDPHolePunching  *bool
	MultiThread             *bool
	BindDevice              *bool
	EnableKCPProxy          *bool
	DisableKCPInput         *bool
	ProxyForwardBySystem    *bool
	AcceptDNS               *bool
	PrivateMode             *bool
	EnableQUICProxy         *bool
	DisableQUICInput        *bool
	MultiThreadCount        *uint32
	EncryptionAlgorithm     string
	DisableSymHolePunching  *bool
	P2POnly                 *bool
	DisableTCPHolePunching  *bool
	LazyP2P                 *bool
	NeedP2P                 *bool
	DisableUPnP             *bool
	EnableUDPBroadcastRelay *bool
}

func boolPtr(v bool) *bool { return &v }

// AndroidPrepared 是生成好的 EasyTier TOML 配置与 VPN 启动参数。
type AndroidPrepared struct {
	Config       string
	InstanceName string
	IPv4         *string
	Routes       []string
	DNS          []string
	MTU          uint32
}

func nonEmptyTrim(value string) string {
	trimmed := strings.TrimSpace(value)
	return trimmed
}

func normalizeSocks5(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.HasPrefix(value, "socks5://") {
		return value, nil
	}
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return "", fmt.Errorf("Socks5 端口格式错误：%s", value)
	}
	return fmt.Sprintf("socks5://0.0.0.0:%d", port), nil
}

// PrepareAndroid 把配置转成 Android 服务组件需要的 EasyTier TOML 配置。
func PrepareAndroid(profile *Profile) (AndroidPrepared, error) {
	networkName := strings.TrimSpace(profile.NetworkName)
	if networkName == "" {
		return AndroidPrepared{}, errors.New("网络名称不能为空")
	}
	if profile.NoTun {
		return AndroidPrepared{}, errors.New("Android 版暂不支持无 TUN 模式")
	}
	instanceName := "hppet-" + profile.ID
	var hostname string
	if value := strings.TrimSpace(profile.Hostname); value != "" {
		r := []rune(value)
		if len(r) > 32 {
			r = r[:32]
		}
		hostname = string(r)
	} else {
		r := []rune(profile.ID)
		start := len(r) - 6
		if start < 0 {
			start = 0
		}
		hostname = "hppet-" + string(r[start:])
	}

	var ipv4 *string
	if !profile.UseDHCP {
		value := strings.TrimSpace(profile.IPv4)
		if value == "" {
			return AndroidPrepared{}, errors.New("关闭 DHCP 后必须填写虚拟 IPv4")
		}
		ipv4 = &value
	}

	routes := make([]string, 0)
	addRoute := func(route string) {
		route = strings.TrimSpace(route)
		if route == "" {
			return
		}
		for _, r := range routes {
			if r == route {
				return
			}
		}
		routes = append(routes, route)
	}
	for _, route := range profile.ManualRoutes {
		addRoute(route)
	}

	var proxyNetworks []androidProxyNetworkCfg
	for _, item := range profile.ProxyNetworks {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		cidr, mapped := item, ""
		if left, right, ok := strings.Cut(item, "->"); ok {
			cidr = strings.TrimSpace(left)
			mapped = strings.TrimSpace(right)
		}
		if cidr != "" {
			proxyNetworks = append(proxyNetworks, androidProxyNetworkCfg{CIDR: cidr, MappedCIDR: mapped})
		}
	}

	dns := make([]string, 0)
	if profile.AcceptDNS {
		dns = append(dns, "100.100.100.101")
		addRoute("100.100.100.101/32")
	}
	if len(profile.ExitNodes) > 0 {
		addRoute("0.0.0.0/0")
	}

	var peers []androidPeerCfg
	for _, peer := range profile.Peers {
		if uri := strings.TrimSpace(peer); uri != "" {
			peers = append(peers, androidPeerCfg{URI: uri})
		}
	}

	var portForward []androidPortForwardCfg
	for _, rule := range profile.PortForwards {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}
		proto, rest, ok := strings.Cut(rule, "://")
		if !ok {
			return AndroidPrepared{}, fmt.Errorf("端口转发格式错误：%s", rule)
		}
		bind, dst, ok := strings.Cut(rest, "/")
		if !ok {
			return AndroidPrepared{}, fmt.Errorf("端口转发格式错误：%s", rule)
		}
		portForward = append(portForward, androidPortForwardCfg{
			BindAddr: strings.TrimSpace(bind),
			DstAddr:  strings.TrimSpace(dst),
			Proto:    strings.TrimSpace(proto),
		})
	}

	var listeners []string
	listenersSet := false
	if profile.NoListener {
		listeners = []string{}
		listenersSet = true
	} else {
		for _, item := range profile.Listeners {
			if v := strings.TrimSpace(item); v != "" {
				listeners = append(listeners, v)
			}
		}
		if len(listeners) > 0 {
			listenersSet = true
		}
	}

	stunServers, stunServersV6, tcpStunServers := profile.stunLists(DefaultSTUNServers, DefaultSTUNV6Servers)

	var exitNodes []string
	for _, item := range profile.ExitNodes {
		if v := strings.TrimSpace(item); v != "" {
			exitNodes = append(exitNodes, v)
		}
	}

	socks5, err := normalizeSocks5(profile.Socks5)
	if err != nil {
		return AndroidPrepared{}, err
	}

	var multiThreadCount *uint32
	if raw := strings.TrimSpace(profile.MultiThreadCount); raw != "" {
		if n, err := strconv.ParseUint(raw, 10, 32); err == nil {
			v := uint32(n)
			multiThreadCount = &v
		}
	}

	flags := androidFlagsCfg{
		NoTun:                   boolPtr(false),
		EnableEncryption:        boolPtr(!profile.DisableEncryption),
		EnableIPv6:              boolPtr(profile.EnableIPv6),
		MTU:                     func() *uint32 { v := uint32(1300); return &v }(),
		LatencyFirst:            boolPtr(profile.LatencyFirst),
		EnableExitNode:          boolPtr(profile.EnableExitNode),
		UseSmoltcp:              boolPtr(profile.UseSmoltcp),
		RelayNetworkWhitelist:   nonEmptyTrim(profile.RelayNetworkWhite),
		DisableP2P:              boolPtr(profile.DisableP2P),
		RelayAllPeerRPC:         boolPtr(profile.RelayAllPeerRPC),
		DisableUDPHolePunching:  boolPtr(profile.DisableUDPHolePunching),
		MultiThread:             boolPtr(profile.MultiThread),
		BindDevice:              boolPtr(false),
		EnableKCPProxy:          boolPtr(profile.EnableKCPProxy),
		DisableKCPInput:         boolPtr(profile.DisableKCPInput),
		ProxyForwardBySystem:    boolPtr(profile.ProxyForwardBySystem),
		AcceptDNS:               boolPtr(profile.AcceptDNS),
		PrivateMode:             boolPtr(profile.PrivateMode),
		EnableQUICProxy:         boolPtr(profile.EnableQUICProxy),
		DisableQUICInput:        boolPtr(profile.DisableQUICInput),
		MultiThreadCount:        multiThreadCount,
		EncryptionAlgorithm:     nonEmptyTrim(profile.EncryptionAlgo),
		DisableSymHolePunching:  boolPtr(profile.DisableSymHolePunching),
		P2POnly:                 boolPtr(profile.P2POnly),
		DisableTCPHolePunching:  boolPtr(profile.DisableTCPHolePunching),
		LazyP2P:                 boolPtr(profile.LazyP2P),
		NeedP2P:                 boolPtr(profile.NeedP2P),
		DisableUPnP:             boolPtr(profile.DisableUPnP),
		EnableUDPBroadcastRelay: boolPtr(false),
	}

	toml := serializeAndroidConfig(androidConfig{
		InstanceName:       instanceName,
		Hostname:           hostname,
		IPv4:               ipv4,
		DHCP:               profile.UseDHCP,
		IPv6PublicAddrAuto: profile.IPv6PublicAddrAuto,
		NetworkName:        networkName,
		NetworkSecret:      nonEmptyTrim(profile.NetworkSecret),
		Listeners:          listeners,
		ListenersSet:       listenersSet,
		STUNServers:        stunServers,
		STUNServersV6:      stunServersV6,
		TCPSTUNServers:     tcpStunServers,
		Routes:             routes,
		ExitNodes:          exitNodes,
		Socks5Proxy:        socks5,
		Peers:              peers,
		ProxyNetworks:      proxyNetworks,
		PortForwards:       portForward,
		Flags:              flags,
	})
	return AndroidPrepared{
		Config:       toml,
		InstanceName: instanceName,
		IPv4:         ipv4,
		Routes:       routes,
		DNS:          dns,
		MTU:          1300,
	}, nil
}

type androidConfig struct {
	InstanceName       string
	Hostname           string
	IPv4               *string
	DHCP               bool
	IPv6PublicAddrAuto bool
	NetworkName        string
	NetworkSecret      string
	Listeners          []string
	ListenersSet       bool
	STUNServers        []string
	STUNServersV6      []string
	TCPSTUNServers     []string
	Routes             []string
	ExitNodes          []string
	Socks5Proxy        string
	Peers              []androidPeerCfg
	ProxyNetworks      []androidProxyNetworkCfg
	PortForwards       []androidPortForwardCfg
	Flags              androidFlagsCfg
}

func tomlQuote(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func tomlStringArray(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = tomlQuote(v)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func serializeAndroidConfig(c androidConfig) string {
	var b strings.Builder
	line := func(key, value string) {
		b.WriteString(key)
		b.WriteString(" = ")
		b.WriteString(value)
		b.WriteByte('\n')
	}
	line("instance_name", tomlQuote(c.InstanceName))
	if c.Hostname != "" {
		line("hostname", tomlQuote(c.Hostname))
	}
	if c.IPv4 != nil {
		line("ipv4", tomlQuote(*c.IPv4))
	}
	if c.DHCP {
		line("dhcp", "true")
	}
	if c.IPv6PublicAddrAuto {
		line("ipv6_public_addr_auto", "true")
	}
	if len(c.Listeners) > 0 || c.ListenersSet {
		line("listeners", tomlStringArray(c.Listeners))
	}
	if len(c.STUNServers) > 0 {
		line("stun_servers", tomlStringArray(c.STUNServers))
	}
	if len(c.STUNServersV6) > 0 {
		line("stun_servers_v6", tomlStringArray(c.STUNServersV6))
	}
	if c.TCPSTUNServers != nil {
		line("tcp_stun_servers", tomlStringArray(c.TCPSTUNServers))
	}
	if len(c.Routes) > 0 {
		line("routes", tomlStringArray(c.Routes))
	}
	if len(c.ExitNodes) > 0 {
		line("exit_nodes", tomlStringArray(c.ExitNodes))
	}
	if c.Socks5Proxy != "" {
		line("socks5_proxy", tomlQuote(c.Socks5Proxy))
	}
	b.WriteString("\n[network_identity]\n")
	line("network_name", tomlQuote(c.NetworkName))
	if c.NetworkSecret != "" {
		line("network_secret", tomlQuote(c.NetworkSecret))
	}
	for _, peer := range c.Peers {
		b.WriteString("\n[[peer]]\n")
		line("uri", tomlQuote(peer.URI))
	}
	for _, pn := range c.ProxyNetworks {
		b.WriteString("\n[[proxy_network]]\n")
		line("cidr", tomlQuote(pn.CIDR))
		if pn.MappedCIDR != "" {
			line("mapped_cidr", tomlQuote(pn.MappedCIDR))
		}
	}
	for _, pf := range c.PortForwards {
		b.WriteString("\n[[port_forward]]\n")
		line("bind_addr", tomlQuote(pf.BindAddr))
		line("dst_addr", tomlQuote(pf.DstAddr))
		line("proto", tomlQuote(pf.Proto))
	}
	b.WriteString("\n[flags]\n")
	writeOptBool := func(key string, v *bool) {
		if v != nil {
			line(key, strconv.FormatBool(*v))
		}
	}
	writeOptBool("no_tun", c.Flags.NoTun)
	writeOptBool("enable_encryption", c.Flags.EnableEncryption)
	writeOptBool("enable_ipv6", c.Flags.EnableIPv6)
	if c.Flags.MTU != nil {
		line("mtu", strconv.FormatUint(uint64(*c.Flags.MTU), 10))
	}
	writeOptBool("latency_first", c.Flags.LatencyFirst)
	writeOptBool("enable_exit_node", c.Flags.EnableExitNode)
	writeOptBool("use_smoltcp", c.Flags.UseSmoltcp)
	if c.Flags.RelayNetworkWhitelist != "" {
		line("relay_network_whitelist", tomlQuote(c.Flags.RelayNetworkWhitelist))
	}
	writeOptBool("disable_p2p", c.Flags.DisableP2P)
	writeOptBool("relay_all_peer_rpc", c.Flags.RelayAllPeerRPC)
	writeOptBool("disable_udp_hole_punching", c.Flags.DisableUDPHolePunching)
	writeOptBool("multi_thread", c.Flags.MultiThread)
	writeOptBool("bind_device", c.Flags.BindDevice)
	writeOptBool("enable_kcp_proxy", c.Flags.EnableKCPProxy)
	writeOptBool("disable_kcp_input", c.Flags.DisableKCPInput)
	writeOptBool("proxy_forward_by_system", c.Flags.ProxyForwardBySystem)
	writeOptBool("accept_dns", c.Flags.AcceptDNS)
	writeOptBool("private_mode", c.Flags.PrivateMode)
	writeOptBool("enable_quic_proxy", c.Flags.EnableQUICProxy)
	writeOptBool("disable_quic_input", c.Flags.DisableQUICInput)
	if c.Flags.MultiThreadCount != nil {
		line("multi_thread_count", strconv.FormatUint(uint64(*c.Flags.MultiThreadCount), 10))
	}
	if c.Flags.EncryptionAlgorithm != "" {
		line("encryption_algorithm", tomlQuote(c.Flags.EncryptionAlgorithm))
	}
	writeOptBool("disable_sym_hole_punching", c.Flags.DisableSymHolePunching)
	writeOptBool("p2p_only", c.Flags.P2POnly)
	writeOptBool("disable_tcp_hole_punching", c.Flags.DisableTCPHolePunching)
	writeOptBool("lazy_p2p", c.Flags.LazyP2P)
	writeOptBool("need_p2p", c.Flags.NeedP2P)
	writeOptBool("disable_upnp", c.Flags.DisableUPnP)
	writeOptBool("enable_udp_broadcast_relay", c.Flags.EnableUDPBroadcastRelay)
	return b.String()
}

type androidStartPayload struct {
	InstanceName  string   `json:"instanceName"`
	Config        string   `json:"config"`
	IPv4          *string  `json:"ipv4"`
	IPv6          *string  `json:"ipv6"`
	Routes        []string `json:"routes"`
	DNS           []string `json:"dns"`
	MTU           uint32   `json:"mtu"`
	Title         string   `json:"title"`
	Text          string   `json:"text"`
	WaitForIPMs   uint64   `json:"waitForIpMs"`
	KernelPath    string   `json:"kernelPath"`
	KernelVersion string   `json:"kernelVersion,omitempty"`
	FollowAppExit bool     `json:"followAppExit"`
}

// BuildAndroidStartPayload 组装传给 Android VPN 服务组件的 JSON 启动参数。
func BuildAndroidStartPayload(profile *Profile, kernelPath, kernelVersion string, followAppExit bool) (string, error) {
	prepared, err := PrepareAndroid(profile)
	if err != nil {
		return "", err
	}
	payload := androidStartPayload{
		InstanceName: prepared.InstanceName,
		Config:       prepared.Config,
		IPv4:         prepared.IPv4,
		Routes:       prepared.Routes,
		DNS:          prepared.DNS,
		MTU:          prepared.MTU,
		Title:        "hppdesk · " + profile.Name,
		Text:         "组网运行中",
		// 对端只有路由、尚无虚拟地址时，ET 会等待多轮 DHCP 通告。
		// 与 VPN 服务的上限一致，获址后仍会提前返回。
		WaitForIPMs:   30_000,
		KernelPath:    kernelPath,
		KernelVersion: strings.TrimSpace(kernelVersion),
		FollowAppExit: followAppExit,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("序列化 VPN 启动参数失败：%w", err)
	}
	return string(data), nil
}

// ---------------- Android 节点解析 ---------------- //

func jsonU64(value any) uint64 {
	switch v := value.(type) {
	case json.Number:
		if n, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
			return n
		}
		if f, err := v.Float64(); err == nil {
			return uint64(f)
		}
	case string:
		n, _ := strconv.ParseUint(v, 10, 64)
		return n
	case float64:
		return uint64(v)
	}
	return 0
}

func jsonF64(value any) float64 {
	switch v := value.(type) {
	case json.Number:
		f, _ := v.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	case float64:
		return v
	}
	return 0
}

func jsonStr(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func jsonID(value any) string {
	id := jsonU64(value)
	if id == 0 {
		return ""
	}
	return strconv.FormatUint(id, 10)
}

func addrToIPv4(addr uint64) string {
	return fmt.Sprintf("%d.%d.%d.%d", (addr>>24)&0xff, (addr>>16)&0xff, (addr>>8)&0xff, addr&0xff)
}

func jsonIPv4(value any) string {
	m, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	addrMap, _ := m["address"].(map[string]any)
	if addrMap == nil {
		return ""
	}
	addr := jsonU64(addrMap["addr"])
	if addr == 0 {
		return ""
	}
	return addrToIPv4(addr)
}

func jsonCIDR(value any) string {
	ip := jsonIPv4(value)
	if ip == "" {
		return ""
	}
	m, _ := value.(map[string]any)
	prefix := uint64(24)
	if m != nil {
		if raw, ok := m["network_length"]; ok && raw != nil {
			prefix = jsonU64(raw)
		}
	}
	return fmt.Sprintf("%s/%d", ip, prefix)
}

func androidNatName(value uint64) string {
	switch value {
	case 1:
		return "OpenInternet"
	case 2:
		return "NoPAT"
	case 3:
		return "FullCone"
	case 4:
		return "Restricted"
	case 5:
		return "PortRestricted"
	case 6:
		return "Symmetric"
	case 7:
		return "SymUdpFirewall"
	case 8:
		return "SymmetricEasyInc"
	case 9:
		return "SymmetricEasyDec"
	default:
		return "Unknown"
	}
}

func androidNatNameValue(value any) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return androidNatName(jsonU64(value))
}

func androidHumanBytes(value float64) string {
	units := []string{"B", "KB", "MB", "GB"}
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f B", value)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func androidPeerStats(peer map[string]any) (latMs, lossRate, rx, tx, proto string) {
	conns, _ := peer["conns"].([]any)
	if len(conns) == 0 {
		return "-", "-", "-", "-", "-"
	}
	var latency float64
	hasLatency := false
	var loss float64
	hasLoss := false
	var totalRx, totalTx float64
	for _, raw := range conns {
		conn, _ := raw.(map[string]any)
		if conn == nil {
			continue
		}
		if stats, ok := conn["stats"].(map[string]any); ok {
			us := jsonF64(stats["latency_us"])
			if us > 0 {
				ms := us / 1000
				if !hasLatency || ms < latency {
					latency = ms
					hasLatency = true
				}
			}
			totalRx += jsonF64(stats["rx_bytes"])
			totalTx += jsonF64(stats["tx_bytes"])
		}
		if rawLoss, ok := conn["loss_rate"]; ok {
			value := jsonF64(rawLoss)
			if !hasLoss || value > loss {
				loss = value
				hasLoss = true
			}
		}
		if proto == "" {
			if tunnel, ok := conn["tunnel"].(map[string]any); ok {
				if kind, ok := tunnel["tunnel_type"].(string); ok {
					proto = kind
					if idx := strings.Index(proto, "://"); idx >= 0 {
						proto = proto[:idx]
					}
					proto = strings.TrimRight(proto, "6")
				}
			}
		}
	}
	if hasLatency {
		latMs = fmt.Sprintf("%.2f", latency)
	} else {
		latMs = "-"
	}
	if hasLoss {
		lossRate = fmt.Sprintf("%.1f%%", loss*100)
	} else {
		lossRate = "-"
	}
	if totalRx > 0 {
		rx = androidHumanBytes(totalRx)
	} else {
		rx = "-"
	}
	if totalTx > 0 {
		tx = androidHumanBytes(totalTx)
	} else {
		tx = "-"
	}
	if proto == "" {
		proto = "-"
	}
	return latMs, lossRate, rx, tx, proto
}

// ParseAndroidPeers 把 Android VPN 服务返回的组网信息 JSON 解析为节点列表。
func ParseAndroidPeers(raw string) ([]PeerInfo, error) {
	return parseAndroidPeersForInstance(raw, "")
}

func parseAndroidPeersForInstance(raw, instanceName string) ([]PeerInfo, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("解析组网信息失败：%w", err)
	}
	obj, ok := root.(map[string]any)
	if !ok {
		return []PeerInfo{}, nil
	}
	if mapped, ok := obj["map"]; ok {
		if m, ok := mapped.(map[string]any); ok {
			obj = m
		}
	}
	if len(obj) == 0 {
		return []PeerInfo{}, nil
	}
	// 切换配置时，旧实例可能仍在退出，不能按名称排序取第一条。
	if instanceName == "" && len(obj) == 1 {
		for name := range obj {
			instanceName = name
		}
	}
	info, _ := obj[instanceName].(map[string]any)
	if info == nil {
		return []PeerInfo{}, nil
	}
	out := make([]PeerInfo, 0)
	if node, ok := info["my_node_info"].(map[string]any); ok {
		natRaw := any(nil)
		if stun, ok := node["stun_info"].(map[string]any); ok {
			natRaw = stun["udp_nat_type"]
		}
		out = append(out, PeerInfo{
			ID:          jsonID(node["peer_id"]),
			CIDR:        jsonCIDR(node["virtual_ipv4"]),
			IPv4:        jsonIPv4(node["virtual_ipv4"]),
			Hostname:    jsonStr(node, "hostname"),
			Cost:        "Local",
			LatMs:       "-",
			LossRate:    "-",
			RxBytes:     "-",
			TxBytes:     "-",
			TunnelProto: "-",
			NatType:     androidNatNameValue(natRaw),
			Version:     jsonStr(node, "version"),
		})
	}
	if pairs, ok := info["peer_route_pairs"].([]any); ok {
		for _, raw := range pairs {
			pair, _ := raw.(map[string]any)
			if pair == nil {
				continue
			}
			route, _ := pair["route"].(map[string]any)
			peer, _ := pair["peer"].(map[string]any)
			if route == nil {
				route = map[string]any{}
			}
			if peer == nil {
				peer = map[string]any{}
			}
			ipv4 := jsonIPv4(route["ipv4_addr"])
			hostname := jsonStr(route, "hostname")
			if ipv4 == "" && hostname == "" {
				continue
			}
			cost := jsonU64(route["cost"])
			costLabel := "Local"
			if cost == 1 {
				costLabel = "p2p"
			} else if cost > 1 {
				costLabel = fmt.Sprintf("relay(%d)", cost)
			}
			lat, loss, rx, tx, proto := androidPeerStats(peer)
			idValue := route["peer_id"]
			if idValue == nil {
				idValue = peer["peer_id"]
			}
			natRaw := any(nil)
			if stun, ok := route["stun_info"].(map[string]any); ok {
				natRaw = stun["udp_nat_type"]
			}
			out = append(out, PeerInfo{
				ID:          jsonID(idValue),
				CIDR:        jsonCIDR(route["ipv4_addr"]),
				IPv4:        ipv4,
				Hostname:    hostname,
				Cost:        costLabel,
				LatMs:       lat,
				LossRate:    loss,
				RxBytes:     rx,
				TxBytes:     tx,
				TunnelProto: proto,
				NatType:     androidNatNameValue(natRaw),
				Version:     jsonStr(route, "version"),
			})
		}
	}
	return out, nil
}

// ---------------- Android 原生模块桥接 ---------------- //

var (
	androidBridgeOnce sync.Once
	androidBridgeInst androidbridge.Bridge
	androidBridgeErr  error
)

func androidBridge() (androidbridge.Bridge, error) {
	if runtime.GOOS != "android" {
		return nil, errors.New("Android 平台能力仅在 Android 上可用")
	}
	androidBridgeOnce.Do(func() {
		androidBridgeInst, androidBridgeErr = androidbridge.NewBridge()
	})
	return androidBridgeInst, androidBridgeErr
}

// AndroidTouchThresholds 读取当前系统的长按时长和触摸移动容差。
func AndroidTouchThresholds() (androidbridge.TouchThresholds, error) {
	bridge, err := androidBridge()
	if err != nil {
		return androidbridge.TouchThresholds{}, err
	}
	return bridge.TouchThresholds()
}

func parseBridgeJSON(raw string, method string) (map[string]any, error) {
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, fmt.Errorf("解析 Android 桥接结果（%s）失败：%w", method, err)
	}
	if value == nil {
		return nil, fmt.Errorf("解析 Android 桥接结果（%s）失败：空响应", method)
	}
	return value, nil
}

func parseOK(raw string, method, fallback string) error {
	value, err := parseBridgeJSON(raw, method)
	if err != nil {
		return err
	}
	if ok, _ := value["ok"].(bool); ok {
		return nil
	}
	if message, _ := value["error"].(string); message != "" {
		return errors.New(message)
	}
	return errors.New(fallback)
}

// AndroidVPNStart 把启动参数交给 VPN 服务组件并等待授权结果。
func AndroidVPNStart(payload string) error {
	bridge, err := androidBridge()
	if err != nil {
		return err
	}
	raw, err := bridge.Start(payload)
	if err != nil {
		return err
	}
	return parseOK(raw, "start", "安卓 VPN 启动失败")
}

// AndroidVPNStop 停止当前组网会话。
func AndroidVPNStop() error {
	bridge, err := androidBridge()
	if err != nil {
		return err
	}
	raw, err := bridge.Stop()
	if err != nil {
		return err
	}
	return parseOK(raw, "stop", "停止 VPN 失败")
}

// AndroidVPNStatus 读取 VPN 服务组件当前会话状态。
func AndroidVPNStatus() (AndroidVpnStatus, error) {
	bridge, err := androidBridge()
	if err != nil {
		return AndroidVpnStatus{}, err
	}
	raw, err := bridge.Status()
	if err != nil {
		return AndroidVpnStatus{}, err
	}
	value, err := parseBridgeJSON(raw, "status")
	if err != nil {
		return AndroidVpnStatus{}, err
	}
	return androidStatusFromSnapshot(value)
}

func androidStatusFromSnapshot(value map[string]any) (AndroidVpnStatus, error) {
	if _, ok := value["running"].(bool); !ok || boolValue(value["unavailable"]) {
		return AndroidVpnStatus{}, errors.New("暂时无法读取 VPN 会话状态")
	}
	return AndroidVpnStatus{
		Running:   boolValue(value["running"]),
		Recovery:  stringValue(value["recovery"]),
		ProfileID: stringValue(value["profileId"]),
		IPv4:      stringValue(value["ipv4"]),
	}, nil
}

// AndroidVPNInfo 只读取当前配置对应的 EasyTier 实例。
func AndroidVPNInfo(profileID string) ([]PeerInfo, error) {
	bridge, err := androidBridge()
	if err != nil {
		return nil, err
	}
	raw, err := bridge.Info()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" {
		return []PeerInfo{}, nil
	}
	if profileID == "" {
		return ParseAndroidPeers(raw)
	}
	return parseAndroidPeersForInstance(raw, "hppet-"+profileID)
}

// AndroidVPNEvents 订阅 Android VPN 服务组件推送的事件 JSON。
// 返回的 Closer 停止订阅。仅 Android 可用。
func AndroidVPNEvents(f func(eventJSON string)) (io.Closer, error) {
	bridge, err := androidBridge()
	if err != nil {
		return nil, err
	}
	return bridge.SubscribeEvents(f), nil
}

// AndroidSetFollowAppExit 保存「服务随应用退出」开关到服务组件。
func AndroidSetFollowAppExit(value bool) error {
	bridge, err := androidBridge()
	if err != nil {
		return err
	}
	raw, err := bridge.SetFollowAppExit(value)
	if err != nil {
		return err
	}
	return parseOK(raw, "setFollowAppExit", "保存服务设置失败")
}

// AndroidVPNServiceStatus 返回服务组件安装 / 运行状态信息。
func AndroidVPNServiceStatus() (map[string]any, error) {
	bridge, err := androidBridge()
	if err != nil {
		return nil, err
	}
	raw, err := bridge.ServiceStatus()
	if err != nil {
		return nil, err
	}
	return parseBridgeJSON(raw, "serviceStatus")
}

// AndroidVPNServiceAction 执行 install / uninstall / restart 服务组件操作。
func AndroidVPNServiceAction(action string) error {
	bridge, err := androidBridge()
	if err != nil {
		return err
	}
	var raw string
	switch action {
	case "install":
		raw, err = bridge.InstallService()
	case "uninstall":
		raw, err = bridge.UninstallService()
	case "restart":
		raw, err = bridge.RestartService()
	default:
		return errors.New("未知的 VPN 服务操作")
	}
	if err != nil {
		return err
	}
	if action == "restart" {
		return parseOK(raw, "restartService", "重启 VPN 服务组件失败")
	}
	// install/uninstall 通过系统界面完成，VpnController 已同步执行并返回 ok。
	return parseOK(raw, action, "VPN 服务组件操作失败")
}

// AndroidRestartApp 重启当前应用进程（安装更新后使用）。
func AndroidRestartApp() error {
	bridge, err := androidBridge()
	if err != nil {
		return err
	}
	raw, err := bridge.Restart()
	if err != nil {
		return err
	}
	_ = raw
	return nil
}

// AndroidExportScript 复制或保存代理脚本。
func AndroidExportScript(script string, copy bool) (bool, error) {
	bridge, err := androidBridge()
	if err != nil {
		return false, err
	}
	return bridge.ExportScript(script, copy)
}

// AndroidDownloadUpdate 交给系统下载管理器下载更新包。
func AndroidDownloadUpdate(url, sha256Hex, version string) (string, error) {
	bridge, err := androidBridge()
	if err != nil {
		return "", err
	}
	return bridge.DownloadUpdate(url, sha256Hex, version)
}

// AndroidInstallApk 打开系统安装器安装指定 APK。
func AndroidInstallApk(path string) (string, error) {
	bridge, err := androidBridge()
	if err != nil {
		return "", err
	}
	return bridge.InstallApk(path)
}

func boolValue(v any) bool {
	b, _ := v.(bool)
	return b
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}

// urlBaseName 返回 URL 路径最后一段的文件名。
func urlBaseName(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return filepath.Base(parsed.Path)
}
