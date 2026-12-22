package core

import (
	"slices"
	"strings"
)

// 桌面启动参数与 Android TOML 共用同一套 STUN 列表合并规则。
func (p *Profile) stunLists(udpDefaults, v6Defaults []string) (udp, v6, tcp []string) {
	merge := func(defaults, user []string) []string {
		var list []string
		if p.STUNAppend {
			user = slices.Concat(defaults, user)
		}
		for _, raw := range user {
			if server := strings.TrimSpace(raw); server != "" && !slices.Contains(list, server) {
				list = append(list, server)
			}
		}
		return list
	}
	udp = merge(udpDefaults, p.STUNServers)
	v6 = merge(v6Defaults, p.STUNServersV6)
	tcp = merge(nil, p.TCPSTUNServers)
	// 省略 TCP 列表时内核会复用所有 UDP 地址。排除按 UDP 配置的腾讯端点，
	// 即使过滤后为空也要显式传空列表，避免再次回退。
	if i := slices.Index(udp, qqLiveUDPSTUN); len(tcp) == 0 && i >= 0 {
		tcp = slices.Delete(slices.Clone(udp), i, i+1)
	}
	return
}

// BuildArgs 构建 EasyTier 内核命令行参数。
func BuildArgs(p *Profile) []string {
	return BuildArgsWithDefaults(p, nil, nil)
}

// BuildArgsWithDefaults 允许为追加模式指定默认 STUN 列表。
func BuildArgsWithDefaults(p *Profile, udpDefaults, v6Defaults []string) []string {
	args := make([]string, 0, 64)
	add := func(flag, value string) {
		args = append(args, flag, value)
	}
	trim := strings.TrimSpace

	if v := trim(p.NetworkName); v != "" {
		add("--network-name", v)
	}
	if v := trim(p.NetworkSecret); v != "" {
		add("--network-secret", v)
	}

	if p.UseDHCP {
		args = append(args, "-d")
	} else if v := trim(p.IPv4); v != "" {
		add("-i", v)
	}

	if v := trim(p.Hostname); v != "" {
		add("--hostname", v)
	}
	for _, peer := range p.Peers {
		if v := trim(peer); v != "" {
			add("-p", v)
		}
	}

	if udpDefaults == nil {
		udpDefaults = DefaultSTUNServers
	}
	if v6Defaults == nil {
		v6Defaults = DefaultSTUNV6Servers
	}
	udp, v6, tcp := p.stunLists(udpDefaults, v6Defaults)
	pushMulti(&args, "--stun-servers", udp)
	pushMulti(&args, "--stun-servers-v6", v6)
	extra := strings.Fields(p.ExtraArgs)
	if tcp != nil && !slices.ContainsFunc(extra, func(arg string) bool {
		return arg == "--tcp-stun-servers" || strings.HasPrefix(arg, "--tcp-stun-servers=")
	}) {
		args = append(args, "--tcp-stun-servers")
		args = append(args, tcp...)
	}

	for _, net := range p.ProxyNetworks {
		if v := trim(net); v != "" {
			add("-n", v)
		}
	}

	// 布尔开关在启用时以 "--flag true" 传，关闭时不出现。
	pushBool := func(flag string, enabled bool) {
		if enabled {
			add(flag, "true")
		}
	}
	pushBool("--disable-ipv6", !p.EnableIPv6)
	pushBool("--no-tun", p.NoTun)
	pushBool("--bind-device", p.BindDevice)
	pushBool("--accept-dns", p.AcceptDNS)
	pushBool("--enable-udp-broadcast-relay", p.UDPBroadcastRelay)
	pushBool("--ipv6-public-addr-auto", p.IPv6PublicAddrAuto)

	pushBool("--p2p-only", p.P2POnly)
	pushBool("--disable-p2p", p.DisableP2P)
	pushBool("--lazy-p2p", p.LazyP2P)
	pushBool("--need-p2p", p.NeedP2P)
	pushBool("--disable-tcp-hole-punching", p.DisableTCPHolePunching)
	pushBool("--disable-udp-hole-punching", p.DisableUDPHolePunching)
	pushBool("--disable-sym-hole-punching", p.DisableSymHolePunching)
	pushBool("--disable-upnp", p.DisableUPnP)

	pushBool("--enable-kcp-proxy", p.EnableKCPProxy)
	pushBool("--disable-kcp-input", p.DisableKCPInput)
	pushBool("--enable-quic-proxy", p.EnableQUICProxy)
	pushBool("--disable-quic-input", p.DisableQUICInput)
	pushBool("--use-smoltcp", p.UseSmoltcp)

	pushBool("--latency-first", p.LatencyFirst)
	pushBool("--multi-thread", p.MultiThread)
	pushBool("--private-mode", p.PrivateMode)
	pushBool("--disable-encryption", p.DisableEncryption)

	if v := trim(p.MultiThreadCount); v != "" {
		add("--multi-thread-count", v)
	}
	if v := trim(p.EncryptionAlgo); v != "" {
		add("--encryption-algorithm", v)
	}
	if c := trim(p.CompressionAlgo); c != "" && c != "none" {
		add("--compression", c)
	} else if p.Compression {
		add("--compression", "zstd")
	}

	pushBool("--enable-exit-node", p.EnableExitNode)
	pushBool("--relay-all-peer-rpc", p.RelayAllPeerRPC)
	pushBool("--proxy-forward-by-system", p.ProxyForwardBySystem)
	if v := trim(p.Socks5); v != "" {
		add("--socks5", v)
	}
	if v := trim(p.RelayNetworkWhite); v != "" {
		add("--relay-network-whitelist", v)
	}
	pushMulti(&args, "--exit-nodes", p.ExitNodes)
	pushMulti(&args, "--manual-routes", p.ManualRoutes)
	pushMulti(&args, "--port-forward", p.PortForwards)

	if p.NoListener {
		args = append(args, "--no-listener")
	} else {
		pushMulti(&args, "--listeners", p.Listeners)
	}

	args = append(args, extra...)

	add("--rpc-portal", "127.0.0.1:15888")
	return args
}

// pushMulti 追加 "--flag v1 v2…"，空列表时不出现。
func pushMulti(args *[]string, flag string, values []string) {
	items := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			items = append(items, v)
		}
	}
	if len(items) == 0 {
		return
	}
	*args = append(*args, flag)
	*args = append(*args, items...)
}

// hasFlag 判断参数里是否出现某个开关。
func hasFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

// hasPair 判断参数里是否出现 "--flag value"。
func hasPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

// countFlag 统计开关出现次数。
func countFlag(args []string, flag string) int {
	n := 0
	for _, arg := range args {
		if arg == flag {
			n++
		}
	}
	return n
}
