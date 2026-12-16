use std::collections::HashSet;

use serde::Serialize;

use crate::models::Profile;

/// EasyTier 的虚拟网只支持 IPv4；无前缀时和 Android TUN 一样使用 /24。
fn address(value: &str, require_prefix: bool) -> Result<IpNetwork, String> {
    let trimmed = value.trim();
    let segments: Vec<&str> = trimmed.split('/').collect();
    let ip = segments.first().copied().unwrap_or("");
    let mask = segments.get(1).copied();
    let extra = segments.get(2).copied();
    let prefix = match mask {
        Some(mask) => mask.to_string(),
        None if require_prefix => String::new(),
        None => "24".to_string(),
    };
    let parts: Vec<&str> = ip.split('.').collect();
    if extra.is_some()
        || parts.len() != 4
        || !parts.iter().all(|part| valid_octet(part))
        || !valid_prefix(&prefix)
    {
        return Err("请输入有效的 IPv4 网段（如 10.126.126.0/24），不支持默认路由或 IPv6".into());
    }
    let bits: u32 = prefix.parse().map_err(|_| "请输入有效的 IPv4 网段（如 10.126.126.0/24），不支持默认路由或 IPv6".to_string())?;
    let mut raw: u32 = 0;
    for part in &parts {
        raw = (raw << 8) | part.parse::<u32>().unwrap_or(0);
    }
    let base = raw & (!0u32 << (32 - bits));
    let network = format!(
        "{}.{}.{}.{}",
        (base >> 24) & 255,
        (base >> 16) & 255,
        (base >> 8) & 255,
        base & 255
    );
    Ok(IpNetwork {
        host: format!("{ip}/{prefix}"),
        network: format!("{network}/{prefix}"),
    })
}

struct IpNetwork {
    host: String,
    network: String,
}

fn valid_octet(part: &str) -> bool {
    !part.is_empty()
        && part.len() <= 3
        && part.chars().all(|c| c.is_ascii_digit())
        && (part == "0" || !part.starts_with('0'))
        && part.parse::<u32>().map(|n| n <= 255).unwrap_or(false)
}

fn valid_prefix(prefix: &str) -> bool {
    !prefix.is_empty()
        && prefix.len() <= 2
        && prefix.chars().all(|c| c.is_ascii_digit())
        && !prefix.starts_with('0')
        && prefix.parse::<u32>().map(|n| (1..=32).contains(&n)).unwrap_or(false)
}

pub fn suggested_network(profile: &Profile, active_cidr: Option<&str>) -> String {
    let value = if profile.use_dhcp {
        active_cidr.unwrap_or("")
    } else {
        profile.ipv4.as_str()
    };
    if value.is_empty() {
        return String::new();
    }
    address(value, false)
        .map(|addr| addr.network)
        .unwrap_or_default()
}

pub fn suggested_subnets(profile: &Profile) -> String {
    // proxyNetworks 发布的是本地 LAN，不是应通过代理访问的远端子网。
    profile
        .manual_routes
        .iter()
        .map(|s| s.trim())
        .filter(|s| !s.is_empty() && !s.contains(':') && !s.ends_with("/0"))
        .collect::<Vec<_>>()
        .join("\n")
}

pub struct ScriptOptions {
    pub network: String,
    pub subnets: String,
    pub magic_dns: bool,
}

fn literal<T: Serialize>(value: &T) -> String {
    serde_json::to_string_pretty(value)
        .unwrap_or_default()
        .replace('\u{2028}', "\\u2028")
        .replace('\u{2029}', "\\u2029")
}

#[derive(Serialize)]
struct ProxyDef {
    name: String,
    #[serde(rename = "type")]
    kind: &'static str,
    #[serde(rename = "instance-name")]
    instance_name: String,
    #[serde(rename = "network-name")]
    network_name: String,
    #[serde(rename = "network-secret")]
    network_secret: String,
    hostname: String,
    peers: Vec<String>,
    dhcp: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    ipv4: Option<String>,
    udp: bool,
    #[serde(rename = "no-listener")]
    no_listener: bool,
    #[serde(rename = "enable-encryption")]
    enable_encryption: bool,
    #[serde(rename = "encryption-algorithm", skip_serializing_if = "Option::is_none")]
    encryption_algorithm: Option<String>,
    #[serde(rename = "private-mode")]
    private_mode: bool,
    #[serde(rename = "latency-first")]
    latency_first: bool,
    #[serde(rename = "disable-p2p")]
    disable_p2p: bool,
    #[serde(rename = "enable-kcp-proxy")]
    enable_kcp_proxy: bool,
    #[serde(rename = "disable-kcp-input")]
    disable_kcp_input: bool,
    #[serde(rename = "enable-quic-proxy")]
    enable_quic_proxy: bool,
    #[serde(rename = "disable-quic-input")]
    disable_quic_input: bool,
    #[serde(rename = "accept-dns")]
    accept_dns: bool,
}

fn valid_peer_address(peer: &str) -> bool {
    let lower = peer.to_lowercase();
    for scheme in ["tcp://", "udp://", "ws://", "wss://"] {
        if lower.starts_with(scheme) {
            let rest = &peer[scheme.len()..];
            return rest
                .chars()
                .next()
                .map(|c| !c.is_whitespace() && !matches!(c, '/' | '?' | '#'))
                .unwrap_or(false);
        }
    }
    false
}

pub fn build_proxy_script(profile: &Profile, options: &ScriptOptions) -> Result<String, String> {
    if profile.network_name.trim().is_empty() {
        return Err("请先填写网络名称".into());
    }
    let mut peers: Vec<String> = Vec::new();
    for peer in &profile.peers {
        let peer = peer.trim();
        if !peer.is_empty() && !peers.iter().any(|existing| existing == peer) {
            peers.push(peer.to_string());
        }
    }
    if peers.is_empty() {
        return Err("请先在组网配置中添加入口节点".into());
    }
    for peer in &peers {
        if !valid_peer_address(peer) {
            return Err("入口节点需要使用 tcp://、udp://、ws:// 或 wss:// 地址".into());
        }
    }
    if options.network.trim().is_empty() {
        return Err("请填写实际虚拟网段，不能从 DHCP 配置猜测网段".into());
    }
    let network = address(&options.network, true)?.network;
    let fixed = if profile.use_dhcp {
        None
    } else {
        Some(address(&profile.ipv4, false)?)
    };
    if let Some(fixed) = &fixed {
        if fixed.network != network {
            return Err(format!("固定虚拟 IP 所在网段为 {}", fixed.network));
        }
    }
    let mut routes: Vec<String> = vec![network.clone()];
    let mut seen: HashSet<String> = HashSet::from([network]);
    for line in options.subnets.split('\n') {
        if !line.trim().is_empty() {
            let route = address(line, true)?.network;
            if seen.insert(route.clone()) {
                routes.push(route);
            }
        }
    }

    // 名称也用于 Mihomo 的规则和 et:// URL，不能直接拼入用户输入的配置名。
    let filtered_id: String = profile
        .id
        .chars()
        .filter(|c| c.is_ascii_alphanumeric() || matches!(c, '_' | '-'))
        .collect();
    let chars: Vec<char> = filtered_id.chars().collect();
    let tail = &chars[chars.len().saturating_sub(32)..];
    let id: String = tail.iter().collect::<String>().to_lowercase();
    let name = format!("hppet-et-{}", if id.is_empty() { "local" } else { &id });

    let proxy = ProxyDef {
        name: name.clone(),
        kind: "easytier",
        instance_name: name.clone(),
        network_name: profile.network_name.trim().to_string(),
        network_secret: profile.network_secret.trim().to_string(),
        hostname: {
            let hostname = profile.hostname.trim();
            if hostname.is_empty() {
                "hppet-proxy".to_string()
            } else {
                hostname.to_string()
            }
        },
        peers,
        dhcp: profile.use_dhcp,
        ipv4: fixed.map(|addr| addr.host),
        udp: true,
        no_listener: true,
        enable_encryption: !profile.disable_encryption,
        encryption_algorithm: {
            let algorithm = profile.encryption_algorithm.trim();
            (!algorithm.is_empty()).then(|| algorithm.to_string())
        },
        private_mode: profile.private_mode,
        latency_first: profile.latency_first,
        disable_p2p: profile.disable_p2p,
        enable_kcp_proxy: profile.enable_kcp_proxy,
        disable_kcp_input: profile.disable_kcp_input,
        enable_quic_proxy: profile.enable_quic_proxy,
        disable_quic_input: profile.disable_quic_input,
        accept_dns: options.magic_dns,
    };

    let mut rules: Vec<String> = routes
        .iter()
        .map(|cidr| format!("IP-CIDR,{cidr},{name},no-resolve"))
        .collect();
    if options.magic_dns {
        rules.insert(0, format!("DOMAIN-SUFFIX,et.net,{name}"));
    }

    let mut script = String::new();
    script.push_str("// hppet · EasyTier 代理扩展脚本。含网络密钥，请勿上传或公开分享。\n");
    script.push_str("function main(config) {\n");
    script.push_str(&format!(
        "  const node = {};\n",
        literal(&proxy).replace('\n', "\n  ")
    ));
    script.push_str(&format!(
        "  const routes = {};\n",
        literal(&rules).replace('\n', "\n  ")
    ));
    script.push_str(
        "  const proxies = config.proxies || [];\n  const matches = p => p.name === node.name;\n  const ours = p => matches(p) && p.type === 'easytier' && p['instance-name'] === node.name;\n  if (proxies.some(p => matches(p) && !ours(p)) || (config['proxy-groups'] || []).some(matches)) {\n    throw new Error('hppet 出站名称与原配置冲突');\n  }\n  config.proxies = proxies.filter(p => !ours(p)).concat(node);\n  config.rules = routes.concat((config.rules || []).filter(r => !routes.includes(r)));",
    );
    if options.magic_dns {
        script.push_str(
            "\n  const dns = config.dns || (config.dns = {});\n  const policy = dns['nameserver-policy'] || (dns['nameserver-policy'] = {});\n  const resolver = 'et://' + node.name;\n  if (policy['+.et.net'] && policy['+.et.net'] !== resolver) {\n    throw new Error('原配置已指定 et.net 的 DNS，请先检查冲突');\n  }\n  dns.enable = true;\n  policy['+.et.net'] = resolver;",
        );
    }
    script.push_str("\n  return config;\n}\n");
    Ok(script)
}
