//! 组网总览页：连接状态卡片、关键指标、已组网节点与运行日志。

use std::time::{Duration, Instant};

use cpui::{Color, IconName, Style, Ui};
use hppet_core::models::PeerInfo;
use serde_json::json;

use crate::app::{HppetApp, Tab, ToastTone};
use crate::format::{format_duration, now_ms};
use crate::pages::peer_table::{
    self, PeerTableAction, PeerTableView, DEFAULT_PEER_COLUMNS, is_local_peer,
};
use crate::theme::dim_color;
use crate::widgets::{self, BadgeTone, ButtonKind};

#[derive(Clone)]
pub(crate) struct SwitchConfirm {
    pub profile_id: String,
    pub label: String,
}

#[derive(Default)]
pub(crate) struct OverviewUi {
    pub logs_open: bool,
    pub copied_until: Option<Instant>,
    pub switch_confirm: Option<SwitchConfirm>,
}

impl HppetApp {
    pub(crate) fn overview_page(&mut self, ui: &mut Ui<'_>) {
        let mut state = std::mem::take(&mut self.overview_ui);

        let profiles = &self.profiles;
        let settings = &self.settings;
        let status = &self.status;
        let peers = &self.peers;
        let logs = &self.logs;
        let external = self.external.as_ref();
        let hidden_peers = &self.prefs.hidden_peers;
        let selected_id = self.selected_id.as_deref();
        let busy = self.busy;
        let vpn_recovery = self.vpn_recovery().map(str::to_string);

        let running = status.running;
        let starting = status.starting && !running;
        let external_active =
            !running && vpn_recovery.is_none() && external.map(|item| item.found).unwrap_or(false);
        let target_id = status.profile_id.as_deref().or(selected_id);
        let profile = target_id.and_then(|id| profiles.iter().find(|profile| profile.id == id));
        let local_peer = peers.iter().find(|peer| is_local_peer(peer));

        let mut connect_clicked = false;
        let mut detect_clicked = false;
        let mut kill_clicked = false;
        let mut open_profiles = false;
        let mut clear_logs = false;
        let mut select_profile: Option<String> = None;
        let mut pending_switch: Option<SwitchConfirm> = None;
        let mut peer_actions: Vec<PeerTableAction> = Vec::new();

        ui.scroll().fill().p(20).gap(14).children(|ui| {
            // ---- 连接状态卡片 ----
            let narrow = ui.window_size().0 < 600.0;
            widgets::card(ui).p(20).gap(0).children(|ui| {
                let title = match vpn_recovery.as_deref() {
                    Some("waiting") => "等待 VPN 释放",
                    Some("restoring") => "正在恢复组网",
                    _ if running => "已连接到虚拟网络",
                    _ if starting => "正在连接虚拟网络",
                    _ if external_active => "检测到外部内核",
                    _ => "未连接",
                };
                if narrow {
                    // 手机：图标与标题、配置信息在上，全宽连接按钮在下
                    ui.column().w_fill().gap(16).children(|ui| {
                        ui.row().w_fill().gap(16).items_center().children(|ui| {
                            let t = ui.theme();
                            let (ring_color, ring_bg, icon_color) = if running {
                                (t.success.alpha(0.4), t.success.alpha(0.1), t.success)
                            } else if starting {
                                (t.accent.alpha(0.4), t.accent.alpha(0.1), t.accent)
                            } else if external_active {
                                (t.warning.alpha(0.4), t.warning.alpha(0.1), t.warning)
                            } else {
                                (t.border, t.muted, t.muted_foreground)
                            };
                            ui.container(
                                Style::column()
                                    .w(64)
                                    .h(64)
                                    .rounded(32)
                                    .items_center()
                                    .justify_center()
                                    .border(1, ring_color)
                                    .bg(ring_bg),
                            )
                            .children(|ui| {
                                ui.icon(IconName::Power).size(28.0).text_color(icon_color);
                            });

                            ui.column().min_w(0).w_fill().gap(8).children(|ui| {
                                ui.row().w_fill().gap(8).items_center().children(|ui| {
                                    let t = ui.theme();
                                    ui.text(title)
                                        .text_size(20.0)
                                        .font_semibold()
                                        .text_color(t.foreground);
                                    if running {
                                        widgets::badge(ui, "运行中", BadgeTone::Ok);
                                    }
                                    if starting {
                                        widgets::badge(ui, "连接中", BadgeTone::Brand);
                                    }
                                    if external_active {
                                        widgets::badge(ui, "非本程序启动", BadgeTone::Warn);
                                    }
                                    ui.spacer();
                                    if running {
                                        ui.text(format_duration(status.started_at, now_ms()))
                                            .text_size(12.0)
                                            .text_color(t.muted_foreground);
                                    } else if vpn_recovery.is_none() && !external_active {
                                        if ui
                                            .button("检测已有内核")
                                            .link()
                                            .small()
                                            .clicked()
                                        {
                                            detect_clicked = true;
                                        }
                                    }
                                });

                                if profiles.len() > 1 || profile.is_none() {
                                    ui.row()
                                        .w_fill()
                                        .gap(8)
                                        .items_center()
                                        .flex_wrap()
                                        .children(|ui| {
                                            let t = ui.theme();
                                            let mut selected = profile
                                                .map(|item| item.id.clone())
                                                .unwrap_or_default();
                                            let mut options: Vec<(String, String)> = Vec::new();
                                            if profile.is_none() {
                                                options.push((
                                                    String::new(),
                                                    "无配置".to_string(),
                                                ));
                                            }
                                            for item in profiles {
                                                let label = if !item.name.is_empty() {
                                                    item.name.clone()
                                                } else if !item.network_name.is_empty() {
                                                    item.network_name.clone()
                                                } else {
                                                    "未命名配置".to_string()
                                                };
                                                options.push((item.id.clone(), label));
                                            }
                                            if ui
                                                .select(&mut selected, &options)
                                                .small()
                                                .w(130)
                                                .disabled(vpn_recovery.is_some())
                                                .tooltip("切换配置")
                                                .changed()
                                            {
                                                if let Some(target) = profiles
                                                    .iter()
                                                    .find(|item| item.id == selected)
                                                {
                                                    let same = profile
                                                        .map(|item| item.id == target.id)
                                                        .unwrap_or(false);
                                                    if !same {
                                                        if running {
                                                            let label =
                                                                if !target.name.is_empty() {
                                                                    target.name.clone()
                                                                } else if !target
                                                                    .network_name
                                                                    .is_empty()
                                                                {
                                                                    target.network_name.clone()
                                                                } else {
                                                                    "未命名配置".to_string()
                                                                };
                                                            pending_switch =
                                                                Some(SwitchConfirm {
                                                                    profile_id: target
                                                                        .id
                                                                        .clone(),
                                                                    label,
                                                                });
                                                        } else {
                                                            select_profile =
                                                                Some(target.id.clone());
                                                        }
                                                    }
                                                }
                                            }
                                            if let Some(item) = profile {
                                                if !item.network_name.is_empty() {
                                                    ui.container(
                                                        Style::row().w(1).h(12).bg(t.border),
                                                    );
                                                    ui.text(format_args!(
                                                        "网络 {}",
                                                        item.network_name
                                                    ))
                                                    .text_size(13.0)
                                                    .text_color(t.muted_foreground);
                                                }
                                            }
                                        });
                                    if let Some(item) = profile {
                                        let ip = if item.use_dhcp {
                                            "DHCP 自动分配".to_string()
                                        } else if item.ipv4.is_empty() {
                                            "未设置 IP".to_string()
                                        } else {
                                            item.ipv4.clone()
                                        };
                                        ui.text(ip)
                                            .text_size(13.0)
                                            .text_color(t.muted_foreground);
                                    }
                                } else {
                                    ui.row()
                                        .w_fill()
                                        .gap(8)
                                        .items_center()
                                        .flex_wrap()
                                        .children(|ui| {
                                            let t = ui.theme();
                                            let name = profile
                                                .map(|item| {
                                                    if item.name.is_empty() {
                                                        "无配置".to_string()
                                                    } else {
                                                        item.name.clone()
                                                    }
                                                })
                                                .unwrap_or_else(|| "无配置".to_string());
                                            ui.text(name)
                                                .text_size(13.0)
                                                .text_color(dim_color(&t));
                                            if let Some(item) = profile {
                                                if !item.network_name.is_empty() {
                                                    ui.container(
                                                        Style::row().w(1).h(12).bg(t.border),
                                                    );
                                                    ui.text(format_args!(
                                                        "网络 {}",
                                                        item.network_name
                                                    ))
                                                    .text_size(13.0)
                                                    .text_color(t.muted_foreground);
                                                }
                                                ui.container(
                                                    Style::row().w(1).h(12).bg(t.border),
                                                );
                                                let ip = if item.use_dhcp {
                                                    "DHCP 自动分配".to_string()
                                                } else if item.ipv4.is_empty() {
                                                    "未设置 IP".to_string()
                                                } else {
                                                    item.ipv4.clone()
                                                };
                                                ui.text(ip)
                                                    .text_size(13.0)
                                                    .text_color(t.muted_foreground);
                                            }
                                        });
                                }
                            });
                        });

                        // 全宽主操作按钮
                        if external_active {
                            if widgets::button(ui, "结束外部内核", ButtonKind::Danger)
                                .icon(IconName::Power)
                                .large()
                                .w_fill()
                                .clicked()
                            {
                                kill_clicked = true;
                            }
                        } else {
                            let label = if vpn_recovery.is_some() {
                                "取消恢复"
                            } else if running {
                                "断开连接"
                            } else if starting {
                                "连接中"
                            } else {
                                "连接"
                            };
                            let kind = if running || vpn_recovery.is_some() {
                                ButtonKind::Danger
                            } else {
                                ButtonKind::Primary
                            };
                            if widgets::button(ui, label, kind)
                                .icon(IconName::Power)
                                .large()
                                .w_fill()
                                .loading(busy || starting)
                                .disabled(busy || starting)
                                .clicked()
                            {
                                connect_clicked = true;
                            }
                        }
                    });
                } else {
                    // 桌面：图标 + 标题与配置 + 右侧操作
                    ui.row()
                        .w_fill()
                        .gap(20)
                        .items_center()
                        .flex_wrap()
                        .children(|ui| {
                            let t = ui.theme();
                            let (ring_color, ring_bg, icon_color) = if running {
                                (t.success.alpha(0.4), t.success.alpha(0.1), t.success)
                            } else if starting {
                                (t.accent.alpha(0.4), t.accent.alpha(0.1), t.accent)
                            } else if external_active {
                                (t.warning.alpha(0.4), t.warning.alpha(0.1), t.warning)
                            } else {
                                (t.border, t.muted, t.muted_foreground)
                            };
                            ui.container(
                                Style::column()
                                    .w(64)
                                    .h(64)
                                    .rounded(32)
                                    .items_center()
                                    .justify_center()
                                    .border(1, ring_color)
                                    .bg(ring_bg),
                            )
                            .children(|ui| {
                                ui.icon(IconName::Power).size(28.0).text_color(icon_color);
                            });

                            ui.column().min_w(0).w_fill().gap(6).children(|ui| {
                                ui.row().gap(8).items_center().children(|ui| {
                                    let t = ui.theme();
                                    ui.text(title)
                                        .text_size(19.0)
                                        .font_semibold()
                                        .text_color(t.foreground);
                                    if running {
                                        widgets::badge(ui, "运行中", BadgeTone::Ok);
                                    }
                                    if starting {
                                        widgets::badge(ui, "连接中", BadgeTone::Brand);
                                    }
                                    if external_active {
                                        widgets::badge(ui, "非本程序启动", BadgeTone::Warn);
                                    }
                                });

                                if external_active {
                                    if let Some(ext) = external {
                                        ui.row()
                                            .w_fill()
                                            .gap(12)
                                            .items_center()
                                            .flex_wrap()
                                            .children(|ui| {
                                                let t = ui.theme();
                                                let network = if ext.network_name.is_empty() {
                                                    "网络名未知".to_string()
                                                } else {
                                                    format!("网络 {}", ext.network_name)
                                                };
                                                ui.text(network)
                                                    .text_size(13.0)
                                                    .text_color(dim_color(&t));
                                                ui.container(
                                                    Style::row().w(1).h(12).bg(t.border),
                                                );
                                                ui.text(format_args!("PID {}", ext.pid))
                                                    .text_size(13.0)
                                                    .text_color(t.muted_foreground);
                                            });
                                    }
                                } else {
                                    ui.row()
                                        .w_fill()
                                        .gap(12)
                                        .items_center()
                                        .flex_wrap()
                                        .children(|ui| {
                                            let t = ui.theme();
                                            if profiles.len() > 1 {
                                                let mut selected = profile
                                                    .map(|item| item.id.clone())
                                                    .unwrap_or_default();
                                                let mut options: Vec<(String, String)> =
                                                    Vec::new();
                                                if profile.is_none() {
                                                    options.push((
                                                        String::new(),
                                                        "无配置".to_string(),
                                                    ));
                                                }
                                                for item in profiles {
                                                    let label = if !item.name.is_empty() {
                                                        item.name.clone()
                                                    } else if !item
                                                        .network_name
                                                        .is_empty()
                                                    {
                                                        item.network_name.clone()
                                                    } else {
                                                        "未命名配置".to_string()
                                                    };
                                                    options.push((item.id.clone(), label));
                                                }
                                                if ui
                                                    .select(&mut selected, &options)
                                                    .small()
                                                    .w(190)
                                                    .disabled(vpn_recovery.is_some())
                                                    .tooltip("切换配置")
                                                    .changed()
                                                {
                                                    if let Some(target) = profiles
                                                        .iter()
                                                        .find(|item| item.id == selected)
                                                    {
                                                        let same = profile
                                                            .map(|item| item.id == target.id)
                                                            .unwrap_or(false);
                                                        if !same {
                                                            if running {
                                                                let label =
                                                                    if !target.name.is_empty() {
                                                                        target.name.clone()
                                                                    } else if !target
                                                                        .network_name
                                                                        .is_empty()
                                                                    {
                                                                        target
                                                                            .network_name
                                                                            .clone()
                                                                    } else {
                                                                        "未命名配置".to_string()
                                                                    };
                                                                pending_switch =
                                                                    Some(SwitchConfirm {
                                                                        profile_id: target
                                                                            .id
                                                                            .clone(),
                                                                        label,
                                                                    });
                                                            } else {
                                                                select_profile =
                                                                    Some(target.id.clone());
                                                            }
                                                        }
                                                    }
                                                }
                                            } else {
                                                let name = profile
                                                    .map(|item| {
                                                        if item.name.is_empty() {
                                                            "无配置".to_string()
                                                        } else {
                                                            item.name.clone()
                                                        }
                                                    })
                                                    .unwrap_or_else(|| "无配置".to_string());
                                                ui.text(name)
                                                    .text_size(13.0)
                                                    .text_color(dim_color(&t));
                                            }
                                            if let Some(item) = profile {
                                                if !item.network_name.is_empty() {
                                                    ui.container(
                                                        Style::row().w(1).h(12).bg(t.border),
                                                    );
                                                    ui.text(format_args!(
                                                        "网络 {}",
                                                        item.network_name
                                                    ))
                                                    .text_size(13.0)
                                                    .text_color(t.muted_foreground);
                                                }
                                                ui.container(
                                                    Style::row().w(1).h(12).bg(t.border),
                                                );
                                                let ip = if item.use_dhcp {
                                                    "DHCP 自动分配".to_string()
                                                } else if item.ipv4.is_empty() {
                                                    "未设置 IP".to_string()
                                                } else {
                                                    item.ipv4.clone()
                                                };
                                                ui.text(ip)
                                                    .text_size(13.0)
                                                    .text_color(t.muted_foreground);
                                            }
                                        });
                                }
                            });

                            ui.row().gap(12).items_center().children(|ui| {
                                if running {
                                    ui.column().gap(2).items_end().children(|ui| {
                                        let t = ui.theme();
                                        ui.text("已运行")
                                            .text_size(11.5)
                                            .text_color(t.muted_foreground);
                                        ui.text(format_duration(status.started_at, now_ms()))
                                            .text_size(13.5)
                                            .text_color(dim_color(&t));
                                    });
                                }
                                if !running && vpn_recovery.is_none() && !external_active {
                                    if ui
                                        .button("检测已有内核")
                                        .link()
                                        .small()
                                        .tooltip("扫描本机是否已有 easytier-core 在运行")
                                        .clicked()
                                    {
                                        detect_clicked = true;
                                    }
                                }
                                if external_active {
                                    if widgets::button(ui, "结束外部内核", ButtonKind::Danger)
                                        .icon(IconName::Power)
                                        .clicked()
                                    {
                                        kill_clicked = true;
                                    }
                                } else {
                                    let label = if vpn_recovery.is_some() {
                                        "取消恢复"
                                    } else if running {
                                        "断开连接"
                                    } else if starting {
                                        "连接中"
                                    } else {
                                        "连接"
                                    };
                                    let kind = if running || vpn_recovery.is_some() {
                                        ButtonKind::Danger
                                    } else {
                                        ButtonKind::Primary
                                    };
                                    if widgets::button(ui, label, kind)
                                        .icon(IconName::Power)
                                        .loading(busy || starting)
                                        .disabled(busy || starting)
                                        .clicked()
                                    {
                                        connect_clicked = true;
                                    }
                                }
                            });
                        });
                }
            });

            // ---- 关键指标 ----
            let pid_value = if let Some(pid) = status.pid.filter(|_| running) {
                pid.to_string()
            } else if external_active {
                external.map(|item| item.pid.to_string()).unwrap_or_else(|| "—".into())
            } else {
                "—".into()
            };
            let pid_hint = if running {
                if cfg!(target_os = "android") {
                    "内置 EasyTier"
                } else {
                    "easytier-core"
                }
            } else if external_active {
                "外部内核"
            } else {
                "内核未运行"
            };
            let local_ip = local_peer
                .map(|peer| peer.ipv4.as_str())
                .filter(|ip| !ip.is_empty());
            let vpn_ip = if running && local_ip.is_some() {
                local_ip.unwrap_or("—").to_string()
            } else if let Some(item) = profile {
                if item.use_dhcp {
                    "DHCP".into()
                } else if item.ipv4.is_empty() {
                    "—".into()
                } else {
                    item.ipv4.clone()
                }
            } else {
                "—".into()
            };
            let vpn_hint = if let Some(item) = profile {
                if !item.hostname.is_empty() {
                    item.hostname.clone()
                } else if running && local_ip.is_some() {
                    "当前实际分配".into()
                } else {
                    "hostname 未设置".into()
                }
            } else if running && local_ip.is_some() {
                "当前实际分配".into()
            } else {
                "hostname 未设置".into()
            };
            let kernel_value = if cfg!(target_os = "android") {
                if settings.android_kernel_version.is_empty() {
                    "未选择".into()
                } else {
                    settings.android_kernel_version.clone()
                }
            } else if settings.core_path.is_empty() {
                "未安装".into()
            } else {
                let normalized = settings.core_path.replace('\\', "/");
                let parts: Vec<&str> = normalized.split('/').collect();
                if parts.len() >= 2 {
                    if parts[parts.len() - 2].is_empty() {
                        "已选择".into()
                    } else {
                        parts[parts.len() - 2].to_string()
                    }
                } else {
                    "已选择".into()
                }
            };
            let kernel_hint: String = if running {
                "内核运行中".into()
            } else if cfg!(target_os = "android") {
                if settings.android_kernel_version.is_empty() {
                    "未下载".into()
                } else {
                    "已就绪".into()
                }
            } else if settings.core_path.is_empty() {
                "未配置内核".into()
            } else {
                "内核已就绪".into()
            };
            let node_hint = if running { "已组网节点" } else { "未连接" };

            // Android 不需要进程 PID，剩下三张卡片一排等分；桌面保持四张。
            let columns = if cfg!(target_os = "android") { 3.0 } else { 4.0 };
            let gap = if cfg!(target_os = "android") { 8.0 } else { 12.0 };
            let width =
                ((ui.available_width() - gap * (columns - 1.0)) / columns).max(96.0);
            ui.grid(width).w_fill().gap(gap).children(|ui| {
                if !cfg!(target_os = "android") {
                    stat(ui, IconName::Cpu, "进程 PID", &pid_value, Some(pid_hint));
                }
                stat(
                    ui,
                    IconName::Users,
                    "节点数",
                    &peers.len().to_string(),
                    Some(node_hint),
                );
                stat(ui, IconName::Globe, "虚拟 IP", &vpn_ip, Some(&vpn_hint));
                stat(ui, IconName::ShieldCheck, "内核", &kernel_value, Some(kernel_hint.as_str()));
            });
            #[cfg(target_os = "android")]
            let _ = (&pid_value, &pid_hint);

            // ---- 已组网节点 ----
            let server_addrs: &[String] = profile
                .map(|item| item.peers.as_slice())
                .unwrap_or(&[]);
            let table_view = PeerTableView {
                peers,
                running,
                updated_at: self.peers_at,
                error: self.peers_error.as_deref(),
                columns: &settings.peer_columns,
                refresh_ms: settings.peer_refresh_ms,
                server_addrs,
                order: &settings.peer_order,
                hidden_peers,
                fetching: self.peers_fetching,
            };
            peer_table::peer_table(ui, &table_view, &mut peer_actions);

            // ---- 运行日志 ----
            if state
                .copied_until
                .is_some_and(|deadline| Instant::now() >= deadline)
            {
                state.copied_until = None;
            }
            let logs_open = state.logs_open;
            widgets::plain_card(ui).children(|ui| {
                let t = ui.theme();
                let dim = dim_color(&t);
                ui.row()
                    .w_fill()
                    .px(16)
                    .py(10)
                    .gap(8)
                    .items_center()
                    .justify_between()
                    .children(|ui| {
                        let (_, header) = ui
                            .container(
                                Style::row()
                                    .gap(8)
                                    .items_center()
                                    .min_w(0)
                                    .w_fill()
                                    .py(2),
                            )
                            .children_with_response(|ui| {
                                let t = ui.theme();
                                ui.icon(IconName::Terminal)
                                    .size(14.0)
                                    .text_color(dim_color(&t));
                                ui.text("运行日志")
                                    .text_size(13.0)
                                    .text_color(dim_color(&t));
                                ui.text(format_args!("{} 行", logs.len()))
                                    .text_size(11.5)
                                    .text_color(t.muted_foreground);
                                let icon = if logs_open {
                                    IconName::ChevronUp
                                } else {
                                    IconName::ChevronDown
                                };
                                ui.icon(icon)
                                    .size(13.0)
                                    .text_color(t.muted_foreground);
                            });
                        if header.clicked() {
                            state.logs_open = !state.logs_open;
                        }
                        if logs_open {
                            let copied = state.copied_until.is_some();
                            let copy_label = if copied { "已复制" } else { "复制" };
                            let copy_icon = if copied {
                                IconName::Check
                            } else {
                                IconName::Copy
                            };
                            if widgets::button(ui, copy_label, ButtonKind::Ghost)
                                .icon(copy_icon)
                                .small()
                                .clicked()
                            {
                                ui.copy_text(logs.join("\n"));
                                state.copied_until =
                                    Some(Instant::now() + Duration::from_millis(1400));
                            }
                            if widgets::button(ui, "清空", ButtonKind::Ghost)
                                .icon(IconName::Trash)
                                .small()
                                .clicked()
                            {
                                clear_logs = true;
                            }
                        }
                        let _ = (dim, t);
                    });
                if logs_open {
                    widgets::divider(ui);
                    let t = ui.theme();
                    let bg = t.background.mix(t.surface, 0.25);
                    ui.container(Style::column().w_fill().bg(bg)).children(|ui| {
                        if logs.is_empty() {
                            let t = ui.theme();
                            ui.column()
                                .w_fill()
                                .h(240)
                                .gap(4)
                                .items_center()
                                .justify_center()
                                .children(|ui| {
                                    let t = ui.theme();
                                    ui.icon(IconName::Clock)
                                        .size(16.0)
                                        .text_color(t.muted_foreground);
                                    ui.text("还没有日志，连接后这里会实时显示内核输出")
                                        .text_size(12.5)
                                        .text_color(t.muted_foreground);
                                });
                            let _ = t;
                        } else {
                            ui.scroll()
                                .w_fill()
                                .h(240)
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
                                            .text_size(12.0)
                                            .line_height(20.0)
                                            .text_color(color)
                                            .w_fill();
                                    }
                                });
                        }
                    });
                }
            });

            // ---- 没有任何配置时的引导 ----
            if profile.is_none() {
                widgets::card(ui).p(16).gap(0).children(|ui| {
                    ui.row()
                        .w_fill()
                        .gap(12)
                        .items_center()
                        .justify_between()
                        .children(|ui| {
                            let t = ui.theme();
                            ui.text("还没有任何配置。先填写网络名称和密钥，就能开始组网。")
                                .text_size(13.0)
                                .text_color(t.muted_foreground);
                            if widgets::button(ui, "去创建", ButtonKind::Outline)
                                .icon(IconName::ArrowRight)
                                .small()
                                .clicked()
                            {
                                open_profiles = true;
                            }
                        });
                });
            }
        });

        self.overview_ui = state;

        if let Some(selected) = select_profile {
            self.selected_id = Some(selected);
        }
        if let Some(confirm) = pending_switch {
            self.overview_ui.switch_confirm = Some(confirm);
            ui.open_dialog("overview-switch-confirm");
        }
        if let Some(confirm) = self.overview_ui.switch_confirm.clone() {
            let confirmed = ui
                .alert_dialog(
                    "overview-switch-confirm",
                    format!(
                        "切换到「{}」会重启组网，当前连接将断开。继续？",
                        confirm.label
                    ),
                )
                .cancel("取消")
                .confirm("继续")
                .danger()
                .confirmed();
            let dismissed = ui.dialog_dismissed("overview-switch-confirm");
            if confirmed {
                self.overview_ui.switch_confirm = None;
                self.spawn_engine_start(confirm.profile_id);
            } else if dismissed {
                self.overview_ui.switch_confirm = None;
            }
        }

        if clear_logs {
            let _ = self.core.engine_clear_logs();
            self.logs.clear();
        }
        if connect_clicked {
            self.connect_from_overview();
        }
        if detect_clicked {
            self.load_external();
        }
        if kill_clicked {
            self.kill_external();
        }
        for action in peer_actions {
            self.handle_peer_action(action);
        }
        if open_profiles {
            self.tab = Tab::Profiles;
        }
        if self.overview_ui.copied_until.is_some() {
            ui.request_repaint_after(Duration::from_millis(300));
        }
    }

    fn connect_from_overview(&mut self) {
        let recovery = self.vpn_recovery().is_some();
        if recovery || self.status.running {
            self.toggle_connection();
            return;
        }
        if self.busy {
            return;
        }
        let target_id = self
            .status
            .profile_id
            .clone()
            .or_else(|| self.selected_id.clone());
        let profile = target_id
            .and_then(|id| self.profiles.iter().find(|profile| profile.id == id).cloned());
        let Some(profile) = profile else {
            self.notify("还没有配置，先去「配置」创建一个", ToastTone::Err);
            self.tab = Tab::Profiles;
            return;
        };
        let kernel_missing = !cfg!(target_os = "android") && self.settings.core_path.is_empty();
        if kernel_missing {
            self.notify("还没有选择 Easytier 内核，先去「设置」下载", ToastTone::Err);
            self.tab = Tab::Settings;
            return;
        }
        if self.external_active() {
            self.notify("已有外部内核占用 RPC 端口，先结束它再连接", ToastTone::Err);
            return;
        }
        #[cfg(not(target_os = "android"))]
        if !self.elevated && !profile.no_tun && !cfg!(target_os = "linux") {
            self.notify(
                "创建虚拟网卡需要管理员权限，请点窗口顶部的「以管理员身份重启」",
                ToastTone::Err,
            );
            return;
        }
        self.spawn_engine_start(profile.id);
    }

    fn handle_peer_action(&mut self, action: PeerTableAction) {
        match action {
            PeerTableAction::Refresh => self.refresh_peers_now(),
            PeerTableAction::ChangeRefresh(ms) => {
                self.update_settings(json!({ "peerRefreshMs": ms }));
            }
            PeerTableAction::ToggleColumn(key) => {
                let mut columns = self.settings.peer_columns.clone();
                if let Some(index) = columns.iter().position(|column| column == &key) {
                    columns.remove(index);
                } else {
                    columns.push(key);
                }
                self.update_settings(json!({ "peerColumns": columns }));
            }
            PeerTableAction::ResetColumns => {
                let columns: Vec<String> = DEFAULT_PEER_COLUMNS
                    .iter()
                    .map(|column| column.to_string())
                    .collect();
                self.update_settings(json!({ "peerColumns": columns }));
            }
            PeerTableAction::Reorder(order) => {
                self.update_settings(json!({ "peerOrder": order }));
            }
            PeerTableAction::Hide(key) => {
                if self.prefs.hide_peer(&key) {
                    self.save_prefs();
                }
            }
            PeerTableAction::Unhide(key) => {
                if self.prefs.unhide_peer(&key) {
                    self.save_prefs();
                }
            }
        }
    }
}

fn stat(ui: &mut Ui<'_>, icon: IconName, label: &str, value: &str, hint: Option<&str>) {
    widgets::card(ui).p(14).gap(6).children(|ui| {
        let t = ui.theme();
        ui.row().gap(6).items_center().children(|ui| {
            let t = ui.theme();
            ui.icon(icon).size(13.0).text_color(t.muted_foreground);
            ui.text(label)
                .text_size(12.0)
                .text_color(t.muted_foreground);
        });
        ui.text(value)
            .text_size(15.5)
            .font_medium()
            .truncate()
            .w_fill()
            .tooltip(value);
        if let Some(hint) = hint {
            ui.text(hint)
                .text_size(11.5)
                .text_color(t.muted_foreground)
                .truncate()
                .w_fill();
        }
        let _ = t;
    });
}

// 让未使用的导入在非 Android 目标下不告警。
#[allow(dead_code)]
fn _peer_type(_: &PeerInfo, _: Color) {}
