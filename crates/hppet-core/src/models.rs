use serde::{Deserialize, Serialize};

/// EasyTier 2.7.1 内置的默认 STUN 列表（UDP）。勾选「在内置默认基础上追加」时，
/// 与用户填写的条目一起显式传给内核——内核本身没有追加参数，`--stun-servers` 是覆盖。
pub const DEFAULT_STUN_SERVERS: [&str; 8] = [
    "stun.easytier.cn:3478",
    "stun.chat.bilibili.com:3478",
    "stun.hot-chilli.net:3478",
    "fwa.lifesizecloud.com:3478",
    "global.turn.twilio.com:3478",
    "turn.cloudflare.com:3478",
    "stun.voip.blackberry.com:3478",
    "stun.radiojar.com:3478",
];

/// EasyTier 2.7.1 内置的默认 IPv6 STUN 列表。
pub const DEFAULT_STUN_V6_SERVERS: [&str; 1] = ["stun-v6.easytier.cn:3478"];

#[derive(Serialize, Deserialize, Clone, Debug)]
#[serde(rename_all = "camelCase", default)]
pub struct Profile {
    pub id: String,
    pub name: String,
    pub network_name: String,
    pub network_secret: String,
    pub ipv4: String,
    pub use_dhcp: bool,
    pub hostname: String,
    pub peers: Vec<String>,
    /// 覆盖内置的 STUN 服务器列表，空表示用内核默认值。
    pub stun_servers: Vec<String>,
    /// IPv6 STUN 服务器列表，空表示用内核默认值。
    pub stun_servers_v6: Vec<String>,
    /// TCP STUN 服务器列表，空表示用内核默认值（或沿用 UDP 列表）。
    pub tcp_stun_servers: Vec<String>,
    /// 把内置默认列表与上面的条目合并后再传给内核，而不是纯覆盖。
    pub stun_append: bool,
    pub proxy_networks: Vec<String>,
    pub port_forwards: Vec<String>,
    pub listeners: Vec<String>,
    pub exit_nodes: Vec<String>,
    pub manual_routes: Vec<String>,
    pub relay_network_whitelist: String,
    pub socks5: String,
    pub multi_thread_count: String,
    pub encryption_algorithm: String,
    pub compression_algo: String,
    pub extra_args: String,

    // 本机信息
    pub enable_ipv6: bool,
    pub no_tun: bool,
    pub bind_device: bool,
    pub accept_dns: bool,
    pub udp_broadcast_relay: bool,
    pub ipv6_public_addr_auto: bool,

    // 连接方式
    pub p2p_only: bool,
    pub disable_p2p: bool,
    pub lazy_p2p: bool,
    pub need_p2p: bool,
    pub disable_tcp_hole_punching: bool,
    pub disable_udp_hole_punching: bool,
    pub disable_sym_hole_punching: bool,
    pub disable_upnp: bool,

    // 连接代理
    pub enable_kcp_proxy: bool,
    pub disable_kcp_input: bool,
    pub enable_quic_proxy: bool,
    pub disable_quic_input: bool,
    pub use_smoltcp: bool,

    // 性能与安全
    pub latency_first: bool,
    pub multi_thread: bool,
    pub private_mode: bool,
    pub disable_encryption: bool,

    // 代理与转发
    pub enable_exit_node: bool,
    pub relay_all_peer_rpc: bool,
    pub proxy_forward_by_system: bool,
    pub no_listener: bool,

    // 兼容旧配置
    pub compression: bool,
    pub created_at: u64,
}

impl Default for Profile {
    fn default() -> Self {
        Self {
            id: String::new(),
            name: "新配置".into(),
            network_name: String::new(),
            network_secret: String::new(),
            ipv4: String::new(),
            use_dhcp: true,
            hostname: String::new(),
            peers: Vec::new(),
            stun_servers: Vec::new(),
            stun_servers_v6: Vec::new(),
            tcp_stun_servers: Vec::new(),
            stun_append: false,
            proxy_networks: Vec::new(),
            port_forwards: Vec::new(),
            listeners: Vec::new(),
            exit_nodes: Vec::new(),
            manual_routes: Vec::new(),
            relay_network_whitelist: String::new(),
            socks5: String::new(),
            multi_thread_count: String::new(),
            encryption_algorithm: String::new(),
            compression_algo: String::new(),
            extra_args: String::new(),
            enable_ipv6: true,
            no_tun: false,
            bind_device: false,
            accept_dns: false,
            udp_broadcast_relay: false,
            ipv6_public_addr_auto: false,
            p2p_only: false,
            disable_p2p: false,
            lazy_p2p: false,
            need_p2p: false,
            disable_tcp_hole_punching: false,
            disable_udp_hole_punching: false,
            disable_sym_hole_punching: false,
            disable_upnp: false,
            enable_kcp_proxy: false,
            disable_kcp_input: false,
            enable_quic_proxy: false,
            disable_quic_input: false,
            use_smoltcp: false,
            latency_first: false,
            multi_thread: true,
            private_mode: true,
            disable_encryption: false,
            enable_exit_node: false,
            relay_all_peer_rpc: false,
            proxy_forward_by_system: false,
            no_listener: false,
            compression: false,
            created_at: 0,
        }
    }
}

fn default_true() -> bool {
    true
}

#[derive(Serialize, Deserialize, Clone, Debug)]
#[serde(rename_all = "camelCase", default)]
pub struct Settings {
    pub core_path: String,
    /// 桌面端内核下载 / 安装目录；为空时回退到数据目录下的 engines
    pub engines_dir: String,
    /// engines_dir 是否是用户自定义目录；false 表示使用默认的 <数据目录>/engines
    pub engines_dir_custom: bool,
    /// Android：退出应用（从最近任务划掉）时是否同时停止 VPN 服务
    pub vpn_follow_app_exit: bool,
    pub android_kernel_path: String,
    pub android_kernel_version: String,
    pub auto_start: bool,
    pub auto_connect: bool,
    /// 开机自启时不显示主窗口，只驻留托盘
    #[serde(default = "default_true")]
    pub silent_start: bool,
    pub minimize_to_tray: bool,
    pub last_profile_id: Option<String>,
    pub peer_refresh_ms: u64,
    /// 上次退出时的窗口尺寸（逻辑像素）；为空用默认 1120 × 780
    pub window_width: Option<f32>,
    pub window_height: Option<f32>,
    pub peer_columns: Vec<String>,
    /// 用户拖拽后的节点顺序（peer id / hostname）
    pub peer_order: Vec<String>,
}

impl Default for Settings {
    fn default() -> Self {
        Self {
            core_path: String::new(),
            engines_dir: String::new(),
            engines_dir_custom: false,
            vpn_follow_app_exit: true,
            android_kernel_path: String::new(),
            android_kernel_version: String::new(),
            auto_start: false,
            auto_connect: false,
            silent_start: true,
            minimize_to_tray: true,
            last_profile_id: None,
            peer_refresh_ms: 5000,
            window_width: None,
            window_height: None,
            peer_order: Vec::new(),
            peer_columns: [
                "ipv4",
                "hostname",
                "cost",
                "latMs",
                "natType",
                "version",
                "tunnelProto",
                "lossRate",
            ]
                .iter()
                .map(|s| s.to_string())
                .collect(),
        }
    }
}

#[derive(Serialize, Clone, Debug, Default)]
#[serde(rename_all = "camelCase")]
pub struct EngineStatus {
    pub running: bool,
    pub starting: bool,
    #[cfg(target_os = "android")]
    pub vpn_recovery: Option<String>,
    #[cfg(target_os = "android")]
    pub vpn_ipv4: String,
    pub pid: Option<u32>,
    pub started_at: Option<u64>,
    pub profile_id: Option<String>,
    pub core_path: String,
    pub logs: Vec<String>,
}

#[derive(Serialize, Clone, Debug, Default)]
#[serde(rename_all = "camelCase")]
pub struct PeerInfo {
    pub id: String,
    pub ipv4: String,
    pub cidr: String,
    pub hostname: String,
    pub cost: String,
    pub lat_ms: String,
    pub loss_rate: String,
    pub rx_bytes: String,
    pub tx_bytes: String,
    pub tunnel_proto: String,
    pub nat_type: String,
    pub version: String,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Bootstrap {
    pub profiles: Vec<Profile>,
    pub settings: Settings,
    pub status: EngineStatus,
    pub autostart: bool,
    pub elevated: bool,
    pub app_version: String,
}
