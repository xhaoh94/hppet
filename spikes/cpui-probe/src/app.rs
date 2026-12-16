//! cpui 0.3 spike 主应用：把阶段 0 验证清单做成可交互页面。

use cpui::{
    App, AppControl, Appearance, Bitmap, Color, FileDialog, FileDialogOutcome, FontSpec, IconName,
    Options, Rect, Style, Ui, Window,
};
use cpui_desktop::{SingleInstance, Tray, TrayEvent, TrayItem, TrayMenu};

use crate::peer_table::PeerTableState;
use crate::theme::{self, ACCENT_PRESETS};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tab {
    Overview,
    Profiles,
    Nodes,
    Settings,
}

impl Tab {
    pub const ALL: [Tab; 4] = [Tab::Overview, Tab::Profiles, Tab::Nodes, Tab::Settings];

    pub fn label(self) -> &'static str {
        match self {
            Tab::Overview => "总览",
            Tab::Profiles => "配置",
            Tab::Nodes => "节点",
            Tab::Settings => "系统集成",
        }
    }
}

pub struct ProfileCard {
    pub id: u32,
    pub name: &'static str,
    pub network: &'static str,
}

/// `drag_source` / `drop_target` / `drag_preview` 原始 API 演示的拖拽载荷。
pub struct DragBadge(pub String);

pub struct ProbeApp {
    pub tab: Tab,
    pub appearance: Appearance,
    pub accent: usize,
    themes_dirty: bool,
    pub table: PeerTableState,
    pub profiles: Vec<ProfileCard>,
    pub reorder_status: String,
    pub badge_dropped: bool,
    pub badge_status: String,
    pub name: String,
    pub secret: String,
    pub notes: String,
    pub connected: bool,
    pub tray: Option<Tray>,
    tray_tried: bool,
    pub tray_status: String,
    pub instance: Option<SingleInstance>,
    pub instance_status: String,
    pub activation_log: Vec<String>,
    pub open_result: String,
    pub save_result: String,
    pub folder_result: String,
}

impl ProbeApp {
    pub fn new(instance: Option<SingleInstance>, instance_status: String) -> Self {
        Self {
            tab: Tab::Overview,
            appearance: Appearance::System,
            accent: 0,
            themes_dirty: false,
            table: PeerTableState::new(),
            profiles: vec![
                ProfileCard {
                    id: 1,
                    name: "家庭网络",
                    network: "home-mesh",
                },
                ProfileCard {
                    id: 2,
                    name: "办公室",
                    network: "office-vpn",
                },
                ProfileCard {
                    id: 3,
                    name: "测试环境",
                    network: "staging",
                },
                ProfileCard {
                    id: 4,
                    name: "远程运维",
                    network: "ops-bastion",
                },
                ProfileCard {
                    id: 5,
                    name: "实验室",
                    network: "lab-10-42",
                },
            ],
            reorder_status: String::new(),
            badge_dropped: false,
            badge_status: String::new(),
            name: String::new(),
            secret: String::new(),
            notes: String::new(),
            connected: false,
            tray: None,
            tray_tried: false,
            tray_status: "尚未初始化".into(),
            instance,
            instance_status,
            activation_log: Vec::new(),
            open_result: "未打开".into(),
            save_result: "未保存".into(),
            folder_result: "未选择".into(),
        }
    }

    fn options(&self) -> Options {
        main_options(ACCENT_PRESETS[self.accent].1)
    }

    fn set_connected(&mut self, connected: bool) {
        self.connected = connected;
        if let Some(tray) = &self.tray {
            tray.set_menu(&tray_menu(connected));
        }
    }

    fn show_main(&self, app: &mut AppControl<'_>) {
        if app.windows().contains(&Window::MAIN) {
            app.show_window(Window::MAIN);
            app.focus_window(Window::MAIN);
        } else {
            app.open_window(Window::MAIN, self.options());
        }
    }

    fn overview(&mut self, ui: &mut Ui<'_>) {
        ui.scroll().fill().p(20).gap(14).children(|ui| {
            ui.row().w_fill().items_center().children(|ui| {
                ui.title("总览");
                ui.spacer();
                if self.connected {
                    ui.badge("已连接").primary();
                } else {
                    ui.badge("未连接");
                }
            });

            ui.card().children(|ui| {
                ui.heading("连接状态");
                ui.text("当前配置：家庭网络 · EasyTier 2.6.1（spike 模拟，不启动真实内核）").muted();
                ui.row().gap(8).items_center().children(|ui| {
                    if self.connected {
                        if ui.button("断开连接").outline().clicked() {
                            self.set_connected(false);
                        }
                    } else if ui.button("连接").primary().clicked() {
                        self.set_connected(true);
                    }
                    ui.text(format_args!(
                        "托盘菜单项：{}",
                        if self.connected { "断开连接" } else { "连接" }
                    ))
                    .muted();
                });
            });

            ui.card().children(|ui| {
                ui.heading("主题与强调色（映射 index.css 令牌）");
                ui.text("Appearance 跟随系统；强调色算法从 src/lib/accent.ts 移植。").muted();
                let appearance_options = [
                    (Appearance::System, "跟随系统"),
                    (Appearance::Light, "浅色"),
                    (Appearance::Dark, "深色"),
                ];
                if ui
                    .select(&mut self.appearance, &appearance_options)
                    .changed()
                {
                    ui.set_appearance(self.appearance);
                }
                ui.row().gap(8).items_center().children(|ui| {
                    ui.text("强调色").muted();
                    for (index, (name, _hex)) in ACCENT_PRESETS.iter().enumerate() {
                        let selected = index == self.accent;
                        let clicked = if selected {
                            ui.button(*name).small().primary().clicked()
                        } else {
                            ui.button(*name).small().outline().clicked()
                        };
                        if clicked && !selected {
                            self.accent = index;
                            self.themes_dirty = true;
                        }
                    }
                });
            });

            ui.card().children(|ui| {
                ui.heading("中文输入法测试");
                ui.text("在以下输入框验证 Windows 中文输入法组合输入、候选框、粘贴与多行输入。").muted();
                ui.form().children(|ui| {
                    ui.field("配置名称").children(|ui| {
                        ui.text_input(&mut self.name)
                            .placeholder("例如：家庭网络（输入中文测试）");
                    });
                    ui.field("网络密钥").children(|ui| {
                        ui.text_input(&mut self.secret).placeholder("输入包含中文 / 符号的密钥");
                    });
                    ui.field("附加参数 / 备注").children(|ui| {
                        ui.textarea(&mut self.notes)
                            .placeholder("多行中文输入、粘贴和换行测试")
                            .h(72);
                    });
                });
                ui.text(format_args!(
                    "名称字符数：{} · 密钥字符数：{} · 备注字符数：{}",
                    self.name.chars().count(),
                    self.secret.chars().count(),
                    self.notes.chars().count()
                ))
                .muted();
            });
        });
    }

    fn profiles(&mut self, ui: &mut Ui<'_>) {
        ui.scroll().fill().p(20).gap(14).children(|ui| {
            ui.title("配置卡片（拖拽排序）");
            ui.text("cpui 内置 ui.reorderable：鼠标拖动或 Alt+方向键移动；触摸屏长按拖动。")
                .muted();

            let moved = ui
                .reorderable(&mut self.profiles, |profile| profile.id)
                .gap(8)
                .w_fill()
                .show(|ui, profile, _response| {
                    ui.card().w_fill().children(|ui| {
                        ui.row().w_fill().items_center().children(|ui| {
                            ui.heading(profile.name);
                            ui.spacer();
                            ui.badge(profile.network).primary();
                        });
                        ui.text(format_args!(
                            "卡片整体可拖动，内部控件不干扰排序（id={}）",
                            profile.id
                        ))
                        .muted();
                    });
                });
            if let Some((from, to)) = moved {
                self.reorder_status = format!("配置从位置 {} 移动到 {}", from + 1, to + 1);
            }
            if !self.reorder_status.is_empty() {
                ui.text(&self.reorder_status).muted();
            }

            ui.card().children(|ui| {
                ui.heading("drag_source / drop_target / drag_preview 原始 API");
                ui.row()
                    .w_fill()
                    .gap(12)
                    .items_center()
                    .children(|ui| {
                        let chip = ui.button("拖动节点卡片").outline().response();
                        let dragging =
                            ui.drag_source(&chip, || DragBadge("节点卡片：客厅路由器".into()));
                        if dragging {
                            ui.text("正在拖动…").muted();
                        }
                        let zone_style = Style::row()
                            .w(220)
                            .h(56)
                            .items_center()
                            .justify_center()
                            .rounded(8.0)
                            .bg(ui.theme().muted)
                            .border(1, ui.theme().border);
                        let (_, zone) = ui.container(zone_style).children_with_response(|ui| {
                            ui.text(if self.badge_dropped {
                                "已接收（可重复拖动）"
                            } else {
                                "拖到这里"
                            })
                            .muted();
                        });
                        let (hovered, dropped) = {
                            let mut target = ui.drop_target::<DragBadge>(&zone);
                            let hovered = target.hovered();
                            let dropped = target.drop().is_some();
                            (hovered, dropped)
                        };
                        if dropped {
                            self.badge_dropped = true;
                            self.badge_status = "drag_source 成功 drop 到 drop_target".into();
                        }
                        if hovered {
                            ui.text("drop_target 悬停中").muted();
                        }
                        if !self.badge_status.is_empty() {
                            ui.text(&self.badge_status).muted();
                        }
                    });
            });
        });
    }

    fn nodes(&mut self, ui: &mut Ui<'_>) {
        ui.column().fill().p(20).gap(10).children(|ui| {
            self.table.ui(ui);
        });
    }

    fn settings(&mut self, ui: &mut Ui<'_>) {
        let t = ui.theme();
        ui.scroll().fill().p(20).gap(14).children(|ui| {
            ui.title("系统集成验证");

            ui.card().children(|ui| {
                ui.heading("托盘（cpui-desktop Tray）");
                ui.text(format_args!("状态：{}", self.tray_status));
                ui.text("左键托盘图标：显示 / 唤起主窗口；关闭窗口后应用继续驻留托盘。").muted();
                ui.text("菜单：显示主界面 / 连接或断开（随状态更新文案）/ 退出 hppet").muted();
            });

            ui.card().children(|ui| {
                ui.heading("单实例（SingleInstance）");
                ui.text(format_args!("状态：{}", self.instance_status));
                ui.text("验证：保持本进程运行，再执行 `cpui-probe --second`，参数会转发并唤起主窗口。")
                    .muted();
                for line in self.activation_log.iter().rev().take(4) {
                    ui.text(line).muted();
                }
            });

            ui.card().children(|ui| {
                ui.heading("原生文件对话框（FileDialog）");
                ui.row().gap(8).children(|ui| {
                    if ui.button("打开 JSON…").outline().clicked() {
                        ui.show_file_dialog(
                            "open",
                            FileDialog::open_file()
                                .title("导入配置")
                                .filter("JSON", &["json"]),
                        );
                    }
                    if ui.button("保存配置…").outline().clicked() {
                        ui.show_file_dialog(
                            "save",
                            FileDialog::save_file()
                                .title("导出配置")
                                .file_name("hppet-profiles.json")
                                .filter("JSON", &["json"]),
                        );
                    }
                    if ui.button("选择内核目录…").outline().clicked() {
                        ui.show_file_dialog(
                            "folder",
                            FileDialog::open_folder().title("选择内核目录"),
                        );
                    }
                });
                ui.text(format_args!("打开结果：{}", self.open_result)).muted();
                ui.text(format_args!("保存结果：{}", self.save_result)).muted();
                ui.text(format_args!("目录结果：{}", self.folder_result)).muted();

                match ui.file_dialog_outcome("open") {
                    Some(FileDialogOutcome::Chosen(paths)) => {
                        self.open_result = paths
                            .iter()
                            .map(|path| path.display().to_string())
                            .collect::<Vec<_>>()
                            .join(", ");
                    }
                    Some(FileDialogOutcome::Cancelled) => self.open_result = "已取消".into(),
                    Some(FileDialogOutcome::Unavailable) => {
                        self.open_result = "当前系统不可用".into()
                    }
                    _ => {}
                }
                match ui.file_dialog_outcome("save") {
                    Some(FileDialogOutcome::Chosen(paths)) => {
                        if let Some(path) = paths.first() {
                            let content = "{\n  \"profiles\": [],\n  \"spike\": true\n}\n";
                            self.save_result = match std::fs::write(path, content) {
                                Ok(()) => format!("已写入 {}", path.display()),
                                Err(error) => format!("写入失败：{error}"),
                            };
                        }
                    }
                    Some(FileDialogOutcome::Cancelled) => self.save_result = "已取消".into(),
                    Some(FileDialogOutcome::Unavailable) => {
                        self.save_result = "当前系统不可用".into()
                    }
                    _ => {}
                }
                match ui.file_dialog_outcome("folder") {
                    Some(FileDialogOutcome::Chosen(paths)) => {
                        self.folder_result = paths
                            .iter()
                            .map(|path| path.display().to_string())
                            .collect::<Vec<_>>()
                            .join(", ");
                    }
                    Some(FileDialogOutcome::Cancelled) => self.folder_result = "已取消".into(),
                    Some(FileDialogOutcome::Unavailable) => {
                        self.folder_result = "当前系统不可用".into()
                    }
                    _ => {}
                }
            });

            ui.card().children(|ui| {
                ui.heading("主题令牌预览（index.css 映射）");
                ui.row().gap(10).children(|ui| {
                    let swatches = [
                        ("背景", t.background),
                        ("面板", t.surface),
                        ("主色", t.accent),
                        ("成功", t.success),
                        ("警告", t.warning),
                        ("危险", t.danger),
                    ];
                    for (label, color) in swatches {
                        ui.column().gap(4).children(|ui| {
                            let _ = ui.canvas(72, 32).paint(move |paint| {
                                paint.rounded(Rect::new(0.0, 0.0, 72.0, 32.0), 6.0, color);
                            });
                            ui.text(label).muted().text_sm();
                        });
                    }
                });
            });

            ui.card().children(|ui| {
                ui.heading("平台与数据目录");
                ui.text(format_args!(
                    "平台：{} / {} · cpui 0.3.0",
                    std::env::consts::OS,
                    std::env::consts::ARCH
                ));
                let data_dir = std::env::var("APPDATA")
                    .map(|base| format!("{base}\\com.ylk.hppet"))
                    .unwrap_or_else(|_| "~/.local/share/com.ylk.hppet".into());
                ui.text(format_args!("Tauri 旧数据目录：{data_dir}")).muted();
            });

            if ui.button("退出应用").danger().outline().clicked() {
                ui.quit();
            }
        });
    }
}

impl App for ProbeApp {
    fn ui(&mut self, ui: &mut Ui<'_>) {
        if self.themes_dirty {
            let (light, dark) = theme::themes_for_accent(ACCENT_PRESETS[self.accent].1);
            ui.set_themes(light, dark);
            self.themes_dirty = false;
        }

        let (width, _) = ui.window_size();
        let narrow = width < 767.0;
        let tab = self.tab;
        let background = ui.theme().background;
        let mut next_tab: Option<Tab> = None;

        ui.column().fill().bg(background).children(|ui| {
            title_bar(ui);
            ui.row().fill().children(|ui| {
                if !narrow {
                    sidebar(ui, tab, &mut next_tab);
                }
                ui.column().fill().children(|ui| {
                    match tab {
                        Tab::Overview => self.overview(ui),
                        Tab::Profiles => self.profiles(ui),
                        Tab::Nodes => self.nodes(ui),
                        Tab::Settings => self.settings(ui),
                    }
                    if narrow {
                        bottom_bar(ui, tab, &mut next_tab);
                    }
                });
            });
        });

        if let Some(next) = next_tab {
            self.tab = next;
        }

        let preview = ui
            .drag_payload::<DragBadge>()
            .map(|badge| badge.0.clone());
        if let Some(text) = preview {
            ui.drag_preview(|ui| {
                ui.card().children(|ui| {
                    ui.text(text);
                });
            });
        }
    }

    fn update(&mut self, app: &mut AppControl<'_>) {
        // 单实例：第二次启动把参数转发给这里，唤起主窗口
        let activations: Vec<String> = if let Some(instance) = &self.instance {
            instance.wake_with(app.waker());
            instance
                .activations()
                .map(|activation| {
                    let args: Vec<String> = activation
                        .args()
                        .iter()
                        .map(|arg| arg.to_string_lossy().into_owned())
                        .collect();
                    format!(
                        "收到第二次启动：参数 {args:?}，cwd {}",
                        activation.cwd().display()
                    )
                })
                .collect()
        } else {
            Vec::new()
        };
        if !activations.is_empty() {
            self.activation_log.extend(activations);
            self.show_main(app);
        }

        // 托盘：只创建一次；不可用时降级为窗口入口
        if !self.tray_tried {
            self.tray_tried = true;
            match Tray::new("com.ylk.hppet.spike", &hppet_icon()) {
                Ok(tray) => {
                    tray.wake_with(app.waker());
                    tray.set_tooltip("hppet（cpui spike）");
                    tray.set_menu(&tray_menu(self.connected));
                    self.tray = Some(tray);
                    self.tray_status = "已创建（菜单：显示主界面 / 连接或断开 / 退出）".into();
                }
                Err(error) => {
                    self.tray_status = format!("不可用（降级为窗口入口）：{error}");
                }
            }
        }

        let events: Vec<TrayEvent> = self
            .tray
            .as_ref()
            .map(|tray| tray.events().collect())
            .unwrap_or_default();
        for event in events {
            match event {
                TrayEvent::Clicked => self.show_main(app),
                TrayEvent::Menu(id) => match id.as_str() {
                    "show" => self.show_main(app),
                    "toggle" => {
                        let connected = !self.connected;
                        self.set_connected(connected);
                        self.activation_log.push(format!(
                            "托盘菜单：{}",
                            if connected { "连接" } else { "断开连接" }
                        ));
                    }
                    "quit" => app.quit(),
                    _ => {}
                },
                _ => {}
            }
        }

        // 托盘不可用时，关闭窗口即退出，避免无入口的后台进程
        if app.windows().is_empty() && self.tray_tried && self.tray.is_none() {
            app.quit();
        }
    }
}

fn title_bar(ui: &mut Ui<'_>) {
    let t = ui.theme();
    ui.container(
        Style::row()
            .w_fill()
            .h(38)
            .px(12)
            .gap(8)
            .items_center()
            .bg(t.surface)
            .border(1, t.border),
    )
    .drag_window()
    .children(|ui| {
        ui.badge("hppet").primary();
        ui.text("cpui 0.3 spike").muted().text_sm();
        ui.spacer();
        let maximized = ui.window_maximized();
        if ui
            .button("最小化")
            .icon(IconName::Minus)
            .icon_only()
            .ghost()
            .small()
            .tab_stop(false)
            .tooltip("最小化")
            .clicked()
        {
            ui.minimize_window();
        }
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
            .small()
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
            .small()
            .tab_stop(false)
            .tooltip("关闭窗口（保持托盘运行）")
            .clicked()
        {
            ui.request_close();
        }
    });
}

fn sidebar(ui: &mut Ui<'_>, current: Tab, next: &mut Option<Tab>) {
    let t = ui.theme();
    ui.container(
        Style::column()
            .w(196)
            .h_fill()
            .p(12)
            .gap(6)
            .bg(t.surface)
            .border(1, t.border),
    )
    .children(|ui| {
        ui.text("页面").muted().text_sm();
        for tab in Tab::ALL {
            if nav_item(ui, tab, current) {
                *next = Some(tab);
            }
        }
        ui.spacer();
        ui.text("阶段 0 · 可行性验证").muted().text_sm();
        ui.text("cpui 0.3.0").muted().text_sm();
    });
}

fn bottom_bar(ui: &mut Ui<'_>, current: Tab, next: &mut Option<Tab>) {
    let t = ui.theme();
    ui.container(
        Style::row()
            .w_fill()
            .h(52)
            .px(8)
            .gap(4)
            .items_center()
            .bg(t.surface)
            .border(1, t.border),
    )
    .children(|ui| {
        for tab in Tab::ALL {
            let clicked = if tab == current {
                ui.button(tab.label()).small().primary().clicked()
            } else {
                ui.button(tab.label()).small().ghost().clicked()
            };
            if clicked {
                *next = Some(tab);
            }
        }
    });
}

fn nav_item(ui: &mut Ui<'_>, tab: Tab, current: Tab) -> bool {
    let t = ui.theme();
    let active = tab == current;
    let style = Style::row()
        .w_fill()
        .h(34)
        .px(10)
        .items_center()
        .rounded(t.radius_sm)
        .bg(if active {
            t.accent.alpha(0.18)
        } else {
            t.surface
        });
    let (_, response) = ui
        .container(style)
        .hover(|style| style.bg(t.muted))
        .children_with_response(|ui| {
            ui.text(tab.label())
                .text_color(if active { t.accent } else { t.foreground });
        });
    response.clicked()
}

fn tray_menu(connected: bool) -> TrayMenu {
    TrayMenu::new()
        .item(TrayItem::new("show", "显示主界面"))
        .item(TrayItem::new(
            "toggle",
            if connected { "断开连接" } else { "连接" },
        ))
        .separator()
        .item(TrayItem::new("quit", "退出 hppet"))
}

/// 32×32 的青色圆形图标，用于窗口与托盘（spike 不依赖图标资源解码）。
pub fn hppet_icon() -> Bitmap {
    let mut rgba = vec![0u8; 32 * 32 * 4];
    for y in 0..32i32 {
        for x in 0..32i32 {
            let dx = x - 16;
            let dy = y - 16;
            if dx * dx + dy * dy <= 12 * 12 {
                let index = ((y * 32 + x) * 4) as usize;
                rgba[index] = 0x06;
                rgba[index + 1] = 0xb6;
                rgba[index + 2] = 0xd4;
                rgba[index + 3] = 0xff;
            }
        }
    }
    Bitmap::from_rgba(32, 32, rgba).expect("32x32 RGBA 图标有效")
}

pub fn main_options(accent: u32) -> Options {
    let (light, dark) = theme::themes_for_accent(accent);
    Options::new("hppet · cpui spike")
        .size(1120, 720)
        .min_size(980, 640)
        .centered()
        .decorations(false)
        .themes(light, dark)
        .app_id("com.ylk.hppet")
        .icon(hppet_icon())
        .font(FontSpec::Name("Segoe UI Variable Text".into()))
        .font(FontSpec::Name("Segoe UI".into()))
        .font(FontSpec::Name("Microsoft YaHei UI".into()))
        .font(FontSpec::Name("PingFang SC".into()))
        .mono_font(FontSpec::Name("Cascadia Mono".into()))
        .mono_font(FontSpec::Name("Consolas".into()))
}

/// 给主题色块用到的公开辅助，避免 bench 之外再引入颜色工具。
pub fn accent_color(hex: u32) -> Color {
    Color::hex(hex)
}
