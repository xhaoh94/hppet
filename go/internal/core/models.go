package core

import "hppet/internal/remote"

const qqLiveUDPSTUN = "stun.qqlive.qq.com:8000"

// DefaultSTUNServers 是客户端在勾选「在内置默认基础上追加」时使用的 UDP 列表。
// 未勾选且列表留空时，由内核自行选择默认服务器。
var DefaultSTUNServers = []string{
	"stun.easytier.cn:3478",
	"stun.chat.bilibili.com:3478",
	"stun.hot-chilli.net:3478",
	"fwa.lifesizecloud.com:3478",
	"global.turn.twilio.com:3478",
	"turn.cloudflare.com:3478",
	"stun.voip.blackberry.com:3478",
	"stun.radiojar.com:3478",
	qqLiveUDPSTUN,
}

// DefaultSTUNV6Servers 是 EasyTier 2.7.1 内置的默认 IPv6 STUN 列表。
var DefaultSTUNV6Servers = []string{"stun-v6.easytier.cn:3478"}

// Profile 是一个组网配置，JSON 字段与 Rust 版完全一致（camelCase）。
type Profile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	NetworkName string `json:"networkName"`
	// NetworkSecret 是组网密钥。
	NetworkSecret string   `json:"networkSecret"`
	IPv4          string   `json:"ipv4"`
	UseDHCP       bool     `json:"useDhcp"`
	Hostname      string   `json:"hostname"`
	Peers         []string `json:"peers"`
	// STUNServers 覆盖内置的 STUN 服务器列表，空表示用内核默认值。
	STUNServers []string `json:"stunServers"`
	// STUNServersV6 是 IPv6 STUN 服务器列表，空表示用内核默认值。
	STUNServersV6 []string `json:"stunServersV6"`
	// TCPSTUNServers 是 TCP STUN 服务器列表。
	TCPSTUNServers []string `json:"tcpStunServers"`
	// STUNAppend 把内置默认列表与上面的条目合并后再传给内核，而不是纯覆盖。
	STUNAppend        bool     `json:"stunAppend"`
	ProxyNetworks     []string `json:"proxyNetworks"`
	PortForwards      []string `json:"portForwards"`
	Listeners         []string `json:"listeners"`
	ExitNodes         []string `json:"exitNodes"`
	ManualRoutes      []string `json:"manualRoutes"`
	RelayNetworkWhite string   `json:"relayNetworkWhitelist"`
	Socks5            string   `json:"socks5"`
	MultiThreadCount  string   `json:"multiThreadCount"`
	EncryptionAlgo    string   `json:"encryptionAlgorithm"`
	CompressionAlgo   string   `json:"compressionAlgo"`
	ExtraArgs         string   `json:"extraArgs"`

	// 本机信息
	EnableIPv6         bool `json:"enableIpv6"`
	NoTun              bool `json:"noTun"`
	BindDevice         bool `json:"bindDevice"`
	AcceptDNS          bool `json:"acceptDns"`
	UDPBroadcastRelay  bool `json:"udpBroadcastRelay"`
	IPv6PublicAddrAuto bool `json:"ipv6PublicAddrAuto"`

	// 连接方式
	P2POnly                bool `json:"p2pOnly"`
	DisableP2P             bool `json:"disableP2p"`
	LazyP2P                bool `json:"lazyP2p"`
	NeedP2P                bool `json:"needP2p"`
	DisableTCPHolePunching bool `json:"disableTcpHolePunching"`
	DisableUDPHolePunching bool `json:"disableUdpHolePunching"`
	DisableSymHolePunching bool `json:"disableSymHolePunching"`
	DisableUPnP            bool `json:"disableUpnp"`

	// 连接代理
	EnableKCPProxy   bool `json:"enableKcpProxy"`
	DisableKCPInput  bool `json:"disableKcpInput"`
	EnableQUICProxy  bool `json:"enableQuicProxy"`
	DisableQUICInput bool `json:"disableQuicInput"`
	UseSmoltcp       bool `json:"useSmoltcp"`

	// 性能与安全
	LatencyFirst      bool `json:"latencyFirst"`
	MultiThread       bool `json:"multiThread"`
	PrivateMode       bool `json:"privateMode"`
	DisableEncryption bool `json:"disableEncryption"`

	// 代理与转发
	EnableExitNode       bool `json:"enableExitNode"`
	RelayAllPeerRPC      bool `json:"relayAllPeerRpc"`
	ProxyForwardBySystem bool `json:"proxyForwardBySystem"`
	NoListener           bool `json:"noListener"`

	// 兼容旧配置
	Compression bool   `json:"compression"`
	CreatedAt   uint64 `json:"createdAt"`
}

// DefaultProfile 返回与 Rust 版一致的默认配置。
func DefaultProfile() Profile {
	return Profile{
		Name:           "新配置",
		UseDHCP:        true,
		EnableIPv6:     true,
		MultiThread:    true,
		PrivateMode:    true,
		Peers:          []string{},
		STUNServers:    []string{},
		STUNServersV6:  []string{},
		TCPSTUNServers: []string{},
		ProxyNetworks:  []string{},
		PortForwards:   []string{},
		Listeners:      []string{},
		ExitNodes:      []string{},
		ManualRoutes:   []string{},
	}
}

// Settings 是应用设置，字段与 Rust 版一致。
type Settings struct {
	// VPNFollowAppExit 是 Android：退出应用时是否同时停止 VPN 服务。
	VPNFollowAppExit  bool                          `json:"vpnFollowAppExit"`
	AutoStart         bool                          `json:"autoStart"`
	AutoConnect       bool                          `json:"autoConnect"`
	SilentStart       bool                          `json:"silentStart"`
	MinimizeToTray    bool                          `json:"minimizeToTray"`
	LastProfileID     *string                       `json:"lastProfileId"`
	WindowWidth       *float64                      `json:"windowWidth"`
	WindowHeight      *float64                      `json:"windowHeight"`
	PeerColumns       []string                      `json:"peerColumns"`
	RemoteCredential  []byte                        `json:"remoteCredential,omitempty"` // OS-specific sealed registration only
	RemoteListen      *remote.ListenScope           `json:"remoteListen,omitempty"`
	RemoteQuality     *remote.Quality               `json:"remoteQuality,omitempty"`
	RemoteFPSMigrated bool                          `json:"remoteFpsMigrated,omitempty"`
	RemoteRecent      map[string]int64              `json:"remoteRecent,omitempty"`
	RemoteDevices     map[string]remote.DevicePrefs `json:"remoteDevices,omitempty"`
	RemoteClipboard   bool                          `json:"remoteClipboard,omitempty"`
	RemotePrivacy     bool                          `json:"remotePrivacy,omitempty"`
	RemoteUnlock      bool                          `json:"remoteUnlock,omitempty"`
	RemoteLockAfter   bool                          `json:"remoteLockAfter,omitempty"`
	// PeerOrder 是用户拖拽后的节点顺序（peer id / hostname）。
	PeerOrder []string `json:"peerOrder"`
}

// DefaultSettings 返回与 Rust 版一致的默认设置。
func DefaultSettings() Settings {
	return Settings{
		VPNFollowAppExit: true,
		AutoStart:        false,
		AutoConnect:      false,
		SilentStart:      true,
		MinimizeToTray:   true,
		PeerColumns: []string{
			"ipv4", "hostname", "cost", "latMs",
			"natType", "version", "tunnelProto", "lossRate",
		},
		PeerOrder: []string{},
	}
}

// EngineStatus 是内核运行状态。
type EngineStatus struct {
	Unavailable bool     `json:"-"` // 临时查询失败，不能据此判定会话已停止
	Running     bool     `json:"running"`
	Starting    bool     `json:"starting"`
	VPNRecovery string   `json:"vpnRecovery,omitempty"`
	VPNIPv4     string   `json:"vpnIpv4,omitempty"`
	PID         *uint32  `json:"pid"`
	StartedAt   *uint64  `json:"startedAt"`
	ProfileID   *string  `json:"profileId"`
	CorePath    string   `json:"corePath"`
	Logs        []string `json:"logs"`
}

// PeerInfo 是一个已组网节点。
type PeerInfo struct {
	ID          string `json:"id"`
	IPv4        string `json:"ipv4"`
	CIDR        string `json:"cidr"`
	Hostname    string `json:"hostname"`
	Cost        string `json:"cost"`
	LatMs       string `json:"latMs"`
	LossRate    string `json:"lossRate"`
	RxBytes     string `json:"rxBytes"`
	TxBytes     string `json:"txBytes"`
	TunnelProto string `json:"tunnelProto"`
	NatType     string `json:"natType"`
	Version     string `json:"version"`
}

// Bootstrap 是启动时一次性返回给界面的数据。
type Bootstrap struct {
	Profiles   []Profile    `json:"profiles"`
	Settings   Settings     `json:"settings"`
	Status     EngineStatus `json:"status"`
	AutoStart  bool         `json:"autostart"`
	Elevated   bool         `json:"elevated"`
	AppVersion string       `json:"appVersion"`
}
