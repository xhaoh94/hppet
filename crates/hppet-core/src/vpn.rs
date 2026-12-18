use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::models::{PeerInfo, Profile};

/// 传给 Android VPN 服务的启动参数（与旧 Tauri 插件 payload 字段保持一致）。
#[derive(Serialize, Clone, Debug)]
pub struct StartPayload {
    #[serde(rename = "instanceName")]
    pub instance_name: String,
    pub config: String,
    pub ipv4: Option<String>,
    pub ipv6: Option<String>,
    pub routes: Vec<String>,
    pub dns: Vec<String>,
    pub mtu: u32,
    pub title: String,
    pub text: String,
    #[serde(rename = "waitForIpMs")]
    pub wait_for_ip_ms: u64,
    #[serde(rename = "kernelPath")]
    pub kernel_path: Option<String>,
    #[serde(rename = "kernelVersion")]
    pub kernel_version: Option<String>,
    #[serde(rename = "followAppExit")]
    pub follow_app_exit: bool,
}

#[derive(Deserialize, Default, Clone, Debug)]
#[serde(rename_all = "camelCase", default)]
pub struct VpnStatus {
    pub running: bool,
    pub recovery: String,
    pub profile_id: String,
    pub ipv4: String,
}

impl VpnStatus {
    pub fn has_session(&self) -> bool {
        self.running || !self.recovery.is_empty()
    }
}

/// 平台 VPN 能力抽象：桌面端不使用，Android 端由 UI 层（Tauri 插件 / JNI）实现。
#[async_trait::async_trait]
pub trait VpnPlatform: Send + Sync {
    async fn start(&self, payload: &StartPayload) -> Result<(), String>;
    fn stop(&self) -> Result<(), String>;
    fn status(&self) -> VpnStatus;
    fn peers(&self) -> Result<Vec<PeerInfo>, String>;
    async fn export_script(&self, script: &str, copy: bool) -> Result<bool, String>;
    fn set_follow_app_exit(&self, follow: bool) -> Result<(), String>;
    fn service_status(&self) -> Result<Value, String>;
    fn install_service(&self) -> Result<Value, String>;
    fn uninstall_service(&self) -> Result<Value, String>;
    fn restart_service(&self) -> Result<(), String>;
    fn restart(&self) -> Result<(), String>;
}

#[derive(Debug)]
pub struct Prepared {
    pub config: String,
    pub instance_name: String,
    pub ipv4: Option<String>,
    pub routes: Vec<String>,
    pub dns: Vec<String>,
    pub mtu: u32,
}

/// 按配置生成 Android 端 EasyTier TOML 配置与 VPN 启动参数。
pub fn prepare(profile: &Profile) -> Result<Prepared, String> {
    let network_name = profile.network_name.trim();
    if network_name.is_empty() {
        return Err("网络名称不能为空".into());
    }
    if profile.no_tun {
        return Err("Android 版暂不支持无 TUN 模式".into());
    }

    let instance_name = format!("hppet-{}", profile.id);
    let hostname = {
        let value = profile.hostname.trim();
        if value.is_empty() {
            let suffix: String = profile
                .id
                .chars()
                .rev()
                .take(6)
                .collect::<Vec<_>>()
                .into_iter()
                .rev()
                .collect();
            format!("hppet-{suffix}")
        } else {
            value.chars().take(32).collect()
        }
    };

    let ipv4 = if profile.use_dhcp {
        None
    } else {
        let value = profile.ipv4.trim();
        if value.is_empty() {
            return Err("关闭 DHCP 后必须填写虚拟 IPv4".into());
        }
        Some(value.to_string())
    };

    let mut routes: Vec<String> = Vec::new();
    for route in &profile.manual_routes {
        let route = route.trim();
        if !route.is_empty() && !routes.iter().any(|r| r == route) {
            routes.push(route.to_string());
        }
    }

    let mut proxy_network = Vec::new();
    for item in &profile.proxy_networks {
        let item = item.trim();
        if item.is_empty() {
            continue;
        }
        let (cidr, mapped) = match item.split_once("->") {
            Some((left, right)) => (left.trim(), Some(right.trim().to_string())),
            None => (item, None),
        };
        if !cidr.is_empty() {
            // 本机配置的 proxy_network 是“本机要代理出去的 LAN 网段”，
            // 本机直接走物理网络即可，不应加入 VpnService 路由（否则会把自己
            // 的局域网流量绕进 TUN）。其它节点发布的代理网段（包括映射后的
            // mapped 网段）会在运行期从 proxy_cidrs 学习后加入。
            proxy_network.push(ProxyNetworkCfg {
                cidr: cidr.to_string(),
                mapped_cidr: mapped,
            });
        }
    }

    let mut dns = Vec::new();
    if profile.accept_dns {
        dns.push("100.100.100.101".to_string());
        let magic = "100.100.100.101/32".to_string();
        if !routes.iter().any(|r| r == &magic) {
            routes.push(magic);
        }
    }

    if !profile.exit_nodes.is_empty() {
        let route = "0.0.0.0/0".to_string();
        if !routes.iter().any(|r| r == &route) {
            routes.push(route);
        }
    }

    let mut peers = Vec::new();
    for peer in &profile.peers {
        let uri = peer.trim();
        if !uri.is_empty() {
            peers.push(PeerCfg {
                uri: uri.to_string(),
            });
        }
    }

    let mut port_forward = Vec::new();
    for rule in &profile.port_forwards {
        let rule = rule.trim();
        if rule.is_empty() {
            continue;
        }
        let (proto, rest) = rule
            .split_once("://")
            .ok_or_else(|| format!("端口转发格式错误：{rule}"))?;
        let (bind, dst) = rest
            .split_once('/')
            .ok_or_else(|| format!("端口转发格式错误：{rule}"))?;
        port_forward.push(PortForwardCfg {
            bind_addr: bind.trim().to_string(),
            dst_addr: dst.trim().to_string(),
            proto: proto.trim().to_string(),
        });
    }

    let listeners = if profile.no_listener {
        Some(Vec::new())
    } else {
        let list: Vec<String> = profile
            .listeners
            .iter()
            .map(|item| item.trim())
            .filter(|item| !item.is_empty())
            .map(ToString::to_string)
            .collect();
        if list.is_empty() { None } else { Some(list) }
    };

    // 内核的 stun_servers 是覆盖语义；勾选「追加」时把内置默认一起写进配置。
    let stun_list = |servers: &[String], defaults: &[&str], append: bool| -> Option<Vec<String>> {
        let mut list: Vec<String> = Vec::new();
        if append {
            list.extend(defaults.iter().map(|server| (*server).to_string()));
        }
        for server in servers {
            let server = server.trim();
            if !server.is_empty() && !list.iter().any(|entry| entry == server) {
                list.push(server.to_string());
            }
        }
        if list.is_empty() { None } else { Some(list) }
    };
    let stun_servers = stun_list(
        &profile.stun_servers,
        &crate::models::DEFAULT_STUN_SERVERS,
        profile.stun_append,
    );
    let stun_servers_v6 = stun_list(
        &profile.stun_servers_v6,
        &crate::models::DEFAULT_STUN_V6_SERVERS,
        profile.stun_append,
    );
    let tcp_stun_servers = stun_list(&profile.tcp_stun_servers, &[], false);

    let exit_nodes: Vec<String> = profile
        .exit_nodes
        .iter()
        .map(|item| item.trim())
        .filter(|item| !item.is_empty())
        .map(ToString::to_string)
        .collect();

    let socks5_proxy = normalize_socks5(&profile.socks5)?;

    let flags = FlagsCfg {
        no_tun: Some(false),
        enable_encryption: Some(!profile.disable_encryption),
        enable_ipv6: Some(profile.enable_ipv6),
        mtu: Some(1300),
        latency_first: Some(profile.latency_first),
        enable_exit_node: Some(profile.enable_exit_node),
        use_smoltcp: Some(profile.use_smoltcp),
        relay_network_whitelist: non_empty(&profile.relay_network_whitelist),
        disable_p2p: Some(profile.disable_p2p),
        relay_all_peer_rpc: Some(profile.relay_all_peer_rpc),
        disable_udp_hole_punching: Some(profile.disable_udp_hole_punching),
        multi_thread: Some(profile.multi_thread),
        bind_device: Some(false),
        enable_kcp_proxy: Some(profile.enable_kcp_proxy),
        disable_kcp_input: Some(profile.disable_kcp_input),
        proxy_forward_by_system: Some(profile.proxy_forward_by_system),
        accept_dns: Some(profile.accept_dns),
        private_mode: Some(profile.private_mode),
        enable_quic_proxy: Some(profile.enable_quic_proxy),
        disable_quic_input: Some(profile.disable_quic_input),
        multi_thread_count: profile.multi_thread_count.trim().parse::<u32>().ok(),
        encryption_algorithm: non_empty(&profile.encryption_algorithm),
        disable_sym_hole_punching: Some(profile.disable_sym_hole_punching),
        p2p_only: Some(profile.p2p_only),
        disable_tcp_hole_punching: Some(profile.disable_tcp_hole_punching),
        lazy_p2p: Some(profile.lazy_p2p),
        need_p2p: Some(profile.need_p2p),
        disable_upnp: Some(profile.disable_upnp),
        enable_udp_broadcast_relay: Some(false),
    };

    let config = EtConfig {
        instance_name: instance_name.clone(),
        hostname: Some(hostname),
        ipv4: ipv4.clone(),
        dhcp: if profile.use_dhcp { Some(true) } else { None },
        ipv6_public_addr_auto: if profile.ipv6_public_addr_auto {
            Some(true)
        } else {
            None
        },
        network_identity: NetworkIdentityCfg {
            network_name: network_name.to_string(),
            network_secret: non_empty(&profile.network_secret),
        },
        listeners,
        stun_servers,
        stun_servers_v6,
        tcp_stun_servers,
        routes: if routes.is_empty() {
            None
        } else {
            Some(routes.clone())
        },
        exit_nodes: if exit_nodes.is_empty() {
            None
        } else {
            Some(exit_nodes)
        },
        socks5_proxy,
        peer: peers,
        proxy_network,
        port_forward,
        flags,
    };

    let toml = toml::to_string(&config).map_err(|e| format!("生成 EasyTier 配置失败：{e}"))?;

    Ok(Prepared {
        config: toml,
        instance_name,
        ipv4,
        routes,
        dns,
        mtu: 1300,
    })
}

/// 组装 Android VPN 启动 payload：配置生成在 core，平台层只负责转发给 VPN 服务。
pub fn build_start_payload(
    profile: &Profile,
    kernel_path: &str,
    kernel_version: &str,
    follow_app_exit: bool,
) -> Result<StartPayload, String> {
    let prepared = prepare(profile)?;
    Ok(StartPayload {
        instance_name: prepared.instance_name,
        config: prepared.config,
        ipv4: prepared.ipv4,
        ipv6: None,
        routes: prepared.routes,
        dns: prepared.dns,
        mtu: prepared.mtu,
        title: format!("hppet · {}", profile.name),
        text: "组网运行中".into(),
        wait_for_ip_ms: 3_000,
        kernel_path: Some(kernel_path.to_string()),
        kernel_version: (!kernel_version.trim().is_empty()).then(|| kernel_version.to_string()),
        follow_app_exit,
    })
}

fn non_empty(value: &str) -> Option<String> {
    let value = value.trim();
    if value.is_empty() {
        None
    } else {
        Some(value.to_string())
    }
}

fn normalize_socks5(value: &str) -> Result<Option<String>, String> {
    let value = value.trim();
    if value.is_empty() {
        return Ok(None);
    }
    if value.starts_with("socks5://") {
        return Ok(Some(value.to_string()));
    }
    let port: u16 = value
        .parse()
        .map_err(|_| format!("Socks5 端口格式错误：{value}"))?;
    Ok(Some(format!("socks5://0.0.0.0:{port}")))
}

/// 解析 Android VPN 服务返回的组网信息 JSON 为节点列表。
pub fn parse_peers(raw: &str) -> Result<Vec<PeerInfo>, String> {
    let root: Value = serde_json::from_str(raw).map_err(|e| format!("解析组网信息失败：{e}"))?;
    let root = root.get("map").cloned().unwrap_or(root);
    let Some(table) = root.as_object() else {
        // 实例信息短暂为空（重建 / RPC 忙）时返回空列表，前端会保留上一份数据
        return Ok(Vec::new());
    };
    let Some((_name, info)) = table.iter().next() else {
        return Ok(Vec::new());
    };

    let mut out = Vec::new();

    if let Some(node) = info.get("my_node_info") {
        let ipv4 = json_ipv4(node.get("virtual_ipv4"));
        out.push(PeerInfo {
            id: json_id(node.get("peer_id")),
            cidr: json_cidr(node.get("virtual_ipv4")),
            ipv4,
            hostname: json_str(node, "hostname"),
            cost: "Local".into(),
            lat_ms: "-".into(),
            loss_rate: "-".into(),
            rx_bytes: "-".into(),
            tx_bytes: "-".into(),
            tunnel_proto: "-".into(),
            nat_type: nat_name_value(node.get("stun_info").and_then(|v| v.get("udp_nat_type"))),
            version: json_str(node, "version"),
        });
    }

    if let Some(pairs) = info.get("peer_route_pairs").and_then(|v| v.as_array()) {
        for pair in pairs {
            let route = pair.get("route").unwrap_or(&Value::Null);
            let peer = pair.get("peer").unwrap_or(&Value::Null);
            let ipv4 = json_ipv4(route.get("ipv4_addr"));
            let hostname = json_str(route, "hostname");
            if ipv4.is_empty() && hostname.is_empty() {
                continue;
            }
            let cost = json_u64(route.get("cost"));
            let (lat_ms, loss_rate, rx_bytes, tx_bytes, tunnel_proto) = peer_stats(peer);
            out.push(PeerInfo {
                id: json_id(route.get("peer_id").or_else(|| peer.get("peer_id"))),
                cidr: json_cidr(route.get("ipv4_addr")),
                ipv4,
                hostname,
                cost: match cost {
                    0 => "Local".into(),
                    1 => "p2p".into(),
                    n => format!("relay({n})"),
                },
                lat_ms,
                loss_rate,
                rx_bytes,
                tx_bytes,
                tunnel_proto,
                nat_type: nat_name_value(
                    route.get("stun_info").and_then(|v| v.get("udp_nat_type")),
                ),
                version: json_str(route, "version"),
            });
        }
    }

    Ok(out)
}

fn json_str(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(|v| v.as_str())
        .unwrap_or_default()
        .to_string()
}

fn json_id(value: Option<&Value>) -> String {
    let id = json_u64(value);
    if id == 0 {
        String::new()
    } else {
        id.to_string()
    }
}

fn json_u64(value: Option<&Value>) -> u64 {
    value
        .and_then(|v| v.as_u64().or_else(|| v.as_str().and_then(|s| s.parse().ok())))
        .unwrap_or(0)
}

fn json_f64(value: Option<&Value>) -> f64 {
    value
        .and_then(|v| v.as_f64().or_else(|| v.as_str().and_then(|s| s.parse().ok())))
        .unwrap_or(0.0)
}

fn addr_to_ipv4(addr: u64) -> String {
    format!(
        "{}.{}.{}.{}",
        (addr >> 24) & 0xff,
        (addr >> 16) & 0xff,
        (addr >> 8) & 0xff,
        addr & 0xff
    )
}

fn json_ipv4(value: Option<&Value>) -> String {
    let Some(value) = value else {
        return String::new();
    };
    let addr = value
        .get("address")
        .and_then(|v| v.get("addr"))
        .map(|v| json_u64(Some(v)))
        .unwrap_or(0);
    if addr == 0 {
        String::new()
    } else {
        addr_to_ipv4(addr)
    }
}

fn json_cidr(value: Option<&Value>) -> String {
    let Some(value) = value else {
        return String::new();
    };
    let ip = json_ipv4(Some(value));
    if ip.is_empty() {
        return String::new();
    }
    let prefix = value
        .get("network_length")
        .map(|v| json_u64(Some(v)))
        .unwrap_or(24);
    format!("{ip}/{prefix}")
}

fn peer_stats(peer: &Value) -> (String, String, String, String, String) {
    let Some(conns) = peer.get("conns").and_then(|v| v.as_array()) else {
        return ("-".into(), "-".into(), "-".into(), "-".into(), "-".into());
    };
    let mut latency: Option<f64> = None;
    let mut loss: Option<f64> = None;
    let mut rx: f64 = 0.0;
    let mut tx: f64 = 0.0;
    let mut proto = String::new();

    for conn in conns {
        if let Some(stats) = conn.get("stats") {
            let us = json_f64(stats.get("latency_us"));
            if us > 0.0 {
                let ms = us / 1000.0;
                latency = Some(latency.map_or(ms, |old| old.min(ms)));
            }
            rx += json_f64(stats.get("rx_bytes"));
            tx += json_f64(stats.get("tx_bytes"));
        }
        if let Some(value) = conn.get("loss_rate") {
            let value = json_f64(Some(value));
            loss = Some(loss.map_or(value, |old| old.max(value)));
        }
        if proto.is_empty() {
            if let Some(tunnel) = conn.get("tunnel") {
                if let Some(kind) = tunnel.get("tunnel_type").and_then(|v| v.as_str()) {
                    proto = kind
                        .split("://")
                        .next()
                        .unwrap_or(kind)
                        .trim_end_matches('6')
                        .to_string();
                }
            }
        }
    }

    (
        latency.map(|v| format!("{v:.2}")).unwrap_or_else(|| "-".into()),
        loss.map(|v| format!("{:.1}%", v * 100.0))
            .unwrap_or_else(|| "-".into()),
        if rx > 0.0 { human_bytes(rx) } else { "-".into() },
        if tx > 0.0 { human_bytes(tx) } else { "-".into() },
        if proto.is_empty() { "-".into() } else { proto },
    )
}

fn human_bytes(value: f64) -> String {
    const UNITS: [&str; 4] = ["B", "KB", "MB", "GB"];
    let mut value = value;
    let mut unit = 0;
    while value >= 1024.0 && unit < UNITS.len() - 1 {
        value /= 1024.0;
        unit += 1;
    }
    if unit == 0 {
        format!("{value:.0} B")
    } else {
        format!("{value:.1} {}", UNITS[unit])
    }
}

fn nat_name_value(value: Option<&Value>) -> String {
    if let Some(text) = value.and_then(|v| v.as_str()) {
        if !text.is_empty() {
            return text.to_string();
        }
    }
    nat_name(json_u64(value))
}

fn nat_name(value: u64) -> String {
    match value {
        1 => "OpenInternet",
        2 => "NoPAT",
        3 => "FullCone",
        4 => "Restricted",
        5 => "PortRestricted",
        6 => "Symmetric",
        7 => "SymUdpFirewall",
        8 => "SymmetricEasyInc",
        9 => "SymmetricEasyDec",
        _ => "Unknown",
    }
    .to_string()
}

#[derive(Serialize)]
struct EtConfig {
    instance_name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    hostname: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    ipv4: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    dhcp: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    ipv6_public_addr_auto: Option<bool>,
    network_identity: NetworkIdentityCfg,
    #[serde(skip_serializing_if = "Option::is_none")]
    listeners: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    stun_servers: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    stun_servers_v6: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    tcp_stun_servers: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    routes: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    exit_nodes: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    socks5_proxy: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    peer: Vec<PeerCfg>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    proxy_network: Vec<ProxyNetworkCfg>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    port_forward: Vec<PortForwardCfg>,
    flags: FlagsCfg,
}

#[derive(Serialize)]
struct NetworkIdentityCfg {
    network_name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    network_secret: Option<String>,
}

#[derive(Serialize)]
struct PeerCfg {
    uri: String,
}

#[derive(Serialize)]
struct ProxyNetworkCfg {
    cidr: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    mapped_cidr: Option<String>,
}

#[derive(Serialize)]
struct PortForwardCfg {
    bind_addr: String,
    dst_addr: String,
    proto: String,
}

#[derive(Serialize)]
struct FlagsCfg {
    #[serde(skip_serializing_if = "Option::is_none")]
    no_tun: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    enable_encryption: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    enable_ipv6: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    mtu: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    latency_first: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    enable_exit_node: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    use_smoltcp: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    relay_network_whitelist: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_p2p: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    relay_all_peer_rpc: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_udp_hole_punching: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    multi_thread: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    bind_device: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    enable_kcp_proxy: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_kcp_input: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    proxy_forward_by_system: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    accept_dns: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    private_mode: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    enable_quic_proxy: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_quic_input: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    multi_thread_count: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    encryption_algorithm: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_sym_hole_punching: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    p2p_only: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_tcp_hole_punching: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    lazy_p2p: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    need_p2p: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    disable_upnp: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    enable_udp_broadcast_relay: Option<bool>,
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_profile() -> Profile {
        let mut profile = Profile::default();
        profile.id = "p123".into();
        profile.name = "我的配置".into();
        profile.network_name = "net".into();
        profile.network_secret = " sec ".into();
        profile.use_dhcp = false;
        profile.ipv4 = "10.0.0.2".into();
        profile.hostname = " host ".into();
        profile.peers = vec!["tcp://a:1".into()];
        profile.listeners = vec!["tcp://0.0.0.0:11010".into()];
        profile.manual_routes = vec!["10.1.0.0/24".into(), "10.1.0.0/24".into()];
        profile.exit_nodes = vec!["node1".into()];
        profile.accept_dns = true;
        profile.socks5 = "1080".into();
        profile.port_forwards = vec!["tcp://127.0.0.1:8080/10.0.0.5:80".into()];
        profile.encryption_algorithm = "aes-gcm".into();
        profile.multi_thread_count = "4".into();
        profile
    }

    #[test]
    fn prepare_generates_toml_and_payload() {
        let profile = sample_profile();
        let prepared = prepare(&profile).unwrap();
        assert_eq!(prepared.instance_name, "hppet-p123");
        assert!(prepared.config.contains("instance_name = \"hppet-p123\""));
        assert!(prepared.config.contains("network_name = \"net\""));
        assert!(prepared.config.contains("network_secret = \"sec\""));
        assert!(prepared.config.contains("ipv4 = \"10.0.0.2\""));
        assert!(prepared.config.contains("hostname = \"host\""));
        assert!(prepared.config.contains("mtu = 1300"));
        assert!(prepared
            .config
            .contains("socks5_proxy = \"socks5://0.0.0.0:1080\""));
        assert!(prepared.config.contains("encryption_algorithm = \"aes-gcm\""));
        assert!(prepared.config.contains("multi_thread_count = 4"));
        assert!(prepared.config.contains("bind_addr = \"127.0.0.1:8080\""));
        assert!(prepared.routes.contains(&"10.1.0.0/24".to_string()));
        assert!(prepared.routes.contains(&"100.100.100.101/32".to_string()));
        assert!(prepared.routes.contains(&"0.0.0.0/0".to_string()));
        assert_eq!(
            prepared
                .routes
                .iter()
                .filter(|route| *route == "10.1.0.0/24")
                .count(),
            1
        );
        assert_eq!(prepared.dns, vec!["100.100.100.101".to_string()]);

        let payload = build_start_payload(&profile, "/k/core", "2.6.1", true).unwrap();
        assert_eq!(payload.instance_name, "hppet-p123");
        assert_eq!(payload.title, "hppet · 我的配置");
        assert_eq!(payload.kernel_path.as_deref(), Some("/k/core"));
        assert_eq!(payload.kernel_version.as_deref(), Some("2.6.1"));
        assert!(payload.follow_app_exit);
        assert_eq!(payload.mtu, 1300);

        let empty_version = build_start_payload(&profile, "/k/core", "  ", false).unwrap();
        assert!(empty_version.kernel_version.is_none());
        assert!(!empty_version.follow_app_exit);
    }

    #[test]
    fn prepare_validates_inputs() {
        let mut profile = sample_profile();
        profile.network_name.clear();
        assert_eq!(prepare(&profile).unwrap_err(), "网络名称不能为空");

        let mut profile = sample_profile();
        profile.no_tun = true;
        assert!(prepare(&profile).unwrap_err().contains("无 TUN 模式"));

        let mut profile = sample_profile();
        profile.ipv4 = " ".into();
        assert!(prepare(&profile).unwrap_err().contains("虚拟 IPv4"));

        let mut profile = sample_profile();
        profile.port_forwards = vec!["bad".into()];
        assert!(prepare(&profile).unwrap_err().contains("端口转发格式错误"));

        let mut profile = sample_profile();
        profile.socks5 = "notaport".into();
        assert!(prepare(&profile).unwrap_err().contains("Socks5 端口格式错误"));
    }

    #[test]
    fn parse_peers_maps_fields() {
        let raw = r#"{"map":{"inst":{"my_node_info":{"peer_id":1,"virtual_ipv4":{"address":{"addr":167772161},"network_length":24},"hostname":"me","version":"2.6.0","stun_info":{"udp_nat_type":3}},"peer_route_pairs":[{"route":{"peer_id":2,"ipv4_addr":{"address":{"addr":167772162},"network_length":24},"hostname":"peer2","cost":1,"version":"2.6.0"},"peer":{"conns":[{"stats":{"latency_us":1500,"rx_bytes":2048,"tx_bytes":0},"loss_rate":0.01,"tunnel":{"tunnel_type":"udp://x"}}]}}]}}}"#;
        let peers = parse_peers(raw).unwrap();
        assert_eq!(peers.len(), 2);
        assert_eq!(peers[0].ipv4, "10.0.0.1");
        assert_eq!(peers[0].cidr, "10.0.0.1/24");
        assert_eq!(peers[0].cost, "Local");
        assert_eq!(peers[0].nat_type, "FullCone");
        assert_eq!(peers[1].ipv4, "10.0.0.2");
        assert_eq!(peers[1].cost, "p2p");
        assert_eq!(peers[1].lat_ms, "1.50");
        assert_eq!(peers[1].loss_rate, "1.0%");
        assert_eq!(peers[1].rx_bytes, "2.0 KB");
        assert_eq!(peers[1].tx_bytes, "-");
        assert_eq!(peers[1].tunnel_proto, "udp");
    }

    #[test]
    fn parse_peers_tolerates_empty_payloads() {
        assert!(parse_peers("{}").unwrap().is_empty());
        assert!(parse_peers("[]").unwrap().is_empty());
        assert!(parse_peers("bad").unwrap_err().contains("解析组网信息失败"));
    }
}
