//! 外壳布局：自绘标题栏、侧栏、底部页签（<767px）与提权提示条。

use cpui::{Color, Gradient, IconName, Style, Theme, Ui};

use crate::app::Tab;
use crate::theme::{dim_color, panel_color};

pub const BREAKPOINT: f32 = 767.0;

/// 与 `src/index.css` 的 hover / hover-weak 叠加效果等价的实色背景。
fn tint(t: &Theme, strength: f32) -> Color {
    panel_color(t).mix(t.foreground, strength)
}

fn status_dot(ui: &mut Ui<'_>, size: f32, color: Color) {
    let _ = ui.canvas(size as u32, size as u32).paint(move |paint| {
        paint.rounded(
            cpui::Rect::new(0.0, 0.0, size, size),
            size / 2.0,
            color,
        );
    });
}

pub fn title_bar(ui: &mut Ui<'_>, tab: Tab, running: bool, can_minimize_to_tray: bool) {
    let t = ui.theme();
    let panel = panel_color(&t);
    let line = t.border.alpha(0.7);
    ui.container(
        Style::row()
            .w_fill()
            .h(48)
            .pl(20)
            .pr(4)
            .gap(8)
            .items_center()
            .bg(panel)
            .border(1, line),
    )
    .drag_window()
    .children(|ui| {
        let t = ui.theme();
        ui.text(tab.title())
            .text_color(dim_color(&t))
            .text_size(13.0);
        ui.container(Style::row().w(1).h(12).bg(t.border));
        ui.row().gap(6).items_center().children(|ui| {
            let t = ui.theme();
            let color = if running {
                t.success
            } else {
                t.muted_foreground.alpha(0.6)
            };
            status_dot(ui, 6.0, color);
            ui.text(if running { "已连接" } else { "未连接" })
                .text_color(if running {
                    t.success
                } else {
                    t.muted_foreground
                })
                .text_size(13.0);
        });
        ui.spacer();
        if cfg!(not(target_os = "android")) {
            if ui
                .button("最小化")
                .icon(IconName::Minus)
                .icon_only()
                .ghost()
                .tab_stop(false)
                .tooltip("最小化")
                .clicked()
            {
                ui.minimize_window();
            }
            let maximized = ui.window_maximized();
            let (icon, tip) = if maximized {
                (IconName::WindowRestore, "还原")
            } else {
                (IconName::WindowMaximize, "最大化")
            };
            if ui
                .button("最大化")
                .icon(icon)
                .icon_only()
                .ghost()
                .tab_stop(false)
                .maximize_button()
                .tooltip(tip)
                .clicked()
            {
                ui.set_window_maximized(!maximized);
            }
            if ui
                .button("关闭")
                .icon(IconName::Close)
                .icon_only()
                .ghost()
                .tab_stop(false)
                .tooltip(if can_minimize_to_tray {
                    "关闭到托盘"
                } else {
                    "关闭"
                })
                .clicked()
            {
                ui.request_close();
            }
        }
    });
}

pub fn sidebar(
    ui: &mut Ui<'_>,
    current: Tab,
    running: bool,
    core_path: &str,
    next: &mut Option<Tab>,
) {
    let t = ui.theme();
    let panel = panel_color(&t);
    let border = t.border.alpha(0.7);
    ui.container(
        Style::column()
            .w(196)
            .h_fill()
            .bg(panel)
            .border(1, border),
    )
    .children(|ui| {
        ui.container(
            Style::row()
                .w_fill()
                .h(48)
                .px(16)
                .gap(10)
                .items_center(),
        )
        .drag_window()
        .children(|ui| {
            let t = ui.theme();
            ui.container(
                Style::row()
                    .w(24)
                    .h(24)
                    .rounded(7)
                    .items_center()
                    .justify_center()
                    .bg_gradient(Gradient::linear(135.0, t.accent, t.accent_hover)),
            )
            .children(|ui| {
                let t = ui.theme();
                ui.text("H")
                    .text_color(t.accent_foreground)
                    .font_bold()
                    .text_size(11.5);
            });
            ui.text("hppet").font_semibold().text_size(14.5);
        });

        ui.container(
            Style::column()
                .w_fill()
                .pt(8)
                .px(8)
                .gap(2),
        )
        .children(|ui| {
            for item in Tab::ALL {
                if nav_item(ui, item, current) {
                    *next = Some(item);
                }
            }
        });

        ui.spacer();

        ui.container(
            Style::row()
                .w_fill()
                .px(12)
                .pb(12)
                .gap(6)
                .items_center(),
        )
        .children(|ui| {
            let t = ui.theme();
            status_dot(
                ui,
                6.0,
                if running {
                    t.success
                } else {
                    t.muted_foreground.alpha(0.5)
                },
            );
            ui.text(format_args!("内核 {}", kernel_version(core_path)))
                .muted()
                .text_size(11.5)
                .truncate();
        });
    });
}

fn nav_item(ui: &mut Ui<'_>, item: Tab, current: Tab) -> bool {
    let t = ui.theme();
    let active = item == current;
    let base_bg = if active {
        tint(&t, 0.07)
    } else {
        panel_color(&t)
    };
    let hover_bg = tint(&t, 0.07);
    let style = Style::row()
        .w_fill()
        .h(36)
        .px(10)
        .gap(10)
        .items_center()
        .rounded(8)
        .bg(base_bg);
    let (_, response) = ui
        .container(style)
        .hover(move |style| style.bg(hover_bg))
        .children_with_response(|ui| {
            let t = ui.theme();
            if active {
                ui.container(Style::row().w(2).h(14).rounded(1).bg(t.accent));
            } else {
                ui.container(Style::row().w(2).h(14));
            }
            ui.icon(item.icon())
                .size(15.0)
                .text_color(if active { t.accent } else { dim_color(&t) });
            let text = ui
                .text(item.label())
                .text_size(13.5)
                .text_color(if active { t.foreground } else { dim_color(&t) });
            let _ = if active {
                text.font_medium()
            } else {
                text.font_normal()
            };
        });
    response.clicked()
}

pub fn bottom_bar(ui: &mut Ui<'_>, current: Tab, next: &mut Option<Tab>) {
    let t = ui.theme();
    let panel = panel_color(&t);
    // 每项等分整条窗口宽度，避免内容宽度不同导致最后一项没有居中。
    let item_width = (ui.window_size().0 / Tab::ALL.len() as f32).max(1.0);
    ui.container(
        Style::row()
            .w_fill()
            .h(56)
            .bg(panel)
            .border(1, t.border.alpha(0.7)),
    )
    .children(|ui| {
        for item in Tab::ALL {
            let active = item == current;
            let style = Style::column()
                .w(item_width)
                .h_fill()
                .gap(2)
                .items_center()
                .justify_center();
            let (_, response) = ui.container(style).children_with_response(|ui| {
                let t = ui.theme();
                let color = if active { t.accent } else { t.muted_foreground };
                let icon_size = if active { 20.0 } else { 19.0 };
                ui.icon(item.icon()).size(icon_size).text_color(color);
                if active {
                    ui.text(item.label())
                        .text_size(11.5)
                        .font_medium()
                        .text_color(color);
                } else {
                    ui.text(item.label()).text_size(11.0).text_color(color);
                }
            });
            if response.clicked() {
                *next = Some(item);
            }
        }
    });
}

/// 非管理员且 Linux 内核尚未获得 CAP_NET_ADMIN 时的提示条；返回是否点击了「以管理员身份重启」。
pub fn warn_banner(ui: &mut Ui<'_>, can_relaunch: bool) -> bool {
    let mut relaunch = false;
    let t = ui.theme();
    let bg = t.background.mix(t.warning, 0.05);
    ui.container(
        Style::row()
            .w_fill()
            .px(16)
            .py(8)
            .gap(8)
            .items_center()
            .bg(bg),
    )
    .children(|ui| {
        let t = ui.theme();
        ui.icon(IconName::Shield)
            .size(13.0)
            .text_color(t.warning);
        let text = if cfg!(target_os = "linux") {
            "首次连接会通过 pkexec 安装内核 TUN 权限，之后不再询问；不会重启整个应用。"
        } else {
            "当前没有管理员权限，创建虚拟网卡（TUN）会失败。"
        };
        ui.text(text)
            .text_color(t.warning)
            .text_size(12.0)
            .w_fill();
        if can_relaunch
            && ui
                .button("以管理员身份重启")
                .small()
                .outline()
                .clicked()
        {
            relaunch = true;
        }
    });
    relaunch
}

/// 与 `Sidebar.tsx` 的 `kernelVersion()` 保持一致：从内核路径提取版本目录名。
pub fn kernel_version(core_path: &str) -> String {
    if core_path.trim().is_empty() {
        return "未安装内核".into();
    }
    let parts: Vec<&str> = core_path
        .split(['/', '\\'])
        .filter(|part| !part.is_empty())
        .collect();
    if let Some(tag) = parts.iter().find(|part| looks_like_version(part)) {
        return (*tag).to_string();
    }
    if parts.len() >= 2 {
        return parts[parts.len() - 2].to_string();
    }
    "内核".into()
}

fn looks_like_version(part: &str) -> bool {
    let trimmed = part.strip_prefix('v').unwrap_or(part);
    let mut segments = trimmed.split('.');
    let major = segments.next().unwrap_or("");
    let minor = segments.next().unwrap_or("");
    !major.is_empty()
        && major.bytes().all(|byte| byte.is_ascii_digit())
        && minor
            .chars()
            .next()
            .map(|ch| ch.is_ascii_digit())
            .unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::kernel_version;

    #[test]
    fn extracts_kernel_version_from_core_path() {
        assert_eq!(kernel_version(""), "未安装内核");
        assert_eq!(
            kernel_version("C:\\Users\\a\\AppData\\Roaming\\com.ylk.hppet\\engines\\v2.7.1\\easytier-core.exe"),
            "v2.7.1"
        );
        assert_eq!(
            kernel_version("/home/u/.local/share/com.ylk.hppet/engines/2.6.1/easytier-core"),
            "2.6.1"
        );
        assert_eq!(kernel_version("easytier-core.exe"), "内核");
    }
}
