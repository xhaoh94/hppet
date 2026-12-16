use serde::Serialize;
use serde_json::Value;

/// 社区公共节点数据来自 info.qtet.cn 的 Uptime Kuma 监控站 status-page API，
/// 本模块只做读取与过滤（详见 README「公共节点监控数据来源」），不自建监控。
const BASE: &str = "https://info.qtet.cn/uptime/api/status-page/";

#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct MonitorItem {
    pub id: i64,
    pub name: String,
    pub address: Option<String>,
    pub kind: String,
    pub online: bool,
    pub ping: Option<i64>,
    pub uptime: Option<f64>,
    pub masked: bool,
}

#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct MonitorGroup {
    pub name: String,
    pub monitors: Vec<MonitorItem>,
}

fn is_web_group(name: &str) -> bool {
    let lower = name.to_lowercase();
    lower.contains("web") || lower.contains("网站") || lower.contains("控制台") || lower.contains("官网")
}

fn extract_address(name: &str) -> Option<(String, String)> {
    let idx = name.find("://")?;
    let bytes = name.as_bytes();
    let mut start = idx;
    while start > 0 && bytes[start - 1].is_ascii_alphanumeric() {
        start -= 1;
    }
    if start == idx {
        return None;
    }
    let scheme = &name[start..idx];
    let rest = &name[idx + 3..];
    let end = rest
        .char_indices()
        .find(|(_, c)| {
            c.is_whitespace() || matches!(c, '（' | '(' | '）' | ')' | '，' | ',' | '；' | ';')
        })
        .map(|(i, _)| i)
        .unwrap_or(rest.len());
    let host = rest[..end].trim();
    if host.is_empty() {
        return None;
    }
    Some((format!("{scheme}://{host}"), scheme.to_string()))
}

pub async fn fetch_nodes(client: &reqwest::Client) -> Result<Vec<MonitorGroup>, String> {
    // status-page/easytier：分组与监控项列表（publicGroupList）
    // status-page/heartbeat/easytier：在线心跳（heartbeatList）与 24h 可用率（uptimeList）
    let status_url = format!("{BASE}easytier");
    let beat_url = format!("{BASE}heartbeat/easytier");

    let status: Value = client
        .get(&status_url)
        .send()
        .await
        .map_err(|e| format!("获取节点列表失败：{e}"))?
        .json()
        .await
        .map_err(|e| format!("解析节点列表失败：{e}"))?;

    let beat: Value = client
        .get(&beat_url)
        .send()
        .await
        .map_err(|e| format!("获取节点状态失败：{e}"))?
        .json()
        .await
        .unwrap_or(Value::Null);

    let heartbeats = beat.get("heartbeatList").and_then(|v| v.as_object());
    let uptimes = beat.get("uptimeList").and_then(|v| v.as_object());

    let mut groups = Vec::new();

    if let Some(list) = status.get("publicGroupList").and_then(|v| v.as_array()) {
        for group in list {
            let gname = group
                .get("name")
                .and_then(|v| v.as_str())
                .unwrap_or("节点")
                .to_string();

            // 官网、文档、web 控制台这类分组监控的是网页，不是可连接的 EasyTier 节点
            if is_web_group(&gname) {
                continue;
            }

            let mut monitors = Vec::new();
            if let Some(items) = group.get("monitorList").and_then(|v| v.as_array()) {
                for item in items {
                    let id = item.get("id").and_then(|v| v.as_i64()).unwrap_or(0);
                    let name = item
                        .get("name")
                        .and_then(|v| v.as_str())
                        .unwrap_or("")
                        .to_string();

                    // 没有 tcp:// / udp:// 之类地址的是官网、文档等网站监控，不属于组网节点，直接跳过
                    let Some((address, scheme)) = extract_address(&name) else {
                        continue;
                    };

                    // [web] 前缀是网页面板入口，不是节点
                    if name.trim_start().to_lowercase().starts_with("[web]") {
                        continue;
                    }

                    let hb = heartbeats
                        .and_then(|m| m.get(&id.to_string()))
                        .and_then(|v| v.as_array())
                        .and_then(|arr| arr.last().cloned());

                    let online = hb
                        .as_ref()
                        .and_then(|v| v.get("status"))
                        .and_then(|v| v.as_i64())
                        .map(|s| s == 1)
                        .unwrap_or(false);

                    let ping = hb
                        .as_ref()
                        .and_then(|v| v.get("ping"))
                        .and_then(|v| v.as_i64());

                    let uptime = uptimes
                        .and_then(|m| m.get(&format!("{id}_24")))
                        .and_then(|v| v.as_f64());

                    let masked = address.contains('*');

                    monitors.push(MonitorItem {
                        id,
                        name,
                        address: Some(address),
                        kind: scheme,
                        online,
                        ping,
                        uptime,
                        masked,
                    });
                }
            }

            if monitors.is_empty() {
                continue;
            }

            monitors.sort_by(|a, b| {
                b.online.cmp(&a.online).then(
                    a.ping
                        .unwrap_or(i64::MAX)
                        .cmp(&b.ping.unwrap_or(i64::MAX)),
                )
            });

            groups.push(MonitorGroup {
                name: gname,
                monitors,
            });
        }
    }

    Ok(groups)
}
