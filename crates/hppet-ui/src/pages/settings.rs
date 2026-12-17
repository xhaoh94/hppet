//! 设置页：内核管理、内核版本、启动与常驻、外观主题与应用更新。

use cpui::{Color, FileDialog, FileDialogOutcome, IconName, Style, Ui};
use hppet_core::kernel::KernelRelease;
use serde_json::{Value, json};

use crate::app::{HppetApp, UpdateStage};
use crate::format::{color_to_hex, format_bytes, format_date};
use crate::layout::kernel_version;
use crate::prefs::ThemePref;
use crate::theme::{self, ACCENT_PRESETS, dim_color};
use crate::widgets::{self, BadgeTone, ButtonKind};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum KernelChannel {
    Stable,
    Preview,
}

impl KernelChannel {
    fn key(self) -> &'static str {
        match self {
            KernelChannel::Stable => "stable",
            KernelChannel::Preview => "preview",
        }
    }
}

impl Default for KernelChannel {
    fn default() -> Self {
        KernelChannel::Stable
    }
}

/// 自定义主题颜色的色相、饱和度与明度，保留编辑中的取值。
#[derive(Clone, Copy, Debug)]
pub(crate) struct Hsv {
    pub hue: f32,
    pub saturation: f32,
    pub value: f32,
}

impl Hsv {
    pub fn from_color(color: Color) -> Self {
        let (r, g, b) = (color.r, color.g, color.b);
        let max = r.max(g).max(b);
        let min = r.min(g).min(b);
        let delta = max - min;
        let hue = if delta <= f32::EPSILON {
            0.0
        } else if max == r {
            60.0 * (((g - b) / delta) % 6.0)
        } else if max == g {
            60.0 * ((b - r) / delta + 2.0)
        } else {
            60.0 * ((r - g) / delta + 4.0)
        };
        Self {
            hue: hue.rem_euclid(360.0),
            saturation: if max <= f32::EPSILON { 0.0 } else { delta / max },
            value: max,
        }
    }

    pub fn color(self) -> Color {
        let hue = self.hue.rem_euclid(360.0);
        let saturation = self.saturation.clamp(0.0, 1.0);
        let value = self.value.clamp(0.0, 1.0);
        let chroma = value * saturation;
        let x = chroma * (1.0 - ((hue / 60.0) % 2.0 - 1.0).abs());
        let m = value - chroma;
        let (r, g, b) = match hue as u32 / 60 {
            0 => (chroma, x, 0.0),
            1 => (x, chroma, 0.0),
            2 => (0.0, chroma, x),
            3 => (0.0, x, chroma),
            4 => (x, 0.0, chroma),
            _ => (chroma, 0.0, x),
        };
        Color {
            r: r + m,
            g: g + m,
            b: b + m,
            a: 1.0,
        }
    }
}

pub(crate) struct SettingsUi {
    pub kernel_channel: KernelChannel,
    pub kernel_open: bool,
    pub delete_kernel_confirm: Option<String>,
    pub accent_picker: Option<Hsv>,
}

impl Default for SettingsUi {
    fn default() -> Self {
        Self {
            kernel_channel: KernelChannel::Stable,
            kernel_open: false,
            delete_kernel_confirm: None,
            accent_picker: None,
        }
    }
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum UpdateAction {
    None,
    Check,
    Download,
    Install,
    Restart,
}

fn platform_core_name() -> &'static str {
    if cfg!(windows) {
        "easytier-core.exe"
    } else {
        "easytier-core"
    }
}

fn platform_separator() -> char {
    if cfg!(windows) {
        '\\'
    } else {
        '/'
    }
}

fn setting_row<'a>(
    ui: &mut Ui<'a>,
    icon: IconName,
    label: &str,
    right: impl FnOnce(&mut Ui<'a>),
) {
    let t = ui.theme();
    let dim = dim_color(&t);
    ui.row()
        .w_fill()
        .py(8)
        .gap(12)
        .items_center()
        .justify_between()
        .children(|ui| {
            ui.row().gap(12).items_center().children(|ui| {
                let t = ui.theme();
                ui.icon(icon).size(15.0).text_color(dim_color(&t));
                ui.text(label)
                    .text_size(13.0)
                    .text_color(t.foreground);
            });
            right(ui);
        });
    let _ = dim;
}

impl HppetApp {
    pub(crate) fn settings_page(&mut self, ui: &mut Ui<'_>) {
        let mut state = std::mem::take(&mut self.settings_ui);

        let settings = self.settings.clone();
        let autostart_enabled = self.autostart;
        let elevated = self.elevated;
        let core_prepared = self.core_prepared();
        let vpn_running = self.status.running;
        let kernels = self.kernels.clone();
        let kernels_loading = self.kernels_loading;
        let downloading = self.downloading_kernel.clone();
        let update_stage = self.update_stage;
        let update_info = self.update_info.clone();
        let update_progress = self.update_progress;
        let update_error = self.update_error.clone();
        let app_version = self.app_version.clone();
        let current_theme = self.prefs.theme;
        let current_accent = self.prefs.accent_u32();

        let mut load_kernels_requested = false;
        let mut install_kernel_requested: Option<(String, String)> = None;
        let mut use_kernel_path: Option<String> = None;
        let mut reset_kernel_dir_requested = false;
        let mut relaunch_requested = false;
        let mut toggle_autostart_requested = false;
        let mut patches: Vec<Value> = Vec::new();
        let mut next_theme: Option<ThemePref> = None;
        let mut next_accent: Option<Option<u32>> = None;
        let mut reveal_core_requested = false;
        let mut open_engines_dir_requested = false;
        let mut engine_dir_pick_blocked = false;
        let mut update_action: Option<UpdateAction> = None;
        #[cfg(target_os = "android")]
        if self.vpn_service.is_none() && !self.vpn_service_loading {
            self.refresh_vpn_service();
        }
        let vpn_service = self.vpn_service.clone();
        let vpn_service_loading = self.vpn_service_loading;
        let mut vpn_service_refresh = false;
        let mut vpn_service_action: Option<&'static str> = None;
        #[cfg(target_os = "android")]
        if state.kernel_open
            && self.android_kernels.is_empty()
            && !self.android_kernels_loading
        {
            self.load_android_kernels();
        }
        let android_kernels = self.android_kernels.clone();
        let android_kernels_loading = self.android_kernels_loading;
        let android_downloading = self.android_downloading.clone();
        let mut android_kernels_refresh = false;
        let mut android_kernel_install: Option<(String, String, String)> = None;
        let mut android_kernel_use: Option<String> = None;
        let mut android_kernel_delete: Option<String> = None;

        ui.scroll().fill().p(24).gap(12).children(|ui| {
            widgets::page_header(ui, "设置", None, |_ui| {});

            // ================= Android：内核版本 =================
            if cfg!(target_os = "android") {
                widgets::card(ui).p(16).gap(10).children(|ui| {
                    let (_, header) = ui
                        .container(
                            Style::row()
                                .w_fill()
                                .gap(8)
                                .items_center()
                                .flex_wrap(),
                        )
                        .children_with_response(|ui| {
                            let t = ui.theme();
                            ui.icon(IconName::Download)
                                .size(15.0)
                                .text_color(t.accent);
                            ui.text("内核版本")
                                .text_size(14.0)
                                .font_medium()
                                .text_color(t.foreground);
                            if settings.android_kernel_version.is_empty() {
                                widgets::badge(ui, "未选择", widgets::BadgeTone::Warn);
                            } else {
                                widgets::badge(
                                    ui,
                                    &settings.android_kernel_version,
                                    widgets::BadgeTone::Brand,
                                );
                            }
                            ui.spacer();
                            let t = ui.theme();
                            let chevron = if state.kernel_open {
                                IconName::ChevronUp
                            } else {
                                IconName::ChevronDown
                            };
                            ui.icon(chevron)
                                .size(15.0)
                                .text_color(t.muted_foreground);
                        });
                    ui.grab(&header);
                    if header.clicked() {
                        state.kernel_open = !state.kernel_open;
                    }
                    if state.kernel_open {
                        ui.row()
                            .w_fill()
                            .items_center()
                            .justify_between()
                            .children(|ui| {
                                let stable = state.kernel_channel == KernelChannel::Stable;
                                let preview = state.kernel_channel == KernelChannel::Preview;
                                if let Some(index) = widgets::segmented(
                                    ui,
                                    &[("稳定版", stable), ("预览版", preview)],
                                ) {
                                    state.kernel_channel = if index == 0 {
                                        KernelChannel::Stable
                                    } else {
                                        KernelChannel::Preview
                                    };
                                }
                                if widgets::button(ui, "刷新", ButtonKind::Ghost)
                                    .icon(IconName::Refresh)
                                    .icon_only()
                                    .small()
                                    .tooltip("刷新内核列表")
                                    .loading(android_kernels_loading)
                                    .clicked()
                                {
                                    android_kernels_refresh = true;
                                }
                            });
                        let channel = state.kernel_channel.key();
                        let filtered: Vec<_> = android_kernels
                            .iter()
                            .filter(|kernel| kernel.channel == channel)
                            .collect();
                        if android_kernels_loading && filtered.is_empty() {
                            ui.row().w_fill().py(16).gap(8).items_center().children(|ui| {
                                widgets::spinner(ui);
                                let t = ui.theme();
                                ui.text("正在获取版本列表…")
                                    .text_size(12.5)
                                    .text_color(t.muted_foreground);
                            });
                        } else if filtered.is_empty() {
                            let t = ui.theme();
                            let message = if android_kernels.is_empty() {
                                "暂无内核版本，点右上角刷新。"
                            } else if channel == "stable" {
                                "暂无正式版内核"
                            } else {
                                "暂无预览版内核"
                            };
                            ui.text(message)
                                .text_size(12.0)
                                .text_color(t.muted_foreground);
                        }
                        for kernel in filtered {
                            let busy = android_downloading.as_deref()
                                == Some(kernel.version.as_str());
                            ui.container(
                                Style::row()
                                    .w_fill()
                                    .py(6)
                                    .gap(10)
                                    .items_center()
                                    .justify_between(),
                            )
                            .children(|ui| {
                                ui.column().min_w(0).gap(2).children(|ui| {
                                    ui.row().gap(8).items_center().children(|ui| {
                                        let t = ui.theme();
                                        ui.text(&kernel.version)
                                            .mono()
                                            .text_size(13.0)
                                            .text_color(t.foreground);
                                        if kernel.channel == "preview" {
                                            widgets::badge(ui, "预览", BadgeTone::Warn);
                                        }
                                        if kernel.installed {
                                            widgets::badge(ui, "已安装", BadgeTone::Ok);
                                        }
                                        if kernel.current {
                                            widgets::badge(ui, "当前", BadgeTone::Brand);
                                        }
                                    });
                                    let t = ui.theme();
                                    let mut detail = format_date(&kernel.published_at);
                                    if kernel.asset_size > 0 {
                                        detail.push_str(" · ");
                                        detail.push_str(&format_bytes(kernel.asset_size as i64));
                                    }
                                    ui.text(detail)
                                        .text_size(11.5)
                                        .text_color(t.muted_foreground);
                                });
                                ui.row().gap(8).items_center().children(|ui| {
                                    if kernel.installed && !kernel.current {
                                        if widgets::button(ui, "", ButtonKind::Ghost)
                                            .icon(IconName::Check)
                                            .icon_only()
                                            .small()
                                            .tooltip("使用此内核")
                                            .clicked()
                                        {
                                            android_kernel_use = Some(kernel.version.clone());
                                        }
                                    }
                                    if !kernel.download_url.is_empty() {
                                        let label = if kernel.installed {
                                            "重新下载"
                                        } else {
                                            "下载"
                                        };
                                        let icon = if kernel.installed {
                                            IconName::RotateCcw
                                        } else {
                                            IconName::Download
                                        };
                                        if widgets::button(ui, "", ButtonKind::Ghost)
                                            .icon(icon)
                                            .icon_only()
                                            .small()
                                            .tooltip(label)
                                            .loading(busy)
                                            .disabled(
                                                android_downloading.is_some() && !busy,
                                            )
                                            .clicked()
                                        {
                                            android_kernel_install = Some((
                                                kernel.version.clone(),
                                                kernel.download_url.clone(),
                                                kernel.sha256.clone(),
                                            ));
                                        }
                                    }
                                    if kernel.installed && !kernel.current {
                                        if widgets::button(ui, "", ButtonKind::Ghost)
                                            .icon(IconName::Trash)
                                            .icon_only()
                                            .small()
                                            .tooltip("删除已下载的内核")
                                            .clicked()
                                        {
                                            android_kernel_delete = Some(kernel.version.clone());
                                        }
                                    }
                                });
                            });
                            widgets::divider(ui);
                        }
                    }
                });
            }

            // ================= Android：VPN 服务组件 =================
            if cfg!(target_os = "android") {
                let installed = vpn_service
                    .as_ref()
                    .and_then(|value| value.get("installed"))
                    .and_then(|value| value.as_bool())
                    .unwrap_or(false);
                let running = vpn_service
                    .as_ref()
                    .and_then(|value| value.get("running"))
                    .and_then(|value| value.as_bool())
                    .unwrap_or(false);
                let error = vpn_service
                    .as_ref()
                    .and_then(|value| value.get("error"))
                    .and_then(|value| value.as_str())
                    .unwrap_or("")
                    .to_string();
                let update_available = vpn_service
                    .as_ref()
                    .and_then(|value| value.get("updateAvailable"))
                    .and_then(|value| value.as_bool())
                    .unwrap_or(false);
                let installed_version = vpn_service
                    .as_ref()
                    .and_then(|value| value.get("version"))
                    .and_then(|value| value.as_str())
                    .unwrap_or("")
                    .to_string();
                let bundled_version = vpn_service
                    .as_ref()
                    .and_then(|value| value.get("bundledVersion"))
                    .and_then(|value| value.as_str())
                    .unwrap_or("")
                    .to_string();
                widgets::card(ui).p(16).gap(12).children(|ui| {
                    ui.row()
                        .w_fill()
                        .gap(8)
                        .items_center()
                        .flex_wrap()
                        .children(|ui| {
                            let t = ui.theme();
                            ui.icon(IconName::ShieldCheck)
                                .size(15.0)
                                .text_color(t.accent);
                            ui.text("VPN 服务组件")
                                .text_size(14.0)
                                .font_medium()
                                .text_color(t.foreground);
                            if !error.is_empty() {
                                widgets::badge(ui, "不可用", widgets::BadgeTone::Danger);
                            } else if installed {
                                widgets::badge(ui, "已安装", widgets::BadgeTone::Ok);
                            } else {
                                widgets::badge(ui, "未安装", widgets::BadgeTone::Warn);
                            }
                            if update_available {
                                widgets::badge(ui, "可更新", widgets::BadgeTone::Warn);
                            }
                            if running {
                                widgets::badge(ui, "运行中", widgets::BadgeTone::Brand);
                            }
                            ui.spacer();
                            if widgets::button(ui, "刷新", ButtonKind::Ghost)
                                .icon(IconName::Refresh)
                                .small()
                                .loading(vpn_service_loading)
                                .clicked()
                            {
                                vpn_service_refresh = true;
                            }
                        });
                    let t = ui.theme();
                    if !error.is_empty() {
                        ui.text(&error)
                            .text_size(11.5)
                            .text_color(t.danger);
                    }
                    if update_available {
                        let detail = if installed_version.is_empty() {
                            format!("内置服务组件 {bundled_version} 比已安装的版本新")
                        } else {
                            format!(
                                "内置服务组件 {bundled_version} 比已安装的 {installed_version} 新"
                            )
                        };
                        ui.text(format!("{detail}，请点「更新服务组件」重新安装"))
                            .text_size(11.5)
                            .text_color(t.danger);
                    }
                    ui.row().w_fill().gap(8).flex_wrap().children(|ui| {
                        let install_label = if update_available {
                            "更新服务组件"
                        } else if installed {
                            "重装服务组件"
                        } else {
                            "安装服务组件"
                        };
                        if widgets::button(ui, install_label, ButtonKind::Primary)
                        .icon(IconName::Download)
                        .small()
                        .loading(vpn_service_loading)
                        .clicked()
                        {
                            vpn_service_action = Some("install");
                        }
                        if installed {
                            if widgets::button(ui, "卸载服务组件", ButtonKind::Danger)
                                .icon(IconName::Trash)
                                .small()
                                .loading(vpn_service_loading)
                                .clicked()
                            {
                                vpn_service_action = Some("uninstall");
                            }
                        }
                    });
                });
            }

            // ================= 桌面：Easytier 内核 =================
            if !cfg!(target_os = "android") {
                widgets::card(ui).p(16).gap(12).children(|ui| {
                    ui.row().gap(8).items_center().children(|ui| {
                        let t = ui.theme();
                        ui.icon(IconName::Cpu).size(15.0).text_color(t.accent);
                        ui.text("Easytier 内核")
                            .text_size(14.0)
                            .font_medium()
                            .text_color(t.foreground);
                        if settings.core_path.is_empty() {
                            widgets::badge(ui, "未选择", BadgeTone::Warn);
                        } else {
                            widgets::badge(ui, "已就绪", BadgeTone::Ok);
                        }
                    });

                    // 内核程序
                    let mut core_path_view = settings.core_path.clone();
                    ui.column().w_fill().gap(4).children(|ui| {
                        let t = ui.theme();
                        ui.text("内核程序")
                            .text_size(11.5)
                            .text_color(t.muted_foreground);
                        ui.row().w_fill().gap(8).items_center().children(|ui| {
                            ui.text_input(&mut core_path_view)
                                .read_only()
                                .mono()
                                .placeholder(if cfg!(windows) {
                                    "尚未选择 easytier-core.exe"
                                } else {
                                    "尚未选择 easytier-core"
                                })
                                .w_fill();
                            if widgets::button(ui, "选择", ButtonKind::Outline)
                                .icon(IconName::FolderOpen)
                                .clicked()
                            {
                                let mut dialog = FileDialog::open_file()
                                    .title("选择 Easytier 内核");
                                if cfg!(windows) {
                                    dialog = dialog.filter("Easytier Core", &["exe"]);
                                }
                                ui.show_file_dialog("pick-core", dialog);
                            }
                            if !settings.core_path.is_empty() {
                                if widgets::button(ui, "目录", ButtonKind::Outline)
                                    .icon(IconName::Locate)
                                    .clicked()
                                {
                                    reveal_core_requested = true;
                                }
                            }
                        });
                    });

                    // 下载目录
                    let mut engines_dir_view = settings.engines_dir.clone();
                    ui.column().w_fill().gap(4).children(|ui| {
                        ui.row().gap(6).items_center().children(|ui| {
                            let t = ui.theme();
                            ui.text("下载目录")
                                .text_size(11.5)
                                .text_color(t.muted_foreground);
                            let note = if cfg!(target_os = "linux") {
                                "切换时会迁移已下载的内核，首次连接需重新授权"
                            } else {
                                "切换时会迁移已下载的内核"
                            };
                            ui.text(note)
                                .text_size(11.0)
                                .text_color(dim_color(&t).alpha(0.7));
                        });
                        ui.row().w_fill().gap(8).items_center().children(|ui| {
                            let mut engines_input = settings.engines_dir.clone();
                            if engines_input.is_empty() {
                                engines_input =
                                    "默认使用应用数据目录下的 engines".to_string();
                            }
                            let _ = &mut engines_dir_view;
                            ui.text_input(&mut engines_input)
                                .read_only()
                                .mono()
                                .placeholder("默认使用应用数据目录下的 engines")
                                .w_fill();
                            if widgets::button(ui, "选择", ButtonKind::Outline)
                                .icon(IconName::FolderOpen)
                                .clicked()
                            {
                                if vpn_running {
                                    engine_dir_pick_blocked = true;
                                } else {
                                    ui.show_file_dialog(
                                        "pick-engines-dir",
                                        FileDialog::open_folder()
                                            .title("选择内核下载目录"),
                                    );
                                }
                            }
                            if settings.engines_dir_custom {
                                if widgets::button(ui, "重置", ButtonKind::Outline)
                                    .icon(IconName::RotateCcw)
                                    .tooltip("恢复到应用数据目录下的 engines")
                                    .clicked()
                                {
                                    reset_kernel_dir_requested = true;
                                }
                            }
                            if !settings.engines_dir.is_empty() {
                                if widgets::button(ui, "打开", ButtonKind::Outline)
                                    .icon(IconName::Locate)
                                    .clicked()
                                {
                                    open_engines_dir_requested = true;
                                }
                            }
                        });
                    });
                });

                // ================= 内核版本折叠卡片 =================
                widgets::plain_card(ui).children(|ui| {
                    let hover_bg = ui.theme().muted;
                    let (_, header) = ui
                        .container(
                            Style::row()
                                .w_fill()
                                .px(20)
                                .py(10)
                                .gap(8)
                                .items_center()
                                .justify_between(),
                        )
                        .hover(move |style| style.bg(hover_bg))
                        .children_with_response(|ui| {
                            ui.row().gap(8).items_center().min_w(0).children(|ui| {
                                let t = ui.theme();
                                ui.icon(IconName::Download)
                                    .size(15.0)
                                    .text_color(t.accent);
                                ui.text("内核版本")
                                    .text_size(13.5)
                                    .font_medium()
                                    .text_color(t.foreground);
                                let current = if settings.core_path.is_empty() {
                                    "未安装".to_string()
                                } else {
                                    format!("当前 {}", kernel_version(&settings.core_path))
                                };
                                ui.text(current)
                                    .text_size(11.5)
                                    .text_color(t.muted_foreground)
                                    .truncate();
                            });
                            let t = ui.theme();
                            let chevron = if state.kernel_open {
                                IconName::ChevronUp
                            } else {
                                IconName::ChevronDown
                            };
                            ui.icon(chevron)
                                .size(15.0)
                                .text_color(t.muted_foreground);
                        });
                    if header.clicked() {
                        state.kernel_open = !state.kernel_open;
                        if state.kernel_open && kernels.is_empty() {
                            load_kernels_requested = true;
                        }
                    }
                    if state.kernel_open {
                        widgets::divider(ui);
                        ui.row()
                            .w_fill()
                            .px(20)
                            .py(8)
                            .items_center()
                            .justify_between()
                            .children(|ui| {
                                let stable = state.kernel_channel == KernelChannel::Stable;
                                let preview = state.kernel_channel == KernelChannel::Preview;
                                if let Some(index) = widgets::segmented(
                                    ui,
                                    &[("稳定版", stable), ("预览版", preview)],
                                ) {
                                    state.kernel_channel = if index == 0 {
                                        KernelChannel::Stable
                                    } else {
                                        KernelChannel::Preview
                                    };
                                }
                                if widgets::button(ui, "刷新内核列表", ButtonKind::Ghost)
                                    .icon(IconName::Refresh)
                                    .icon_only()
                                    .small()
                                    .tooltip("刷新")
                                    .loading(kernels_loading)
                                    .clicked()
                                {
                                    load_kernels_requested = true;
                                }
                            });
                        widgets::divider(ui);
                        let channel = state.kernel_channel.key();
                        let filtered: Vec<&KernelRelease> = kernels
                            .iter()
                            .filter(|kernel| kernel.channel == channel)
                            .collect();
                        if kernels_loading && filtered.is_empty() {
                            ui.row()
                                .w_fill()
                                .py(24)
                                .gap(8)
                                .items_center()
                                .justify_center()
                                .children(|ui| {
                                    widgets::spinner(ui);
                                    let t = ui.theme();
                                    ui.text("正在获取版本列表…")
                                        .text_size(13.0)
                                        .text_color(t.muted_foreground);
                                });
                        } else if !kernels_loading && filtered.is_empty() {
                            ui.container(Style::column().w_fill().py(24).items_center())
                                .children(|ui| {
                                    let t = ui.theme();
                                    let message = if kernels.is_empty() {
                                        "没有拿到版本数据，可能是网络或 GitHub 限流，稍后点右上角刷新。"
                                    } else if channel == "stable" {
                                        "暂无稳定版内核"
                                    } else {
                                        "暂无预览版内核"
                                    };
                                    ui.text(message)
                                        .text_size(13.0)
                                        .text_color(t.muted_foreground)
                                        .text_align(cpui::Align::Center);
                                });
                        } else {
                            let normalized_core =
                                settings.core_path.replace('\\', "/");
                            ui.scroll()
                                .w_fill()
                                .max_h(288.0)
                                .scrollbar_gutter()
                                .children(|ui| {
                                for kernel in filtered {
                                    let current = !normalized_core.is_empty()
                                        && normalized_core.contains(&format!("/{}/", kernel.tag));
                                    let busy = downloading.as_deref()
                                        == Some(kernel.tag.as_str());
                                    let row_bg = ui.theme().muted;
                                    ui.container(
                                        Style::row()
                                            .w_fill()
                                            .px(20)
                                            .py(8)
                                            .gap(12)
                                            .items_center()
                                            .justify_between(),
                                    )
                                    .hover(move |style| style.bg(row_bg))
                                    .children(|ui| {
                                        ui.column().min_w(0).gap(2).children(|ui| {
                                            ui.row().gap(8).items_center().children(|ui| {
                                                let t = ui.theme();
                                                ui.text(&kernel.tag)
                                                    .mono()
                                                    .text_size(13.0)
                                                    .text_color(t.foreground);
                                                if kernel.channel == "preview" {
                                                    widgets::badge(ui, "预览", BadgeTone::Warn);
                                                }
                                                if kernel.installed {
                                                    widgets::badge(ui, "已安装", BadgeTone::Ok);
                                                }
                                                if current {
                                                    widgets::badge(ui, "当前", BadgeTone::Brand);
                                                }
                                            });
                                            let t = ui.theme();
                                            let mut detail = format_date(&kernel.published_at);
                                            if kernel.asset_size > 0 {
                                                detail.push_str(" · ");
                                                detail.push_str(&format_bytes(
                                                    kernel.asset_size as i64,
                                                ));
                                            }
                                            ui.text(detail)
                                                .text_size(11.5)
                                                .text_color(t.muted_foreground);
                                        });
                                        ui.row().gap(8).items_center().children(|ui| {
                                            if kernel.installed
                                                && kernel.local_dir.is_some()
                                                && !current
                                            {
                                                if widgets::button(
                                                    ui,
                                                    "",
                                                    ButtonKind::Ghost,
                                                )
                                                .icon(IconName::Check)
                                                .icon_only()
                                                .small()
                                                .tooltip("使用此内核")
                                                .clicked()
                                                {
                                                    if let Some(local_dir) =
                                                        &kernel.local_dir
                                                    {
                                                        use_kernel_path = Some(format!(
                                                            "{}{}{}",
                                                            local_dir,
                                                            platform_separator(),
                                                            platform_core_name()
                                                        ));
                                                    }
                                                }
                                            }
                                            if let Some(url) = &kernel.download_url {
                                                let label = if kernel.installed {
                                                    "重新下载"
                                                } else {
                                                    "下载"
                                                };
                                                let icon = if kernel.installed {
                                                    IconName::RotateCcw
                                                } else {
                                                    IconName::Download
                                                };
                                                if widgets::button(ui, "", ButtonKind::Ghost)
                                                    .icon(icon)
                                                    .icon_only()
                                                    .small()
                                                    .tooltip(label)
                                                    .loading(busy)
                                                    .disabled(
                                                        downloading.is_some() && !busy,
                                                    )
                                                    .clicked()
                                                {
                                                    install_kernel_requested = Some((
                                                        kernel.tag.clone(),
                                                        url.clone(),
                                                    ));
                                                }
                                            }
                                            if kernel.installed && !current {
                                                if widgets::button(
                                                    ui,
                                                    format_args!("删除 {}", kernel.tag),
                                                    ButtonKind::Ghost,
                                                )
                                                .icon(IconName::Trash)
                                                .icon_only()
                                                .small()
                                                .tooltip(format_args!("删除 {}", kernel.tag))
                                                .clicked()
                                                {
                                                    state.delete_kernel_confirm =
                                                        Some(kernel.tag.clone());
                                                    ui.open_dialog("kernel-delete-confirm");
                                                }
                                            }
                                        });
                                    });
                                }
                            });
                        }
                    }
                });
            }

            // ================= 启动与常驻 =================
            // 最后一行本身已有 py(8)，卡片再留 16 会让底部明显比顶部空，
            // 这里把底部内边距收到 6，使最后一项与下边框的间距和标题到上边框一致。
            widgets::card(ui).px(16).pt(16).pb(6).gap(0).children(|ui| {
                ui.row().pb(10).gap(8).items_center().children(|ui| {
                    let t = ui.theme();
                    ui.icon(IconName::Rocket).size(15.0).text_color(t.accent);
                    ui.text("启动与常驻")
                        .text_size(13.5)
                        .font_medium()
                        .text_color(t.foreground);
                });
                widgets::divider(ui);

                if !cfg!(target_os = "android") {
                    setting_row(ui, IconName::ShieldCheck, if cfg!(target_os = "linux") {
                        "内核 TUN 权限"
                    } else {
                        "管理员权限"
                    }, |ui| {
                        if elevated {
                            widgets::badge(ui, "已提权", BadgeTone::Ok);
                        } else if cfg!(target_os = "linux") {
                            if core_prepared {
                                widgets::badge(ui, "已免密", BadgeTone::Ok);
                            } else {
                                widgets::badge(ui, "首次连接授权", BadgeTone::Neutral);
                            }
                        } else if widgets::button(ui, "以管理员重启", ButtonKind::Outline)
                            .small()
                            .clicked()
                        {
                            relaunch_requested = true;
                        }
                    });
                    widgets::divider(ui);
                }

                if !cfg!(target_os = "android") {
                    setting_row(ui, IconName::Power, "开机自启", |ui| {
                        let mut value = autostart_enabled;
                        if ui.switch(&mut value, "").changed() {
                            toggle_autostart_requested = true;
                        }
                    });
                    widgets::divider(ui);
                    setting_row(ui, IconName::EyeOff, "静默启动", |ui| {
                        let mut value = settings.silent_start;
                        if ui.switch(&mut value, "").changed() {
                            patches.push(json!({ "silentStart": value }));
                        }
                    });
                    widgets::divider(ui);
                }
                setting_row(ui, IconName::ShieldCheck, "启动后自动连接", |ui| {
                    let mut value = settings.auto_connect;
                    if ui.switch(&mut value, "").changed() {
                        patches.push(json!({ "autoConnect": value }));
                    }
                });
                if cfg!(target_os = "android") {
                    widgets::divider(ui);
                    setting_row(ui, IconName::Power, "服务随应用退出", |ui| {
                        let mut value = settings.vpn_follow_app_exit;
                        if ui.switch(&mut value, "").changed() {
                            patches.push(json!({ "vpnFollowAppExit": value }));
                        }
                    });
                }
                if !cfg!(target_os = "android") {
                    widgets::divider(ui);
                    setting_row(ui, IconName::Info, "关闭窗口后驻留托盘", |ui| {
                        let mut value = settings.minimize_to_tray;
                        if ui.switch(&mut value, "").changed() {
                            patches.push(json!({ "minimizeToTray": value }));
                        }
                    });
                }
            });

            // ================= 外观主题 =================
            widgets::card(ui).p(16).gap(12).children(|ui| {
                ui.row()
                    .w_fill()
                    .gap(12)
                    .items_center()
                    .justify_between()
                    .flex_wrap()
                    .children(|ui| {
                        ui.row().gap(8).items_center().children(|ui| {
                            let t = ui.theme();
                            ui.icon(IconName::Palette)
                                .size(15.0)
                                .text_color(t.accent);
                            ui.text("外观主题")
                                .text_size(13.0)
                                .text_color(t.foreground);
                        });
                        if let Some(index) = widgets::segmented(
                            ui,
                            &[
                                ("跟随系统", current_theme == ThemePref::System),
                                ("深色", current_theme == ThemePref::Dark),
                                ("浅色", current_theme == ThemePref::Light),
                            ],
                        ) {
                            next_theme = Some(match index {
                                0 => ThemePref::System,
                                1 => ThemePref::Dark,
                                _ => ThemePref::Light,
                            });
                        }
                    });
                ui.row()
                    .w_fill()
                    .gap(12)
                    .items_center()
                    .justify_between()
                    .flex_wrap()
                    .children(|ui| {
                        ui.row().gap(8).items_center().children(|ui| {
                            let t = ui.theme();
                            ui.icon(IconName::Brush)
                                .size(15.0)
                                .text_color(t.accent);
                            ui.text("主题颜色")
                                .text_size(13.0)
                                .text_color(t.foreground);
                        });
                        ui.row().gap(8).items_center().children(|ui| {
                            let active_color = current_accent.unwrap_or(0x06b6d4);
                            for (_name, hex) in ACCENT_PRESETS {
                                let active = active_color == hex;
                                let response = ui.canvas(20, 20).paint(move |paint| {
                                    let t = *paint.theme();
                                    if active {
                                        paint.rounded(
                                            cpui::Rect::new(0.0, 0.0, 20.0, 20.0),
                                            10.0,
                                            t.border_strong,
                                        );
                                        paint.rounded(
                                            cpui::Rect::new(2.5, 2.5, 15.0, 15.0),
                                            7.5,
                                            Color::hex(hex),
                                        );
                                    } else {
                                        paint.rounded(
                                            cpui::Rect::new(0.0, 0.0, 20.0, 20.0),
                                            10.0,
                                            Color::hex(hex),
                                        );
                                    }
                                });
                                if response.clicked() {
                                    next_accent = Some(Some(hex));
                                }
                            }
                            // 自定义颜色：彩虹环按钮，点击打开色盘，不需要显示色号。
                            let swatch_color = active_color;
                            let picker = ui.canvas(22, 22).paint(|p| {
                                let t = *p.theme();
                                p.rounded(
                                    cpui::Rect::new(0.0, 0.0, 22.0, 22.0),
                                    11.0,
                                    t.surface,
                                );
                                for index in 0..24 {
                                    let hue = index as f32 * 15.0;
                                    let (sin, cos) = hue.to_radians().sin_cos();
                                    let x = 11.0 + cos * 8.0;
                                    let y = 11.0 - sin * 8.0;
                                    let dot = Hsv {
                                        hue,
                                        saturation: 1.0,
                                        value: 1.0,
                                    }
                                    .color();
                                    p.rounded(
                                        cpui::Rect::new(x - 1.8, y - 1.8, 3.6, 3.6),
                                        1.8,
                                        dot,
                                    );
                                }
                                p.rounded(
                                    cpui::Rect::new(6.0, 6.0, 10.0, 10.0),
                                    5.0,
                                    Color::hex(swatch_color),
                                );
                            });
                            if picker.clicked() {
                                state.accent_picker =
                                    Some(Hsv::from_color(Color::hex(active_color)));
                                ui.open_dialog("accent-custom");
                            }
                            if current_accent.is_some() {
                                if widgets::button(ui, "默认", ButtonKind::Ghost)
                                    .small()
                                    .clicked()
                                {
                                    next_accent = Some(None);
                                }
                            }
                        });
                    });
            });

            // ================= 应用版本与更新 =================
            render_update_card(
                ui,
                &app_version,
                update_stage,
                update_info.as_ref(),
                update_progress,
                update_error.as_deref(),
                &mut update_action,
            );

            // 页脚
            let t = ui.theme();
            ui.text("hppet · cpui 0.3.0 + Rust · 内核 EasyTier（LGPL-3.0）")
                .text_size(11.5)
                .text_color(t.muted_foreground);
        });

        // ---- 自定义主题颜色 ----
        if let Some(mut hsv) = state.accent_picker {
            let mut apply = false;
            let mut cancel = false;
            ui.dialog("accent-custom")
                .title("自定义主题颜色")
                .children(|ui| {
                    // 饱和度与明度面板。
                    let area = ui.canvas(240, 132).paint(|p| {
                        let (w, h) = p.size();
                        let pure = Hsv {
                            hue: hsv.hue,
                            saturation: 1.0,
                            value: 1.0,
                        }
                        .color();
                        let columns = w.ceil().max(1.0) as usize;
                        for i in 0..columns {
                            let t = i as f32 / (columns - 1).max(1) as f32;
                            p.rect(
                                cpui::Rect::new(i as f32, 0.0, 1.0, h),
                                Color::hex(0xffffff).mix(pure, t),
                            );
                        }
                        let rows = h.ceil().max(1.0) as usize;
                        for j in 0..rows {
                            let t = j as f32 / (rows - 1).max(1) as f32;
                            p.rect(
                                cpui::Rect::new(0.0, j as f32, w, 1.0),
                                Color::hex(0).alpha(t),
                            );
                        }
                        let x = (hsv.saturation * w).clamp(0.0, w);
                        let y = ((1.0 - hsv.value) * h).clamp(0.0, h);
                        p.circle((x, y), 7.0, 2.0, Color::hex(0xffffff));
                        p.circle((x, y), 5.0, 0.0, hsv.color());
                    });
                    ui.grab(&area);
                    if let Some((x, y)) = ui.pointer() {
                        let rect = area.rect();
                        if rect.w > 0.0
                            && ui.input().down
                            && x >= rect.x
                            && x <= rect.x + rect.w
                            && y >= rect.y
                            && y <= rect.y + rect.h
                        {
                            hsv.saturation = ((x - rect.x) / rect.w).clamp(0.0, 1.0);
                            hsv.value = 1.0 - ((y - rect.y) / rect.h).clamp(0.0, 1.0);
                        }
                    }

                    // 色相条。
                    let bar = ui.canvas(240, 14).paint(|p| {
                        let (w, h) = p.size();
                        for i in 0..w.ceil().max(1.0) as usize {
                            let t = i as f32 / (w - 1.0).max(1.0);
                            p.rect(
                                cpui::Rect::new(i as f32, 0.0, 1.0, h),
                                Hsv {
                                    hue: t * 360.0,
                                    saturation: 1.0,
                                    value: 1.0,
                                }
                                .color(),
                            );
                        }
                        let x = (hsv.hue / 360.0 * w).clamp(0.0, w);
                        p.circle((x, h / 2.0), 6.0, 2.0, Color::hex(0xffffff));
                    });
                    ui.grab(&bar);
                    if let Some((x, _)) = ui.pointer() {
                        let rect = bar.rect();
                        if rect.w > 0.0
                            && ui.input().down
                            && x >= rect.x
                            && x <= rect.x + rect.w
                        {
                            hsv.hue = ((x - rect.x) / rect.w).clamp(0.0, 1.0) * 360.0;
                        }
                    }

                    let chosen = hsv.color();
                    ui.row()
                        .w_fill()
                        .items_center()
                        .justify_between()
                        .children(|ui| {
                            ui.canvas(28, 28).paint(|p| {
                                p.rounded(
                                    cpui::Rect::new(0.0, 0.0, 28.0, 28.0),
                                    14.0,
                                    chosen,
                                );
                            });
                            ui.row().gap(8).items_center().children(|ui| {
                                if widgets::button(ui, "取消", ButtonKind::Ghost).clicked() {
                                    ui.close_dialog("accent-custom");
                                    cancel = true;
                                }
                                if widgets::button(ui, "应用", ButtonKind::Primary).clicked() {
                                    apply = true;
                                }
                            });
                        });
                });
            if apply {
                next_accent = Some(Some(color_to_hex(hsv.color())));
                state.accent_picker = None;
                ui.close_dialog("accent-custom");
            } else if cancel || ui.dialog_dismissed("accent-custom") {
                state.accent_picker = None;
            } else {
                state.accent_picker = Some(hsv);
            }
        }

        // ---- 删除内核确认 ----
        let mut pending_kernel_delete: Option<String> = None;
        if let Some(tag) = state.delete_kernel_confirm.clone() {
            let confirmed = ui
                .alert_dialog(
                    "kernel-delete-confirm",
                    format!("删除内核 {tag}？之后可以重新下载"),
                )
                .cancel("取消")
                .confirm("删除")
                .danger()
                .confirmed();
            let dismissed = ui.dialog_dismissed("kernel-delete-confirm");
            if confirmed {
                pending_kernel_delete = Some(tag);
                state.delete_kernel_confirm = None;
            } else if dismissed {
                state.delete_kernel_confirm = None;
            }
        }

        self.settings_ui = state;

        // ---- 文件对话框结果 ----
        match ui.file_dialog_outcome("pick-core") {
            Some(FileDialogOutcome::Chosen(paths)) if !paths.is_empty() => {
                let path = paths[0].to_string_lossy().to_string();
                self.update_settings(json!({ "corePath": path }));
                self.notify("已切换内核", crate::app::ToastTone::Ok);
            }
            Some(FileDialogOutcome::Unavailable) => {
                self.notify("当前系统无法打开文件对话框", crate::app::ToastTone::Err);
            }
            _ => {}
        }
        match ui.file_dialog_outcome("pick-engines-dir") {
            Some(FileDialogOutcome::Chosen(paths)) if !paths.is_empty() => {
                let path = paths[0].to_string_lossy().to_string();
                self.set_kernel_dir(path);
            }
            Some(FileDialogOutcome::Unavailable) => {
                self.notify("当前系统无法打开目录选择框", crate::app::ToastTone::Err);
            }
            _ => {}
        }

        // ---- 应用动作 ----
        if vpn_service_refresh {
            self.refresh_vpn_service();
        }
        if let Some(action) = vpn_service_action {
            match action {
                "install" => self.install_vpn_service(),
                "uninstall" => self.uninstall_vpn_service(),
                "restart" => self.restart_vpn_service(),
                _ => {}
            }
        }
        if android_kernels_refresh {
            self.android_kernels_loading = false;
            self.load_android_kernels();
        }
        if let Some((version, url, sha256)) = android_kernel_install {
            self.install_android_kernel(version, url, sha256);
        }
        if let Some(version) = android_kernel_use {
            self.use_android_kernel(version);
        }
        if let Some(version) = android_kernel_delete {
            self.delete_android_kernel(version);
        }
        if engine_dir_pick_blocked {
            self.notify(
                "组网运行中，请先断开连接再更换内核目录",
                crate::app::ToastTone::Err,
            );
        }
        if load_kernels_requested {
            self.load_kernels();
        }
        if let Some((tag, url)) = install_kernel_requested {
            self.install_kernel(tag, url);
        }
        if let Some(path) = use_kernel_path {
            self.update_settings(json!({ "corePath": path }));
        }
        if reset_kernel_dir_requested {
            self.reset_kernel_dir();
        }
        if relaunch_requested && self.relaunch_as_admin() {
            self.quit_requested = true;
        }
        if toggle_autostart_requested {
            self.toggle_autostart();
        }
        for patch in patches {
            self.update_settings(patch);
        }
        if reveal_core_requested {
            #[cfg(not(target_os = "android"))]
            if let Err(error) =
                crate::platform::desktop::reveal_item_in_dir(&self.settings.core_path)
            {
                self.notify(error, crate::app::ToastTone::Err);
            }
        }
        if open_engines_dir_requested {
            #[cfg(not(target_os = "android"))]
            if let Err(error) =
                crate::platform::desktop::open_dir(&self.settings.engines_dir)
            {
                self.notify(error, crate::app::ToastTone::Err);
            }
        }
        if let Some(tag) = pending_kernel_delete {
            self.delete_kernel(&tag);
        }
        if let Some(action) = update_action {
            match action {
                UpdateAction::Check => self.check_app_update(true),
                UpdateAction::Download => self.download_app_update(),
                UpdateAction::Install => self.install_app_update(),
                UpdateAction::Restart => self.restart_app(),
                UpdateAction::None => {}
            }
        }
        if let Some(pref) = next_theme {
            if self.prefs.theme != pref {
                self.prefs.theme = pref;
                ui.set_appearance(pref.appearance());
                self.save_prefs();
            }
        }
        if let Some(accent) = next_accent {
            if self.prefs.accent_u32() != accent {
                self.prefs.set_accent(accent);
                let (light, dark) = theme::themes_for_accent(accent);
                ui.set_themes(light, dark);
                self.save_prefs();
            }
        }
    }
}

fn render_update_card(
    ui: &mut Ui<'_>,
    app_version: &str,
    stage: UpdateStage,
    info: Option<&hppet_core::update::AppUpdate>,
    progress: i64,
    error: Option<&str>,
    action_out: &mut Option<UpdateAction>,
) {
    let (label, primary, loading, disabled, action) = match stage {
        UpdateStage::Checking => ("检查中".to_string(), false, true, true, UpdateAction::None),
        UpdateStage::Available => (
            format!(
                "更新到 {}",
                info.map(|info| info.version.as_str()).unwrap_or("新版本")
            ),
            true,
            false,
            false,
            UpdateAction::Download,
        ),
        UpdateStage::Downloading => (
            if progress >= 0 {
                format!("下载中 {progress}%")
            } else {
                "后台下载中".to_string()
            },
            false,
            false,
            true,
            UpdateAction::None,
        ),
        UpdateStage::Downloaded => {
            ("安装更新".to_string(), true, false, false, UpdateAction::Install)
        }
        UpdateStage::Permission => {
            ("去授权".to_string(), true, false, false, UpdateAction::Install)
        }
        UpdateStage::Installed => {
            ("重启应用".to_string(), true, false, false, UpdateAction::Restart)
        }
        UpdateStage::Installing => {
            ("正在安装".to_string(), false, true, true, UpdateAction::None)
        }
        _ => (
            "检查更新".to_string(),
            false,
            false,
            false,
            UpdateAction::Check,
        ),
    };
    let status = match stage {
        UpdateStage::Available => info
            .map(|info| format!("新版本 {} 已发布", info.version))
            .unwrap_or_default(),
        UpdateStage::Downloading => "正在后台下载，可暂时离开此页面".into(),
        UpdateStage::Installed => "安装完成，重启应用后生效".into(),
        UpdateStage::Downloaded => {
            if cfg!(target_os = "android") {
                "更新包已下载，安装时会打开系统安装器".into()
            } else if cfg!(windows) {
                "更新包已下载，点击「安装更新」运行安装程序".into()
            } else {
                "更新包已下载，点击「安装更新」替换当前 AppImage".into()
            }
        }
        UpdateStage::Permission => "需要允许 hppet 安装未知应用".into(),
        UpdateStage::Error => error.unwrap_or("更新失败，请稍后重试").to_string(),
        UpdateStage::UpToDate => "已是最新版本".into(),
        _ => String::new(),
    };

    widgets::card(ui).p(16).gap(8).children(|ui| {
        ui.row()
            .w_fill()
            .gap(12)
            .items_center()
            .justify_between()
            .children(|ui| {
                ui.row().gap(8).items_center().children(|ui| {
                    let t = ui.theme();
                    ui.icon(IconName::Info).size(15.0).text_color(t.accent);
                    ui.text("应用版本")
                        .text_size(13.0)
                        .text_color(t.foreground);
                });
                ui.row().gap(8).items_center().children(|ui| {
                    let t = ui.theme();
                    let version_text = if app_version.is_empty() {
                        "读取中…".to_string()
                    } else {
                        format!("v{app_version}")
                    };
                    ui.container(
                        Style::row()
                            .px(8)
                            .py(4)
                            .rounded(6)
                            .border(1, t.border)
                            .bg(t.muted)
                            .items_center(),
                    )
                    .children(|ui| {
                        let t = ui.theme();
                        ui.text(version_text)
                            .mono()
                            .text_size(12.0)
                            .text_color(dim_color(&t));
                    });
                    let kind = if primary {
                        ButtonKind::Primary
                    } else {
                        ButtonKind::Outline
                    };
                    if widgets::button(ui, label, kind)
                        .small()
                        .loading(loading)
                        .disabled(disabled)
                        .clicked()
                    {
                        *action_out = Some(action);
                    }
                });
            });
        if !status.is_empty() || stage == UpdateStage::Downloading {
            if stage == UpdateStage::Downloading && progress >= 0 {
                ui.progress(progress as f64 / 100.0).w_fill();
            }
            if !status.is_empty() {
                let t = ui.theme();
                let color = if stage == UpdateStage::Error {
                    t.danger
                } else if stage == UpdateStage::Permission {
                    t.warning
                } else {
                    t.muted_foreground
                };
                ui.text(status).text_size(11.5).text_color(color);
            }
        }
    });
}
