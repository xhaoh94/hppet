//! 后台动作、异步回传消息处理、轮询与状态更新（从 `useApp.ts` 的 action 层迁移）。

use std::time::Instant;

use hppet_core::{
    app::KernelDirResult,
    kernel::KernelRelease,
    models::{PeerInfo, Profile},
    monitor::MonitorGroup,
    probe::ExternalCore,
    update::AppUpdate,
};
use serde_json::Value;

use crate::app::{HppetApp, Tab, ToastTone, UiMessage, UpdateStage};
use crate::format::now_ms;

impl HppetApp {
    pub(crate) fn external_found(&self) -> bool {
        self.external.as_ref().map(|external| external.found).unwrap_or(false)
    }

    pub(crate) fn external_active(&self) -> bool {
        !self.status.running && self.vpn_recovery().is_none() && self.external_found()
    }

    /// 刷新 Android VPN 服务组件状态（其他平台直接标记为不可用）。
    pub(crate) fn refresh_vpn_service(&mut self) {
        #[cfg(target_os = "android")]
        {
            if self.vpn_service_loading {
                // 查询进行中又收到刷新请求（例如刚卸载完服务组件）：等这次结果回来再查。
                self.vpn_service_refresh_pending = true;
                return;
            }
            self.vpn_service_loading = true;
            let core = self.core.clone();
            let tx = self.tx.clone();
            let sink = self.sink.clone();
            self.runtime.spawn_blocking(move || {
                let result = core.vpn().service_status();
                let _ = tx.send(UiMessage::VpnServiceLoaded(result));
                sink.wake();
            });
        }
        #[cfg(not(target_os = "android"))]
        {
            self.vpn_service = Some(serde_json::json!({ "installed": false }));
        }
    }

    #[cfg(target_os = "android")]
    fn run_vpn_service_action(&mut self, action: &'static str) {
        if self.vpn_service_loading {
            return;
        }
        self.vpn_service_loading = true;
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn_blocking(move || {
            let vpn = core.vpn();
            let result = match action {
                "install" => vpn.install_service().map(|_| ()),
                "uninstall" => vpn.uninstall_service().map(|_| ()),
                "restart" => vpn.restart_service(),
                _ => Err("未知的 VPN 服务操作".to_string()),
            };
            let _ = tx.send(UiMessage::VpnServiceAction(result));
            sink.wake();
        });
    }

    pub(crate) fn install_vpn_service(&mut self) {
        #[cfg(target_os = "android")]
        self.run_vpn_service_action("install");
    }

    pub(crate) fn uninstall_vpn_service(&mut self) {
        #[cfg(target_os = "android")]
        self.run_vpn_service_action("uninstall");
    }

    pub(crate) fn restart_vpn_service(&mut self) {
        #[cfg(target_os = "android")]
        self.run_vpn_service_action("restart");
    }

    fn spawn_fetch_nodes(&mut self) {
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.fetch_monitor_nodes().await;
            let _ = tx.send(UiMessage::NodesLoaded(result));
            sink.wake();
        });
    }

    pub(crate) fn pull_nodes(&mut self) {
        if self.nodes_loading {
            return;
        }
        self.nodes_loading = true;
        self.spawn_fetch_nodes();
    }

    pub(crate) fn ensure_nodes_loaded(&mut self) {
        let stale = match self.nodes_at {
            Some(at) => now_ms().saturating_sub(at) > 60_000,
            None => true,
        };
        if stale && !self.nodes_loading {
            self.pull_nodes();
        }
    }

    pub(crate) fn on_tab_changed(&mut self) {
        match self.tab {
            Tab::Nodes => self.ensure_nodes_loaded(),
            Tab::Overview => self.last_peers_poll = None,
            _ => {}
        }
    }

    fn spawn_peers_fetch(&mut self) {
        if self.peers_fetching {
            return;
        }
        self.peers_fetching = true;
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.fetch_peers().await;
            let _ = tx.send(UiMessage::PeersLoaded(result));
            sink.wake();
        });
    }

    pub(crate) fn poll_peers_if_due(&mut self) {
        #[cfg(target_os = "android")]
        if !crate::platform::android::is_foreground() {
            self.last_peers_poll = None;
            return;
        }
        // 窗口隐藏到托盘后不再轮询，回到前台时立刻补一次
        if self.window_hidden {
            self.last_peers_poll = None;
            return;
        }
        // 组网页在前台时轮询：本程序的内核或外部内核都读节点列表
        let active = self.tab == Tab::Overview && (self.status.running || self.external_found());
        if !active {
            self.last_peers_poll = None;
            return;
        }
        let now = Instant::now();
        let fast_poll = self.busy || self.fast_poll_until.is_some_and(|until| now < until);
        let refresh_ms = if fast_poll {
            self.settings.peer_refresh_ms.min(1_000)
        } else {
            self.settings.peer_refresh_ms
        };
        let due = match self.last_peers_poll {
            None => true,
            Some(last) => {
                refresh_ms > 0 && now.duration_since(last).as_millis() as u64 >= refresh_ms
            }
        };
        if due && !self.peers_fetching {
            self.last_peers_poll = Some(now);
            self.spawn_peers_fetch();
        }
    }

    /// 手动刷新或轮询触发的节点拉取；未连接且没有外部内核时清空节点列表。
    pub(crate) fn refresh_peers_now(&mut self) {
        if !self.status.running && !self.external_found() {
            self.peers.clear();
            self.peers_at = None;
            self.peers_error = None;
            return;
        }
        self.spawn_peers_fetch();
    }

    pub(crate) fn load_external(&mut self) {
        if self.status.running {
            self.external = None;
            return;
        }
        // 本程序自己启动的内核（可能还在启动或退出中）不算外部内核
        #[cfg(not(target_os = "android"))]
        if let Ok(engine) = self.core.engine.lock() {
            if engine.child.is_some() {
                self.external = None;
                return;
            }
        }
        if self.probing_external {
            return;
        }
        self.probing_external = true;
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn_blocking(move || {
            let result = hppet_core::probe::probe();
            let stored = core.set_external_core(result);
            let _ = tx.send(UiMessage::ExternalProbed(Ok(stored)));
            sink.wake();
        });
    }

    pub(crate) fn kill_external(&mut self) {
        let Some(external) = self.external.clone().filter(|external| external.found) else {
            return;
        };
        match self.core.kill_external_core(external.pid) {
            Ok(()) => {
                self.running_false_streak = 0;
                self.external = None;
                self.peers.clear();
                self.peers_at = None;
                self.peers_error = None;
                self.notify("已结束外部内核", ToastTone::Ok);
            }
            Err(error) => self.notify(error, ToastTone::Err),
        }
    }

    pub(crate) fn load_android_kernels(&mut self) {
        if self.android_kernels_loading {
            return;
        }
        self.android_kernels_loading = true;
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.android_kernel_list().await;
            let _ = tx.send(UiMessage::AndroidKernelsLoaded(result));
            sink.wake();
        });
    }

    pub(crate) fn install_android_kernel(&mut self, version: String, url: String, sha256: String) {
        if self.android_downloading.is_some() {
            return;
        }
        self.android_downloading = Some(version.clone());
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core
                .android_kernel_install(&version, &url, &sha256)
                .await;
            let _ = tx.send(UiMessage::AndroidKernelInstalled { version, result });
            sink.wake();
        });
    }

    pub(crate) fn use_android_kernel(&mut self, version: String) {
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn_blocking(move || {
            let result = core.android_kernel_use(&version);
            let _ = tx.send(UiMessage::AndroidKernelUsed(result));
            sink.wake();
        });
    }

    pub(crate) fn delete_android_kernel(&mut self, version: String) {
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn_blocking(move || {
            let result = core.android_kernel_delete(&version);
            let _ = tx.send(UiMessage::AndroidKernelDeleted { version, result });
            sink.wake();
        });
    }

    pub(crate) fn load_kernels(&mut self) {
        if self.kernels_loading {
            return;
        }
        self.kernels_loading = true;
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.kernel_list().await;
            let _ = tx.send(UiMessage::KernelsLoaded(result));
            sink.wake();
        });
    }

    pub(crate) fn install_kernel(&mut self, tag: String, url: String) {
        if self.downloading_kernel.is_some() {
            return;
        }
        self.downloading_kernel = Some(tag.clone());
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.kernel_download(&tag, &url).await;
            let _ = tx.send(UiMessage::KernelInstalled { tag, result });
            sink.wake();
        });
    }

    pub(crate) fn delete_kernel(&mut self, tag: &str) {
        match self.core.kernel_delete(tag) {
            Ok(()) => {
                self.load_kernels();
                self.notify(format!("已删除内核 {tag}"), ToastTone::Ok);
            }
            Err(error) => self.notify(error, ToastTone::Err),
        }
    }

    pub(crate) fn set_kernel_dir(&mut self, dir: String) {
        if self.status.running {
            self.notify(
                "组网运行中，请先断开连接再更换内核目录",
                ToastTone::Err,
            );
            return;
        }
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn_blocking(move || {
            let result = core.kernel_dir_set(&dir);
            let _ = tx.send(UiMessage::KernelDirChanged {
                reset: false,
                result,
            });
            sink.wake();
        });
    }

    pub(crate) fn reset_kernel_dir(&mut self) {
        if self.status.running {
            self.notify(
                "组网运行中，请先断开连接再重置内核目录",
                ToastTone::Err,
            );
            return;
        }
        let core = self.core.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn_blocking(move || {
            let result = core.kernel_dir_reset();
            let _ = tx.send(UiMessage::KernelDirChanged {
                reset: true,
                result,
            });
            sink.wake();
        });
    }

    pub(crate) fn update_settings(&mut self, patch: Value) {
        match self.core.settings_save(patch) {
            Ok(settings) => self.settings = settings,
            Err(error) => self.notify(error, ToastTone::Err),
        }
    }

    pub(crate) fn toggle_autostart(&mut self) {
        let next = !self.autostart;
        match hppet_core::autostart::set(next) {
            Ok(enabled) => {
                self.autostart = enabled;
                self.notify(
                    if enabled {
                        "已开启开机自启"
                    } else {
                        "已关闭开机自启"
                    },
                    ToastTone::Ok,
                );
            }
            Err(error) => self.notify(error, ToastTone::Err),
        }
    }

    pub(crate) fn save_profile(&mut self, profile: Profile) -> Option<String> {
        let is_new = profile.id.is_empty();
        let original_id = profile.id.clone();
        if self.vpn_recovery().is_some()
            && !is_new
            && self.status.profile_id.as_deref() == Some(profile.id.as_str())
        {
            self.notify("请先取消恢复，再修改该组网配置", ToastTone::Err);
            return None;
        }
        match self.core.profile_save(profile) {
            Ok(profiles) => {
                let saved_id = if is_new {
                    profiles.last().map(|profile| profile.id.clone())
                } else {
                    Some(original_id)
                };
                self.profiles = profiles;
                if let Some(id) = &saved_id {
                    self.selected_id = Some(id.clone());
                }
                if is_new {
                    if let Some(id) = &saved_id {
                        self.settings.last_profile_id = Some(id.clone());
                    }
                    self.notify("配置已创建", ToastTone::Ok);
                } else {
                    self.notify("配置已保存", ToastTone::Ok);
                }
                saved_id
            }
            Err(error) => {
                self.notify(error, ToastTone::Err);
                None
            }
        }
    }

    pub(crate) fn delete_profile(&mut self, id: &str) {
        match self.core.profile_delete(id) {
            Ok(profiles) => {
                if self.selected_id.as_deref() == Some(id) {
                    self.selected_id = profiles.first().map(|profile| profile.id.clone());
                }
                if self.settings.last_profile_id.as_deref() == Some(id) {
                    self.settings.last_profile_id = None;
                }
                self.profiles = profiles;
                self.notify("配置已删除", ToastTone::Info);
            }
            Err(error) => self.notify(error, ToastTone::Err),
        }
    }

    pub(crate) fn reorder_profiles(&mut self, ids: &[String]) {
        let mut ordered = Vec::with_capacity(self.profiles.len());
        for id in ids {
            if let Some(index) = self.profiles.iter().position(|profile| &profile.id == id) {
                ordered.push(self.profiles.remove(index));
            }
        }
        ordered.append(&mut self.profiles);
        self.profiles = ordered;
        match self.core.profile_reorder(ids) {
            Ok(profiles) => self.profiles = profiles,
            Err(error) => self.notify(error, ToastTone::Err),
        }
    }

    pub(crate) fn append_peer(&mut self, address: String) {
        let Some(selected_id) = self.selected_id.clone() else {
            self.notify("请先在「配置」里选择一个配置", ToastTone::Err);
            return;
        };
        let Some(profile) = self
            .profiles
            .iter()
            .find(|profile| profile.id == selected_id)
            .cloned()
        else {
            self.notify("请先在「配置」里选择一个配置", ToastTone::Err);
            return;
        };
        if profile.peers.iter().any(|peer| peer == &address) {
            self.notify("该节点已在当前配置中", ToastTone::Info);
            return;
        }
        let next = {
            let mut profile = profile;
            profile.peers.push(address);
            profile
        };
        let name = next.name.clone();
        if self.save_profile(next).is_some() {
            self.notify(format!("已加入 {name}"), ToastTone::Ok);
        }
    }

    pub(crate) fn check_app_update(&mut self, manual: bool) {
        if self.update_stage.is_checking() {
            return;
        }
        self.update_stage = UpdateStage::Checking;
        self.update_error = None;
        let core = self.core.clone();
        let version = self.app_version.clone();
        let tx = self.tx.clone();
        let sink = self.sink.clone();
        self.runtime.spawn(async move {
            let result = core.app_update_check(&version).await;
            let _ = tx.send(UiMessage::UpdateChecked { manual, result });
            sink.wake();
        });
    }

    pub(crate) fn download_app_update(&mut self) {
        let Some(info) = self.update_info.clone() else {
            self.check_app_update(true);
            return;
        };
        self.update_stage = UpdateStage::Downloading;
        self.update_progress = 0;
        self.update_error = None;
        #[cfg(target_os = "android")]
        {
            // 交给系统下载管理器：后台/锁屏继续下载，完成后由 Kotlin 校验并打开安装器。
            match crate::platform::android::download_update(&info.url, &info.sha256, &info.version)
            {
                Ok(raw) => {
                    let value: serde_json::Value =
                        serde_json::from_str(&raw).unwrap_or_default();
                    if value.get("ok").and_then(serde_json::Value::as_bool) == Some(true) {
                        self.notify("已交给系统下载，进度见通知栏", ToastTone::Info);
                    } else {
                        self.update_stage = UpdateStage::Error;
                        self.update_error = Some(
                            value
                                .get("error")
                                .and_then(serde_json::Value::as_str)
                                .unwrap_or("启动系统下载失败")
                                .to_string(),
                        );
                    }
                }
                Err(error) => {
                    self.update_stage = UpdateStage::Error;
                    self.update_error = Some(error);
                }
            }
        }
        #[cfg(not(target_os = "android"))]
        {
            let core = self.core.clone();
            let tx = self.tx.clone();
            let sink = self.sink.clone();
            self.runtime.spawn(async move {
                let result = core
                    .desktop_update_download(&info.url, &info.version, &info.signature)
                    .await;
                let _ = tx.send(UiMessage::UpdateDownloaded(result));
                sink.wake();
            });
        }
    }

    pub(crate) fn install_app_update(&mut self) {
        self.update_error = None;
        #[cfg(not(target_os = "android"))]
        {
            let Some(info) = self.update_info.clone() else {
                self.update_stage = UpdateStage::Error;
                self.update_error = Some("更新信息已失效，请重新检查".into());
                return;
            };
            self.update_stage = UpdateStage::Installing;
            let core = self.core.clone();
            let tx = self.tx.clone();
            let sink = self.sink.clone();
            self.runtime.spawn_blocking(move || {
                let result = core.desktop_update_install(&info.version);
                let _ = tx.send(UiMessage::UpdateInstalled(result));
                sink.wake();
            });
        }
    }

    pub(crate) fn restart_app(&mut self) {
        // 先释放单实例句柄，避免新进程启动时被转发回即将退出的旧进程。
        #[cfg(not(target_os = "android"))]
        {
            self.instance = None;
        }
        match self.core.restart_after_update() {
            Ok(()) => self.quit_requested = true,
            Err(error) => {
                #[cfg(not(target_os = "android"))]
                if let crate::platform::desktop::InstanceOutcome::Held(instance) =
                    crate::platform::desktop::acquire_instance()
                {
                    self.instance = Some(instance);
                }
                self.notify(error, ToastTone::Err);
            }
        }
    }

    pub(crate) fn run_startup_tasks(&mut self) {
        if !self.status.running {
            self.load_external();
        }
        let current = self.app_version.clone();
        if !current.is_empty() {
            let previous = self.prefs.last_version.clone();
            let upgraded = previous
                .as_deref()
                .map(|version| !version.is_empty() && version != current)
                .unwrap_or(false);
            self.pending_upgrade_cleanup = upgraded && !self.status.running;
            if previous.as_deref() != Some(current.as_str()) {
                self.prefs.last_version = Some(current);
                self.save_prefs();
            }
        }
        self.check_app_update(false);
    }

    pub(crate) fn describe_update_error(raw: &str) -> String {
        const MESSAGES: [(&str, &str); 7] = [
            ("CHECKSUM_MISMATCH", "安装包校验失败，请重新下载"),
            ("DOWNLOAD_TOO_LARGE", "安装包大小异常，已停止下载"),
            ("DOWNLOAD_FAILED", "安装包下载失败，请检查网络后重试"),
            ("INSTALL_FILE_MISSING", "安装包已失效，请重新下载"),
            (
                "INSTALL_PERMISSION_REQUIRED",
                "请先允许 hppet 安装未知应用",
            ),
            ("UPDATE_REQUEST_INVALID", "更新请求无效，请稍后重试"),
            ("UPDATE_METADATA_INVALID", "更新信息格式异常，请稍后重试"),
        ];
        let upper = raw.to_uppercase();
        for (code, message) in MESSAGES {
            if upper.contains(code) {
                return message.to_string();
            }
        }
        let lower = raw.to_lowercase();
        if ["timeout", "timed out", "network", "failed to fetch", "connect", "dns"]
            .iter()
            .any(|needle| lower.contains(needle))
        {
            return "无法连接更新服务器，请检查网络后重试".into();
        }
        if ["404", "not found", "valid release json", "failed to fetch"]
            .iter()
            .any(|needle| lower.contains(needle))
        {
            return "暂时无法获取更新信息，请稍后重试".into();
        }
        if raw.trim().is_empty() {
            "更新失败，请稍后重试".into()
        } else {
            raw.to_string()
        }
    }

    pub(crate) fn handle_action_message(&mut self, message: UiMessage) {
        match message {
            UiMessage::Core(_)
            | UiMessage::EngineStarted { .. }
            | UiMessage::EngineStopped { .. } => {}
            UiMessage::NodesLoaded(result) => {
                self.nodes_loading = false;
                match result {
                    Ok(nodes) => {
                        self.nodes = nodes;
                        self.nodes_at = Some(now_ms());
                    }
                    Err(error) => self.notify(error, ToastTone::Err),
                }
            }
            UiMessage::PeersLoaded(result) => {
                self.peers_fetching = false;
                if !self.status.running && !self.external_found() {
                    return;
                }
                match result {
                    Ok(peers) => {
                        // 内核瞬时无数据时会返回空列表（实例重建 / RPC 忙），此时保留旧列表，
                        // 避免界面闪成「等待其他节点加入」。
                        if peers.is_empty() && !self.peers.is_empty() {
                            self.peers_error = None;
                            return;
                        }
                        self.peers = peers;
                        self.peers_at = Some(now_ms());
                        self.peers_error = None;
                    }
                    Err(error) => self.peers_error = Some(error),
                }
            }
            UiMessage::ExternalProbed(result) => {
                self.probing_external = false;
                let cleanup = std::mem::take(&mut self.pending_upgrade_cleanup);
                let Ok(external) = result else {
                    self.external = None;
                    return;
                };
                if !external.found {
                    self.external = None;
                    return;
                }
                if cleanup
                    && external.verified
                    && !external.core_path.is_empty()
                    && !self.settings.core_path.is_empty()
                    && external
                        .core_path
                        .eq_ignore_ascii_case(&self.settings.core_path)
                    && self.core.kill_external_core(external.pid).is_ok()
                {
                    self.external = None;
                    self.notify("已清理上次升级遗留的内核进程", ToastTone::Info);
                    return;
                }
                self.external = Some(external);
            }
            UiMessage::KernelsLoaded(result) => {
                self.kernels_loading = false;
                match result {
                    Ok(kernels) => self.kernels = kernels,
                    Err(error) => self.notify(error, ToastTone::Err),
                }
            }
            UiMessage::KernelInstalled { tag, result } => {
                self.downloading_kernel = None;
                match result {
                    Ok(path) => {
                        self.settings.core_path = path;
                        self.load_kernels();
                        self.notify(
                            format!("已安装 {tag} 并设为当前内核"),
                            ToastTone::Ok,
                        );
                    }
                    Err(error) => self.notify(error, ToastTone::Err),
                }
            }
            UiMessage::KernelDirChanged { reset, result } => {
                self.handle_kernel_dir_changed(reset, result);
            }
            UiMessage::VpnServiceLoaded(result) => {
                self.vpn_service_loading = false;
                match result {
                    Ok(value) => self.vpn_service = Some(value),
                    Err(error) => {
                        self.vpn_service = Some(serde_json::json!({
                            "installed": false,
                            "error": error,
                        }));
                    }
                }
                if std::mem::take(&mut self.vpn_service_refresh_pending) {
                    self.refresh_vpn_service();
                }
            }
            UiMessage::VpnServiceAction(result) => {
                self.vpn_service_loading = false;
                if let Err(error) = result {
                    self.notify(error, ToastTone::Err);
                }
                self.refresh_vpn_service();
            }
            UiMessage::AndroidKernelsLoaded(result) => {
                self.android_kernels_loading = false;
                match result {
                    Ok(list) => self.android_kernels = list,
                    Err(error) => self.notify(error, ToastTone::Err),
                }
            }
            UiMessage::AndroidKernelInstalled { version, result } => {
                self.android_downloading = None;
                match result {
                    Ok(settings) => {
                        self.settings = settings;
                        self.android_kernels_loading = false;
                        self.load_android_kernels();
                        self.notify(format!("内核 {version} 已安装"), ToastTone::Ok);
                    }
                    Err(error) => self.notify(error, ToastTone::Err),
                }
            }
            UiMessage::AndroidKernelUsed(result) => match result {
                Ok(settings) => {
                    self.settings = settings;
                    self.android_kernels_loading = false;
                    self.load_android_kernels();
                    #[cfg(target_os = "android")]
                    {
                        // 内核跑在独立的服务组件进程里，已加载的 .so 不能替换；
                        // 重启服务组件即可换用新内核，界面进程无需重启。
                        self.restart_vpn_service();
                        self.notify("已切换内核，服务组件已重启", ToastTone::Ok);
                    }
                    #[cfg(not(target_os = "android"))]
                    self.notify("已切换 Android 内核", ToastTone::Ok);
                }
                Err(error) => self.notify(error, ToastTone::Err),
            },
            UiMessage::AndroidKernelDeleted { version, result } => match result {
                Ok(settings) => {
                    self.settings = settings;
                    self.android_kernels_loading = false;
                    self.load_android_kernels();
                    self.notify(format!("已删除内核 {version}"), ToastTone::Ok);
                }
                Err(error) => self.notify(error, ToastTone::Err),
            },
            UiMessage::UpdateChecked { manual, result } => {
                self.handle_update_checked(manual, result);
            }
            UiMessage::UpdateDownloaded(result) => match result {
                Ok(_) => {
                    self.update_stage = UpdateStage::Downloaded;
                    self.update_progress = 100;
                }
                Err(error) => {
                    self.update_stage = UpdateStage::Error;
                    self.update_error = Some(Self::describe_update_error(&error));
                }
            },
            UiMessage::UpdateInstalled(result) => match result {
                Ok(_) => {
                    self.update_stage = UpdateStage::Installed;
                    #[cfg(windows)]
                    {
                        // Windows 安装包会以 /R 参数在安装完成后自行重启应用。
                        self.quit_requested = true;
                    }
                }
                Err(error) => {
                    self.update_stage = UpdateStage::Error;
                    self.update_error = Some(Self::describe_update_error(&error));
                }
            },
        }
    }

    fn handle_kernel_dir_changed(
        &mut self,
        reset: bool,
        result: Result<KernelDirResult, String>,
    ) {
        match result {
            Ok(result) => {
                self.settings = result.settings;
                self.load_kernels();
                self.refresh_status_now();
                let detail = if result.migrated > 0 {
                    format!("，已迁移 {} 个内核版本", result.migrated)
                } else {
                    String::new()
                };
                if let Some(warning) = result.warning {
                    self.notify(warning, ToastTone::Info);
                } else if reset {
                    self.notify(format!("已恢复默认内核目录{detail}"), ToastTone::Ok);
                } else {
                    self.notify(format!("内核目录已切换{detail}"), ToastTone::Ok);
                }
            }
            Err(error) => {
                self.refresh_status_now();
                self.notify(error, ToastTone::Err);
            }
        }
    }

    fn handle_update_checked(&mut self, manual: bool, result: Result<Option<AppUpdate>, String>) {
        match result {
            Ok(None) => {
                self.update_stage = if manual {
                    UpdateStage::UpToDate
                } else {
                    UpdateStage::Idle
                };
                self.update_info = None;
                if manual {
                    self.notify("已是最新版本", ToastTone::Ok);
                }
            }
            Ok(Some(info)) => {
                let version = info.version.clone();
                self.update_info = Some(info);
                self.update_stage = UpdateStage::Available;
                if !manual && self.notified_update_version.as_deref() != Some(version.as_str()) {
                    self.notified_update_version = Some(version.clone());
                    self.notify(
                        format!("发现新版本 {version}，可在设置中更新"),
                        ToastTone::Info,
                    );
                }
            }
            Err(error) => {
                if manual {
                    self.update_stage = UpdateStage::Error;
                    self.update_error = Some(Self::describe_update_error(&error));
                } else {
                    self.update_stage = UpdateStage::Idle;
                }
            }
        }
    }
}

// 避免未使用告警：仅在某些平台分支使用到的类型别名。
#[allow(dead_code)]
type _Unused = (KernelRelease, PeerInfo, MonitorGroup, ExternalCore);
