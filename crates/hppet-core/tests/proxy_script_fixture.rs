use hppet_core::models::Profile;
use hppet_core::proxy_script::{
    build_proxy_script, suggested_network, suggested_subnets, ScriptOptions,
};

fn load(name: &str) -> Profile {
    let raw = match name {
        "base" => include_str!("fixtures/proxy_base.input.json"),
        "dhcp" => include_str!("fixtures/proxy_dhcp.input.json"),
        _ => unreachable!(),
    };
    serde_json::from_str(raw).expect("fixture profile 应能反序列化")
}

fn options(network: &str, subnets: &str, magic_dns: bool) -> ScriptOptions {
    ScriptOptions {
        network: network.to_string(),
        subnets: subnets.to_string(),
        magic_dns,
    }
}

#[test]
fn matches_ts_reference_script_for_base_profile() {
    let profile = load("base");
    let subnets = suggested_subnets(&profile);
    let script = build_proxy_script(
        &profile,
        &options("10.42.0.0/20", &subnets, true),
    )
    .expect("应生成脚本");
    assert_eq!(
        script,
        include_str!("fixtures/proxy_base.expected.js"),
        "生成的脚本必须与 src/lib/proxyScript.ts 的输出逐字节一致"
    );
}

#[test]
fn matches_ts_reference_script_for_dhcp_profile() {
    let profile = load("dhcp");
    let script = build_proxy_script(&profile, &options("10.88.10.3/23", "", false))
        .expect("应生成脚本");
    assert_eq!(
        script,
        include_str!("fixtures/proxy_dhcp.expected.js"),
        "DHCP + 关闭 Magic DNS 的脚本必须与 TS 输出一致"
    );
}

#[test]
fn suggested_network_and_subnets_match_ts() {
    let base = load("base");
    let dhcp = load("dhcp");
    assert_eq!(suggested_network(&base, None), "10.42.0.0/20");
    assert_eq!(suggested_network(&dhcp, None), "");
    assert_eq!(
        suggested_network(&dhcp, Some("10.88.10.3/23")),
        "10.88.10.0/23"
    );
    assert_eq!(suggested_subnets(&base), "192.168.20.0/24");
}

#[test]
fn dhcp_script_omits_ipv4_and_dns_block() {
    let dhcp = load("dhcp");
    let script = build_proxy_script(&dhcp, &options("10.88.10.3/23", "", false)).unwrap();
    assert!(script.contains("\"dhcp\": true"));
    assert!(!script.contains("\"ipv4\""));
    assert!(!script.contains("nameserver-policy"));
}

#[test]
fn rejects_missing_peers_invalid_networks_and_default_routes() {
    let base = load("base");
    let subnets = suggested_subnets(&base);

    let mut no_peers = load("base");
    no_peers.peers.clear();
    let error = build_proxy_script(&no_peers, &options("10.42.0.0/20", &subnets, true))
        .unwrap_err();
    assert!(error.contains("入口"), "错误信息应提示入口节点：{error}");

    for network in [
        "",
        "0.0.0.0/0",
        "10.0.0.256/24",
        "::/0",
        "10.10.0.1",
        "10.42.0.0/20,DIRECT",
    ] {
        assert!(
            build_proxy_script(&base, &options(network, &subnets, true)).is_err(),
            "网段 {network:?} 应被拒绝"
        );
    }
    assert!(build_proxy_script(&base, &options("10.42.0.0/20", "0.0.0.0/0", true)).is_err());

    let fixed_outside = build_proxy_script(&load("base"), &options("10.99.0.0/24", &subnets, true));
    assert!(fixed_outside.is_err());
}

#[test]
fn script_sanitizes_proxy_name_and_rejects_bad_peer_scheme() {
    let mut base = load("base");
    base.id = "a b/c!@#ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789".into();
    let script = build_proxy_script(&base, &options("10.42.0.0/20", "", true)).unwrap();
    assert!(script.contains("\"name\": \"hppet-et-efghijklmnopqrstuvwxyz0123456789\""));

    let mut bad_peer = load("base");
    bad_peer.peers = vec!["http://example.org".into()];
    let error = build_proxy_script(&bad_peer, &options("10.42.0.0/20", "", true)).unwrap_err();
    assert!(error.contains("tcp://"), "错误信息应提示协议：{error}");
}
