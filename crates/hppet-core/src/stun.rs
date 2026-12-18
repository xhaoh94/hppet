//! 从内核二进制里提取内置的默认 STUN 服务器，供「追加」模式使用。
//!
//! EasyTier 没有运行时接口能拿到默认列表（`easytier-cli node config` 只回显传入的配置），
//! 但默认域名以明文编进二进制。相邻的 `&str` 在 Rust 里会被拼成一块，所以按域名格式
//! 扫描即可还原。提取失败时回退到 [`crate::models::DEFAULT_STUN_SERVERS`]。

use std::path::Path;

use crate::models::{DEFAULT_STUN_SERVERS, DEFAULT_STUN_V6_SERVERS};

/// 域名结尾，用来在连成一片的字符串里切出每个域名。
const TLDS: [&str; 10] = [
    ".cn", ".com", ".net", ".ru", ".org", ".io", ".de", ".co", ".uk", ".jp",
];

/// 默认列表里的域名都以这些前缀开头（`fwa.lifesizecloud.com` 是其中一个 TURN 服务器）。
const PREFIXES: [&str; 3] = ["stun", "turn", "fwa"];

/// 读取 `core_path` 指向的内核二进制，提取它的默认 STUN 列表。
///
/// 失败（文件读不到、没有解析出域名）时返回内置的兜底列表。
pub fn default_servers(core_path: &Path) -> Vec<String> {
    let mut servers = match std::fs::read(core_path) {
        Ok(bytes) => extract(&bytes),
        Err(_) => Vec::new(),
    };
    // IPv6 的那条（stun-v6.*）单独归到 v6 列表，这里只留 IPv4 可用的。
    servers.retain(|server| !server.starts_with("stun-v6."));
    // 内置端口 3478：二进制里域名和端口是分开存的，先统一补上再合并去重。
    for server in &mut servers {
        if !server.contains(':') {
            server.push_str(":3478");
        }
    }
    // 与内置列表合并：提取会丢掉 `global.turn.twilio.com` 这类带子域的条目，
    // 合并后既能跟上内核升级，也不漏掉已知可用的服务器。
    for server in DEFAULT_STUN_SERVERS {
        if !servers.iter().any(|entry| entry == server) {
            servers.push(server.to_string());
        }
    }
    servers
}

/// IPv6 默认列表：只有 `stun-v6.easytier.cn`，同样优先从二进制里找。
pub fn default_servers_v6(core_path: &Path) -> Vec<String> {
    let mut servers: Vec<String> = match std::fs::read(core_path) {
        Ok(bytes) => extract(&bytes)
            .into_iter()
            .filter(|server| server.starts_with("stun-v6."))
            .collect(),
        Err(_) => Vec::new(),
    };
    for server in &mut servers {
        if !server.contains(':') {
            server.push_str(":3478");
        }
    }
    for server in DEFAULT_STUN_V6_SERVERS {
        if !servers.iter().any(|entry| entry == server) {
            servers.push(server.to_string());
        }
    }
    servers
}

/// 从二进制内容里扫出形如 `stun.example.com` 的域名。
///
/// 全程按字节扫描：二进制里夹着大量非 UTF-8 数据，用字符串索引切片会落在
/// 字符中间而 panic。
pub fn extract(bytes: &[u8]) -> Vec<String> {
    let mut out: Vec<String> = Vec::new();
    let mut from = 0usize;
    while let Some(at) = find_prefix(&bytes[from..]) {
        let start = from + at;
        let Some(len) = domain_len(&bytes[start..]) else {
            from = start + 1;
            continue;
        };
        if len <= 96 {
            let domain = String::from_utf8_lossy(&bytes[start..start + len]).into_owned();
            if !out.iter().any(|entry| entry == &domain) {
                out.push(domain);
            }
        }
        from = start + len.max(1);
    }
    out
}

/// 找到下一个域名前缀。相邻域名在字符串池里是首尾相连的，所以不检查前一个字符；
/// 名字格式由 `domain_len` 把关（`stun_info` 这类标识符没有 TLD，会被跳过）。
fn find_prefix(bytes: &[u8]) -> Option<usize> {
    let mut at = 0usize;
    while at + 3 <= bytes.len() {
        for prefix in PREFIXES {
            if bytes[at..].starts_with(prefix.as_bytes()) {
                return Some(at);
            }
        }
        at += 1;
    }
    None
}

/// 从这个位置开始，返回域名（含结尾 TLD）的字节长度；不是域名则返回 `None`。
fn domain_len(bytes: &[u8]) -> Option<usize> {
    let mut at = 0usize;
    while at < bytes.len() {
        let byte = bytes[at];
        let allowed = byte.is_ascii_alphanumeric() || byte == b'.' || byte == b'-';
        if !allowed {
            return None;
        }
        if byte == b'.' {
            // 相邻域名在字符串池里首尾相连，所以 TLD 后面紧跟字母也算结尾。
            for tld in TLDS {
                let end = at + tld.len();
                if end <= bytes.len() && bytes[at..].starts_with(tld.as_bytes()) {
                    return Some(end);
                }
            }
        }
        at += 1;
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn extracts_servers_from_packed_strings() {
        // EasyTier 2.7.1 的二进制里这些域名连成一整块，中间没有分隔符。
        let packed = b"txt:stun.easytier.cnstun.chat.bilibili.comstun.hot-chilli.netfwa.lifesizecloud.comglobal.turn.twilio.comturn.cloudflare.comstun.voip.blackberry.comstun.radiojar.comtxt:stun-v6.easytier.cnleasedAddr";
        let found = extract(packed);
        assert!(found.contains(&"stun.easytier.cn".to_string()));
        assert!(found.contains(&"stun.chat.bilibili.com".to_string()));
        assert!(found.contains(&"stun.hot-chilli.net".to_string()));
        assert!(found.contains(&"fwa.lifesizecloud.com".to_string()));
        assert!(found.contains(&"turn.cloudflare.com".to_string()));
        assert!(found.contains(&"stun.radiojar.com".to_string()));
        assert!(found.contains(&"stun-v6.easytier.cn".to_string()));
        // 标识符不该被当成域名
        assert!(!found.iter().any(|entry| entry == "stun_info"));
    }

    #[test]
    fn appends_default_port() {
        let packed = b"stun.example.com:3478stun.other.org";
        let mut servers = extract(packed);
        for server in &mut servers {
            if !server.contains(':') {
                server.push_str(":3478");
            }
        }
        assert!(servers.contains(&"stun.example.com:3478".to_string()));
        assert!(servers.contains(&"stun.other.org:3478".to_string()));
    }

    #[test]
    #[ignore = "需要本机装有 EasyTier 内核"]
    fn extracts_from_installed_core() {
        let Some(appdata) = std::env::var_os("APPDATA") else {
            return;
        };
        let path = std::path::PathBuf::from(appdata)
            .join("com.ylk.hppet/engines/v2.7.1/easytier-core.exe");
        if !path.exists() {
            return;
        }
        let servers = default_servers(&path);
        println!("extracted: {servers:?}");
        assert!(servers.len() >= 5, "只解析出 {} 条", servers.len());
        assert!(servers.iter().all(|server| server.contains(':')));
        assert!(!servers.iter().any(|server| server.starts_with("stun-v6.")));
        let v6 = default_servers_v6(&path);
        println!("extracted v6: {v6:?}");
        assert!(v6.iter().all(|server| server.starts_with("stun-v6.")));
    }

    #[test]
    fn falls_back_when_file_is_missing() {
        let servers = default_servers(std::path::Path::new("/nonexistent/easytier-core"));
        assert_eq!(servers.len(), DEFAULT_STUN_SERVERS.len());
    }
}