//! 配置页：配置卡片列表、拖拽排序、编辑弹窗、代理脚本导出与导入导出。
//!
//! 编辑弹窗与旧版一致使用居中模态框：遮罩 + 居中面板（最大宽度 896、最大高度约 88% 窗口），
//! 表单在面板内部滚动，标题与底部保存/取消按钮固定；Escape、点击遮罩或 Android 返回键关闭。

use std::collections::HashSet;

use cpui::{FileDialog, FileDialogOutcome, IconName, Key, Place, Style, Ui};
use hppet_core::{
    models::Profile,
    monitor::MonitorGroup,
    proxy_script::{ScriptOptions, build_proxy_script, suggested_network, suggested_subnets},
};
use serde_json::Value;

use crate::app::{HppetApp, Tab, ToastTone};
use crate::pages::peer_table::is_local_peer;
use crate::theme::{dim_color, line_soft_color};
use crate::widgets::{self, ButtonKind};

pub(crate) struct PeerEntry {
    pub key: u64,
    pub value: String,
}

pub(crate) struct ProfileDraft {
    pub profile: Profile,
    pub peers: Vec<PeerEntry>,
    pub next_peer_key: u64,
    pub exit_nodes_text: String,
    pub manual_routes_text: String,
    pub proxy_networks_text: String,
    pub port_forwards_text: String,
    pub listeners_text: String,
}

impl ProfileDraft {
    fn new(profile: Profile) -> Self {
        let peers: Vec<PeerEntry> = profile
            .peers
            .iter()
            .enumerate()
            .map(|(index, value)| PeerEntry {
                key: index as u64,
                value: value.clone(),
            })
            .collect();
        let next_peer_key = peers.len() as u64;
        Self {
            exit_nodes_text: profile.exit_nodes.join("\n"),
            manual_routes_text: profile.manual_routes.join("\n"),
            proxy_networks_text: profile.proxy_networks.join("\n"),
            port_forwards_text: profile.port_forwards.join("\n"),
            listeners_text: profile.listeners.join("\n"),
            profile,
            peers,
            next_peer_key,
        }
    }

    fn to_profile(&self) -> Profile {
        let mut profile = self.profile.clone();
        profile.peers = self
            .peers
            .iter()
            .map(|entry| entry.value.trim().to_string())
            .filter(|value| !value.is_empty())
            .collect();
        profile.exit_nodes = to_lines(&self.exit_nodes_text);
        profile.manual_routes = to_lines(&self.manual_routes_text);
        profile.proxy_networks = to_lines(&self.proxy_networks_text);
        profile.port_forwards = to_lines(&self.port_forwards_text);
        profile.listeners = to_lines(&self.listeners_text);
        profile
    }
}

pub(crate) struct ProfileSections {
    pub local: bool,
    pub connection: bool,
    pub proxy: bool,
    pub performance: bool,
    pub forwarding: bool,
    pub listeners: bool,
}

impl Default for ProfileSections {
    fn default() -> Self {
        // 默认折叠，打开弹窗先看到概览；需要时再展开分组。
        Self {
            local: false,
            connection: false,
            proxy: false,
            performance: false,
            forwarding: false,
            listeners: false,
        }
    }
}

#[derive(Clone)]
pub(crate) struct RestartPrompt {
    pub id: String,
    pub name: String,
}

#[derive(Clone)]
pub(crate) struct DeleteConfirm {
    pub id: String,
    pub name: String,
}

pub(crate) struct ProxyExportUi {
    pub profile: Profile,
    pub network: String,
    pub subnets: String,
    pub magic_dns: bool,
    pub preview: bool,
    pub message: String,
    pub message_error: bool,
}

impl ProxyExportUi {
    fn new(profile: Profile, active_cidr: Option<&str>) -> Self {
        let network = suggested_network(&profile, active_cidr);
        let subnets = suggested_subnets(&profile);
        let magic_dns = profile.accept_dns;
        Self {
            profile,
            network,
            subnets,
            magic_dns,
            preview: false,
            message: String::new(),
            message_error: false,
        }
    }

    fn script(&self) -> Result<String, String> {
        build_proxy_script(
            &self.profile,
            &ScriptOptions {
                network: self.network.clone(),
                subnets: self.subnets.clone(),
                magic_dns: self.magic_dns,
            },
        )
    }
}

/// 拖拽中的配置行：跟随指针，松开后插入目标位置。
pub(crate) struct ProfileDrag {
    id: String,
    /// 目标位置（配置顺序中的索引）
    to: usize,
    /// 指针到行顶部的距离
    offset: f32,
    /// 行的左边界、宽度与高度，浮层用
    x: f32,
    w: f32,
    h: f32,
}

pub(crate) struct ProfilesUi {
    pub draft: Option<ProfileDraft>,
    pub creating: bool,
    /// 列表拖拽状态
    pub drag: Option<ProfileDrag>,
    /// 上一帧每行 (x, y, w, h)，按显示顺序
    pub row_rects: Vec<(f32, f32, f32, f32)>,
    pub show_public: bool,
    pub sections: ProfileSections,
    /// 打开编辑弹窗时把表单滚动条复位到顶部。
    pub scroll_to_top: bool,
    pub restart_prompt: Option<RestartPrompt>,
    pub delete_confirm: Option<DeleteConfirm>,
    pub proxy_export: Option<ProxyExportUi>,
}

impl Default for ProfilesUi {
    fn default() -> Self {
        Self {
            draft: None,
            creating: false,
            drag: None,
            row_rects: Vec::new(),
            show_public: false,
            sections: ProfileSections::default(),
            scroll_to_top: false,
            restart_prompt: None,
            delete_confirm: None,
            proxy_export: None,
        }
    }
}

enum ProfilesAction {
    Select(String),
    New,
    Edit(Profile),
    Delete(Profile),
    ProxyExport(Profile),
    Reorder(Vec<String>),
    ExportAll,
    ImportAll,
}

struct PublicNode {
    group: String,
    name: String,
    address: String,
    ping: Option<i64>,
}

/// 配置行主体：图标、名称摘要与操作按钮；列表行与拖拽浮层共用。
fn profile_row_content(
    ui: &mut Ui<'_>,
    profile: &Profile,
    active: bool,
    running: bool,
    actions: &mut Vec<ProfilesAction>,
) {
    let t = ui.theme();
    // Wifi 图标方块
                                                let icon_bg = if active {
                                                    t.accent.alpha(0.1)
                                                } else {
                                                    t.muted
                                                };
                                                let icon_color = if active {
                                                    t.accent
                                                } else {
                                                    t.muted_foreground
                                                };
                                                ui.container(
                                                    Style::row()
                                                        .w(28)
                                                        .h(28)
                                                        .rounded(8)
                                                        .bg(icon_bg)
                                                        .items_center()
                                                        .justify_center(),
                                                )
                                                .children(|ui| {
                                                    ui.icon(IconName::Wifi)
                                                        .size(13.0)
                                                        .text_color(icon_color);
                                                });

                                                // 名称与摘要
                                                ui.column().w_fill().min_w(0).gap(2).children(|ui| {
                                                    ui.row().gap(6).items_center().children(|ui| {
                                                        let t = ui.theme();
                                                        ui.text(display_name(profile))
                                                            .text_size(13.0)
                                                            .font_medium()
                                                            .text_color(t.foreground)
                                                            .truncate();
                                                        if running {
                                                            let dot = ui.canvas(6, 6).paint(move |paint| {
                                                                paint.rounded(
                                                                    cpui::Rect::new(
                                                                        0.0, 0.0, 6.0, 6.0,
                                                                    ),
                                                                    3.0,
                                                                    t.success,
                                                                );
                                                            });
                                                            ui.tooltip(&dot, "运行中");
                                                        }
                                                        let t = ui.theme();
                                                        ui.row().gap(4).items_center().min_w(0).children(|ui| {
                                                            let t = ui.theme();
                                                            ui.icon(IconName::Globe)
                                                                .size(10.0)
                                                                .text_color(t.muted_foreground.alpha(0.7));
                                                            let network = if profile.network_name.is_empty() {
                                                                "未命名网络".to_string()
                                                            } else {
                                                                profile.network_name.clone()
                                                            };
                                                            ui.text(network)
                                                                .text_size(11.5)
                                                                .text_color(t.muted_foreground)
                                                                .truncate();
                                                        });
                                                        let _ = t;
                                                    });
                                                    let t = ui.theme();
                                                    let hostname = {
                                                        let trimmed = profile.hostname.trim();
                                                        if trimmed.is_empty() {
                                                            "自动".to_string()
                                                        } else {
                                                            trimmed.to_string()
                                                        }
                                                    };
                                                    let ip_text = if profile.use_dhcp {
                                                        "DHCP".to_string()
                                                    } else {
                                                        let trimmed = profile.ipv4.trim();
                                                        if trimmed.is_empty() {
                                                            "未设置".to_string()
                                                        } else {
                                                            trimmed.to_string()
                                                        }
                                                    };
                                                    let _ = t;
                                                    ui.row().gap(8).items_center().children(|ui| {
                                                        ui.row().gap(4).items_center().min_w(0).children(|ui| {
                                                            let t = ui.theme();
                                                            ui.icon(IconName::Server)
                                                                .size(10.0)
                                                                .text_color(t.muted_foreground.alpha(0.7));
                                                            ui.text(&hostname)
                                                                .text_size(11.0)
                                                                .text_color(dim_color(&t))
                                                                .tooltip(format_args!("Hostname：{hostname}"));
                                                        });
                                                        let t = ui.theme();
                                                        ui.text("·")
                                                            .text_size(11.0)
                                                            .text_color(t.muted_foreground.alpha(0.4));
                                                        ui.row().gap(4).items_center().min_w(0).children(|ui| {
                                                            let t = ui.theme();
                                                            ui.icon(IconName::Globe)
                                                                .size(10.0)
                                                                .text_color(t.muted_foreground.alpha(0.7));
                                                            ui.text(&ip_text)
                                                                .mono()
                                                                .text_size(11.0)
                                                                .text_color(dim_color(&t))
                                                                .tooltip(format_args!("IP：{ip_text}"));
                                                        });
                                                    });
                                                });

    // 行操作按钮
                                                ui.row().gap(2).items_center().children(|ui| {
                                                    if widgets::button(ui, "删除配置", ButtonKind::Ghost)
                                                        .icon(IconName::Trash)
                                                        .icon_only()
                                                        .small()
                                                        .tooltip("删除")
                                                        .clicked()
                                                    {
                                                        actions.push(ProfilesAction::Delete(profile.clone()));
                                                    }
                                                    if widgets::button(ui, "导出脚本", ButtonKind::Ghost)
                                                        .icon(IconName::FileCode)
                                                        .icon_only()
                                                        .small()
                                                        .tooltip("导出脚本")
                                                        .clicked()
                                                    {
                                                        actions.push(ProfilesAction::ProxyExport(
                                                            profile.clone(),
                                                        ));
                                                    }
                                                    if widgets::button(ui, "编辑配置", ButtonKind::Ghost)
                                                        .icon(IconName::Edit)
                                                        .icon_only()
                                                        .small()
                                                        .tooltip("编辑")
                                                        .clicked()
                                                    {
                                                        actions.push(ProfilesAction::Edit(profile.clone()));
                                                    }
                                                });
}

fn display_name(profile: &Profile) -> String {
    if !profile.name.is_empty() {
        profile.name.clone()
    } else if !profile.network_name.is_empty() {
        profile.network_name.clone()
    } else {
        "未命名配置".into()
    }
}

fn to_lines(value: &str) -> Vec<String> {
    value
        .split('\n')
        .map(|line| line.trim().to_string())
        .filter(|line| !line.is_empty())
        .collect()
}

fn normalize_value(value: Value) -> Value {
    match value {
        Value::String(text) => Value::String(text.trim().to_string()),
        Value::Array(items) => Value::Array(
            items
                .into_iter()
                .filter_map(|item| match item {
                    Value::String(text) => {
                        let trimmed = text.trim().to_string();
                        (!trimmed.is_empty()).then_some(Value::String(trimmed))
                    }
                    other => Some(other),
                })
                .collect(),
        ),
        other => other,
    }
}

/// 判断两份配置是否改动了会影响组网的字段（显示名称、创建时间等不算）。
fn affects_networking(prev: &Profile, next: &Profile) -> bool {
    let (Ok(Value::Object(prev)), Ok(Value::Object(next))) = (
        serde_json::to_value(prev),
        serde_json::to_value(next),
    ) else {
        return true;
    };
    let ignored = ["id", "name", "createdAt"];
    let mut keys: HashSet<String> = prev.keys().cloned().collect();
    keys.extend(next.keys().cloned());
    for key in keys {
        if ignored.contains(&key.as_str()) {
            continue;
        }
        let before = prev.get(&key).cloned().map(normalize_value);
        let after = next.get(&key).cloned().map(normalize_value);
        if before != after {
            return true;
        }
    }
    false
}

fn clean_node_name(name: &str, address: &str) -> String {
    let mut value = name.replace(address, "");
    value = value.trim().to_string();
    value = value
        .trim_start_matches(|ch: char| {
            ch.is_whitespace() || matches!(ch, '（' | '(' | '·' | '-' | '—')
        })
        .to_string();
    value = value
        .trim_end_matches(|ch: char| ch.is_whitespace() || matches!(ch, '）' | ')'))
        .to_string();
    if value.is_empty() {
        address.to_string()
    } else {
        value
    }
}

fn collect_public_nodes(nodes: &[MonitorGroup]) -> Vec<PublicNode> {
    let mut seen: HashSet<String> = HashSet::new();
    let mut out = Vec::new();
    for group in nodes {
        for monitor in &group.monitors {
            if !monitor.online || monitor.masked {
                continue;
            }
            let Some(address) = monitor.address.as_ref() else {
                continue;
            };
            if !seen.insert(address.clone()) {
                continue;
            }
            out.push(PublicNode {
                group: group.name.clone(),
                name: monitor.name.clone(),
                address: address.clone(),
                ping: monitor.ping,
            });
            if out.len() >= 30 {
                return out;
            }
        }
    }
    out
}

fn profile_section<'a>(
    ui: &mut Ui<'a>,
    title: &str,
    icon: IconName,
    open: &mut bool,
    children: impl FnOnce(&mut Ui<'a>),
) -> cpui::Response {
    let t = ui.theme();
    let border = t.border.alpha(0.7);
    let bg = t.background.mix(t.surface, 0.3);
    let (_, outer) = ui
        .container(
            Style::column()
                .w_fill()
                .rounded(10)
                .border(1, border)
                .bg(bg),
        )
        .children_with_response(|ui| {
        let hover_bg = ui.theme().muted;
        let (_, header) = ui
            .container(
                Style::row()
                    .w_fill()
                    .px(14)
                    .py(10)
                    .gap(8)
                    .items_center(),
            )
            .hover(move |style| style.bg(hover_bg))
            .children_with_response(|ui| {
                let t = ui.theme();
                ui.icon(icon).size(14.0).text_color(t.accent);
                ui.text(title)
                    .text_size(13.0)
                    .font_medium()
                    .text_color(t.foreground);
                ui.spacer();
                let chevron = if *open {
                    IconName::ChevronUp
                } else {
                    IconName::ChevronDown
                };
                ui.icon(chevron)
                    .size(14.0)
                    .text_color(t.muted_foreground);
            });
        // 触摸设备上滚动区会先接管按下事件，显式 grab 才能让整行标题收到点击。
        ui.grab(&header);
        if header.clicked() {
            *open = !*open;
        }
        if *open {
            widgets::divider(ui);
            ui.container(Style::column().w_fill().px(14).py(14).gap(12))
                .children(children);
        }
    });
    outer
}

impl HppetApp {
    pub(crate) fn profiles_page(&mut self, ui: &mut Ui<'_>) {
        let mut actions: Vec<ProfilesAction> = Vec::new();
        let profiles_snapshot = self.profiles.clone();
        let selected_id = self.selected_id.clone();
        let running_id = if self.status.running {
            self.status.profile_id.clone()
        } else {
            None
        };
        let has_profiles = !profiles_snapshot.is_empty();

        ui.scroll().fill().p(24).gap(14).children(|ui| {
            widgets::page_header(
                ui,
                "配置",
                Some("每套配置对应一个 EasyTier 网络，可保存多套随时切换"),
                |ui| {
                    if widgets::button(ui, "导出", ButtonKind::Outline)
                        .icon(IconName::Download)
                        .small()
                        .disabled(!has_profiles)
                        .clicked()
                    {
                        actions.push(ProfilesAction::ExportAll);
                    }
                    if widgets::button(ui, "导入", ButtonKind::Outline)
                        .icon(IconName::Upload)
                        .small()
                        .clicked()
                    {
                        actions.push(ProfilesAction::ImportAll);
                    }
                    if widgets::button(ui, "新建配置", ButtonKind::Primary)
                        .icon(IconName::Plus)
                        .clicked()
                    {
                        actions.push(ProfilesAction::New);
                    }
                },
            );

            if !has_profiles {
                widgets::card(ui)
                    .min_h(260)
                    .border_dashed()
                    .items_center()
                    .justify_center()
                    .children(|ui| {
                        widgets::empty(
                            ui,
                            IconName::Layers,
                            "还没有配置",
                            "新建一套配置，填写网络名称和密钥后即可连接。",
                        );
                    });
            } else {
                let t = ui.theme();
                let line_color = t.border;
                let list_bg = t.surface;
                let mut display = profiles_snapshot.clone();
                // 拖拽中：把被拖项移到目标位置
                if let Some(drag) = &self.profiles_ui.drag {
                    if let Some(from) = display.iter().position(|profile| profile.id == drag.id) {
                        let to = drag.to.min(display.len().saturating_sub(1));
                        let item = display.remove(from);
                        display.insert(to, item);
                    }
                }
                // 按指针位置换算目标行号
                if let Some(drag) = &mut self.profiles_ui.drag {
                    if let Some((_, pointer_y)) = ui.pointer() {
                        let rects = &self.profiles_ui.row_rects;
                        if let Some((_, top, _, _)) = rects.first() {
                            let avg_h =
                                rects.iter().map(|row| row.3).sum::<f32>() / rects.len() as f32;
                            if avg_h > 1.0 {
                                let center = pointer_y - drag.offset + avg_h / 2.0;
                                let last = display.len().saturating_sub(1) as isize;
                                let to = ((center - top) / avg_h).round() as isize;
                                drag.to = to.clamp(0, last) as usize;
                            }
                        }
                    }
                }
                let mut row_rects: Vec<(f32, f32, f32, f32)> = Vec::with_capacity(display.len());
                ui.container(
                    Style::column()
                        .w_fill()
                        .bg(list_bg)
                        .border(1, line_color)
                        .rounded(t.radius_lg),
                )
                .children(|ui| {
                    for (index, profile) in display.iter().enumerate() {
                        let t = ui.theme();
                        let active = selected_id.as_deref() == Some(profile.id.as_str());
                        let running = running_id.as_deref() == Some(profile.id.as_str());
                        let dragging = self
                            .profiles_ui
                            .drag
                            .as_ref()
                            .is_some_and(|drag| drag.id == profile.id);
                        if dragging {
                            // 被拖的行浮起来，列表里留出等高的空位
                            let height = self.profiles_ui.drag.as_ref().map_or(56.0, |drag| drag.h);
                            let (_, empty) = ui
                                .container(Style::column().w_fill().h(height))
                                .children_with_response(|_| {});
                            row_rects.push((
                                empty.rect().x,
                                empty.rect().y,
                                empty.rect().w,
                                empty.rect().h,
                            ));
                            continue;
                        }
                        let active_bg = t.surface.mix(t.accent, 0.07);
                        let bg = if active { active_bg } else { t.surface };
                        let (_, row) = ui
                            .container(
                                Style::row()
                                    .w_fill()
                                    .bg(bg)
                                    .px(12)
                                    .py(10)
                                    .gap(10)
                                    .items_center(),
                            )
                            .children_with_response(|ui| {
                                // 拖拽手柄：按下即开始拖动，不用长按
                                let (_, handle) = ui
                                    .container(
                                        Style::row()
                                            .w(14)
                                            .h(20)
                                            .items_center()
                                            .justify_center(),
                                    )
                                    .children_with_response(|ui| {
                                        let t = ui.theme();
                                        ui.icon(IconName::GripVertical)
                                            .size(14.0)
                                            .text_color(t.muted_foreground.alpha(0.5))
                                            .tooltip("按住拖动调整顺序");
                                    });
                                ui.grab(&handle);
                                if handle.pressed() && self.profiles_ui.drag.is_none() {
                                    if let Some((_, pointer_y)) = ui.pointer() {
                                        let (x, top, w, h) = self
                                            .profiles_ui
                                            .row_rects
                                            .get(index)
                                            .copied()
                                            .unwrap_or((0.0, pointer_y, 200.0, 56.0));
                                        self.profiles_ui.drag = Some(ProfileDrag {
                                            id: profile.id.clone(),
                                            to: index,
                                            offset: pointer_y - top,
                                            x,
                                            w,
                                            h,
                                        });
                                    }
                                }
                                profile_row_content(ui, profile, active, running, &mut actions);
                            });
                        row_rects.push((row.rect().x, row.rect().y, row.rect().w, row.rect().h));
                        if row.clicked() && self.profiles_ui.drag.is_none() {
                            actions.push(ProfilesAction::Select(profile.id.clone()));
                        }
                        ui.container(
                            Style::row()
                                .w_fill()
                                .h(1)
                                .bg(line_soft_color(&t)),
                        );
                    }
                });
                self.profiles_ui.row_rects = row_rects;
                // 松开指针：提交新顺序
                if self.profiles_ui.drag.is_some() && !ui.input().down {
                    self.profiles_ui.drag = None;
                    let ids: Vec<String> = display.iter().map(|profile| profile.id.clone()).collect();
                    if ids != profiles_snapshot.iter().map(|p| p.id.clone()).collect::<Vec<_>>() {
                        actions.push(ProfilesAction::Reorder(ids));
                    }
                }
                // 悬浮跟随指针的拖拽行
                if let Some(drag) = &self.profiles_ui.drag {
                    if let (Some((_, pointer_y)), Some(profile)) = (
                        ui.pointer(),
                        profiles_snapshot.iter().find(|profile| profile.id == drag.id),
                    ) {
                        let t = ui.theme();
                        let active = selected_id.as_deref() == Some(profile.id.as_str());
                        let running = running_id.as_deref() == Some(profile.id.as_str());
                        let mut float_actions: Vec<ProfilesAction> = Vec::new();
                        let shadow = t.shadow.alpha(0.22);
                        ui.overlay(Place::At(drag.x, pointer_y - drag.offset))
                            .children(|ui| {
                                ui.container(
                                    Style::row()
                                        .w(drag.w)
                                        .h(drag.h)
                                        .rounded(t.radius_lg)
                                        .bg(t.surface)
                                        .shadow(18, 4, shadow)
                                        .px(12)
                                        .py(10)
                                        .gap(10)
                                        .items_center(),
                                )
                                .children(|ui| {
                                    ui.container(
                                        Style::row()
                                            .w(14)
                                            .h(20)
                                            .items_center()
                                            .justify_center(),
                                    )
                                    .children(|ui| {
                                        let t = ui.theme();
                                        ui.icon(IconName::GripVertical)
                                            .size(14.0)
                                            .text_color(t.accent);
                                    });
                                    profile_row_content(
                                        ui,
                                        profile,
                                        active,
                                        running,
                                        &mut float_actions,
                                    );
                                });
                            });
                        let _ = float_actions;
                    }
                }
            }
        });

        // ---- 应用列表动作 ----
        for action in actions {
            match action {
                ProfilesAction::Select(id) => self.selected_id = Some(id),
                ProfilesAction::New => {
                    self.profiles_ui.draft = Some(ProfileDraft::new(Profile::default()));
                    self.profiles_ui.creating = true;
                    self.profiles_ui.show_public = false;
                    self.profiles_ui.sections = ProfileSections::default();
                    self.profiles_ui.scroll_to_top = true;
                }
                ProfilesAction::Edit(profile) => {
                    self.profiles_ui.draft = Some(ProfileDraft::new(profile));
                    self.profiles_ui.creating = false;
                    self.profiles_ui.show_public = false;
                    self.profiles_ui.sections = ProfileSections::default();
                    self.profiles_ui.scroll_to_top = true;
                }
                ProfilesAction::Delete(profile) => {
                    self.profiles_ui.delete_confirm = Some(DeleteConfirm {
                        id: profile.id.clone(),
                        name: display_name(&profile),
                    });
                    ui.open_dialog("profile-delete-confirm");
                }
                ProfilesAction::ProxyExport(profile) => {
                    let active_cidr = if self.status.running
                        && self.status.profile_id.as_deref() == Some(profile.id.as_str())
                    {
                        self.peers.iter().find(|peer| is_local_peer(peer)).map(|peer| {
                            if !peer.cidr.is_empty() {
                                peer.cidr.clone()
                            } else {
                                peer.ipv4.clone()
                            }
                        })
                    } else {
                        None
                    };
                    self.profiles_ui.proxy_export = Some(ProxyExportUi::new(
                        profile,
                        active_cidr.as_deref(),
                    ));
                    ui.open_dialog("proxy-export");
                }
                ProfilesAction::Reorder(ids) => self.reorder_profiles(&ids),
                ProfilesAction::ExportAll => {
                    ui.show_file_dialog(
                        "profiles-export",
                        FileDialog::save_file()
                            .title("导出配置")
                            .file_name("hppet-profiles.json")
                            .filter("JSON", &["json"]),
                    );
                }
                ProfilesAction::ImportAll => {
                    ui.show_file_dialog(
                        "profiles-import",
                        FileDialog::open_file()
                            .title("导入配置")
                            .filter("JSON", &["json"]),
                    );
                }
            }
        }

        // ---- 配置文件对话框结果 ----
        let export_outcome = match ui.file_dialog_outcome("profiles-export") {
            Some(FileDialogOutcome::Chosen(paths)) => paths.first().cloned(),
            Some(FileDialogOutcome::Unavailable) => {
                self.notify("当前系统无法打开文件对话框", ToastTone::Err);
                None
            }
            _ => None,
        };
        if let Some(path) = export_outcome {
            match self.core.profiles_export(&path.to_string_lossy()) {
                Ok(count) => self.notify(format!("已导出 {count} 个配置"), ToastTone::Ok),
                Err(error) => self.notify(error, ToastTone::Err),
            }
        }
        let import_outcome = match ui.file_dialog_outcome("profiles-import") {
            Some(FileDialogOutcome::Chosen(paths)) => paths.first().cloned(),
            Some(FileDialogOutcome::Unavailable) => {
                self.notify("当前系统无法打开文件对话框", ToastTone::Err);
                None
            }
            _ => None,
        };
        if let Some(path) = import_outcome {
            let before = self.profiles.len();
            match self.core.profiles_import(&path.to_string_lossy()) {
                Ok(list) => {
                    let count = list.len().saturating_sub(before);
                    if let Some(last) = list.last() {
                        self.selected_id = Some(last.id.clone());
                    }
                    self.profiles = list;
                    self.notify(format!("已导入 {count} 个配置"), ToastTone::Ok);
                }
                Err(error) => self.notify(error, ToastTone::Err),
            }
        }

        // ---- 编辑弹窗（Sheet）----
        let mut state = std::mem::take(&mut self.profiles_ui);
        let public_nodes = collect_public_nodes(&self.nodes);
        let nodes_loading = self.nodes_loading;
        let nodes_stale = match self.nodes_at {
            Some(at) => crate::format::now_ms().saturating_sub(at) > 60_000,
            None => true,
        };
        let mut pull_nodes_requested = false;

        if let Some(mut draft) = state.draft.take() {
            let ProfilesUi {
                creating,
                show_public,
                sections,
                scroll_to_top,
                ..
            } = &mut state;
            let is_new = *creating || draft.profile.id.is_empty();
            let title = if *creating {
                "新建配置".to_string()
            } else {
                display_name(&draft.profile)
            };
            let id_badge = (!is_new).then(|| {
                let tail: String = draft
                    .profile
                    .id
                    .chars()
                    .rev()
                    .take(6)
                    .collect::<Vec<_>>()
                    .into_iter()
                    .rev()
                    .collect();
                format!("ID {tail}")
            });
            let mut save_clicked = false;
            let mut cancel_clicked = false;
            let mut add_public_peer: Option<String> = None;
            let mut remove_peer_keys: Vec<u64> = Vec::new();
            let mut toggle_public = false;

            // 居中模态框：宽度与旧版 max-w-4xl（896）一致，高度约 88% 窗口，内部表单滚动
            let t = ui.theme();
            let (win_w, win_h) = ui.window_size();
            let android = cfg!(target_os = "android");
            let panel_width = if android {
                (win_w - 48.0).clamp(280.0, 640.0)
            } else {
                (win_w - 32.0).clamp(320.0, 896.0)
            };
            let panel_height = if android {
                (win_h * 0.72).max(200.0)
            } else {
                ((win_h - 48.0).min(win_h * 0.8)).max(200.0)
            };
            let panel_style = Style::column()
                .w(panel_width)
                .h(panel_height)
                .p(if android { 12.0 } else { 20.0 })
                .gap(12)
                .rounded(16)
                .border(1, t.border.alpha(0.8))
                .bg(crate::theme::panel_color(&t))
                .shadow(40, 16, t.shadow)
                .overflow_hidden();
            let scrim_style = Style::default().bg(t.scrim);
            let (_, scrim) = ui
                .overlay(Place::Fill)
                .style(scrim_style)
                .children_with_response(|_| {});
            let scrim_clicked = scrim.clicked();

            ui.overlay(Place::Center).style(panel_style).children(|ui| {
                // 标题栏
                ui.row().w_fill().gap(8).items_center().children(|ui| {
                    let t = ui.theme();
                    ui.icon(IconName::Server).size(15.0).text_color(t.accent);
                    ui.text(&title)
                        .text_size(14.0)
                        .font_medium()
                        .text_color(t.foreground);
                    if let Some(badge) = id_badge.as_deref() {
                        widgets::badge(ui, badge, widgets::BadgeTone::Neutral);
                    }
                });
                let (_, editor_scroll) = ui
                    .scroll()
                    .fill()
                    .w_fill()
                    .gap(12)
                    .scrollbar(cpui::Scrollbar::Never)
                    .children_with_response(|ui| {
                        // 基本信息
                        ui.grid(330.0).w_fill().gap(12).children(|ui| {
                            widgets::field(ui, "配置名称", None, |ui| {
                                widgets::input(ui, &mut draft.profile.name, "例如：家里、公司")
                                    .changed();
                            });
                            widgets::field(ui, "网络名称", Some("支持中文"), |ui| {
                                widgets::input(
                                    ui,
                                    &mut draft.profile.network_name,
                                    "与其它节点保持一致",
                                )
                                .changed();
                            });
                            widgets::field(ui, "网络密钥", None, |ui| {
                                ui.text_input(&mut draft.profile.network_secret)
                                    .password()
                                    .revealable()
                                    .placeholder("网络密码")
                                    .w_fill();
                            });
                            widgets::field(ui, "Hostname", Some("可选"), |ui| {
                                widgets::input(
                                    ui,
                                    &mut draft.profile.hostname,
                                    "在虚拟网中显示的名字",
                                )
                                .changed();
                            });
                        });

                        // 自动分配虚拟 IP
                        let t = ui.theme();
                        let box_bg = t.background.mix(t.surface, 0.3);
                        let box_border = t.border.alpha(0.7);
                        ui.container(
                            Style::column()
                                .w_fill()
                                .rounded(10)
                                .border(1, box_border)
                                .bg(box_bg)
                                .p(14)
                                .gap(10),
                        )
                        .children(|ui| {
                            ui.row()
                                .w_fill()
                                .gap(12)
                                .items_center()
                                .justify_between()
                                .children(|ui| {
                                    let t = ui.theme();
                                    ui.column().gap(2).min_w(0).w_fill().children(|ui| {
                                        let t = ui.theme();
                                        ui.text("自动分配虚拟 IP")
                                            .text_size(13.0)
                                            .font_medium()
                                            .text_color(t.foreground);
                                        let desc = if cfg!(target_os = "android") {
                                            "首次分配可能需要 20-30 秒；填写固定 IP 可更快连接"
                                        } else {
                                            "使用 DHCP 时由 EasyTier 自动分配，冲突会自动变更"
                                        };
                                        ui.text(desc)
                                            .text_size(12.0)
                                            .text_color(t.muted_foreground);
                                    });
                                    if ui
                                        .switch(&mut draft.profile.use_dhcp, "")
                                        .changed()
                                    {
                                    }
                                    let _ = t;
                                });
                            if !cfg!(target_os = "android") && draft.profile.no_tun {
                                ui.alert("已开启无 TUN 模式，本机不会创建虚拟网卡，虚拟 IP 也不会生效；此时只能通过子网代理访问其他节点。")
                                    .warning();
                            }
                            if !draft.profile.use_dhcp {
                                widgets::field(
                                    ui,
                                    "虚拟 IPv4",
                                    Some("需与网络内其它节点同网段"),
                                    |ui| {
                                        widgets::input(
                                            ui,
                                            &mut draft.profile.ipv4,
                                            "例如 10.144.144.1/24",
                                        )
                                        .changed();
                                    },
                                );
                            }
                        });

                        // 初始节点 peers
                        ui.column().w_fill().gap(8).children(|ui| {
                            ui.row()
                                .w_fill()
                                .items_center()
                                .justify_between()
                                .children(|ui| {
                                    let t = ui.theme();
                                    ui.text("初始节点 peers")
                                        .text_size(12.5)
                                        .font_medium()
                                        .text_color(dim_color(&t));
                                    if widgets::button(ui, "公共节点", ButtonKind::Ghost)
                                        .icon(IconName::Globe)
                                        .small()
                                        .clicked()
                                    {
                                        toggle_public = true;
                                    }
                                });
                            if *show_public {
                                let t = ui.theme();
                                let panel_bg = t.background.mix(t.surface, 0.25);
                                let panel_border = t.border.alpha(0.7);
                                ui.container(
                                    Style::column()
                                        .w_fill()
                                        .rounded(10)
                                        .border(1, panel_border)
                                        .bg(panel_bg)
                                        .p(8)
                                        .gap(4),
                                )
                                .children(|ui| {
                                    ui.row()
                                        .w_fill()
                                        .px(4)
                                        .items_center()
                                        .justify_between()
                                        .children(|ui| {
                                            let t = ui.theme();
                                            let label = if nodes_loading {
                                                "正在获取公共节点…".to_string()
                                            } else {
                                                format!("在线公共节点 {}", public_nodes.len())
                                            };
                                            ui.text(label)
                                                .text_size(11.5)
                                                .text_color(t.muted_foreground);
                                            if widgets::button(
                                                ui,
                                                "刷新公共节点",
                                                ButtonKind::Ghost,
                                            )
                                            .icon(IconName::Refresh)
                                            .icon_only()
                                            .small()
                                            .tooltip("刷新公共节点")
                                            .loading(nodes_loading)
                                            .clicked()
                                            {
                                                pull_nodes_requested = true;
                                            }
                                        });
                                    if public_nodes.is_empty() && !nodes_loading {
                                        let t = ui.theme();
                                        ui.text("没有拿到在线公共节点，可稍后刷新或手动填写地址")
                                            .text_size(11.5)
                                            .text_color(t.muted_foreground);
                                    }
                                    ui.scroll()
                                        .w_fill()
                                        .max_h(200.0)
                                        .gap(2)
                                        .scrollbar_gutter()
                                        .children(|ui| {
                                        for node in &public_nodes {
                                            let added = draft
                                                .peers
                                                .iter()
                                                .any(|entry| entry.value.trim() == node.address);
                                            let t = ui.theme();
                                            let row_bg = t.muted;
                                            ui.container(
                                                Style::row()
                                                    .w_fill()
                                                    .gap(8)
                                                    .px(8)
                                                    .py(4)
                                                    .items_center()
                                                    .rounded(6),
                                            )
                                            .hover(move |style| style.bg(row_bg))
                                            .children(|ui| {
                                                ui.column()
                                                    .w_fill()
                                                    .min_w(0)
                                                    .gap(1)
                                                    .children(|ui| {
                                                        let t = ui.theme();
                                                        let label = clean_node_name(
                                                            &node.name,
                                                            &node.address,
                                                        );
                                                        ui.text(label)
                                                            .text_size(12.5)
                                                            .text_color(t.foreground)
                                                            .truncate()
                                                            .tooltip(&node.group);
                                                        ui.text(&node.address)
                                                            .mono()
                                                            .text_size(11.0)
                                                            .text_color(t.muted_foreground)
                                                            .truncate();
                                                    });
                                                if let Some(ping) = node.ping {
                                                    let t = ui.theme();
                                                    ui.text(format_args!("{ping} ms"))
                                                        .mono()
                                                        .text_size(11.0)
                                                        .text_color(t.muted_foreground);
                                                }
                                                let kind = if added {
                                                    ButtonKind::Ghost
                                                } else {
                                                    ButtonKind::Outline
                                                };
                                                if widgets::button(
                                                    ui,
                                                    if added { "已添加" } else { "添加" },
                                                    kind,
                                                )
                                                .small()
                                                .disabled(added)
                                                .clicked()
                                                {
                                                    add_public_peer =
                                                        Some(node.address.clone());
                                                }
                                            });
                                        }
                                    });
                                });
                            }
                            // 节点列表（可拖动排序）
                            let moved_peers = ui
                                .reorderable(&mut draft.peers[..], |entry| entry.key)
                                .w_fill()
                                .gap(6)
                                .show(|ui, entry, _| {
                                    ui.row()
                                        .w_fill()
                                        .gap(8)
                                        .items_center()
                                        .children(|ui| {
                                            let t = ui.theme();
                                            ui.icon(IconName::GripVertical)
                                                .size(14.0)
                                                .text_color(t.muted_foreground.alpha(0.5))
                                                .tooltip("拖动调整节点顺序");
                                            ui.text_input(&mut entry.value)
                                                .placeholder("tcp://1.2.3.4:11010")
                                                .w_fill();
                                            if widgets::button(ui, "删除节点", ButtonKind::Outline)
                                                .icon(IconName::Trash)
                                                .icon_only()
                                                .tooltip("删除节点")
                                                .clicked()
                                            {
                                                remove_peer_keys.push(entry.key);
                                            }
                                        });
                                });
                            let _ = moved_peers;
                            for key in remove_peer_keys {
                                draft.peers.retain(|entry| entry.key != key);
                            }
                            if let Some(address) = add_public_peer.take() {
                                if !draft
                                    .peers
                                    .iter()
                                    .any(|entry| entry.value.trim() == address)
                                {
                                    draft.peers.push(PeerEntry {
                                        key: draft.next_peer_key,
                                        value: address,
                                    });
                                    draft.next_peer_key += 1;
                                }
                            }
                            if widgets::button(ui, "添加节点", ButtonKind::Outline)
                                .icon(IconName::Plus)
                                .small()
                                .clicked()
                            {
                                draft.peers.push(PeerEntry {
                                    key: draft.next_peer_key,
                                    value: String::new(),
                                });
                                draft.next_peer_key += 1;
                            }
                        });

                        // ---- 折叠配置分组 ----
                        profile_section(
                            ui,
                            "本机信息",
                            IconName::Monitor,
                            &mut sections.local,
                            |ui| {
                                ui.grid(230.0).w_fill().gap(10).children(|ui| {
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.enable_ipv6,
                                        "启用 IPv6",
                                        Some("关闭后添加 --disable-ipv6，只使用 IPv4 建立连接"),
                                    );
                                    if !cfg!(target_os = "android") {
                                        widgets::check(
                                            ui,
                                            &mut draft.profile.no_tun,
                                            "无 TUN 模式",
                                            Some("不创建虚拟网卡，仅参与转发和子网代理；不需要管理员权限"),
                                        );
                                        widgets::check(
                                            ui,
                                            &mut draft.profile.bind_device,
                                            "仅使用物理网卡",
                                            Some("把连接套接字绑定到物理网卡，避免与 Clash 等 TUN 的路由冲突"),
                                        );
                                    }
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.accept_dns,
                                        "启用魔法 DNS",
                                        Some("可以用 hostname.et.net 访问其他节点，会修改系统 DNS 设置"),
                                    );
                                    if cfg!(windows) {
                                        widgets::check(
                                            ui,
                                            &mut draft.profile.udp_broadcast_relay,
                                            "UDP 广播中继",
                                            Some("仅 Windows：捕获物理网卡上的 UDP 广播并转发，帮助局域网游戏发现房间"),
                                        );
                                    }
                                    if !cfg!(target_os = "android") {
                                        widgets::check(
                                            ui,
                                            &mut draft.profile.ipv6_public_addr_auto,
                                            "自动获取公网 IPv6",
                                            Some("从共享了公网 IPv6 子网的对等节点获取一个地址"),
                                        );
                                    }
                                });
                            },
                        );

                        profile_section(
                            ui,
                            "连接方式",
                            IconName::Globe,
                            &mut sections.connection,
                            |ui| {
                                ui.grid(230.0).w_fill().gap(10).children(|ui| {
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.p2p_only,
                                        "仅 P2P",
                                        Some("只与已经建立 P2P 连接的对等节点通信"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_p2p,
                                        "禁用 P2P",
                                        Some("禁用普通自动 P2P，强制走中继转发"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.lazy_p2p,
                                        "延迟 P2P",
                                        Some("只有实际流量需要某节点时才尝试建立 P2P"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.need_p2p,
                                        "需要 P2P",
                                        Some("声明其他节点应主动与本节点建立 P2P"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_tcp_hole_punching,
                                        "禁用 TCP 打洞",
                                        Some("关闭 TCP 打洞，仅保留 UDP 打洞"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_udp_hole_punching,
                                        "禁用 UDP 打洞",
                                        Some("关闭 UDP 打洞；UDP 被代理接管时可以试试"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_sym_hole_punching,
                                        "禁用对称 NAT 打洞",
                                        Some("对称 NAT 打洞可能被运营商封锁，禁用后更稳但可能连不上 NAT4 对端"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_upnp,
                                        "禁用 UPnP",
                                        Some("关闭运行时 UPnP/NAT-PMP 自动端口映射"),
                                    );
                                });
                            },
                        );

                        profile_section(
                            ui,
                            "连接代理",
                            IconName::Share,
                            &mut sections.proxy,
                            |ui| {
                                ui.grid(230.0).w_fill().gap(10).children(|ui| {
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.enable_kcp_proxy,
                                        "启用 KCP 代理",
                                        Some("用 KCP 代理 TCP 流，改善丢包网络下的延迟与吞吐"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_kcp_input,
                                        "禁用 KCP 输入",
                                        Some("不允许其他节点用 KCP 代理访问本节点"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.enable_quic_proxy,
                                        "启用 QUIC 代理",
                                        Some("用 QUIC 代理 TCP 流，改善丢包网络下的延迟与吞吐"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_quic_input,
                                        "禁用 QUIC 输入",
                                        Some("不允许其他节点用 QUIC 代理访问本节点"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.use_smoltcp,
                                        "使用用户态协议栈",
                                        Some("为子网代理和 KCP 代理启用 smoltcp，配合无 TUN 模式使用"),
                                    );
                                });
                            },
                        );

                        profile_section(
                            ui,
                            "性能与安全",
                            IconName::Zap,
                            &mut sections.performance,
                            |ui| {
                                ui.grid(230.0).w_fill().gap(10).children(|ui| {
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.latency_first,
                                        "延迟优先",
                                        Some("优先使用最低延迟路径，而不是最短跳数"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.multi_thread,
                                        "启用多线程",
                                        Some("多线程可提高吞吐，默认开启"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.private_mode,
                                        "启用私有模式",
                                        Some("只允许能验证相同 network secret 的节点接入"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.disable_encryption,
                                        "禁用加密",
                                        Some("关闭对等节点通信加密，必须与对端设置一致；能省 CPU 但不安全"),
                                    );
                                });
                                ui.grid(220.0).w_fill().gap(12).children(|ui| {
                                    widgets::field(ui, "线程数", None, |ui| {
                                        widgets::input(
                                            ui,
                                            &mut draft.profile.multi_thread_count,
                                            "留空默认为 2",
                                        )
                                        .changed();
                                    });
                                    widgets::field(ui, "加密算法", None, |ui| {
                                        let options: Vec<(String, &str)> = [
                                            ("", "默认 aes-gcm"),
                                            ("aes-gcm", "aes-gcm"),
                                            ("aes-256-gcm", "aes-256-gcm"),
                                            ("chacha20", "chacha20"),
                                            ("xor", "xor"),
                                        ]
                                        .iter()
                                        .map(|(value, label)| (value.to_string(), *label))
                                        .collect();
                                        let mut current =
                                            draft.profile.encryption_algorithm.clone();
                                        if ui.select(&mut current, &options).w_fill().changed() {
                                            draft.profile.encryption_algorithm = current;
                                        }
                                    });
                                    if !cfg!(target_os = "android") {
                                        widgets::field(ui, "压缩算法", None, |ui| {
                                            let options: Vec<(String, &str)> = [
                                                ("", "无压缩"),
                                                ("zstd", "zstd"),
                                            ]
                                            .iter()
                                            .map(|(value, label)| (value.to_string(), *label))
                                            .collect();
                                            let mut current =
                                                draft.profile.compression_algo.clone();
                                            if ui
                                                .select(&mut current, &options)
                                                .w_fill()
                                                .changed()
                                            {
                                                draft.profile.compression_algo = current;
                                            }
                                        });
                                    }
                                });
                            },
                        );

                        profile_section(
                            ui,
                            "代理与转发",
                            IconName::Share,
                            &mut sections.forwarding,
                            |ui| {
                                ui.grid(230.0).w_fill().gap(10).children(|ui| {
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.enable_exit_node,
                                        "启用出口节点",
                                        Some("允许本节点转发其他节点的全部流量"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.relay_all_peer_rpc,
                                        "转发 RPC 包",
                                        Some("即使不在转发白名单中，也转发对等节点的 RPC，帮助其建立 P2P"),
                                    );
                                    widgets::check(
                                        ui,
                                        &mut draft.profile.proxy_forward_by_system,
                                        "系统转发",
                                        Some("通过系统内核转发子网代理数据包，禁用内置 NAT"),
                                    );
                                });
                                ui.grid(330.0).w_fill().gap(12).children(|ui| {
                                    widgets::field(ui, "Socks5 端口", None, |ui| {
                                        widgets::input(
                                            ui,
                                            &mut draft.profile.socks5,
                                            "留空不开启，例如 1080",
                                        )
                                        .changed();
                                    });
                                    widgets::field(ui, "转发白名单网络", None, |ui| {
                                        widgets::input(
                                            ui,
                                            &mut draft.profile.relay_network_whitelist,
                                            "支持 *，例如 net1 net2",
                                        )
                                        .changed();
                                    });
                                    widgets::field(ui, "出口节点", None, |ui| {
                                        let changed = ui
                                            .textarea(&mut draft.exit_nodes_text)
                                            .placeholder("每行一个虚拟 IP，例如\n10.126.126.1")
                                            .w_fill()
                                            .multiline(2)
                                            .changed();
                                        if changed {
                                            draft.profile.exit_nodes =
                                                to_lines(&draft.exit_nodes_text);
                                        }
                                    });
                                    widgets::field(ui, "自定义路由", None, |ui| {
                                        let changed = ui
                                            .textarea(&mut draft.manual_routes_text)
                                            .placeholder("每行一个网段，例如\n192.168.0.0/16")
                                            .w_fill()
                                            .multiline(2)
                                            .changed();
                                        if changed {
                                            draft.profile.manual_routes =
                                                to_lines(&draft.manual_routes_text);
                                        }
                                    });
                                });
                                widgets::field(
                                    ui,
                                    "子网代理",
                                    Some("每行一个，支持 A->B 映射"),
                                    |ui| {
                                        let changed = ui
                                            .textarea(&mut draft.proxy_networks_text)
                                            .placeholder(
                                                "192.168.1.0/24\n10.0.0.0/24->192.168.0.0/24",
                                            )
                                            .w_fill()
                                            .multiline(2)
                                            .changed();
                                        if changed {
                                            draft.profile.proxy_networks =
                                                to_lines(&draft.proxy_networks_text);
                                        }
                                    },
                                );
                                widgets::field(ui, "端口转发", Some("每行一条规则"), |ui| {
                                    let changed = ui
                                        .textarea(&mut draft.port_forwards_text)
                                        .placeholder(
                                            "udp://0.0.0.0:12345/10.126.126.1:23456",
                                        )
                                        .w_fill()
                                        .multiline(2)
                                        .changed();
                                    if changed {
                                        draft.profile.port_forwards =
                                            to_lines(&draft.port_forwards_text);
                                    }
                                });
                            },
                        );

                        profile_section(
                            ui,
                            "监听地址",
                            IconName::Link,
                            &mut sections.listeners,
                            |ui| {
                                let t = ui.theme();
                                let row_bg = t.muted;
                                ui.row()
                                    .w_fill()
                                    .px(12)
                                    .py(8)
                                    .rounded(8)
                                    .bg(row_bg)
                                    .items_center()
                                    .justify_between()
                                    .children(|ui| {
                                        let t = ui.theme();
                                        ui.text("不监听任何端口")
                                            .text_size(12.5)
                                            .text_color(dim_color(&t));
                                        if ui
                                            .switch(&mut draft.profile.no_listener, "")
                                            .changed()
                                        {
                                        }
                                    });
                                let disabled = draft.profile.no_listener;
                                widgets::field(
                                    ui,
                                    "监听地址",
                                    Some("每行一个，留空用默认 11010"),
                                    |ui| {
                                        let changed = ui
                                            .textarea(&mut drafts_listeners_text(
                                                &mut draft.listeners_text,
                                            ))
                                            .placeholder(
                                                "tcp://0.0.0.0:11010\nwss://0.0.0.0:11011",
                                            )
                                            .w_fill()
                                            .multiline(2)
                                            .disabled(disabled)
                                            .changed();
                                        if changed {
                                            draft.profile.listeners =
                                                to_lines(&draft.listeners_text);
                                        }
                                    },
                                );
                            },
                        );

                        if !cfg!(target_os = "android") {
                            widgets::field(ui, "额外参数", Some("高级，会追加到命令末尾"), |ui| {
                                widgets::input(
                                    ui,
                                    &mut draft.profile.extra_args,
                                    "--instance-name my-node",
                                )
                                .changed();
                            });
                        }
                });
                if std::mem::take(scroll_to_top) {
                    ui.set_scroll_offset(&editor_scroll, 0);
                }

                // 底部操作栏
                widgets::divider(ui);
                ui.row()
                    .w_fill()
                    .gap(8)
                    .items_center()
                    .justify_end()
                    .children(|ui| {
                        if widgets::button(ui, "取消", ButtonKind::Ghost)
                            .small()
                            .clicked()
                        {
                            cancel_clicked = true;
                        }
                        let label = if is_new { "创建配置" } else { "保存修改" };
                        if widgets::button(ui, label, ButtonKind::Primary)
                            .icon(IconName::Save)
                            .small()
                            .clicked()
                        {
                            save_clicked = true;
                        }
                    });
            });

            let dismissed = scrim_clicked
                || ui.take_key(Key::Escape)
                || (android && ui.back_pressed());
            if toggle_public {
                *show_public = !*show_public;
                let should_pull = *show_public && nodes_stale && !nodes_loading;
                if should_pull {
                    pull_nodes_requested = true;
                }
            }

            if cancel_clicked || dismissed {
                *creating = false;
                *show_public = false;
            } else if save_clicked {
                if draft.profile.network_name.trim().is_empty() {
                    self.notify("网络名称不能为空", ToastTone::Err);
                    state.draft = Some(draft);
                } else {
                    let profile = draft.to_profile();
                    let previous = self
                        .profiles
                        .iter()
                        .find(|item| item.id == profile.id)
                        .cloned();
                    let network_changed = previous
                        .as_ref()
                        .map(|prev| affects_networking(prev, &profile))
                        .unwrap_or(false);
                    let is_new_profile = profile.id.is_empty();
                    let saved = self.save_profile(profile.clone());
                    match saved {
                        Some(saved_id) => {
                            *creating = false;
                            *show_public = false;
                            if network_changed {
                                self.refresh_status_now();
                                if self.status.running
                                    && self.status.profile_id.as_deref()
                                        == Some(saved_id.as_str())
                                {
                                    state.restart_prompt = Some(RestartPrompt {
                                        id: saved_id,
                                        name: if profile.name.is_empty() {
                                            "未命名配置".to_string()
                                        } else {
                                            profile.name.clone()
                                        },
                                    });
                                    ui.open_dialog("profile-restart-prompt");
                                }
                            }
                            let _ = is_new_profile;
                        }
                        None => {
                            state.draft = Some(draft);
                        }
                    }
                }
            } else {
                state.draft = Some(draft);
            }
        }

        if pull_nodes_requested {
            self.pull_nodes();
        }

        // ---- 代理脚本导出弹窗 ----
        if state.proxy_export.is_some() {
            let mut close_requested = false;
            let mut save_script_requested = false;
            let mut copy_script_requested = false;
            if let Some(export) = state.proxy_export.as_mut() {
                let script_result = export.script();
                let (script, script_error) = match &script_result {
                    Ok(script) => (Some(script.as_str()), None),
                    Err(error) => (None, Some(error.as_str())),
                };
                let profile_use_dhcp = export.profile.use_dhcp;
                let profile_ipv4 = export.profile.ipv4.clone();
                let network_name = export.profile.network_name.clone();
                let dialog_open = ui
                    .dialog("proxy-export")
                    .title("导出代理脚本")
                    .children(|ui| {
                        ui.row()
                            .w_fill()
                            .gap(8)
                            .items_center()
                            .justify_between()
                            .children(|ui| {
                                let t = ui.theme();
                                let summary = format!(
                                    "{} · {}",
                                    network_name,
                                    if profile_use_dhcp {
                                        "DHCP".to_string()
                                    } else {
                                        profile_ipv4.clone()
                                    }
                                );
                                ui.text(summary)
                                    .mono()
                                    .text_size(12.0)
                                    .text_color(t.muted_foreground)
                                    .truncate();
                                if widgets::button(ui, "关闭", ButtonKind::Ghost)
                                    .icon(IconName::Close)
                                    .icon_only()
                                    .small()
                                    .tooltip("关闭")
                                    .clicked()
                                {
                                    close_requested = true;
                                }
                            });
                        let changed_network = widgets::field(ui, "虚拟网段", None, |ui| {
                            ui.text_input(&mut export.network)
                                .placeholder("例如 10.126.126.0/24")
                                .disabled(!export.profile.use_dhcp)
                                .w_fill()
                                .changed()
                        });
                        let changed_subnets = widgets::field(
                            ui,
                            "远端子网",
                            Some("可选，每行一个 IPv4 网段"),
                            |ui| {
                                ui.textarea(&mut export.subnets)
                                    .placeholder("例如 192.168.50.0/24")
                                    .w_fill()
                                    .multiline(2)
                                    .changed()
                            },
                        );
                        let changed_dns = ui
                            .row()
                            .w_fill()
                            .items_center()
                            .justify_between()
                            .children(|ui| {
                                let t = ui.theme();
                                ui.text("Magic DNS（*.et.net）")
                                    .text_size(13.0)
                                    .text_color(t.foreground);
                                ui.switch(&mut export.magic_dns, "").changed()
                            });
                        if changed_network || changed_subnets || changed_dns {
                            export.message.clear();
                            export.message_error = false;
                        }
                        let t = ui.theme();
                        ui.column().w_fill().gap(4).children(|ui| {
                            let t = ui.theme();
                            for line in [
                                "1. 代理软件需支持 EasyTier 出站。",
                                "2. 需要关闭「绕过私有路由地址」或为虚拟网段添加例外。",
                                "3. 需要访问组网才会建立起组网",
                            ] {
                                ui.text(line)
                                    .text_size(12.5)
                                    .text_color(t.muted_foreground);
                            }
                        });
                        if script.is_some() {
                            let label = if export.preview {
                                "隐藏脚本"
                            } else {
                                "预览脚本（显示密钥）"
                            };
                            if ui.button(label).link().small().clicked() {
                                export.preview = !export.preview;
                            }
                        }
                        if export.preview {
                            if let Some(script) = script {
                                let t = ui.theme();
                                let bg = t.background.mix(t.surface, 0.25);
                                let border = t.border.alpha(0.7);
                                ui.scroll()
                                    .w_fill()
                                    .max_h(180.0)
                                    .p(12)
                                    .rounded(8)
                                    .border(1, border)
                                    .bg(bg)
                                    .scrollbar_gutter()
                                    .children(|ui| {
                                        let t = ui.theme();
                                        ui.text(script)
                                            .mono()
                                            .text_size(11.0)
                                            .text_color(t.foreground)
                                            .w_fill();
                                    });
                            }
                        }
                        let message = if let Some(error) = script_error {
                            Some((error.to_string(), true))
                        } else if !export.message.is_empty() {
                            Some((export.message.clone(), export.message_error))
                        } else {
                            None
                        };
                        if let Some((message, is_error)) = message {
                            let t = ui.theme();
                            let color = if is_error { t.danger } else { t.foreground };
                            ui.text(message).text_size(12.5).text_color(color);
                        }
                        let script_ok = script.is_some();
                        ui.row().w_fill().gap(8).items_center().children(|ui| {
                            if widgets::button(ui, "保存文件", ButtonKind::Outline)
                                .icon(IconName::Download)
                                .w_fill()
                                .disabled(!script_ok)
                                .clicked()
                            {
                                save_script_requested = true;
                            }
                            if widgets::button(ui, "复制脚本", ButtonKind::Primary)
                                .icon(IconName::Copy)
                                .w_fill()
                                .disabled(!script_ok)
                                .clicked()
                            {
                                copy_script_requested = true;
                            }
                        });
                        let _ = t;
                    });
                let dismissed = ui.dialog_dismissed("proxy-export");
                let _ = dialog_open;

                if copy_script_requested {
                    if let Some(script) = script {
                        ui.copy_text(script);
                        export.message = "已复制，请在代理软件的脚本编辑器中粘贴".into();
                        export.message_error = false;
                    }
                }
                if save_script_requested {
                    ui.show_file_dialog(
                        "proxy-script-save",
                        FileDialog::save_file()
                            .title("保存代理扩展脚本")
                            .file_name("hppet-easytier.js")
                            .filter("JavaScript", &["js"]),
                    );
                }
                // 处理保存文件对话框结果
                let save_outcome: Option<(String, bool)> =
                    match ui.file_dialog_outcome("proxy-script-save") {
                        Some(FileDialogOutcome::Chosen(paths)) if !paths.is_empty() => {
                            match export.script() {
                                Ok(script) => {
                                    let path = &paths[0];
                                    match std::fs::write(path, script) {
                                        Ok(()) => Some(("已保存 .js 脚本".into(), false)),
                                        Err(error) => {
                                            Some((format!("写入脚本失败：{error}"), true))
                                        }
                                    }
                                }
                                Err(error) => Some((error, true)),
                            }
                        }
                        Some(FileDialogOutcome::Unavailable) => {
                            Some(("当前系统无法打开保存对话框".into(), true))
                        }
                        _ => None,
                    };
                if let Some((message, is_error)) = save_outcome {
                    export.message = message;
                    export.message_error = is_error;
                }
                if dismissed || close_requested {
                    if close_requested {
                        ui.close_dialog("proxy-export");
                    }
                    state.proxy_export = None;
                }
            }
        }

        // ---- 删除配置确认 ----
        let mut pending_delete: Option<String> = None;
        if let Some(confirm) = state.delete_confirm.clone() {
            let confirmed = ui
                .alert_dialog(
                    "profile-delete-confirm",
                    format!("确定删除「{}」？", confirm.name),
                )
                .cancel("取消")
                .confirm("删除")
                .danger()
                .confirmed();
            let dismissed = ui.dialog_dismissed("profile-delete-confirm");
            if confirmed {
                pending_delete = Some(confirm.id);
                state.delete_confirm = None;
            } else if dismissed {
                state.delete_confirm = None;
            }
        }

        // ---- 保存后重启组网确认 ----
        let mut pending_restart: Option<String> = None;
        if let Some(prompt) = state.restart_prompt.clone() {
            let confirmed = ui
                .alert_dialog("profile-restart-prompt", "重启组网？")
                .description(format!(
                    "配置「{}」正在运行，保存的修改需要重启组网后生效。",
                    prompt.name
                ))
                .cancel("稍后")
                .confirm("重启组网")
                .confirmed();
            let dismissed = ui.dialog_dismissed("profile-restart-prompt");
            if confirmed {
                pending_restart = Some(prompt.id);
                state.restart_prompt = None;
            } else if dismissed {
                state.restart_prompt = None;
            }
        }

        self.profiles_ui = state;

        if let Some(id) = pending_delete {
            self.delete_profile(&id);
        }
        if let Some(id) = pending_restart {
            self.selected_id = Some(id.clone());
            self.spawn_engine_start(id);
        }

        // 保持导入/导出按钮文案在未选中配置时仍可读。
        let _ = Tab::Profiles;
    }
}

/// 小工具：返回可变 String 引用（避免借用检查器对闭包捕获的误判）。
fn drafts_listeners_text(text: &mut String) -> &mut String {
    text
}

#[cfg(test)]
mod tests {
    use super::*;
    use cpui::{App, Context, Offscreen, Ui};
    use std::cell::Cell;
    use std::rc::Rc;

    /// 回归：配置分组曾因外层容器 `overflow_hidden` 在 column 方向上不随内容增长而塌陷，
    /// 导致「本机信息」「连接方式」等整组配置在弹窗中不可见。
    #[test]
    fn profile_section_keeps_content_height() {
        struct Probe {
            height: Rc<Cell<f32>>,
        }

        impl App for Probe {
            fn ui(&mut self, ui: &mut Ui<'_>) {
                let mut open = true;
                let response = profile_section(
                    ui,
                    "本机信息",
                    IconName::Monitor,
                    &mut open,
                    |ui| {
                        ui.text("启用 IPv6");
                        ui.text("无 TUN 模式");
                    },
                );
                self.height.set(response.rect().h);
            }
        }

        let height = Rc::new(Cell::new(0.0));
        let mut app = Probe {
            height: height.clone(),
        };
        let mut ctx = Context::new(crate::theme::theme(true, None));
        let mut target = Offscreen::new(600.0, 400.0, 1.0).expect("创建离屏目标失败");
        let _ = ctx.frame(&mut target, &mut app);
        let _ = ctx.frame(&mut target, &mut app);
        assert!(
            height.get() > 60.0,
            "配置分组高度不应塌陷，实际为 {}",
            height.get()
        );
    }
}
