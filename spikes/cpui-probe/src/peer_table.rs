//! 复刻 hppet `PeerTable` 结构：动态列、排序、搜索、右键菜单、隐藏节点与虚拟列表压测。

use std::cmp::Ordering;
use std::collections::HashSet;

use cpui::{Align, IconName, Ui};

#[derive(Clone)]
pub struct Peer {
    pub id: u32,
    pub ipv4: String,
    pub hostname: String,
    pub cost: u8,
    pub lat_ms: u32,
    pub nat: &'static str,
    pub version: &'static str,
    pub tunnel: &'static str,
    pub loss: f32,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Column {
    pub key: &'static str,
    pub label: &'static str,
    pub width: f32,
    pub visible: bool,
}

const fn col(key: &'static str, label: &'static str, width: f32) -> Column {
    Column {
        key,
        label,
        width,
        visible: true,
    }
}

const DEFAULT_COLUMNS: [Column; 8] = [
    col("ipv4", "IPv4", 112.0),
    col("hostname", "主机名", 150.0),
    col("cost", "连接", 64.0),
    col("latMs", "延迟", 74.0),
    col("natType", "NAT", 108.0),
    col("version", "版本", 70.0),
    col("tunnelProto", "隧道", 76.0),
    col("lossRate", "丢包", 70.0),
];

pub struct PeerTableState {
    base: Vec<Peer>,
    stress: Vec<Peer>,
    pub stress_mode: bool,
    pub hidden: HashSet<u32>,
    pub columns: Vec<Column>,
    pub search: String,
    pub sort: Option<(&'static str, bool)>,
    pub selected: Option<u32>,
    pub status: String,
}

impl Default for PeerTableState {
    fn default() -> Self {
        Self::new()
    }
}

impl PeerTableState {
    pub fn new() -> Self {
        Self {
            base: generate_peers(36),
            stress: generate_peers(5000),
            stress_mode: false,
            hidden: HashSet::new(),
            columns: DEFAULT_COLUMNS.to_vec(),
            search: String::new(),
            sort: Some(("latMs", true)),
            selected: None,
            status: "点击表头排序，右键行可隐藏节点或复制 ID".into(),
        }
    }

    fn peers(&self) -> &[Peer] {
        if self.stress_mode {
            &self.stress
        } else {
            &self.base
        }
    }

    pub fn visible_indices(&self) -> Vec<usize> {
        let peers = self.peers();
        let query = self.search.trim().to_lowercase();
        let mut indices: Vec<usize> = peers
            .iter()
            .enumerate()
            .filter(|(_, peer)| !self.hidden.contains(&peer.id))
            .filter(|(_, peer)| {
                if query.is_empty() {
                    return true;
                }
                peer.hostname.to_lowercase().contains(&query)
                    || peer.ipv4.contains(&query)
                    || peer.nat.to_lowercase().contains(&query)
                    || peer.version.contains(&query)
            })
            .map(|(index, _)| index)
            .collect();

        if let Some((key, ascending)) = self.sort {
            indices.sort_by(|&a, &b| {
                let order = compare(peers, a, b, key);
                if ascending { order } else { order.reverse() }
            });
        }
        indices
    }

    pub fn ui(&mut self, ui: &mut Ui<'_>) {
        let t = ui.theme();
        let mut next_search = std::mem::take(&mut self.search);
        let peers = self.peers();
        let total = peers.len();
        let hidden_count = self.hidden.len();
        let columns_snapshot = self.columns.clone();
        let visible_columns: Vec<Column> = columns_snapshot
            .iter()
            .copied()
            .filter(|column| column.visible)
            .collect();
        if visible_columns.is_empty() {
            ui.text("至少保留一列").muted();
        }

        let mut next_columns = columns_snapshot.clone();
        let mut next_stress = self.stress_mode;
        let mut selected_action: Option<u32> = None;
        let mut hide_action: Option<u32> = None;
        let mut copy_action: Option<u32> = None;
        let mut restore_hidden = false;
        let mut sort_click: Option<&'static str> = None;
        let selected_id = self.selected;
        let hidden = &self.hidden;
        let sort = self.sort;
        let indices = {
            let query = next_search.trim().to_lowercase();
            let mut indices: Vec<usize> = peers
                .iter()
                .enumerate()
                .filter(|(_, peer)| !hidden.contains(&peer.id))
                .filter(|(_, peer)| {
                    if query.is_empty() {
                        return true;
                    }
                    peer.hostname.to_lowercase().contains(&query)
                        || peer.ipv4.contains(&query)
                        || peer.nat.to_lowercase().contains(&query)
                        || peer.version.contains(&query)
                })
                .map(|(index, _)| index)
                .collect();
            if let Some((key, ascending)) = sort {
                indices.sort_by(|&a, &b| {
                    let order = compare(peers, a, b, key);
                    if ascending { order } else { order.reverse() }
                });
            }
            indices
        };
        let visible_count = indices.len();

        ui.column().fill().gap(10).children(|ui| {
            ui.row().w_fill().gap(8).items_center().children(|ui| {
                ui.heading("节点列表（PeerTable 原型）");
                ui.spacer();
                ui.text(format_args!("显示 {visible_count} / {total} 行")).muted();
                if hidden_count > 0
                    && ui
                        .button(format_args!("恢复隐藏（{hidden_count}）"))
                        .outline()
                        .small()
                        .clicked()
                {
                    restore_hidden = true;
                }
                let columns_button = ui
                    .button("显示列")
                    .icon(IconName::Settings)
                    .outline()
                    .small()
                    .response();
                ui.dropdown_menu(&columns_button)
                    .align(Align::End)
                    .children(|ui| {
                        for column in next_columns.iter_mut() {
                            if ui
                                .menu_item(column.label)
                                .checked(column.visible)
                                .clicked()
                            {
                                column.visible = !column.visible;
                            }
                        }
                    });
                if ui
                    .button(if next_stress {
                        "恢复 36 节点"
                    } else {
                        "压测 5000 节点"
                    })
                    .outline()
                    .small()
                    .clicked()
                {
                    next_stress = !next_stress;
                }
            });

            ui.row().w_fill().gap(8).items_center().children(|ui| {
                ui.text_input(&mut next_search)
                    .placeholder("搜索节点（中文输入法测试）")
                    .w(260);
                let sort_label = match sort {
                    Some((key, true)) => format!("按 {key} 升序"),
                    Some((key, false)) => format!("按 {key} 降序"),
                    None => "默认顺序".to_string(),
                };
                ui.text(format_args!("排序：{sort_label}")).muted();
                ui.spacer();
                ui.text(&self.status).muted().truncate();
            });

            // 表头
            ui.row()
                .w_fill()
                .h(32)
                .px(8)
                .gap(8)
                .items_center()
                .bg(t.surface)
                .rounded(t.radius_sm)
                .children(|ui| {
                    for column in &visible_columns {
                        let active = sort.map(|(key, _)| key) == Some(column.key);
                        let arrow = match sort {
                            Some((key, true)) if key == column.key => " ↑",
                            Some((key, false)) if key == column.key => " ↓",
                            _ => "",
                        };
                        let label = format_args!("{}{arrow}", column.label);
                        if ui
                            .button(label)
                            .ghost()
                            .small()
                            .when(active, |button| button.primary())
                            .clicked()
                        {
                            sort_click = Some(column.key);
                        }
                    }
                });

            // 虚拟列表
            let row_height = 32.0;
            let stripe = t.background.mix(t.foreground, 0.035);

            ui.list(indices.len())
                .row_height(row_height)
                .fill()
                .bordered()
                .rounded_md()
                .show(|ui, row| {
                    let peer = &peers[indices[row]];
                    let row_bg = if selected_id == Some(peer.id) {
                        t.background.mix(t.accent, 0.18)
                    } else if row % 2 == 1 {
                        stripe
                    } else {
                        t.background
                    };
                    let (_, response) = ui
                        .row()
                        .w_fill()
                        .h(row_height)
                        .px(8)
                        .gap(8)
                        .items_center()
                        .bg(row_bg)
                        .children_with_response(|ui| {
                            for column in &visible_columns {
                                cell(ui, peer, column, t);
                            }
                        });
                    if response.clicked() {
                        selected_action = Some(peer.id);
                    }
                    ui.context_menu(&response).children(|ui| {
                        if ui.menu_item("隐藏节点").clicked() {
                            hide_action = Some(peer.id);
                        }
                        if ui.menu_item("复制节点 ID").clicked() {
                            copy_action = Some(peer.id);
                        }
                    });
                });
        });

        self.search = next_search;
        if next_columns != self.columns {
            self.columns = next_columns;
        }
        if next_stress != self.stress_mode {
            self.stress_mode = next_stress;
            self.selected = None;
            self.status = if next_stress {
                "已切换到 5000 节点压测（ui.list 虚拟化）".into()
            } else {
                "已恢复 36 个节点".into()
            };
        }
        if let Some(id) = selected_action {
            self.selected = Some(id);
        }
        if let Some(id) = hide_action {
            self.hidden.insert(id);
            if self.selected == Some(id) {
                self.selected = None;
            }
            self.status = format!("已隐藏节点 {id}");
        }
        if let Some(id) = copy_action {
            self.status = format!("已复制节点 ID：{id}（spike 仅记录）");
        }
        if restore_hidden {
            self.hidden.clear();
            self.status = "已恢复隐藏节点".into();
        }
        if let Some(key) = sort_click {
            self.sort = match self.sort {
                Some((current, ascending)) if current == key => Some((key, !ascending)),
                _ => Some((key, true)),
            };
            self.status = format!("按 {key} 排序");
        }
    }
}

fn compare(peers: &[Peer], a: usize, b: usize, key: &str) -> Ordering {
    let (pa, pb) = (&peers[a], &peers[b]);
    match key {
        "ipv4" => pa.ipv4.cmp(&pb.ipv4),
        "hostname" => pa.hostname.cmp(&pb.hostname),
        "cost" => pa.cost.cmp(&pb.cost),
        "latMs" => pa.lat_ms.cmp(&pb.lat_ms),
        "natType" => pa.nat.cmp(pb.nat),
        "version" => pa.version.cmp(pb.version),
        "tunnelProto" => pa.tunnel.cmp(pb.tunnel),
        "lossRate" => pa.loss.partial_cmp(&pb.loss).unwrap_or(Ordering::Equal),
        _ => Ordering::Equal,
    }
}

fn cell(ui: &mut Ui<'_>, peer: &Peer, column: &Column, t: cpui::Theme) {
    let width = column.width;
    match column.key {
        "ipv4" => {
            ui.text(&peer.ipv4).w(width).truncate();
        }
        "hostname" => {
            ui.text(&peer.hostname).w(width).truncate();
        }
        "cost" => {
            let text = match peer.cost {
                0 => "Local".to_string(),
                1 => "p2p".to_string(),
                n => format!("relay({n})"),
            };
            ui.text(text).w(width).truncate();
        }
        "latMs" => {
            let color = if peer.lat_ms < 30 {
                t.success
            } else if peer.lat_ms < 120 {
                t.warning
            } else {
                t.danger
            };
            ui.text(format_args!("{} ms", peer.lat_ms))
                .text_color(color)
                .w(width);
        }
        "natType" => {
            ui.text(peer.nat).w(width).truncate();
        }
        "version" => {
            ui.text(peer.version).muted().w(width);
        }
        "tunnelProto" => {
            ui.text(peer.tunnel).muted().w(width);
        }
        "lossRate" => {
            let color = if peer.loss <= 0.001 {
                t.muted_foreground
            } else if peer.loss < 0.1 {
                t.warning
            } else {
                t.danger
            };
            ui.text(format_args!("{:.1}%", peer.loss * 100.0))
                .text_color(color)
                .w(width);
        }
        _ => {}
    }
}

fn generate_peers(count: usize) -> Vec<Peer> {
    const NATS: [&str; 6] = [
        "OpenInternet",
        "FullCone",
        "Restricted",
        "PortRestricted",
        "Symmetric",
        "Unknown",
    ];
    const TUNNELS: [&str; 3] = ["udp", "tcp", "ws"];
    const VERSIONS: [&str; 3] = ["2.6.1", "2.6.0", "2.5.9"];
    let named = [
        "客厅路由器",
        "书房-NAS",
        "卧室-mini",
        "laptop-win",
        "phone-01",
        "树莓派-gw",
        "办公室-mac",
        "gaming-pc",
        "平板-客厅",
        "云主机-sh",
    ];

    (0..count)
        .map(|index| {
            let id = index as u32 + 1;
            let hostname = if count <= 36 && index < named.len() {
                named[index].to_string()
            } else {
                format!("peer-{id:04}")
            };
            let cost = if index % 2 == 0 { 1 } else { 2 + (index % 4) as u8 };
            let lat_ms = ((index * 37) % 260) as u32 + 3;
            Peer {
                id,
                ipv4: format!("10.126.{}.{}", 16 + (index / 200) % 200, 1 + (index * 7) % 250),
                hostname,
                cost,
                lat_ms,
                nat: NATS[index % NATS.len()],
                version: VERSIONS[index % VERSIONS.len()],
                tunnel: TUNNELS[index % TUNNELS.len()],
                loss: match index % 11 {
                    0 => 0.12,
                    1..=3 => 0.01,
                    _ => 0.0,
                },
            }
        })
        .collect()
}
