#![cfg(target_os = "android")]

use serde::{Deserialize, Serialize};
use serde_json::Value;
use tauri::plugin::{Builder, PluginHandle, TauriPlugin};
use tauri::{AppHandle, Manager, Runtime, Wry};

use crate::commands::PeerInfo;
use crate::models::Profile;

pub struct VpnHandle<R: Runtime> {
    handle: PluginHandle<R>,
}

pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new("vpn")
        .setup(|app, api| {
            let handle = api.register_android_plugin("com.ylk.hppet.vpn", "VpnPlugin")?;
            app.manage(VpnHandle::<R> { handle });
            Ok(())
        })
        .build()
}

#[derive(Serialize)]
struct StartPayload {
    #[serde(rename = "instanceName")]
    instance_name: String,
    config: String,
    ipv4: Option<String>,
    ipv6: Option<String>,
    routes: Vec<String>,
    dns: Vec<String>,
    mtu: u32,
    title: String,
    text: String,
    #[serde(rename = "waitForIpMs")]
    wait_for_ip_ms: u64,
    #[serde(rename = "kernelPath")]
    kernel_path: Option<String>,
    #[serde(rename = "kernelVersion")]
    kernel_version: Option<String>,
    #[serde(rename = "followAppExit")]
    follow_app_exit: bool,
}

#[derive(Deserialize, Default)]
struct StartResponse {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    ipv4: Option<String>,
}

#[derive(Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
pub struct StatusResponse {
    pub running: bool,
    pub recovery: String,
    pub profile_id: String,
    pub ipv4: String,
}

impl StatusResponse {
    pub fn has_session(&self) -> bool {
        self.running || !self.recovery.is_empty()
    }
}

#[derive(Deserialize, Default)]
struct InfoResponse {
    #[serde(default)]
    info: Option<String>,
}

fn plugin(app: &AppHandle) -> Result<tauri::State<'_, VpnHandle<Wry>>, String> {
    app.try_state::<VpnHandle<Wry>>()
        .ok_or_else(|| "VPN 插件尚未初始化".to_string())
}

pub async fn start(app: &AppHandle, profile: &Profile, kernel_path: Option<&str>) -> Result<(), String> {
    let prepared = prepare(profile)?;
    let handle = plugin(app)?;
    let (follow_app_exit, version) = {
        let state = app.state::<crate::commands::AppState>();
        let store = state.store.lock().map_err(|_| "读取配置失败")?;
        let settings = &store.settings;
        (settings.vpn_follow_app_exit, settings.android_kernel_version.clone())
    };
    let payload = StartPayload {
        instance_name: prepared.instance_name.clone(),
        config: prepared.config,
        ipv4: prepared.ipv4,
        ipv6: None,
        routes: prepared.routes,
        dns: prepared.dns,
        mtu: prepared.mtu,
        title: format!("hppet · {}", profile.name),
        text: "组网运行中".into(),
        wait_for_ip_ms: 30_000,
        kernel_path: kernel_path.map(|path| path.to_string()),
        kernel_version: (!version.trim().is_empty()).then_some(version),
        follow_app_exit,
    };
    let response: StartResponse = handle
        .handle
        .run_mobile_plugin_async("start", payload)
        .await
        .map_err(|e| format!("启动安卓 VPN 失败：{e}"))?;
    if !response.ok {
        return Err(response
            .ipv4
            .unwrap_or_else(|| "安卓 VPN 启动失败".into()));
    }
    Ok(())
}

pub fn restart_service(app: &AppHandle) -> Result<(), String> {
    let handle = plugin(app)?;
    let _: Value = handle
        .handle
        .run_mobile_plugin("restartService", serde_json::json!({}))
        .map_err(|e| format!("重启 VPN 服务组件失败：{e}"))?;
    Ok(())
}

pub fn restart(app: &AppHandle) -> Result<(), String> {
    let handle = plugin(app)?;
    let _: Value = handle
        .handle
        .run_mobile_plugin("restart", serde_json::json!({}))
        .map_err(|e| format!("重启应用失败：{e}"))?;
    Ok(())
}

pub async fn export_script(app: &AppHandle, script: String, copy: bool) -> Result<bool, String> {
    let result: Value = plugin(app)?.handle
        .run_mobile_plugin_async("exportScript", serde_json::json!({ "script": script, "copy": copy }))
        .await
        .map_err(|e| format!("导出脚本失败：{e}"))?;
    Ok(result["ok"].as_bool().unwrap_or(false))
}

pub fn stop(app: &AppHandle) -> Result<(), String> {
    let handle = plugin(app)?;
    let _: Value = handle
        .handle
        .run_mobile_plugin("stop", serde_json::json!({}))
        .map_err(|e| format!("停止安卓 VPN 失败：{e}"))?;
    Ok(())
}

pub fn status(app: &AppHandle) -> StatusResponse {
    let Ok(handle) = plugin(app) else {
        return StatusResponse::default();
    };
    handle
        .handle
        .run_mobile_plugin::<StatusResponse>("status", serde_json::json!({}))
        .unwrap_or_default()
}

pub fn collect_info(app: &AppHandle) -> Result<String, String> {
    let handle = plugin(app)?;
    let response: InfoResponse = handle
        .handle
        .run_mobile_plugin("info", serde_json::json!({}))
        .map_err(|e| format!("读取组网信息失败：{e}"))?;
    Ok(response.info.unwrap_or_else(|| "{}".into()))
}

/// 同步当前会话的退出策略，不启动空闲服务。
pub fn set_follow_app_exit(app: &AppHandle, follow: bool) -> Result<(), String> {
    let handle = plugin(app)?;
    let _: Value = handle
        .handle
        .run_mobile_plugin("setFollowAppExit", serde_json::json!({ "value": follow }))
        .map_err(|e| format!("同步 VPN 服务设置失败：{e}"))?;
    Ok(())
}

/// 独立服务包的安装/版本/运行状态。
pub fn service_status(app: &AppHandle) -> Result<Value, String> {
    let handle = plugin(app)?;
    handle
        .handle
        .run_mobile_plugin("serviceStatus", serde_json::json!({}))
        .map_err(|e| format!("读取 VPN 服务组件状态失败：{e}"))
}

/// 打开内置服务包的系统安装器。
pub fn install_service(app: &AppHandle) -> Result<Value, String> {
    let handle = plugin(app)?;
    handle
        .handle
        .run_mobile_plugin("installService", serde_json::json!({}))
        .map_err(|e| format!("打开 VPN 服务组件安装器失败：{e}"))
}

/// 打开服务包的系统卸载确认页。
pub fn uninstall_service(app: &AppHandle) -> Result<Value, String> {
    let handle = plugin(app)?;
    handle
        .handle
        .run_mobile_plugin("uninstallService", serde_json::json!({}))
        .map_err(|e| format!("打开 VPN 服务组件卸载页失败：{e}"))
}

struct Prepared {
    config: String,
    instance_name: String,
    ipv4: Option<String>,
    routes: Vec<String>,
    dns: Vec<String>,
    mtu: u32,
}

fn prepare(profile: &Profile) -> Result<Prepared, String> {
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

pub fn peers(app: &AppHandle) -> Result<Vec<PeerInfo>, String> {
    let raw = collect_info(app)?;
    let root: Value = serde_json::from_str(&raw).map_err(|e| format!("解析组网信息失败：{e}"))?;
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