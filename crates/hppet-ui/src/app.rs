//! `cpui::App` 实现：状态、事件泵、后台任务与桌面窗口/托盘/单实例接入。

use std::{
    path::PathBuf,
    sync::{
        Arc, Mutex,
        mpsc::{self, Receiver, Sender},
    },
    time::{Duration, Instant},
};

use cpui::{App, AppControl, Bitmap, FontSpec, IconName, Locale, Options, Ui, Window, Waker};
use hppet_core::{
    app::{AppCore, CoreDeps, KernelDirResult},
    event::{CoreEvent, EventSink},
    kernel::KernelRelease,
    models::{Bootstrap, EngineStatus, PeerInfo, Profile, Settings},
    monitor::MonitorGroup,
    probe::ExternalCore,
    update::AppUpdate,
};
use serde_json::Value;

use crate::layout;
use crate::pages::{
    nodes::NodesUi,
    overview::OverviewUi,
    profiles::ProfilesUi,
    settings::SettingsUi,
};
use crate::prefs::UiPrefs;
use crate::theme;

#[cfg(not(target_os = "android"))]
use crate::platform::desktop::{self, InstanceOutcome, TrayAction, TrayController};
#[cfg(not(target_os = "android"))]
use cpui_desktop::SingleInstance;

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
            Tab::Overview => "组网",
            Tab::Profiles => "配置",
            Tab::Nodes => "节点",
            Tab::Settings => "设置",
        }
    }

    pub fn title(self) -> &'static str {
        self.label()
    }

    pub fn icon(self) -> IconName {
        match self {
            Tab::Overview => IconName::Home,
            Tab::Profiles => IconName::Layers,
            Tab::Nodes => IconName::Globe,
            Tab::Settings => IconName::Settings,
        }
    }
}

pub(crate) enum UiMessage {
    Core(CoreEvent),
    EngineStarted {
        profile_id: String,
        result: Result<EngineStatus, String>,
    },
    EngineStopped {
        result: Result<EngineStatus, String>,
        cancelling_recovery: bool,
    },
    NodesLoaded(Result<Vec<MonitorGroup>, String>),
    PeersLoaded(Result<Vec<PeerInfo>, String>),
    ExternalProbed(Result<ExternalCore, String>),
    KernelsLoaded(Result<Vec<KernelRelease>, String>),
    KernelInstalled {
        tag: String,
        result: Result<String, String>,
    },
    KernelDirChanged {
        reset: bool,
        result: Result<KernelDirResult, String>,
    },
    UpdateChecked {
        manual: bool,
        result: Result<Option<AppUpdate>, String>,
    },
    UpdateDownloaded(Result<String, String>),
    UpdateInstalled(Result<String, String>),
    VpnServiceLoaded(Result<Value, String>),
    VpnServiceAction(Result<(), String>),
    AndroidKernelsLoaded(Result<Vec<hppet_core::kernel::AndroidKernelRelease>, String>),
    AndroidKernelInstalled {
        version: String,
        result: Result<Settings, String>,
    },
    AndroidKernelUsed(Result<Settings, String>),
    AndroidKernelDeleted {
        version: String,
        result: Result<Settings, String>,
    },
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum UpdateStage {
    Idle,
    Checking,
    Available,
    UpToDate,
    Downloading,
    Downloaded,
    Installed,
    Installing,
    Permission,
    Error,
}

impl UpdateStage {
    pub(crate) fn is_checking(self) -> bool {
        self == UpdateStage::Checking
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum ToastTone {
    Ok,
    Err,
    Info,
}

pub(crate) struct ToastMessage {
    pub text: String,
    pub tone: ToastTone,
}

/// core 的 `CoreEvent` → 通道 + 唤醒 UI。
pub(crate) struct UiEventSink {
    tx: Sender<UiMessage>,
    waker: Mutex<Option<Waker>>,
}

impl UiEventSink {
    fn new(tx: Sender<UiMessage>) -> Self {
        Self {
            tx,
            waker: Mutex::new(None),
        }
    }

    pub(crate) fn set_waker(&self, waker: Waker) {
        if let Ok(mut slot) = self.waker.lock() {
            *slot = Some(waker);
        }
    }

    pub(crate) fn wake(&self) {
        let waker = self
            .waker
            .lock()
            .ok()
            .and_then(|slot| slot.clone());
        if let Some(waker) = waker {
            waker.wake();
        }
    }
}

impl EventSink for UiEventSink {
    fn emit(&self, event: CoreEvent) {
        let _ = self.tx.send(UiMessage::Core(event));
        self.wake();
    }
}

/// 平台入口注入的启动配置。
pub struct AppConfig {
    pub data_dir: PathBuf,
    pub icon: Bitmap,
    /// 命令行带 `--autostart`：配合 `settings.silentStart` 与可用托盘静默启动。
    pub autostart_flag: bool,
    #[cfg(not(target_os = "android"))]
    pub instance: InstanceOutcome,
}

pub struct HppetApp {
    pub(crate) core: Arc<AppCore>,
    pub(crate) runtime: tokio::runtime::Runtime,
    pub(crate) tx: Sender<UiMessage>,
    rx: Receiver<UiMessage>,
    pub(crate) sink: Arc<UiEventSink>,
    pub(crate) data_dir: PathBuf,
    pub(crate) prefs: UiPrefs,
    pub(crate) icon: Bitmap,
    autostart_flag: bool,
    pub(crate) tab: Tab,
    pub(crate) ready: bool,
    pub(crate) boot_error: Option<String>,
    pub(crate) profiles: Vec<Profile>,
    pub(crate) settings: Settings,
    pub(crate) status: EngineStatus,
    pub(crate) autostart: bool,
    pub(crate) elevated: bool,
    pub(crate) app_version: String,
    pub(crate) logs: Vec<String>,
    pub(crate) selected_id: Option<String>,
    pub(crate) busy: bool,
    pub(crate) nodes: Vec<MonitorGroup>,
    pub(crate) nodes_loading: bool,
    pub(crate) nodes_at: Option<u64>,
    pub(crate) peers: Vec<PeerInfo>,
    pub(crate) peers_at: Option<u64>,
    pub(crate) peers_error: Option<String>,
    pub(crate) peers_fetching: bool,
    pub(crate) last_peers_poll: Option<Instant>,
    pub(crate) external: Option<ExternalCore>,
    pub(crate) probing_external: bool,
    pub(crate) pending_upgrade_cleanup: bool,
    pub(crate) kernels: Vec<KernelRelease>,
    pub(crate) kernels_loading: bool,
    pub(crate) downloading_kernel: Option<String>,
    pub(crate) update_stage: UpdateStage,
    pub(crate) update_info: Option<AppUpdate>,
    pub(crate) update_progress: i64,
    pub(crate) update_error: Option<String>,
    pub(crate) notified_update_version: Option<String>,
    pub(crate) vpn_service: Option<Value>,
    pub(crate) vpn_service_loading: bool,
    /// 刷新进行中又收到刷新请求：结果回来后补查一次，避免卸载/安装后状态滞后。
    pub(crate) vpn_service_refresh_pending: bool,
    pub(crate) android_kernels: Vec<hppet_core::kernel::AndroidKernelRelease>,
    pub(crate) android_kernels_loading: bool,
    pub(crate) android_downloading: Option<String>,
    init_pending: bool,
    pub(crate) quit_requested: bool,
    pub(crate) overview_ui: OverviewUi,
    pub(crate) profiles_ui: ProfilesUi,
    pub(crate) nodes_ui: NodesUi,
    pub(crate) settings_ui: SettingsUi,
    toast: Option<ToastMessage>,
    last_status_poll: Instant,
    /// 刚连上的一段窗口内加快轮询，节点一出现就不用等满刷新间隔。
    pub(crate) fast_poll_until: Option<Instant>,
    /// 开关的防抖冷却：快速连点不会立刻启停组网。
    switch_guard_until: Instant,
    pub(crate) running_false_streak: u32,
    hide_pending: bool,
    /// Wayland 下「返回托盘」是关闭窗口而不是隐藏，用它避免退出进程。
    tray_minimized: bool,
    pub(crate) window_hidden: bool,
    window_opened: bool,
    /// 首次绘制时把窗口缩到显示器工作区约 65%，避免默认窗口占满高 DPI 屏幕。
    window_sized: bool,
    /// 上次非最大化时的窗口尺寸，退出时写回设置
    last_window_size: Option<(f32, f32)>,
    auto_connect_pending: bool,
    #[cfg(not(target_os = "android"))]
    pub(crate) instance: Option<SingleInstance>,
    #[cfg(not(target_os = "android"))]
    tray: TrayController,
}

impl HppetApp {
    pub fn new(config: AppConfig) -> Result<Self, String> {
        let data_dir = config.data_dir;
        let icon = config.icon;
        let autostart_flag = config.autostart_flag;

        #[cfg(not(target_os = "android"))]
        let instance = match config.instance {
            InstanceOutcome::Held(instance) => Some(instance),
            InstanceOutcome::Forwarded => None,
            InstanceOutcome::Unavailable(error) => {
                eprintln!("[hppet] 单实例不可用，继续运行：{error}");
                None
            }
        };

        let prefs = UiPrefs::load(&data_dir);
        let (tx, rx) = mpsc::channel();
        let sink = Arc::new(UiEventSink::new(tx.clone()));
        let core = Arc::new(AppCore::new(
            data_dir.clone(),
            CoreDeps {
                sink: sink.clone(),
                #[cfg(target_os = "android")]
                vpn: std::sync::Arc::new(crate::platform::android::AndroidVpn::new()),
            },
        )?);
        let runtime = tokio::runtime::Builder::new_multi_thread()
            .worker_threads(2)
            .thread_name("hppet-worker")
            .enable_all()
            .build()
            .map_err(|error| format!("初始化异步运行时失败：{error}"))?;
        let app_version = env!("CARGO_PKG_VERSION").to_string();
        let mut app = Self {
            core,
            runtime,
            tx,
            rx,
            sink,
            data_dir,
            prefs,
            icon,
            autostart_flag,
            tab: Tab::Overview,
            ready: false,
            boot_error: None,
            profiles: Vec::new(),
            settings: Settings::default(),
            status: EngineStatus::default(),
            autostart: false,
            elevated: true,
            app_version,
            logs: Vec::new(),
            selected_id: None,
            busy: false,
            nodes: Vec::new(),
            nodes_loading: false,
            nodes_at: None,
            peers: Vec::new(),
            peers_at: None,
            peers_error: None,
            peers_fetching: false,
            last_peers_poll: None,
            external: None,
            probing_external: false,
            pending_upgrade_cleanup: false,
            kernels: Vec::new(),
            kernels_loading: false,
            downloading_kernel: None,
            update_stage: UpdateStage::Idle,
            update_info: None,
            update_progress: -1,
            update_error: None,
            notified_update_version: None,
            vpn_service: None,
            vpn_service_loading: false,
            vpn_service_refresh_pending: false,
            android_kernels: Vec::new(),
            android_kernels_loading: false,
            android_downloading: None,
            init_pending: true,
            quit_requested: false,
            overview_ui: OverviewUi::default(),
            profiles_ui: ProfilesUi::default(),
            nodes_ui: NodesUi::default(),
            settings_ui: SettingsUi::default(),
            toast: None,
            last_status_poll: Instant::now(),
            fast_poll_until: None,
            switch_guard_until: Instant::now(),
            running_false_streak: 0,
            hide_pending: false,
            tray_minimized: false,
            window_hidden: false,
            window_opened: false,
            window_sized: false,
            last_window_size: None,
            auto_connect_pending: false,
            #[cfg(not(target_os = "android"))]
            instance,
            #[cfg(not(target_os = "android"))]
            tray: TrayController::new(),
        };
        app.reload_bootstrap();
        Ok(app)
    }

    pub fn shared_options(&self) -> Options {
        self.build_options(true)
    }

    fn window_options(&self, visible: bool) -> Options {
        self.build_options(visible)
    }

    fn build_options(&self, visible: bool) -> Options {
        let (light, dark) = theme::themes_for_accent(self.prefs.accent_u32());
        // 2K/4K 屏上 1252 × 875 偏大，默认收紧到 1120 × 780；
        // 用户拖动过窗口后按上次的尺寸恢复。
        let window_w = self.settings.window_width.unwrap_or(1120.0).round() as u32;
        let window_h = self.settings.window_height.unwrap_or(780.0).round() as u32;
        Options::new("hppet")
            .size(window_w.max(760), window_h.max(480))
            .min_size(760, 480)
            .centered()
            .decorations(false)
            .visible(visible)
            .appearance(self.prefs.theme.appearance())
            .themes(light, dark)
            .app_id(crate::APP_ID)
            .icon(self.icon.clone())
            .locale(Locale::zh_cn())
            .font(FontSpec::Name("Segoe UI Variable Text".into()))
            .font(FontSpec::Name("Segoe UI".into()))
            .font(FontSpec::Name("Microsoft YaHei UI".into()))
            .font(FontSpec::Name("PingFang SC".into()))
            .mono_font(FontSpec::Name("Cascadia Mono".into()))
            .mono_font(FontSpec::Name("Consolas".into()))
    }

    pub(crate) fn reload_bootstrap(&mut self) {
        match self.core.bootstrap(&self.app_version) {
            Ok(Bootstrap {
                profiles,
                settings,
                mut status,
                autostart,
                elevated,
                app_version,
            }) => {
                let logs = std::mem::take(&mut status.logs);
                self.ready = true;
                self.boot_error = None;
                self.profiles = profiles;
                self.settings = settings;
                self.status = status;
                self.status.logs.clear();
                self.autostart = autostart;
                self.elevated = elevated;
                self.app_version = app_version;
                self.logs = logs;
                trim_logs(&mut self.logs);
                self.selected_id = self
                    .settings
                    .last_profile_id
                    .clone()
                    .or_else(|| self.profiles.first().map(|profile| profile.id.clone()));
                self.running_false_streak = if self.status.running { 0 } else { 1 };
                self.auto_connect_pending = self.settings.auto_connect
                    && self.selected_id.is_some()
                    && !self.status.running
                    && self.core_ready();
                #[cfg(not(target_os = "android"))]
                self.tray.sync_menu(self.status.running);
            }
            Err(error) => {
                self.ready = true;
                self.status.logs.clear();
                self.boot_error = Some(error.clone());
                self.notify(error, ToastTone::Err);
            }
        }
    }

    pub(crate) fn core_ready(&self) -> bool {
        #[cfg(target_os = "android")]
        {
            !self.settings.android_kernel_version.is_empty()
        }
        #[cfg(not(target_os = "android"))]
        {
            !self.settings.core_path.is_empty()
        }
    }

    pub(crate) fn core_prepared(&self) -> bool {
        cfg!(target_os = "linux")
            && self
                .settings
                .core_path
                .replace('\\', "/")
                .contains("/usr/local/lib/hppet/engines/")
    }

    pub(crate) fn notify(&mut self, text: impl Into<String>, tone: ToastTone) {
        self.toast = Some(ToastMessage {
            text: text.into(),
            tone,
        });
    }

    pub(crate) fn push_log(&mut self, line: String) {
        if self.logs.last().map(|last| last == &line).unwrap_or(false) {
            return;
        }
        self.logs.push(line);
        trim_logs(&mut self.logs);
    }

    pub(crate) fn save_prefs(&mut self) {
        if let Err(error) = self.prefs.save(&self.data_dir) {
            self.notify(error, ToastTone::Err);
        }
    }

    fn apply_status(&mut self, mut status: EngineStatus) {
        status.logs.clear();
        #[cfg(target_os = "android")]
        let recovering = status.vpn_recovery.is_some();
        #[cfg(not(target_os = "android"))]
        let recovering = false;
        self.running_false_streak = if status.running {
            0
        } else {
            self.running_false_streak.saturating_add(1)
        };
        // 连续两次观察到未运行（或处于 VPN 恢复态）才认定停止，避免状态轮询偶发抖动清空节点列表；
        // 外部内核在跑时列表仍由轮询维护，不能清空。
        if !status.running
            && !self.external_found()
            && (recovering || self.running_false_streak >= 2)
        {
            self.peers.clear();
            self.peers_at = None;
            self.peers_error = None;
        }
        if let Some(profile_id) = &status.profile_id {
            if self.settings.last_profile_id.as_deref() != Some(profile_id.as_str()) {
                self.settings.last_profile_id = Some(profile_id.clone());
            }
        }
        self.status = status;
        #[cfg(not(target_os = "android"))]
        self.tray.sync_menu(self.status.running);
    }

    fn poll_status_if_due(&mut self) {
        #[cfg(target_os = "android")]
        if !crate::platform::android::is_foreground() {
            return;
        }
        if self.window_hidden
            || !self.ready
            || self.last_status_poll.elapsed() < Duration::from_secs(2)
        {
            return;
        }
        self.last_status_poll = Instant::now();
        if let Ok(status) = self.core.engine_status() {
            self.apply_status(status);
        }
        // 外部内核可能随时退出或被手动结束，复查一次，免得状态一直停在「检测到外部内核」
        if !self.status.running && self.external.as_ref().is_some_and(|item| item.found) {
            self.load_external();
        }
    }

    pub(crate) fn refresh_status_now(&mut self) {
        if let Ok(status) = self.core.engine_status() {
            self.apply_status(status);
        }
    }

    pub(crate) fn toggle_connection(&mut self) {
        if self.busy || Instant::now() < self.switch_guard_until {
            return;
        }
        self.switch_guard_until = Instant::now() + Duration::from_millis(700);
        if self.status.running || self.vpn_recovery().is_some() {
            let cancelling_recovery = self.vpn_recovery().is_some();
            // 停止内核在 Android 上要跨 Binder 等服务组件，同步做会把界面卡住；
            // 立刻进入 busy 也让开关的第二次点击被忽略。
            self.busy = true;
            self.sink.wake();
            let core = self.core.clone();
            let tx = self.tx.clone();
            let sink = self.sink.clone();
            self.runtime.spawn(async move {
                let result = tokio::task::spawn_blocking(move || core.engine_stop())
                    .await
                    .unwrap_or_else(|error| Err(format!("停止内核失败：{error}")));
                let _ = tx.send(UiMessage::EngineStopped {
                    result,
                    cancelling_recovery,
                });
                sink.wake();
            });
            return;
        }
        let Some(profile_id) = self.selected_id.clone() else {
            self.notify("请先创建并选择一个配置", ToastTone::Err);
            return;
        };
        if !self.profiles.iter().any(|profile| profile.id == profile_id) {
            self.notify("请先创建并选择一个配置", ToastTone::Err);
            return;
        }
        self.spawn_engine_start(profile_id);
    }

    pub(crate) fn spawn_engine_start(&mut self, profile_id: String) {
        if self.busy {
            return;
        }
        self.busy = true;
        self.sink.wake();
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.engine_start(&profile_id).await;
            let _ = tx.send(UiMessage::EngineStarted { profile_id, result });
            sink.wake();
        });
    }

    fn handle_messages(&mut self) {
        while let Ok(message) = self.rx.try_recv() {
            match message {
                UiMessage::Core(CoreEvent::EngineLog(line)) => self.push_log(line),
                UiMessage::Core(CoreEvent::UpdateProgress(progress)) => {
                    self.update_progress = if progress.total > 0 {
                        ((progress.downloaded.saturating_mul(100) / progress.total).min(100))
                            as i64
                    } else {
                        -1
                    };
                }
                UiMessage::EngineStopped {
                    result,
                    cancelling_recovery,
                } => {
                    self.busy = false;
                    match result {
                        Ok(status) => {
                            self.running_false_streak = 0;
                            self.fast_poll_until = None;
                            // 主动断开后旧的外部内核探测结果不再适用，别让卡片短暂显示「外部内核」
                            self.external = None;
                            self.peers.clear();
                            self.peers_at = None;
                            self.peers_error = None;
                            self.apply_status(status);
                            #[cfg(target_os = "android")]
                            self.refresh_vpn_service();
                            self.notify(
                                if cancelling_recovery {
                                    "已取消恢复"
                                } else {
                                    "已断开连接"
                                },
                                ToastTone::Info,
                            );
                        }
                        Err(error) => self.notify(error, ToastTone::Err),
                    }
                }
                UiMessage::EngineStarted { profile_id, result } => {
                    self.busy = false;
                    match result {
                        Ok(status) => {
                            self.selected_id = Some(profile_id.clone());
                            self.settings.last_profile_id = Some(profile_id);
                            if !status.core_path.is_empty() {
                                self.settings.core_path = status.core_path.clone();
                            }
                            self.apply_status(status);
                            self.fast_poll_until =
                                Some(Instant::now() + Duration::from_secs(8));
                            #[cfg(target_os = "android")]
                            self.refresh_vpn_service();
                            self.refresh_peers_now();
                            self.notify("内核已启动", ToastTone::Ok);
                        }
                        Err(error) => {
                            self.fast_poll_until = None;
                            self.notify(error, ToastTone::Err);
                            self.refresh_status_now();
                        }
                    }
                }
                other => self.handle_action_message(other),
            }
        }
    }

    /// 本程序是否已经 spawn 了内核子进程（桌面端）。
    #[cfg(not(target_os = "android"))]
    fn engine_has_child(&self) -> bool {
        self.core
            .engine
            .lock()
            .map(|engine| engine.child.is_some())
            .unwrap_or(false)
    }

    #[cfg(target_os = "android")]
    fn engine_has_child(&self) -> bool {
        false
    }

    pub(crate) fn vpn_recovery(&self) -> Option<&str> {
        #[cfg(target_os = "android")]
        {
            self.status.vpn_recovery.as_deref()
        }
        #[cfg(not(target_os = "android"))]
        {
            None
        }
    }

    pub(crate) fn tray_ready(&self) -> bool {
        #[cfg(not(target_os = "android"))]
        {
            self.tray.is_ready()
        }
        #[cfg(target_os = "android")]
        {
            false
        }
    }

    /// 释放单实例句柄后请求提权重启；返回 true 表示调用方应退出当前进程。
    pub(crate) fn relaunch_as_admin(&mut self) -> bool {
        #[cfg(not(target_os = "android"))]
        {
            // 必须先 drop 单实例句柄，新启动的提权进程才能成为主实例。
            self.instance = None;
            match hppet_core::elevate::relaunch_as_admin() {
                Ok(()) => true,
                Err(error) => {
                    if let InstanceOutcome::Held(instance) = desktop::acquire_instance() {
                        self.instance = Some(instance);
                    }
                    self.notify(error, ToastTone::Err);
                    false
                }
            }
        }
        #[cfg(target_os = "android")]
        {
            self.notify("当前平台不支持提权重启", ToastTone::Err);
            false
        }
    }

    /// 显示并聚焦主窗口；窗口不存在时按当前主题重新打开。
    fn show_main(&mut self, app: &mut AppControl<'_>) {
        self.tray_minimized = false;
        self.window_hidden = false;
        if app.windows().contains(&Window::MAIN) {
            app.show_window(Window::MAIN);
            app.focus_window(Window::MAIN);
        } else {
            self.window_opened = true;
            app.open_window(Window::MAIN, self.window_options(true));
        }
    }
}

impl HppetApp {
    /// 退出前主动停掉内核，不依赖 Drop 的时机。
    fn stop_engine(&mut self, reason: &str) {
        if let Ok(mut engine) = self.core.engine.lock() {
            engine.stop(reason);
        }
    }
}

impl Drop for HppetApp {
    fn drop(&mut self) {
        if let Ok(mut engine) = self.core.engine.lock() {
            engine.stop("应用退出");
        }
    }
}

impl App for HppetApp {
    fn ui(&mut self, ui: &mut Ui<'_>) {
        if std::mem::take(&mut self.hide_pending) {
            ui.hide_window();
            self.window_hidden = true;
        }
        #[cfg(target_os = "android")]
        crate::platform::android::set_need_info(matches!(
            self.tab,
            Tab::Overview | Tab::Nodes
        ));
        if let Some(monitor) = ui.window_monitor() {
            let area = monitor.work_area;
            let (w, h) = ui.window_size();
            // 最大化或接近铺满时不记录，避免下次启动直接占满屏幕
            if w < area.w * 0.95 || h < area.h * 0.95 {
                self.last_window_size = Some((w, h));
            }
        }
        if !self.window_sized {
            self.window_sized = true;
            if let Some(monitor) = ui.window_monitor() {
                let area = monitor.work_area;
                let (w, h) = ui.window_size();
                let target_w = (area.w * 0.65).clamp(760.0, w);
                // 保持截图里的窗口比例（1252 × 875）
                let target_h = (target_w * 875.0 / 1252.0).clamp(480.0, h);
                if target_w < w || target_h < h {
                    ui.set_window_size(target_w, target_h);
                    let x = area.x + (area.w - target_w) / 2.0;
                    let y = area.y + (area.h - target_h) / 2.0;
                    ui.set_window_position(x, y);
                }
            }
        }
        // 组网页按设置里的刷新间隔轮询，其余页面低频兜底；
        // 降低整帧重绘的频率，缓解软件渲染环境里的可见刷新。
        let fast_poll = self.busy
            || self
                .fast_poll_until
                .is_some_and(|until| Instant::now() < until);
        let repaint_ms = match self.tab {
            Tab::Overview => {
                let base = self.settings.peer_refresh_ms.clamp(500, 10_000);
                if fast_poll { base.min(1_000) } else { base }
            }
            _ => {
                if fast_poll { 1_000 } else { 5_000 }
            }
        };
        #[cfg(target_os = "android")]
        let background = !crate::platform::android::is_foreground();
        #[cfg(not(target_os = "android"))]
        let background = self.window_hidden;
        if !background {
            ui.request_repaint_after(Duration::from_millis(repaint_ms));
        }
        // 包广播只在 JNI 线程置了标志，没有事件唤醒 update()：在每帧的 ui() 里兜底消费。
        #[cfg(target_os = "android")]
        if crate::platform::android::take_service_check() {
            self.refresh_vpn_service();
            self.refresh_status_now();
        }
        self.poll_status_if_due();
        // 节点列表轮询放在每帧的 ui() 中：定时重绘只触发 ui()，不会触发 update()。
        self.poll_peers_if_due();

        if let Some(toast) = self.toast.take() {
            // 默认 4 秒太久了，提示统一停在 1 秒
            let linger = Duration::from_secs(1);
            let _ = match toast.tone {
                ToastTone::Ok => ui.toast(&toast.text).success().duration(linger),
                ToastTone::Err => ui.toast(&toast.text).danger().duration(linger),
                ToastTone::Info => ui.toast(&toast.text).primary().duration(linger),
            };
        }

        let (width, _) = ui.window_size();
        let narrow = width < layout::BREAKPOINT;
        let background = ui.theme().background;
        let tab = self.tab;
        let running = self.status.running;
        let can_minimize_to_tray = self.settings.minimize_to_tray && self.tray_ready();
        let show_warning = self.ready && !self.elevated && !self.core_prepared();
        let mut next_tab: Option<Tab> = None;
        let mut relaunch_clicked = false;

        ui.column().fill().bg(background).children(|ui| {
            ui.row().fill().children(|ui| {
                if !narrow {
                    layout::sidebar(ui, tab, running, &mut next_tab);
                }
                ui.column().fill().children(|ui| {
                    if !narrow {
                        // Wayland 平铺合成器（niri/sway 等）不会最小化窗口，隐藏这个按钮
                        let show_minimize = !(cfg!(target_os = "linux")
                            && std::env::var_os("WAYLAND_DISPLAY").is_some());
                        layout::title_bar(
                            ui,
                            tab,
                            running,
                            can_minimize_to_tray,
                            show_minimize,
                        );
                    }
                    if show_warning
                        && layout::warn_banner(ui, cfg!(not(target_os = "linux")))
                    {
                        relaunch_clicked = true;
                    }
                    ui.column().fill().children(|ui| match tab {
                        Tab::Overview => self.overview_page(ui),
                        Tab::Profiles => self.profiles_page(ui),
                        Tab::Nodes => self.nodes_page(ui),
                        Tab::Settings => self.settings_page(ui),
                    });
                });
            });
            if narrow {
                layout::bottom_bar(ui, tab, &mut next_tab);
            }
        });

        if let Some(next) = next_tab {
            if next != self.tab {
                self.tab = next;
                self.on_tab_changed();
            }
        }
        if relaunch_clicked && self.relaunch_as_admin() {
            ui.quit();
        }
        if std::mem::take(&mut self.quit_requested) {
            ui.quit();
        }
    }

    fn update(&mut self, app: &mut AppControl<'_>) {
        self.sink.set_waker(app.waker());
        let mut reopening = false;

        #[cfg(target_os = "android")]
        if crate::platform::android::take_service_check() {
            self.refresh_vpn_service();
            self.refresh_status_now();
        }

        #[cfg(not(target_os = "android"))]
        if let Some(instance) = &self.instance {
            instance.wake_with(app.waker());
            // 第二次启动带来的 activation token：Wayland 下靠它经 xdg_activation_v1
            // 把窗口真正提到前台，而不是只在任务栏里闪一下。
            let tokens: Vec<Option<String>> = instance
                .activations()
                .map(|activation| activation.activation_token().map(str::to_owned))
                .collect();
            if !tokens.is_empty() {
                self.show_main(app);
                reopening = true;
                for token in tokens {
                    app.focus_window_with_token(Window::MAIN, token.as_deref());
                }
            }
        }

        #[cfg(not(target_os = "android"))]
        {
            let running = self.status.running;
            self.tray.ensure(&self.icon, running);
            self.tray.wake_with(app.waker());
            for action in self.tray.poll() {
                match action {
                    TrayAction::Show => {
                        self.show_main(app);
                        reopening = true;
                    }
                    TrayAction::Toggle => {
                        self.toggle_connection();
                        self.show_main(app);
                        reopening = true;
                    }
                    TrayAction::Quit => {
                        self.stop_engine("从托盘退出");
                        app.quit();
                    }
                }
            }
        }

        let was_opened = self.window_opened;
        if !was_opened {
            self.window_opened = true;
            reopening = true;
            // Linux 的 niri 等合成器没有状态栏托盘：没有托盘时也要静默，
            // 否则开机自启会直接弹窗；窗口用再次启动程序（单实例唤醒）恢复。
            let silent = self.autostart_flag && self.settings.silent_start;
            app.open_window(Window::MAIN, self.window_options(!silent));
        }

        self.handle_messages();
        if std::mem::take(&mut self.quit_requested) {
            app.quit();
            return;
        }

        if self.init_pending && self.ready && self.boot_error.is_none() {
            self.init_pending = false;
            self.run_startup_tasks();
        }

        if std::mem::take(&mut self.auto_connect_pending) && self.ready && !self.status.running {
            if let Some(profile_id) = self.selected_id.clone() {
                if self.core_ready()
                    && !self.busy
                    && (self.elevated || self.core_prepared())
                    && self.profiles.iter().any(|profile| profile.id == profile_id)
                {
                    self.spawn_engine_start(profile_id);
                }
            }
        }

        #[cfg(not(target_os = "android"))]
        self.tray.sync_menu(self.status.running);

        // 窗口被真正关闭（未拦截为隐藏到托盘）时退出应用；重开请求在 update 返回后生效。
        if was_opened && !reopening && app.windows().is_empty() && !self.tray_minimized {
            app.quit();
        }
    }

    fn close_requested(&mut self, window: Window) -> bool {
        #[cfg(not(target_os = "android"))]
        {
            if window == Window::MAIN
                && self.settings.minimize_to_tray
                && self.tray.is_ready()
            {
                // Wayland 不支持隐藏已显示的窗口（hide_window 无效，窗口会留在屏幕上），
                // 改为真正关闭窗口，进程留在托盘，点托盘图标再打开。
                let wayland = cfg!(target_os = "linux")
                    && std::env::var_os("WAYLAND_DISPLAY").is_some();
                if !wayland {
                    // 返回 false 保留窗口，下一次 ui() 调用 hide_window() 隐藏到托盘。
                    self.hide_pending = true;
                    return false;
                }
                self.tray_minimized = true;
                return true;
            }
        }
        // Wayland 下窗口关闭后 ui() 不再运行，等不到 windows().is_empty() 的检查，
        // 这里直接请求退出，否则进程会一直挂在后台，表现为「关不掉」。
        if window == Window::MAIN || self.window_opened {
            if let Some((w, h)) = self.last_window_size {
                if let Ok(mut store) = self.core.store.lock() {
                    store.settings.window_width = Some(w);
                    store.settings.window_height = Some(h);
                    store.save_settings();
                }
            }
            self.quit_requested = true;
        }
        self.stop_engine("关闭窗口");
        let _ = window;
        true
    }
}

fn trim_logs(logs: &mut Vec<String>) {
    const MAX_LOGS: usize = 600;
    if logs.len() > MAX_LOGS {
        let overflow = logs.len() - MAX_LOGS;
        logs.drain(0..overflow);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use cpui::{Context, Offscreen};
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(name: &str) -> PathBuf {
        let unique = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|duration| duration.as_nanos())
            .unwrap_or(0);
        std::env::temp_dir().join(format!(
            "hppet-ui-app-test-{name}-{}-{unique}",
            std::process::id()
        ))
    }

    fn test_icon() -> Bitmap {
        Bitmap::from_rgba(1, 1, vec![0x06, 0xb6, 0xd4, 0xff]).expect("1x1 RGBA 有效")
    }

    #[test]
    fn trims_logs_to_limit() {
        let mut logs: Vec<String> = (0..650).map(|index| format!("line {index}")).collect();
        trim_logs(&mut logs);
        assert_eq!(logs.len(), 600);
        assert_eq!(logs.first().map(String::as_str), Some("line 50"));
        assert_eq!(logs.last().map(String::as_str), Some("line 649"));
    }

    #[test]
    fn renders_shell_tabs_offscreen() {
        let dir = temp_dir("render");
        let mut app = HppetApp::new(AppConfig {
            data_dir: dir.clone(),
            icon: test_icon(),
            autostart_flag: false,
            instance: InstanceOutcome::Unavailable("test".into()),
        })
        .expect("创建应用失败");
        let mut ctx = Context::new(theme::theme(true, None));
        let mut target = Offscreen::new(1120.0, 720.0, 1.0).expect("创建离屏目标失败");
        for tab in Tab::ALL {
            app.tab = tab;
            let _ = ctx.frame(&mut target, &mut app);
        }
        app.prefs.theme = crate::prefs::ThemePref::Light;
        app.prefs.set_accent(Some(0x3b82f6));
        app.tab = Tab::Settings;
        let _ = ctx.frame(&mut target, &mut app);
        std::fs::remove_dir_all(&dir).ok();
    }

    #[test]
    fn renders_populated_pages_offscreen() {
        use crate::pages::overview::SwitchConfirm;
        use crate::pages::profiles::{
            DeleteConfirm, PeerEntry, ProfileDraft, ProxyExportUi, RestartPrompt,
        };
        use hppet_core::monitor::MonitorItem;

        let dir = temp_dir("render-data");
        let mut app = HppetApp::new(AppConfig {
            data_dir: dir.clone(),
            icon: test_icon(),
            autostart_flag: false,
            instance: InstanceOutcome::Unavailable("test".into()),
        })
        .expect("创建应用失败");

        let mut p1 = Profile::default();
        p1.id = "p1".into();
        p1.name = "家里网络".into();
        p1.network_name = "mynet".into();
        p1.hostname = "hppet-pc".into();
        p1.use_dhcp = false;
        p1.ipv4 = "10.126.126.1".into();
        p1.peers = vec![
            "tcp://1.2.3.4:11010".into(),
            "udp://example.com:11010".into(),
        ];
        p1.exit_nodes = vec!["tcp://5.6.7.8:11010".into()];
        let mut p2 = Profile::default();
        p2.id = "p2".into();
        p2.name = "公司网络".into();
        p2.network_name = "office".into();
        p2.use_dhcp = true;

        app.profiles = vec![p1.clone(), p2.clone()];
        app.selected_id = Some("p1".into());
        app.settings.core_path =
            "C:/Users/test/engines/easytier-core-v2.2.0/easytier-core.exe".into();
        app.settings.engines_dir = "C:/Users/test/AppData/engines".into();
        app.settings.peer_order = vec!["hppet-pc".into(), "node-b".into()];
        app.status.running = true;
        app.status.pid = Some(4321);
        app.status.started_at = Some(crate::format::now_ms().saturating_sub(125_000));
        app.status.profile_id = Some("p1".into());
        app.status.core_path = app.settings.core_path.clone();
        app.peers = vec![
            PeerInfo {
                id: "1".into(),
                ipv4: "10.126.126.1".into(),
                cidr: "10.126.126.0/24".into(),
                hostname: "hppet-pc".into(),
                cost: "local".into(),
                lat_ms: "1".into(),
                loss_rate: "0".into(),
                rx_bytes: "2048".into(),
                tx_bytes: "4096".into(),
                tunnel_proto: "udp".into(),
                nat_type: "FullCone".into(),
                version: "2.2.0-abc".into(),
            },
            PeerInfo {
                id: "2".into(),
                ipv4: String::new(),
                cidr: String::new(),
                hostname: "node-b".into(),
                cost: "relay(1)".into(),
                lat_ms: "48".into(),
                loss_rate: "0.5".into(),
                rx_bytes: "1024".into(),
                tx_bytes: "2048".into(),
                tunnel_proto: "tcp".into(),
                nat_type: "Symmetric".into(),
                version: "2.2.0".into(),
            },
        ];
        app.peers_at = Some(crate::format::now_ms());
        app.logs = vec![
            "[hppet] 内核已启动".into(),
            "ERROR rpc timeout".into(),
            "info ok".into(),
        ];
        app.nodes = vec![MonitorGroup {
            name: "社区节点".into(),
            monitors: vec![
                MonitorItem {
                    id: 1,
                    name: "公共节点 tcp://node.example.com:11010".into(),
                    address: Some("tcp://node.example.com:11010".into()),
                    kind: "tcp".into(),
                    online: true,
                    ping: Some(42),
                    uptime: Some(0.998),
                    masked: false,
                },
                MonitorItem {
                    id: 2,
                    name: "打码节点 tcp://***:11010".into(),
                    address: None,
                    kind: "tcp".into(),
                    online: false,
                    ping: None,
                    uptime: None,
                    masked: true,
                },
            ],
        }];
        app.nodes_at = Some(crate::format::now_ms());
        app.kernels = vec![
            KernelRelease {
                tag: "v2.2.0".into(),
                name: "EasyTier 2.2.0".into(),
                prerelease: false,
                channel: "stable".into(),
                published_at: "2026-12-01T00:00:00Z".into(),
                download_url: Some("https://example.com/a.zip".into()),
                asset_size: 12_345_678,
                installed: true,
                local_dir: Some("C:/Users/test/engines/easytier-core-v2.2.0".into()),
            },
            KernelRelease {
                tag: "v2.3.0-beta.1".into(),
                name: "EasyTier 2.3.0-beta.1".into(),
                prerelease: true,
                channel: "preview".into(),
                published_at: "2026-12-10T00:00:00Z".into(),
                download_url: Some("https://example.com/b.zip".into()),
                asset_size: 9_000_000,
                installed: false,
                local_dir: None,
            },
        ];

        let mut ctx = Context::new(theme::theme(true, None));
        let mut target = Offscreen::new(1120.0, 720.0, 1.0).expect("创建离屏目标失败");

        // 常规页面（带数据）
        app.tab = Tab::Overview;
        let _ = ctx.frame(&mut target, &mut app);
        app.tab = Tab::Profiles;
        let _ = ctx.frame(&mut target, &mut app);
        app.tab = Tab::Nodes;
        let _ = ctx.frame(&mut target, &mut app);
        app.tab = Tab::Settings;
        app.settings_ui.kernel_open = true;
        let _ = ctx.frame(&mut target, &mut app);

        // 应用更新各阶段
        app.update_info = Some(AppUpdate {
            version: "0.2.0".into(),
            url: "https://example.com/setup.exe".into(),
            sha256: String::new(),
            size: 15_000_000,
            notes: "- 修复若干问题\n- 优化性能".into(),
            published_at: "2026-12-15T00:00:00Z".into(),
            asset_name: "hppet-0.2.0-setup.exe".into(),
            signature: "sig".into(),
        });
        app.update_progress = 42;
        for stage in [
            UpdateStage::Idle,
            UpdateStage::Checking,
            UpdateStage::Available,
            UpdateStage::UpToDate,
            UpdateStage::Downloading,
            UpdateStage::Downloaded,
            UpdateStage::Installed,
            UpdateStage::Installing,
            UpdateStage::Permission,
            UpdateStage::Error,
        ] {
            app.update_stage = stage;
            app.update_error = (stage == UpdateStage::Error).then(|| "网络不可用".into());
            let _ = ctx.frame(&mut target, &mut app);
        }
        app.settings_ui.delete_kernel_confirm = Some("v2.3.0-beta.1".into());
        let _ = ctx.frame(&mut target, &mut app);
        app.settings_ui.delete_kernel_confirm = None;

        // 配置编辑 Sheet（含公共节点面板）、导出脚本弹窗、删除与重启确认
        app.tab = Tab::Profiles;
        app.profiles_ui.draft = Some(ProfileDraft {
            profile: p1.clone(),
            peers: vec![PeerEntry {
                key: 0,
                value: "tcp://1.2.3.4:11010".into(),
            }],
            next_peer_key: 1,
            exit_nodes_text: String::new(),
            manual_routes_text: String::new(),
            proxy_networks_text: String::new(),
            port_forwards_text: String::new(),
            listeners_text: String::new(),
        });
        app.profiles_ui.show_public = true;
        let _ = ctx.frame(&mut target, &mut app);
        app.profiles_ui.show_public = false;
        app.profiles_ui.draft = None;
        app.profiles_ui.proxy_export = Some(ProxyExportUi {
            profile: p1.clone(),
            network: "10.126.126.0/24".into(),
            subnets: "192.168.1.0/24".into(),
            magic_dns: true,
            preview: true,
            message: String::new(),
            message_error: false,
        });
        let _ = ctx.frame(&mut target, &mut app);
        app.profiles_ui.proxy_export = None;
        app.profiles_ui.delete_confirm = Some(DeleteConfirm {
            id: "p1".into(),
            name: "家里网络".into(),
        });
        let _ = ctx.frame(&mut target, &mut app);
        app.profiles_ui.delete_confirm = None;
        app.profiles_ui.restart_prompt = Some(RestartPrompt {
            id: "p1".into(),
            name: "家里网络".into(),
        });
        let _ = ctx.frame(&mut target, &mut app);
        app.profiles_ui.restart_prompt = None;

        // 切换配置确认与外部内核
        app.tab = Tab::Overview;
        app.overview_ui.switch_confirm = Some(SwitchConfirm {
            profile_id: "p2".into(),
            label: "公司网络".into(),
        });
        let _ = ctx.frame(&mut target, &mut app);
        app.overview_ui.switch_confirm = None;
        app.status.running = false;
        app.external = Some(ExternalCore {
            found: true,
            verified: true,
            pid: 9001,
            rpc: "127.0.0.1:15888".into(),
            core_path: "C:/easytier-core.exe".into(),
            version: "2.2.0".into(),
            network_name: "external-net".into(),
            hostname: "ext-host".into(),
        });
        let _ = ctx.frame(&mut target, &mut app);

        // 窄窗口（底部导航）
        let mut narrow = Offscreen::new(600.0, 720.0, 1.0).expect("创建窄屏离屏目标失败");
        for tab in Tab::ALL {
            app.tab = tab;
            let _ = ctx.frame(&mut narrow, &mut app);
        }
        app.external = None;

        // 空数据状态
        app.profiles.clear();
        app.selected_id = None;
        app.peers.clear();
        app.logs.clear();
        app.nodes.clear();
        app.kernels.clear();
        for tab in Tab::ALL {
            app.tab = tab;
            let _ = ctx.frame(&mut target, &mut app);
        }
        std::fs::remove_dir_all(&dir).ok();
    }

    fn click_at(
        ctx: &mut Context,
        target: &mut Offscreen,
        app: &mut HppetApp,
        x: f32,
        y: f32,
    ) {
        ctx.input.pointer = Some((x, y));
        ctx.input.pressed = true;
        ctx.input.down = true;
        let _ = ctx.frame(target, app);
        ctx.input.pressed = false;
        ctx.input.released = true;
        let _ = ctx.frame(target, app);
        ctx.input.released = false;
        ctx.input.down = false;
        let _ = ctx.frame(target, app);
    }

    #[test]
    fn profile_editor_modal_dismisses_only_outside() {
        use crate::pages::profiles::{PeerEntry, ProfileDraft};
        use cpui::Key;

        let dir = temp_dir("profile-modal");
        let mut app = HppetApp::new(AppConfig {
            data_dir: dir.clone(),
            icon: test_icon(),
            autostart_flag: false,
            instance: InstanceOutcome::Unavailable("test".into()),
        })
        .expect("创建应用失败");
        let mut ctx = Context::new(theme::theme(true, None));
        let mut target = Offscreen::new(1120.0, 720.0, 1.0).expect("创建离屏目标失败");
        app.tab = Tab::Profiles;

        let make_draft = || ProfileDraft {
            profile: Profile::default(),
            peers: vec![PeerEntry {
                key: 0,
                value: "tcp://1.2.3.4:11010".into(),
            }],
            next_peer_key: 1,
            exit_nodes_text: String::new(),
            manual_routes_text: String::new(),
            proxy_networks_text: String::new(),
            port_forwards_text: String::new(),
            listeners_text: String::new(),
        };

        app.profiles_ui.draft = Some(make_draft());
        let _ = ctx.frame(&mut target, &mut app);
        let _ = ctx.frame(&mut target, &mut app);
        // 面板内边距（居中面板约 x=112..1008、y=72..648）不是遮罩，点击不应关闭
        click_at(&mut ctx, &mut target, &mut app, 200.0, 120.0);
        assert!(
            app.profiles_ui.draft.is_some(),
            "点击居中面板内部不应关闭配置弹窗"
        );

        // 点击遮罩空白处关闭
        click_at(&mut ctx, &mut target, &mut app, 4.0, 4.0);
        assert!(
            app.profiles_ui.draft.is_none(),
            "点击遮罩应关闭配置弹窗"
        );

        // Escape 关闭
        app.profiles_ui.draft = Some(make_draft());
        let _ = ctx.frame(&mut target, &mut app);
        ctx.input.keys.push(Key::Escape);
        let _ = ctx.frame(&mut target, &mut app);
        assert!(
            app.profiles_ui.draft.is_none(),
            "按 Escape 应关闭配置弹窗"
        );

        std::fs::remove_dir_all(&dir).ok();
    }
}
