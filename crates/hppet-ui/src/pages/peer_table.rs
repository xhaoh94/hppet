//! 已组网节点卡片网格：字段开关、隐藏节点、拖拽排序与手动刷新。

use std::collections::{HashMap, HashSet};

use cpui::{Align, Color, IconName, Place, Style, Ui};
use hppet_core::models::PeerInfo;

use crate::format::{format_bytes, format_time_hms};
use crate::theme::{dim_color, hover_color, line_soft_color};
use crate::widgets::{self, BadgeTone, ButtonKind};

pub const PEER_COLUMNS: [(&str, &str); 10] = [
    ("cost", "链路"),
    ("latMs", "延迟"),
    ("natType", "NAT"),
    ("ipv4", "地址"),
    ("hostname", "主机名"),
    ("tunnelProto", "协议"),
    ("lossRate", "丢包率"),
    ("version", "内核版本"),
    ("rxBytes", "接收"),
    ("txBytes", "发送"),
];

const REFRESH_OPTIONS: [(u64, &str); 6] = [
    (1000, "1 秒"),
    (2000, "2 秒"),
    (3000, "3 秒"),
    (5000, "5 秒"),
    (10000, "10 秒"),
    (0, "手动"),
];

/// 本机节点判定：Android 是 `Local`，桌面 easytier-cli 输出 `relay(0)`。
pub(crate) fn is_local_peer(peer: &PeerInfo) -> bool {
    let cost = peer.cost.trim().to_lowercase();
    cost == "local" || cost == "relay(0)"
}

fn is_blank(value: &str) -> bool {
    value.is_empty() || value == "-"
}

/// 隐藏与排序用主机名作为稳定标识；主机名为空时退回节点 ID。
fn peer_addr_key(peer: &PeerInfo) -> String {
    if !peer.hostname.is_empty() {
        peer.hostname.clone()
    } else {
        peer.id.clone()
    }
}

fn nat_label(value: &str) -> String {
    let label = match value.trim().to_lowercase().as_str() {
        "unknown" => "未知",
        "openinternet" => "开放互联网",
        "nopat" => "无 NAT",
        "fullcone" => "全锥形",
        "restricted" => "地址受限",
        "portrestricted" => "端口受限",
        "symmetric" => "对称型",
        "symudpfirewall" => "对称型 UDP 防火墙",
        "symmetriceasyinc" => "对称型（易增）",
        "symmetriceasydec" => "对称型（易减）",
        _ => return value.to_string(),
    };
    label.to_string()
}

/// `tcp://host:port` → `host:port`；无法去掉 scheme 时原样返回。
fn clean_server_addr(addr: &str) -> String {
    let trimmed = addr.trim();
    let bytes = trimmed.as_bytes();
    if bytes.first().is_some_and(|b| b.is_ascii_alphabetic()) {
        let mut index = 1;
        while index < bytes.len()
            && (bytes[index].is_ascii_alphanumeric()
                || matches!(bytes[index], b'+' | b'.' | b'-'))
        {
            index += 1;
        }
        if trimmed[index..].starts_with("://") {
            let rest = cleaned_rest(&trimmed[index + 3..]);
            if !rest.is_empty() {
                return rest.to_string();
            }
        }
    }
    trimmed.to_string()
}

fn cleaned_rest(rest: &str) -> &str {
    rest.trim()
}

fn latency_color(t: &cpui::Theme, value: &str) -> Color {
    let Ok(ms) = value.trim().parse::<f64>() else {
        return t.muted_foreground;
    };
    if ms < 120.0 {
        t.success
    } else if ms < 300.0 {
        t.warning
    } else {
        t.danger
    }
}

fn field_value<'a>(peer: &'a PeerInfo, key: &str) -> &'a str {
    match key {
        "cost" => &peer.cost,
        "latMs" => &peer.lat_ms,
        "natType" => &peer.nat_type,
        "ipv4" => &peer.ipv4,
        "hostname" => &peer.hostname,
        "tunnelProto" => &peer.tunnel_proto,
        "lossRate" => &peer.loss_rate,
        "version" => &peer.version,
        "rxBytes" => &peer.rx_bytes,
        "txBytes" => &peer.tx_bytes,
        _ => "",
    }
}

pub(crate) struct PeerTableView<'a> {
    pub peers: &'a [PeerInfo],
    pub running: bool,
    pub updated_at: Option<u64>,
    pub error: Option<&'a str>,
    pub refresh_ms: u64,
    pub server_addrs: &'a [String],
    pub order: &'a [String],
    pub hidden_peers: &'a [String],
    pub fetching: bool,
    pub logs: &'a [String],
}

pub(crate) enum PeerTableAction {
    Refresh,
    ChangeRefresh(u64),
    Reorder(Vec<String>),
    Hide(String),
    ClearLogs,
    Unhide(String),
}

/// 拖动中的节点卡片：浮层跟随指针，网格里留出等高空位。
#[derive(Clone, Default)]
struct PeerCardDrag {
    key: String,
    offset_x: f32,
    offset_y: f32,
    w: f32,
    h: f32,
    /// 拖动中的预览顺序，松手后按它保存。
    order: Vec<String>,
    /// 拖动开始时各卡片的位置，用来判断落点。
    rects: Vec<(String, cpui::Rect)>,
    /// 指针停在本机卡片上：本机固定在最前，浮层显示为不可放置。
    invalid: bool,
}

fn server_addr_by_peer(
    sorted: &[&PeerInfo],
    server_addrs: &[String],
) -> HashMap<String, String> {
    let addrs: Vec<&str> = server_addrs
        .iter()
        .map(|addr| addr.trim())
        .filter(|addr| !addr.is_empty())
        .collect();
    let mut map = HashMap::new();
    if addrs.is_empty() {
        return map;
    }
    let mut index = 0usize;
    for peer in sorted {
        if !is_blank(&peer.ipv4) {
            continue;
        }
        let Some(addr) = addrs.get(index) else {
            break;
        };
        index += 1;
        map.insert(peer_addr_key(peer), clean_server_addr(addr));
    }
    map
}

pub(crate) fn peer_table(
    ui: &mut Ui<'_>,
    view: &PeerTableView<'_>,
    actions: &mut Vec<PeerTableAction>,
) {
    let t = ui.theme();
    let border = t.border.alpha(0.7);
    let dim = dim_color(&t);
    let muted = t.muted_foreground;

    let hidden_set: HashSet<&str> = view.hidden_peers.iter().map(String::as_str).collect();
    let visible: Vec<&PeerInfo> = view
        .peers
        .iter()
        .filter(|peer| !hidden_set.contains(peer_addr_key(peer).as_str()))
        .collect();
    let hidden_list: Vec<&PeerInfo> = view
        .peers
        .iter()
        .filter(|peer| {
            hidden_set.contains(peer_addr_key(peer).as_str())
                || hidden_set.contains(peer.id.as_str())
        })
        .collect();

    let order_index: HashMap<&str, usize> = view
        .order
        .iter()
        .enumerate()
        .map(|(index, key)| (key.as_str(), index))
        .collect();
    let mut sorted: Vec<&PeerInfo> = visible;
    sorted.sort_by(|a, b| {
        // 本机永远排最前
        match (is_local_peer(a), is_local_peer(b)) {
            (true, false) => return std::cmp::Ordering::Less,
            (false, true) => return std::cmp::Ordering::Greater,
            _ => {}
        }
        // 其余按上次拖拽记住的顺序
        let a_key = peer_addr_key(a);
        let b_key = peer_addr_key(b);
        let ai = order_index
            .get(a_key.as_str())
            .or_else(|| order_index.get(a.id.as_str()))
            .copied();
        let bi = order_index
            .get(b_key.as_str())
            .or_else(|| order_index.get(b.id.as_str()))
            .copied();
        match (ai, bi) {
            (Some(ai), Some(bi)) if ai != bi => return ai.cmp(&bi),
            (Some(_), None) => return std::cmp::Ordering::Less,
            (None, Some(_)) => return std::cmp::Ordering::Greater,
            _ => {}
        }
        a.hostname.cmp(&b.hostname)
    });
    let sorted_keys: Vec<String> = sorted.iter().map(|peer| peer_addr_key(peer)).collect();
    let server_addrs = server_addr_by_peer(&sorted, view.server_addrs);

    let show_address = true;
    // 卡片固定显示字段：地址与主机名放在标题行，收发流量不显示
    let fields: Vec<(&str, &str)> = [
        ("cost", "链路"),
        ("latMs", "延迟"),
        ("lossRate", "丢包率"),
        ("natType", "NAT"),
        ("tunnelProto", "协议"),
        ("version", "内核版本"),
    ]
    .to_vec();

    widgets::plain_card(ui).children(|ui| {
        // 标题栏
        let t = ui.theme();
        let dim = dim_color(&t);
        ui.row()
            .w_fill()
            .px(16)
            .py(8)
            .gap(12)
            .items_center()
            .justify_between()
            .children(|ui| {
                ui.row().gap(6).items_center().min_w(0).children(|ui| {
                    let t = ui.theme();
                    ui.icon(IconName::Users).size(14.0).text_color(dim);
                    ui.text("已组网节点")
                        .text_size(13.0)
                        .text_color(dim)
                        .truncate();
                    ui.container(
                        Style::row()
                            .px(6)
                            .py(2)
                            .rounded(6)
                            .bg(t.muted)
                            .items_center(),
                    )
                    .children(|ui| {
                        let color = ui.theme().muted_foreground;
                        ui.text(sorted.len())
                            .text_size(11.5)
                            .text_color(color);
                    });
                    if !hidden_list.is_empty() {
                        let t = ui.theme();
                        let chip_bg = t.muted.alpha(0.9);
                        let chip_hover = t.border.alpha(0.6);
                        let (_, trigger) = ui
                            .container(
                                Style::row()
                                    .gap(4)
                                    .px(8)
                                    .py(3)
                                    .rounded(6)
                                    .items_center()
                                    .bg(chip_bg),
                            )
                            .hover(move |style| style.bg(chip_hover))
                            .children_with_response(|ui| {
                                let t = ui.theme();
                                ui.icon(IconName::EyeOff)
                                    .size(11.0)
                                    .text_color(t.muted_foreground);
                                ui.text(hidden_list.len())
                                    .text_size(11.5)
                                    .text_color(t.muted_foreground);
                            });
                        let hover_bg = ui.theme().muted.alpha(0.7);
                        ui.popover(&trigger)
                            .w(240.0)
                            .align(Align::Start)
                            .children(|ui| {
                                ui.column().w_fill().gap(0).px(8).children(|ui| {
                                    ui.row()
                                        .w_fill()
                                        .py(6)
                                        .gap(8)
                                        .items_center()
                                        .children(|ui| {
                                            let t = ui.theme();
                                            ui.text("已隐藏节点")
                                                .text_size(12.0)
                                                .font_medium()
                                                .text_color(t.foreground)
                                                .w_fill();
                                            ui.text(hidden_list.len())
                                                .mono()
                                                .text_size(11.0)
                                                .text_color(t.muted_foreground);
                                        });
                                    widgets::divider(ui);
                                    ui.scroll()
                                        .w_fill()
                                        .max_h(240.0)
                                        .gap(0)
                                        .children(|ui| {
                                            for (index, peer) in hidden_list.iter().enumerate() {
                                                if index > 0 {
                                                    widgets::divider(ui);
                                                }
                                                let key = peer_addr_key(peer);
                                                let label = if !peer.hostname.is_empty() {
                                                    peer.hostname.clone()
                                                } else if !peer.ipv4.is_empty() {
                                                    peer.ipv4.clone()
                                                } else {
                                                    "未知主机".into()
                                                };
                                                ui.container(
                                                    Style::row()
                                                        .w_fill()
                                                        .gap(8)
                                                        .py(4)
                                                        .items_center(),
                                                )
                                                .hover(move |style| style.bg(hover_bg))
                                                .children_with_response(|ui| {
                                                    let t = ui.theme();
                                                    ui.text(label)
                                                        .text_size(12.0)
                                                        .text_color(dim_color(&t))
                                                        .w_fill()
                                                        .truncate();
                                                    let (_, unhide) = ui
                                                        .container(
                                                            Style::row().py(2),
                                                        )
                                                        .children_with_response(|ui| {
                                                            let t = ui.theme();
                                                            ui.text("取消隐藏")
                                                                .text_size(12.0)
                                                                .text_color(t.accent);
                                                        });
                                                    if unhide.clicked() {
                                                        actions.push(PeerTableAction::Unhide(
                                                            key.clone(),
                                                        ));
                                                    }
                                                });
                                            }
                                        });
                                });
                            });
                    }
                });

                ui.row().gap(4).items_center().children(|ui| {
                    let mut current_ms = view.refresh_ms;
                    if ui
                        .select(&mut current_ms, &REFRESH_OPTIONS)
                        .small()
                        // 菜单行还有面板/行内边距与勾，比按钮本身更宽
                        .w(96)
                        .changed()
                    {
                        actions.push(PeerTableAction::ChangeRefresh(current_ms));
                    }
                    if widgets::button(ui, "立即刷新", ButtonKind::Ghost)
                        .icon(IconName::Refresh)
                        .icon_only()
                        .small()
                        .loading(view.fetching)
                        .tooltip("立即刷新")
                        .clicked()
                    {
                        actions.push(PeerTableAction::Refresh);
                    }
                });
            });
        widgets::divider(ui);

        // 拖动中的卡片：浮层跟随指针，网格里留出等高空位
        let mut drag_state = ui.local(("peer-card-drag", ""), PeerCardDrag::default);

        // 节点卡片网格
        if sorted.is_empty() {
            let message = if !hidden_list.is_empty() {
                format!(
                    "所有节点都已隐藏（{} 个），点击「隐藏 {}」可恢复",
                    hidden_list.len(),
                    hidden_list.len()
                )
            } else if view.running {
                "已连接，正在等待其他节点加入".to_string()
            } else {
                "连接后这里会显示已组网的节点".to_string()
            };
            ui.container(
                Style::column()
                    .w_fill()
                    .py(28)
                    .gap(4)
                    .items_center()
                    .justify_center(),
            )
            .children(|ui| {
                    let t = ui.theme();
                    ui.text(message)
                        .text_size(13.0)
                        .text_color(t.muted_foreground);
                    if let Some(error) = view.error {
                        ui.text(error)
                            .text_size(11.5)
                            .text_color(t.danger.alpha(0.8));
                    }
                });
        } else {
            let show_address = show_address;
            // 高度跟随卡片数量，滚动交给页面本身
            ui.column().w_fill().children(|ui| {
            ui.grid(240.0).w_fill().p(12).gap(8).children(|ui| {
                let mut pending_start: Option<(String, f32, f32, f32, f32, f32, f32)> = None;
                let mut rects: Vec<(String, cpui::Rect)> = Vec::new();
                // 拖动中按预览顺序渲染：被拖卡片让位，其余卡片顶上
                let render_order: Vec<String> = if drag_state.key.is_empty() {
                    sorted_keys.clone()
                } else {
                    drag_state.order.clone()
                };
                for key in &render_order {
                    let Some(peer) = sorted.iter().find(|peer| peer_addr_key(peer) == *key)
                    else {
                        continue;
                    };
                    let hovered_prev = ui.local(("peer-hover", key.as_str()), || false);
                    let local = is_local_peer(peer);
                    if drag_state.key == *key {
                        // 卡片被拖起：网格里留出等高的空位
                        let height = drag_state.h.max(1.0);
                        let _ = ui
                            .container(Style::column().w_fill().h(height))
                            .children_with_response(|_| {});
                        continue;
                    }
                    let t = ui.theme();
                    let (border_color, bg) = if local {
                        (t.accent.alpha(0.35), t.accent.alpha(0.06))
                    } else {
                        (t.border.alpha(0.6), t.muted)
                    };
                    let hover_border = t.accent.alpha(0.35);
                    let style = Style::column()
                        .w_fill()
                        .min_w(0)
                        .px(12)
                        .py(10)
                        .gap(0)
                        .rounded(10)
                        .border(1, border_color)
                        .bg(bg);
                    let mut hide_hovered = false;
                    let (_, response) = ui
                        .container(style)
                        .hover(move |style| style.border(1, hover_border))
                        .children_with_response(|ui| {
                            hide_hovered = peer_card_content(
                                ui,
                                peer,
                                &key,
                                local,
                                hovered_prev,
                                show_address,
                                &fields,
                                &server_addrs,
                                actions,
                            );
                        });
                    // 鼠标按下就接管，拖拽跟手；
                    // 触摸按下先让滚动区处理，长按（cpui 把触摸长按映射成 secondary）后才接管，
                    // 否则手指一滑就被当成拖动卡片，列表滚不动。
                    let long_press = ui.input().touch && ui.input().secondary;
                    if !local && (!ui.input().touch || long_press) {
                        ui.grab(&response);
                    }
                    // 记录悬浮状态，隐藏按钮只在指针停在卡片上时出现
                    ui.local_mut(("peer-hover", key.as_str()), || false, |value| {
                        *value = response.hovered();
                    });
                    // 拖拽排序：按住卡片移动后才算拖动，点击仍交给卡片里的按钮
                    let rect = response.rect();
                    // 触摸：长按成立时立刻进入拖拽，之后跟手移动
                    if !local
                        && long_press
                        && drag_state.key.is_empty()
                        && let Some((px, py)) = ui.pointer()
                        && rect.contains(px, py)
                    {
                        drag_state = PeerCardDrag {
                            key: key.clone(),
                            offset_x: px - rect.x,
                            offset_y: py - rect.y,
                            w: rect.w,
                            h: rect.h,
                            order: sorted_keys.clone(),
                            rects: rects.clone(),
                            invalid: false,
                        };
                    }
                    if ui.input().pressed
                        && !local
                        && !hide_hovered
                        && drag_state.key.is_empty()
                        && ui.pointer().is_some_and(|(px, py)| rect.contains(px, py))
                        && let Some((pointer_x, pointer_y)) = ui.pointer()
                    {
                        pending_start = Some((
                            key.clone(),
                            pointer_x - rect.x,
                            pointer_y - rect.y,
                            rect.w,
                            rect.h,
                            pointer_x,
                            pointer_y,
                        ));
                    }
                    rects.push((key.clone(), rect));
                }
                let mut pending = ui.local(
                    ("peer-drag-pending", ""),
                    || None::<(String, f32, f32, f32, f32, f32, f32)>,
                );
                if let Some(start) = pending_start {
                    pending = Some(start);
                }
                if let Some((key, offset_x, offset_y, w, h, start_x, start_y)) = pending.clone()
                {
                    if !ui.input().down {
                        pending = None;
                    } else if !ui.input().touch
                        && ui
                            .pointer()
                            .is_some_and(|(px, py)| (px - start_x).hypot(py - start_y) > 4.0)
                    {
                        drag_state = PeerCardDrag {
                            key,
                            offset_x,
                            offset_y,
                            w,
                            h,
                            order: sorted_keys.clone(),
                            rects: rects.clone(),
                            invalid: false,
                        };
                        pending = None;
                    }
                }
                ui.local_mut(
                    ("peer-drag-pending", ""),
                    || None::<(String, f32, f32, f32, f32, f32, f32)>,
                    |slot| *slot = pending,
                );
                // 拖动中：拖到哪个卡片上，就和它换位置
                if !drag_state.key.is_empty() {
                    let mut order = sorted_keys.clone();
                    let mut invalid = false;
                    if let Some((pointer_x, pointer_y)) = ui.pointer()
                        && let Some(target) = drag_state
                            .rects
                            .iter()
                            .find(|(key, rect)| {
                                *key != drag_state.key && rect.contains(pointer_x, pointer_y)
                            })
                            .map(|(key, _)| key.clone())
                    {
                        // 本机固定在最前，拖到它上面不放
                        invalid = sorted
                            .iter()
                            .any(|peer| peer_addr_key(peer) == target && is_local_peer(peer));
                        if !invalid
                            && let (Some(from), Some(to)) = (
                                order.iter().position(|item| *item == drag_state.key),
                                order.iter().position(|item| *item == target),
                            )
                        {
                            order.swap(from, to);
                        }
                    }
                    drag_state.invalid = invalid;
                    drag_state.order = order;
                }
                // 松手：按预览顺序保存
                if !ui.input().down && !drag_state.key.is_empty() {
                    let keys = drag_state.order.clone();
                    if keys != sorted_keys {
                        actions.push(PeerTableAction::Reorder(keys));
                    }
                    drag_state = PeerCardDrag::default();
                }
            });
                });
            ui.local_mut(("peer-card-drag", ""), PeerCardDrag::default, |state| {
                *state = drag_state.clone();
            });
            if !drag_state.key.is_empty()
                && let Some((pointer_x, pointer_y)) = ui.pointer()
                && let Some(peer) = sorted
                    .iter()
                    .find(|peer| peer_addr_key(peer) == drag_state.key)
            {
                let t = ui.theme();
                let local = is_local_peer(peer);
                let (border_color, bg) = if drag_state.invalid {
                    // 不可放置只提示边框，背景保持原样
                    (t.danger, t.muted)
                } else if local {
                    (t.accent.alpha(0.35), t.accent.alpha(0.06))
                } else {
                    (t.border.alpha(0.6), t.muted)
                };
                let shadow = t.shadow.alpha(0.22);
                let mut float_actions: Vec<PeerTableAction> = Vec::new();
                ui.overlay(Place::At(
                    pointer_x - drag_state.offset_x,
                    pointer_y - drag_state.offset_y,
                ))
                    .children(|ui| {
                        ui.container(
                            Style::column()
                                .w(drag_state.w)
                                .h(drag_state.h)
                                .px(12)
                                .py(10)
                                .gap(0)
                                .rounded(10)
                                .border(1, border_color)
                                .bg(bg)
                                .shadow(18, 4, shadow),
                        )
                        .children(|ui| {
                            peer_card_content(
                                ui,
                                peer,
                                &drag_state.key,
                                local,
                                false,
                                show_address,
                                &fields,
                                &server_addrs,
                                &mut float_actions,
                            );
                        });
                    });
                let _ = float_actions;
            }
        }

        // 底部：日志入口 + 更新时间；没有数据时也占一行，免得刷新时卡片高度随之跳动
        widgets::divider(ui);
        ui.row()
            .w_fill()
            .px(16)
            .py(6)
            .gap(8)
            .items_center()
            .children(|ui| {
            let log_lines = view.logs.len();
            let count = if log_lines > 99 {
                "99+".to_string()
            } else {
                log_lines.to_string()
            };
            let (_, log_btn) = {
                let t = ui.theme();
                let bg = t.muted.alpha(0.9);
                let hover = t.border.alpha(0.6);
                ui.container(
                    Style::row()
                        .w(22)
                        .h(22)
                        .rounded(11)
                        .items_center()
                        .justify_center()
                        .bg(bg),
                )
                .hover(move |style| style.bg(hover))
                .children_with_response(|ui| {
                    let t = ui.theme();
                    ui.text(count)
                        .mono()
                        .text_size(10.0)
                        .text_color(t.muted_foreground);
                })
            };
            if log_btn.clicked() {
                ui.open_dialog("run-logs");
            }
            ui.spacer();
            let t = ui.theme();
            let text = match view.updated_at {
                Some(updated_at) => format!("更新于 {}", format_time_hms(updated_at)),
                None => "尚未更新".to_string(),
            };
            ui.text(text)
                .mono()
                .text_size(11.0)
                .text_color(t.muted_foreground.alpha(0.7));
        });
    });

    // 运行日志弹窗：可复制、可清空
    ui.dialog("run-logs").children(|ui| {
        let logs = view.logs;
        let t = ui.theme();
        ui.row()
            .w_fill()
            .gap(8)
            .items_center()
            .justify_between()
            .children(|ui| {
                let t = ui.theme();
                ui.text(format_args!("{} 行", logs.len()))
                    .mono()
                    .text_size(11.5)
                    .text_color(t.muted_foreground);
                ui.row().gap(6).children(|ui| {
                    if widgets::button(ui, "复制", ButtonKind::Ghost)
                        .icon(IconName::Copy)
                        .small()
                        .clicked()
                    {
                        ui.copy_text(logs.join("\n"));
                    }
                    if widgets::button(ui, "清空", ButtonKind::Ghost)
                        .icon(IconName::Trash)
                        .small()
                        .clicked()
                    {
                        actions.push(PeerTableAction::ClearLogs);
                    }
                });
            });
        let bg = t.background.mix(t.surface, 0.3);
        ui.column().w_fill().gap(8).children(|ui| {
        ui.container(
            Style::column()
                .w_fill()
                .h(380.0)
                .rounded(10)
                .border(1, t.border.alpha(0.5))
                .bg(bg),
        )
        .children(|ui| {
            if logs.is_empty() {
                ui.column()
                    .fill()
                    .gap(6)
                    .items_center()
                    .justify_center()
                    .children(|ui| {
                        let t = ui.theme();
                        ui.icon(IconName::Terminal)
                            .size(18.0)
                            .text_color(t.muted_foreground.alpha(0.8));
                        ui.text("还没有日志，连接后这里会显示内核输出")
                            .text_size(12.5)
                            .text_color(t.muted_foreground);
                    });
            } else {
                ui.scroll()
                    .w_fill()
                    .h(380.0)
                    .p(12)
                    .gap(2)
                    .stick_to_end()
                    .scrollbar_gutter()
                    .children(|ui| {
                        for line in logs {
                            let t = ui.theme();
                            let lower = line.to_lowercase();
                            let color = if lower.contains("error")
                                || lower.contains("failed")
                                || lower.contains("panic")
                            {
                                t.danger.alpha(0.9)
                            } else if line.starts_with("[hppet]") {
                                t.accent.alpha(0.8)
                            } else {
                                dim_color(&t)
                            };
                            ui.text(line)
                                .mono()
                                .text_size(11.5)
                                .line_height(19.0)
                                .text_color(color)
                                .w_fill();
                        }
                    });
            }
        });
        });
    });

    let _ = (border, dim, muted, hover_color(&ui.theme()), line_soft_color(&ui.theme()));
}

/// 对应 JS `Number.parseInt(raw, 10)`：取开头可选的符号与连续数字，忽略后面的单位。
fn parse_leading_i64(raw: &str) -> Option<i64> {
    let trimmed = raw.trim();
    let mut end = 0usize;
    for (index, ch) in trimmed.char_indices() {
        if index == 0 && (ch == '-' || ch == '+') {
            end = ch.len_utf8();
        } else if ch.is_ascii_digit() {
            end = index + ch.len_utf8();
        } else {
            break;
        }
    }
    if end == 0 {
        return None;
    }
    trimmed[..end].parse::<i64>().ok()
}

#[allow(clippy::too_many_arguments)]
fn peer_card_content(
    ui: &mut Ui<'_>,
    peer: &PeerInfo,
    key: &str,
    local: bool,
    hovered_prev: bool,
    show_address: bool,
    fields: &[(&'static str, &'static str)],
    server_addrs: &HashMap<String, String>,
    actions: &mut Vec<PeerTableAction>,
) -> bool {
    let mut hide_hovered = false;
    // 标题：状态点 + 主机名 + 本机标记 + 隐藏按钮
    ui.row().w_fill().gap(6).items_center().children(|ui| {
        let t = ui.theme();
        let dot_color = if local { t.accent } else { t.success };
        let _ = ui.canvas(6, 6).paint(move |paint| {
            paint.rounded(
                cpui::Rect::new(0.0, 0.0, 6.0, 6.0),
                3.0,
                dot_color,
            );
        });
        let hostname = if peer.hostname.is_empty() {
            "未知主机".to_string()
        } else {
            peer.hostname.clone()
        };
        {
            let _ = ui
                .text(&hostname)
                .text_size(13.0)
                .font_medium()
                .truncate();
        }
        // IP 跟在名字后面（本机不显示）
        if show_address && !local {
            let t = ui.theme();
            let addr = if !is_blank(&peer.ipv4) {
                Some(peer.ipv4.clone())
            } else {
                server_addrs.get(peer_addr_key(peer).as_str()).cloned()
            };
            if let Some(addr) = addr.filter(|addr| !addr.is_empty()) {
                let _ = ui
                    .text(addr)
                    .mono()
                    .tabular_nums(true)
                    .text_size(11.0)
                    .text_color(dim_color(&t))
                    .truncate();
            }
        }
        if local {
            widgets::badge(ui, "本机", BadgeTone::Brand);
        }
        ui.spacer();
        // 隐藏按钮固定占位，只在悬浮时可见，卡片尺寸不变；不弹 tooltip
        let hide_hover = t.muted.alpha(0.8);
        let hide_button = ui
            .container(
                Style::row()
                    .w(20)
                    .h(20)
                    .rounded(5)
                    .items_center()
                    .justify_center()
                    .opacity(if hovered_prev || cfg!(target_os = "android") {
                        1.0
                    } else {
                        0.0
                    }),
            )
            .hover(move |style| style.bg(hide_hover));
        let (_, hide_btn) = hide_button.children_with_response(|ui| {
            let t = ui.theme();
            ui.icon(IconName::EyeOff)
                .size(11.0)
                .text_color(t.muted_foreground.alpha(0.65));
        });
        if (hovered_prev || cfg!(target_os = "android")) && hide_btn.clicked() {
            actions.push(PeerTableAction::Hide(key.to_string()));
        }
        hide_hovered = hide_btn.hovered();
    });

    // 字段 chips
    let card_fields: Vec<(&str, &str)> = fields
        .iter()
        .copied()
        .filter(|(field_key, _)| {
            !(local && *field_key == "cost")
                && !is_blank(field_value(peer, field_key))
        })
        .collect();
    // 底部固定两行：字段一多就缩字号，尽量塞进两行
    let text_size = match card_fields.len() {
        0..=4 => 11.0,
        5..=6 => 10.5,
        _ => 10.0,
    };
    ui.container(
        Style::row()
            .w_fill()
            .flex_wrap()
            .gap(4)
            .mt(8)
            // 两行字段 chips：11px 文字在 Linux 上比 Windows 高 1~2px，
            // 38 会把第二行裁掉一截，留到 46 让两行都完整。
            .h(46.0)
            .overflow_hidden(),
    )
    .children(|ui| {
        for (field_key, label) in card_fields {
            let t = ui.theme();
            ui.container(
                Style::row()
                    .gap(6)
                    .items_center()
                    .px(6)
                    .py(2)
                    .rounded(6)
                    .bg(t.muted)
                    .max_w(u32::MAX),
            )
            .children(|ui| {
                let t = ui.theme();
                ui.text(label)
                    .text_size(text_size)
                    .text_color(t.muted_foreground);
                render_field_value(ui, peer, field_key, text_size);
            });
        }
    });

    hide_hovered
}

fn render_field_value(ui: &mut Ui<'_>, peer: &PeerInfo, key: &str, text_size: f32) {
    let t = ui.theme();
    match key {
        "natType" => {
            let label = nat_label(&peer.nat_type);
            ui.text(label)
                .text_size(text_size)
                .text_color(t.foreground);
        }
        "tunnelProto" => {
            ui.text(peer.tunnel_proto.to_uppercase())
                .text_size(text_size)
                .text_color(dim_color(&t));
        }
        "latMs" => {
            let color = latency_color(&t, &peer.lat_ms);
            ui.text(format_args!("{} ms", peer.lat_ms))
                .mono()
                .font_medium()
                .tabular_nums(true)
                .text_size(text_size)
                .text_color(color);
        }
        "lossRate" => {
            let loss = peer.loss_rate.trim().parse::<f64>().unwrap_or(0.0);
            let color = if loss > 0.0 {
                t.warning
            } else {
                dim_color(&t)
            };
            ui.text(&peer.loss_rate)
                .mono()
                .tabular_nums(true)
                .text_size(text_size)
                .text_color(color);
        }
        "version" => {
            let version = peer.version.split('-').next().unwrap_or(&peer.version);
            ui.text(version)
                .mono()
                .tabular_nums(true)
                .text_size(text_size)
                .text_color(dim_color(&t));
        }
        "cost" => {
            let color = if peer.cost == "p2p" {
                t.success
            } else {
                t.warning
            };
            ui.text(&peer.cost)
                .text_size(11.5)
                .text_color(color);
        }
        "rxBytes" | "txBytes" => {
            let raw = if key == "rxBytes" {
                &peer.rx_bytes
            } else {
                &peer.tx_bytes
            };
            let text = parse_leading_i64(raw)
                .map(format_bytes)
                .unwrap_or_else(|| "—".into());
            ui.text(text)
                .mono()
                .tabular_nums(true)
                .text_size(11.5)
                .text_color(dim_color(&t));
        }
        _ => {
            ui.text(field_value(peer, key))
                .text_size(11.5)
                .text_color(t.foreground);
        }
    }
}
