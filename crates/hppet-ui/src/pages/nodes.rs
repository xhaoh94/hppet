//! 节点页：社区公共节点分组、延迟/在线率、复制地址与一键加入当前配置。

use std::time::{Duration, Instant};

use cpui::{Color, IconName, Style, Ui};
use hppet_core::monitor::{MonitorGroup, MonitorItem};

use crate::app::HppetApp;
use crate::format::{format_time_hms, now_ms};
use crate::theme::dim_color;
use crate::widgets::{self, BadgeTone, ButtonKind};

#[derive(Default)]
pub(crate) struct NodesUi {
    pub copied: Option<(String, Instant)>,
}

fn clean_name(name: &str, address: Option<&str>) -> String {
    let Some(address) = address else {
        return name.to_string();
    };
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

fn ping_color(t: &cpui::Theme, ping: Option<i64>) -> Color {
    let Some(ping) = ping else {
        return t.muted_foreground;
    };
    if ping < 120 {
        t.success
    } else if ping < 300 {
        t.warning
    } else {
        t.danger
    }
}

impl HppetApp {
    pub(crate) fn nodes_page(&mut self, ui: &mut Ui<'_>) {
        let mut state = std::mem::take(&mut self.nodes_ui);
        if state
            .copied
            .as_ref()
            .is_some_and(|(_, deadline)| Instant::now() >= *deadline)
        {
            state.copied = None;
        }

        let nodes = &self.nodes;
        let loading = self.nodes_loading;
        let updated_at = self.nodes_at;
        let profiles = &self.profiles;
        let selected_profile = self
            .selected_id
            .as_ref()
            .and_then(|id| profiles.iter().find(|profile| &profile.id == id));
        let total: usize = nodes.iter().map(|group| group.monitors.len()).sum();
        let online: usize = nodes
            .iter()
            .flat_map(|group| group.monitors.iter())
            .filter(|monitor| monitor.online)
            .count();
        let wide = ui.window_size().0 >= 767.0;

        let mut pull_nodes = false;
        let mut append_addresses: Vec<String> = Vec::new();

        ui.column().fill().p(20).gap(12).children(|ui| {
            // 页头
            ui.row()
                .w_fill()
                .gap(12)
                .items_center()
                .justify_between()
                .children(|ui| {
                    ui.row().gap(12).items_center().min_w(0).children(|ui| {
                        let t = ui.theme();
                        ui.text("节点")
                            .text_size(18.0)
                            .font_semibold()
                            .text_color(t.foreground);
                        if wide {
                            let hint = match selected_profile {
                                Some(profile) => format!(
                                    "点击 + 加入「{}」（已有 {} 个节点）",
                                    profile.name,
                                    profile.peers.len()
                                ),
                                None => "点击 + 加入当前配置，先选择一个配置".to_string(),
                            };
                            let t = ui.theme();
                            ui.text(hint)
                                .text_size(12.0)
                                .text_color(t.muted_foreground)
                                .truncate();
                        }
                    });
                    ui.row().gap(12).items_center().children(|ui| {
                        let t = ui.theme();
                        ui.row().gap(6).items_center().children(|ui| {
                            let t = ui.theme();
                            let _ = ui.canvas(8, 8).paint(move |paint| {
                                paint.rounded(
                                    cpui::Rect::new(0.0, 0.0, 8.0, 8.0),
                                    4.0,
                                    t.success,
                                );
                            });
                            ui.text("在线")
                                .text_size(12.5)
                                .text_color(dim_color(&t));
                            ui.text(online)
                                .text_size(12.5)
                                .font_semibold()
                                .text_color(t.foreground);
                            ui.text(format_args!(" / {total}"))
                                .text_size(12.5)
                                .text_color(t.muted_foreground);
                        });
                        if wide {
                            if let Some(at) = updated_at {
                                if !nodes.is_empty() {
                                    let t = ui.theme();
                                    ui.text(format_time_hms(at))
                                        .mono()
                                        .text_size(11.5)
                                        .text_color(t.muted_foreground.alpha(0.7));
                                }
                            }
                        }
                        if widgets::button(ui, "刷新", ButtonKind::Outline)
                            .icon(IconName::Refresh)
                            .small()
                            .loading(loading)
                            .clicked()
                        {
                            pull_nodes = true;
                        }
                        let _ = t;
                    });
                });

            if loading && nodes.is_empty() {
                widgets::card(ui)
                    .min_h(240)
                    .gap(8)
                    .items_center()
                    .justify_center()
                    .children(|ui| {
                        widgets::spinner(ui);
                        let t = ui.theme();
                        ui.text("正在获取监控数据…")
                            .text_size(13.0)
                            .text_color(t.muted_foreground);
                    });
            } else if !loading && nodes.is_empty() {
                widgets::card(ui)
                    .min_h(240)
                    .gap(12)
                    .items_center()
                    .justify_center()
                    .children(|ui| {
                        let t = ui.theme();
                        ui.icon(IconName::Globe)
                            .size(22.0)
                            .text_color(t.muted_foreground);
                        ui.text("暂时没有拿到节点数据")
                            .text_size(13.5)
                            .text_color(dim_color(&t));
                        if widgets::button(ui, "重试", ButtonKind::Primary)
                            .icon(IconName::Refresh)
                            .small()
                            .clicked()
                        {
                            pull_nodes = true;
                        }
                    });
            } else if !nodes.is_empty() {
                widgets::plain_card(ui).fill().children(|ui| {
                    render_header(ui, wide);
                    widgets::divider(ui);
                    ui.scroll().fill().w_fill().scrollbar_gutter().children(|ui| {
                        render_groups(ui, nodes, wide, &mut state, &mut append_addresses);
                    });
                    widgets::divider(ui);
                    ui.row()
                        .w_fill()
                        .px(16)
                        .py(4)
                        .gap(6)
                        .items_center()
                        .children(|ui| {
                            let t = ui.theme();
                            ui.icon(IconName::Rss)
                                .size(11.0)
                                .text_color(t.muted_foreground);
                            ui.text("数据来自社区监控站 info.qtet.cn/uptime，标「打码」的节点地址不完整，需自行补全后才能使用")
                                .text_size(11.5)
                                .text_color(t.muted_foreground)
                                .truncate();
                        });
                });
            }
        });

        self.nodes_ui = state;
        if pull_nodes {
            self.pull_nodes();
        }
        for address in append_addresses {
            self.append_peer(address);
        }
        if self.nodes_ui.copied.is_some() {
            ui.request_repaint_after(Duration::from_millis(300));
        }
    }
}

fn render_header(ui: &mut Ui<'_>, wide: bool) {
    ui.row()
        .w_fill()
        .px(16)
        .py(6)
        .gap(8)
        .items_center()
        .children(|ui| {
            let t = ui.theme();
            ui.container(Style::row().w(14));
            ui.text("节点")
                .text_size(11.5)
                .font_medium()
                .text_color(t.muted_foreground)
                .w_fill();
            ui.container(Style::row().w(68).justify_end()).children(|ui| {
                let t = ui.theme();
                ui.text("延迟")
                    .text_size(11.5)
                    .font_medium()
                    .text_color(t.muted_foreground);
            });
            if wide {
                ui.container(Style::row().w(52).justify_end()).children(|ui| {
                    let t = ui.theme();
                    ui.text("24h")
                        .text_size(11.5)
                        .font_medium()
                        .text_color(t.muted_foreground);
                });
            }
            ui.container(Style::row().w(52).justify_end()).children(|ui| {
                let t = ui.theme();
                ui.text("操作")
                    .text_size(11.5)
                    .font_medium()
                    .text_color(t.muted_foreground);
            });
        });
}

fn render_groups(
    ui: &mut Ui<'_>,
    nodes: &[MonitorGroup],
    wide: bool,
    state: &mut NodesUi,
    append_addresses: &mut Vec<String>,
) {
    for group in nodes {
        let t = ui.theme();
        let group_bg = t.muted;
        let online = group.monitors.iter().filter(|monitor| monitor.online).count();
        ui.row()
            .w_fill()
            .px(16)
            .py(3)
            .gap(8)
            .items_center()
            .justify_between()
            .bg(group_bg)
            .children(|ui| {
                let t = ui.theme();
                ui.row().gap(6).items_center().min_w(0).children(|ui| {
                    let t = ui.theme();
                    ui.icon(IconName::Globe)
                        .size(12.0)
                        .text_color(dim_color(&t));
                    ui.text(&group.name)
                        .text_size(12.0)
                        .font_medium()
                        .text_color(dim_color(&t))
                        .truncate();
                });
                ui.text(format_args!("{online}/{} 在线", group.monitors.len()))
                    .text_size(11.0)
                    .text_color(t.muted_foreground);
            });
        for monitor in &group.monitors {
            render_monitor(ui, monitor, wide, state, append_addresses);
        }
    }
}

fn render_monitor(
    ui: &mut Ui<'_>,
    monitor: &MonitorItem,
    wide: bool,
    state: &mut NodesUi,
    append_addresses: &mut Vec<String>,
) {
    let usable = monitor.address.is_some() && !monitor.masked;
    let hover_bg = ui.theme().muted.alpha(0.6);
    ui.container(
        Style::row()
            .w_fill()
            .px(16)
            .py(4)
            .gap(8)
            .items_center(),
    )
    .hover(move |style| style.bg(hover_bg))
    .children(|ui| {
        let t = ui.theme();
        let dot = if monitor.online {
            t.success
        } else {
            t.danger.alpha(0.7)
        };
        ui.container(Style::row().w(14).items_center()).children(|ui| {
            let _ = ui.canvas(6, 6).paint(move |paint| {
                paint.rounded(cpui::Rect::new(0.0, 0.0, 6.0, 6.0), 3.0, dot);
            });
        });

        // 名称 + 标签 + 地址
        ui.column().w_fill().min_w(0).gap(1).children(|ui| {
            ui.row().gap(6).items_center().children(|ui| {
                let t = ui.theme();
                let label = clean_name(&monitor.name, monitor.address.as_deref());
                ui.text(&label)
                    .text_size(12.5)
                    .text_color(t.foreground)
                    .truncate()
                    .tooltip(&monitor.name);
                widgets::badge(ui, monitor.kind.to_uppercase(), BadgeTone::Neutral);
                if monitor.masked {
                    widgets::badge(ui, "打码", BadgeTone::Warn);
                }
            });
            let t = ui.theme();
            ui.text(monitor.address.as_deref().unwrap_or("—"))
                .mono()
                .text_size(11.5)
                .text_color(t.muted_foreground)
                .truncate()
                .tooltip(monitor.address.as_deref().unwrap_or(""));
        });

        // 延迟
        ui.container(Style::row().w(68).justify_end()).children(|ui| {
            let t = ui.theme();
            let color = ping_color(&t, monitor.ping);
            let text = monitor
                .ping
                .map(|ping| format!("{ping} ms"))
                .unwrap_or_else(|| "—".into());
            ui.text(text)
                .mono()
                .tabular_nums(true)
                .text_size(12.0)
                .text_color(color);
        });

        // 24h 在线率
        if wide {
            ui.container(Style::row().w(52).justify_end()).children(|ui| {
                let t = ui.theme();
                let text = monitor
                    .uptime
                    .map(|uptime| format!("{:.1}%", uptime * 100.0))
                    .unwrap_or_else(|| "—".into());
                ui.text(text)
                    .mono()
                    .tabular_nums(true)
                    .text_size(12.0)
                    .text_color(dim_color(&t));
            });
        }

        // 操作
        ui.container(Style::row().w(52).justify_end().gap(2).items_center()).children(
            |ui| {
                let copied = state
                    .copied
                    .as_ref()
                    .map(|(text, _)| text.as_str())
                    == monitor.address.as_deref();
                let copy_icon = if copied {
                    IconName::Check
                } else {
                    IconName::Copy
                };
                if widgets::button(ui, "复制地址", ButtonKind::Ghost)
                    .icon(copy_icon)
                    .icon_only()
                    .small()
                    .disabled(monitor.address.is_none())
                    .tooltip("复制地址")
                    .clicked()
                {
                    if let Some(address) = &monitor.address {
                        ui.copy_text(address);
                        state.copied = Some((
                            address.clone(),
                            Instant::now() + Duration::from_millis(1400),
                        ));
                    }
                }
                let tip = if usable {
                    "加入当前配置"
                } else if monitor.masked {
                    "地址被打码，无法直接使用"
                } else {
                    "缺少地址"
                };
                if widgets::button(ui, "加入当前配置", ButtonKind::Ghost)
                    .icon(IconName::Plus)
                    .icon_only()
                    .small()
                    .disabled(!usable)
                    .tooltip(tip)
                    .clicked()
                {
                    if let Some(address) = &monitor.address {
                        append_addresses.push(address.clone());
                    }
                }
            },
        );
    });
}

#[allow(dead_code)]
fn _unused(_: fn() -> u64) {
    let _ = now_ms;
}
