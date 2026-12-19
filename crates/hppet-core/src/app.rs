use std::{
    path::PathBuf,
    sync::{Arc, Mutex},
};
#[cfg(not(target_os = "android"))]
use std::process::{Command, Stdio};

use serde_json::Value;

use crate::{
    autostart, elevate,
    engine::{now_ms, Engine},
    event::EventSink,
    kernel,
    models::{Bootstrap, EngineStatus, PeerInfo, Profile, Settings},
    monitor::{self, MonitorGroup},
    probe::{self, ExternalCore},
    store::Store,
    update,
};

#[cfg(target_os = "android")]
use crate::vpn::VpnPlatform;

/// 构造 `AppCore` 所需的运行时依赖，由各平台 UI 层注入。
pub struct CoreDeps {
    pub sink: Arc<dyn EventSink>,
    #[cfg(target_os = "android")]
    pub vpn: Arc<dyn VpnPlatform>,
}

/// 无 UI / 框架依赖的业务核心：配置、引擎、内核、更新、探测等状态与动作。
pub struct AppCore {
    pub store: Mutex<Store>,
    pub engine: Mutex<Engine>,
    pub http: reqwest::Client,
    /// 最近一次探测到的外部内核，供 peer 拉取复用其 cli 与 rpc 端口
    pub external: Mutex<Option<ExternalCore>>,
    sink: Arc<dyn EventSink>,
    #[cfg(target_os = "android")]
    vpn: Arc<dyn VpnPlatform>,
}

#[cfg(windows)]
fn no_window(cmd: &mut Command) {
    use std::os::windows::process::CommandExt;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    cmd.creation_flags(CREATE_NO_WINDOW);
}

#[cfg(all(not(windows), not(target_os = "android")))]
fn no_window(_cmd: &mut Command) {}

#[cfg(not(target_os = "android"))]
fn cli_name() -> &'static str {
    if cfg!(windows) {
        "easytier-cli.exe"
    } else {
        "easytier-cli"
    }
}

fn gen_id() -> String {
    format!("p{}", now_ms())
}

#[derive(serde::Serialize)]
#[serde(rename_all = "camelCase")]
pub struct KernelDirResult {
    pub settings: Settings,
    /// 迁移到新目录的已下载内核版本数
    pub migrated: usize,
    /// 迁移成功但旧目录未能删除时的提示（例如内核正在运行）
    pub warning: Option<String>,
}

/// 把当前内核目录切换到 target，并按需迁移已下载内核。
fn switch_engines_dir(
    s: &mut Store,
    target: PathBuf,
    custom: bool,
) -> Result<KernelDirResult, String> {
    let current = s.engines_dir();
    // 用实际路径比较，避免通过符号链接或尾部斜杠选了同一个目录导致自复制。
    let current_real = current.canonicalize().unwrap_or_else(|_| current.clone());
    let target_real = target.canonicalize().unwrap_or_else(|_| target.clone());
    if current_real == target_real {
        s.settings.engines_dir = target.to_string_lossy().to_string();
        s.settings.engines_dir_custom = custom;
        s.save_settings();
        return Ok(KernelDirResult {
            settings: s.settings.clone(),
            migrated: 0,
            warning: None,
        });
    }
    if target_real.starts_with(&current_real) || current_real.starts_with(&target_real) {
        if custom {
            return Err("新目录不能是当前内核目录本身、子目录或父目录".into());
        }
        // 重置到默认目录时，默认目录可能与用户自定义目录互相包含。
        // 此时不迁移，避免把目录复制进自身；旧目录文件保留。
        s.settings.engines_dir = target.to_string_lossy().to_string();
        s.settings.engines_dir_custom = false;
        s.save_settings();
        return Ok(KernelDirResult {
            settings: s.settings.clone(),
            migrated: 0,
            warning: Some("默认目录与旧目录存在包含关系，已保留旧目录文件，未自动迁移".into()),
        });
    }

    let (migrated, warning) = kernel::migrate(&current, &target)?;

    // 当前内核如果位于旧目录，同步改为新目录里的副本，避免重启后指回已删除的旧路径。
    let old_core = PathBuf::from(&s.settings.core_path);
    if let Ok(rel) = old_core.strip_prefix(&current) {
        let new_core = target.join(rel);
        if new_core.exists() {
            s.settings.core_path = new_core.to_string_lossy().to_string();
        }
    }

    s.settings.engines_dir = target.to_string_lossy().to_string();
    s.settings.engines_dir_custom = custom;
    s.save_settings();
    Ok(KernelDirResult {
        settings: s.settings.clone(),
        migrated,
        warning,
    })
}

impl AppCore {
    pub fn new(data_dir: PathBuf, deps: CoreDeps) -> Result<Self, String> {
        let store = Store::load(data_dir);
        let core_path = store.settings.core_path.clone();

        let http = reqwest::Client::builder()
            .user_agent("hppet/0.1")
            .timeout(std::time::Duration::from_secs(25))
            .build()
            .map_err(|e| e.to_string())?;

        #[cfg(target_os = "android")]
        let engine = Engine::new(core_path, deps.sink.clone(), deps.vpn.clone());
        #[cfg(not(target_os = "android"))]
        let engine = Engine::new(core_path, deps.sink.clone());

        Ok(Self {
            store: Mutex::new(store),
            engine: Mutex::new(engine),
            http,
            external: Mutex::new(None),
            sink: deps.sink,
            #[cfg(target_os = "android")]
            vpn: deps.vpn,
        })
    }

    #[cfg(target_os = "android")]
    pub fn vpn(&self) -> &Arc<dyn VpnPlatform> {
        &self.vpn
    }

    pub fn bootstrap(&self, app_version: &str) -> Result<Bootstrap, String> {
        let (profiles, settings) = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            (s.profiles.clone(), s.settings.clone())
        };
        let status = {
            let mut e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
            e.status()
        };
        // 升级后计划任务可能仍指向旧安装目录里的程序，这里顺手纠正。
        let autostart = match autostart::ensure_current() {
            Ok(enabled) => enabled,
            Err(error) => {
                eprintln!("{error}");
                false
            }
        };
        Ok(Bootstrap {
            profiles,
            settings,
            status,
            autostart,
            elevated: elevate::is_elevated(),
            app_version: app_version.to_string(),
        })
    }

    pub fn profile_save(&self, mut profile: Profile) -> Result<Vec<Profile>, String> {
        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        if profile.id.is_empty() {
            profile.id = gen_id();
        }
        if profile.created_at == 0 {
            profile.created_at = now_ms();
        }
        if let Some(existing) = s.profiles.iter_mut().find(|p| p.id == profile.id) {
            *existing = profile;
        } else {
            s.profiles.push(profile);
        }
        s.save_profiles();
        Ok(s.profiles.clone())
    }

    pub fn profile_delete(&self, profile_id: &str) -> Result<Vec<Profile>, String> {
        let running_id = {
            let e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
            if e.is_running() {
                e.profile_id.clone()
            } else {
                None
            }
        };

        if running_id.as_deref() == Some(profile_id) {
            let mut e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
            e.stop("删除正在使用的配置");
        }

        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        s.profiles.retain(|p| p.id != profile_id);
        if s.settings.last_profile_id.as_deref() == Some(profile_id) {
            s.settings.last_profile_id = None;
            s.save_settings();
        }
        s.save_profiles();
        Ok(s.profiles.clone())
    }

    /// 按前端拖拽后的 id 顺序重排配置卡片，未列出的保持原相对顺序。
    pub fn profile_reorder(&self, ids: &[String]) -> Result<Vec<Profile>, String> {
        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        let mut ordered: Vec<Profile> = Vec::with_capacity(s.profiles.len());
        for id in ids {
            if let Some(index) = s.profiles.iter().position(|p| &p.id == id) {
                ordered.push(s.profiles.remove(index));
            }
        }
        ordered.append(&mut s.profiles);
        s.profiles = ordered;
        s.save_profiles();
        Ok(s.profiles.clone())
    }

    pub fn settings_save(&self, patch: Value) -> Result<Settings, String> {
        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        let mut current = serde_json::to_value(&s.settings).map_err(|e| e.to_string())?;
        if let (Some(dst), Some(src)) = (current.as_object_mut(), patch.as_object()) {
            for (key, value) in src {
                if dst.contains_key(key) {
                    dst.insert(key.clone(), value.clone());
                }
            }
        }
        s.settings = serde_json::from_value(current).map_err(|e| e.to_string())?;
        s.save_settings();
        let settings = s.settings.clone();
        drop(s);

        #[cfg(target_os = "android")]
        if patch.get("vpnFollowAppExit").is_some() {
            self.vpn
                .set_follow_app_exit(settings.vpn_follow_app_exit)?;
        }

        Ok(settings)
    }

    /// Linux：首次连接前把内核安装到 root 管理的目录并授予 CAP_NET_ADMIN。
    /// 授权成功后 settings.corePath 会切换到 root 管理的路径，之后无需再次授权。
    #[cfg(target_os = "linux")]
    fn prepare_core(&self, core_path: &str, no_tun: bool) -> Result<String, String> {
        if core_path.trim().is_empty()
            || no_tun
            || elevate::is_elevated()
            || elevate::core_has_net_admin(core_path)
        {
            return Ok(core_path.to_string());
        }

        let installed = elevate::install_core_with_cap(core_path)?;
        if let Ok(mut store) = self.store.lock() {
            store.settings.core_path = installed.clone();
            store.save_settings();
        }
        Ok(installed)
    }

    #[cfg(all(not(target_os = "linux"), not(target_os = "android")))]
    fn prepare_core(&self, core_path: &str, _no_tun: bool) -> Result<String, String> {
        Ok(core_path.to_string())
    }

    pub async fn engine_start(&self, profile_id: &str) -> Result<EngineStatus, String> {
        #[cfg(target_os = "android")]
        {
            let (profile, kernel_path, kernel_version, follow_app_exit) = {
                let s = self.store.lock().map_err(|_| "读取配置失败")?;
                let profile = s
                    .profiles
                    .iter()
                    .find(|p| p.id == profile_id)
                    .cloned()
                    .ok_or("配置不存在")?;
                let kernel_path = Some(s.settings.android_kernel_path.clone())
                    .filter(|path| !path.trim().is_empty());
                (
                    profile,
                    kernel_path,
                    s.settings.android_kernel_version.clone(),
                    s.settings.vpn_follow_app_exit,
                )
            };

            crate::engine::start_android(
                &self.engine,
                &profile,
                kernel_path.as_deref(),
                &kernel_version,
                follow_app_exit,
            )
            .await?;

            if let Ok(mut s) = self.store.lock() {
                s.settings.last_profile_id = Some(profile_id.to_string());
                s.save_settings();
            }
            let mut e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
            Ok(e.status())
        }

        #[cfg(not(target_os = "android"))]
        {
            let (profile, core_path) = {
                let s = self.store.lock().map_err(|_| "读取配置失败")?;
                let profile = s
                    .profiles
                    .iter()
                    .find(|p| p.id == profile_id)
                    .cloned()
                    .ok_or("配置不存在")?;
                (profile, s.settings.core_path.clone())
            };

            // Linux 首次连接时通过 pkexec 安装 CAP_NET_ADMIN；之后的连接直接启动内核。
            let core_path = self.prepare_core(&core_path, profile.no_tun)?;
            let mut e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
            e.start(&profile, &core_path)?;

            if let Ok(mut s) = self.store.lock() {
                s.settings.last_profile_id = Some(profile_id.to_string());
                s.save_settings();
            }

            Ok(e.status())
        }
    }

    pub fn engine_stop(&self) -> Result<EngineStatus, String> {
        let mut e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
        e.stop("手动断开");
        Ok(e.status())
    }

    pub fn engine_status(&self) -> Result<EngineStatus, String> {
        let mut e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
        let mut status = e.status();
        // 日志已通过 engine-log 事件实时推送，轮询不必重复传输整份日志
        status.logs.clear();
        Ok(status)
    }

    pub fn is_engine_running(&self) -> bool {
        self.engine
            .lock()
            .map(|e| e.is_running())
            .unwrap_or(false)
    }

    pub fn engine_clear_logs(&self) -> Result<(), String> {
        let e = self.engine.lock().map_err(|_| "读取内核状态失败")?;
        e.clear_logs();
        Ok(())
    }

    pub async fn fetch_monitor_nodes(&self) -> Result<Vec<MonitorGroup>, String> {
        monitor::fetch_nodes(&self.http).await
    }

    pub async fn fetch_peers(&self) -> Result<Vec<PeerInfo>, String> {
        #[cfg(target_os = "android")]
        {
            let _ = &self.http;
            self.vpn.peers()
        }

        #[cfg(not(target_os = "android"))]
        {
            self.fetch_peers_desktop()
        }
    }

    #[cfg(not(target_os = "android"))]
    fn fetch_peers_desktop(&self) -> Result<Vec<PeerInfo>, String> {
        let core_path = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.settings.core_path.clone()
        };
        if core_path.is_empty() {
            return Ok(Vec::new());
        }

        let external = self
            .external
            .lock()
            .ok()
            .and_then(|slot| slot.clone())
            .filter(|e| e.found);

        let (cli, rpc) = match external {
            Some(e) => (
                std::path::Path::new(&e.core_path).with_file_name(cli_name()),
                e.rpc,
            ),
            None => (
                std::path::Path::new(&core_path).with_file_name(cli_name()),
                "127.0.0.1:15888".to_string(),
            ),
        };

        if !cli.exists() {
            return Err(format!(
                "当前内核目录里没有 {}，无法读取节点列表",
                cli_name()
            ));
        }

        let mut cmd = Command::new(&cli);
        cmd.args(["-o", "json", "--rpc-portal", &rpc, "peer"])
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());
        no_window(&mut cmd);

        let output = cmd
            .output()
            .map_err(|e| format!("调用 easytier-cli 失败：{e}"))?;

        if !output.status.success() {
            let err = String::from_utf8_lossy(&output.stderr);
            if err.contains("failed to connect") || err.contains("10061") {
                return Err("内核没有运行，或 RPC 端口不可用".into());
            }
            return Err(err
                .lines()
                .next()
                .unwrap_or("查询节点列表失败")
                .to_string());
        }

        let text = String::from_utf8_lossy(&output.stdout);
        let value: Value =
            serde_json::from_str(text.trim()).map_err(|e| format!("解析节点数据失败：{e}"))?;
        let list = value.as_array().cloned().unwrap_or_default();

        Ok(list
            .iter()
            .map(|item| PeerInfo {
                id: text_field(item, "id"),
                ipv4: text_field(item, "ipv4"),
                cidr: text_field(item, "cidr"),
                hostname: text_field(item, "hostname"),
                cost: text_field(item, "cost"),
                lat_ms: text_field(item, "lat_ms"),
                loss_rate: text_field(item, "loss_rate"),
                rx_bytes: text_field(item, "rx_bytes"),
                tx_bytes: text_field(item, "tx_bytes"),
                tunnel_proto: text_field(item, "tunnel_proto"),
                nat_type: text_field(item, "nat_type"),
                version: text_field(item, "version"),
            })
            .collect())
    }

    pub async fn kernel_list(&self) -> Result<Vec<kernel::KernelRelease>, String> {
        let engines = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.engines_dir()
        };
        kernel::list(&self.http, &engines).await
    }

    pub async fn kernel_download(&self, tag: &str, url: &str) -> Result<String, String> {
        let engines = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.engines_dir()
        };
        let path = kernel::download(&self.http, &engines, tag, url).await?;

        if let Ok(mut s) = self.store.lock() {
            s.settings.core_path = path.clone();
            s.save_settings();
        }

        Ok(path)
    }

    fn ensure_kernel_dir_change_allowed(&self) -> Result<(), String> {
        if let Ok(engine) = self.engine.lock() {
            if engine.is_running() {
                return Err("组网运行中，请先断开连接再更换内核目录".into());
            }
        }
        Ok(())
    }

    /// 切换桌面端内核下载目录，并把已下载的内核版本迁移到新目录。
    pub fn kernel_dir_set(&self, dir: &str) -> Result<KernelDirResult, String> {
        let text = dir.trim();
        if text.is_empty() {
            return Err("内核目录不能为空".into());
        }
        self.ensure_kernel_dir_change_allowed()?;

        let target = PathBuf::from(text);
        std::fs::create_dir_all(&target).map_err(|e| format!("创建内核目录失败：{e}"))?;

        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        switch_engines_dir(&mut s, target, true)
    }

    /// 恢复到应用数据目录下的 engines，并把已下载内核迁移回去。
    pub fn kernel_dir_reset(&self) -> Result<KernelDirResult, String> {
        self.ensure_kernel_dir_change_allowed()?;

        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        let target = s.default_engines_dir();
        std::fs::create_dir_all(&target).map_err(|e| format!("创建默认内核目录失败：{e}"))?;
        switch_engines_dir(&mut s, target, false)
    }

    /// 删除桌面端已下载的内核版本目录。
    pub fn kernel_delete(&self, tag: &str) -> Result<(), String> {
        let s = self.store.lock().map_err(|_| "读取配置失败")?;
        let dir = s.engines_dir().join(tag);
        let core = s.settings.core_path.replace('\\', "/");
        if core.contains(&format!("/{tag}/")) {
            return Err("当前正在使用这个内核，先切换到其他版本再删除".into());
        }
        if dir.is_dir() {
            std::fs::remove_dir_all(&dir)
                .map_err(|e| format!("删除内核失败（内核可能正在运行）：{e}"))?;
        }
        s.save_settings();
        Ok(())
    }

    pub async fn android_kernel_list(&self) -> Result<Vec<kernel::AndroidKernelRelease>, String> {
        let (data_dir, current_version) = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            (s.dir.clone(), s.settings.android_kernel_version.clone())
        };
        kernel::list_android(&self.http, &data_dir, &current_version).await
    }

    fn stop_engine_for_android_kernel(&self) {
        if let Ok(mut engine) = self.engine.lock() {
            engine.stop("切换 EasyTier 内核");
        }
    }

    pub async fn android_kernel_install(
        &self,
        version: &str,
        url: &str,
        sha256: &str,
    ) -> Result<Settings, String> {
        let data_dir = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.dir.clone()
        };
        let path = kernel::download_android(&self.http, &data_dir, version, url, sha256).await?;

        self.stop_engine_for_android_kernel();

        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        s.settings.android_kernel_path = path;
        s.settings.android_kernel_version = version.to_string();
        s.save_settings();
        Ok(s.settings.clone())
    }

    pub fn android_kernel_use(&self, version: &str) -> Result<Settings, String> {
        let path = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            kernel::installed_android_path(&s.dir, version)
        };
        if !path.is_file() {
            return Err(format!("{version} 尚未下载"));
        }

        self.stop_engine_for_android_kernel();

        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        s.settings.android_kernel_path = path.to_string_lossy().to_string();
        s.settings.android_kernel_version = version.to_string();
        s.save_settings();
        Ok(s.settings.clone())
    }

    /// 删除 Android 端已下载的内核版本。
    pub fn android_kernel_delete(&self, version: &str) -> Result<Settings, String> {
        let s = self.store.lock().map_err(|_| "读取配置失败")?;
        if s.settings.android_kernel_version == version {
            return Err("当前正在使用这个内核，先切换到其他版本再删除".into());
        }
        let dir = s.dir.join("kernels").join(version);
        if dir.is_dir() {
            std::fs::remove_dir_all(&dir).map_err(|e| format!("删除内核失败：{e}"))?;
        }
        s.save_settings();
        Ok(s.settings.clone())
    }

    #[cfg(target_os = "android")]
    pub fn android_restart(&self) -> Result<(), String> {
        self.stop_engine_for_android_kernel();
        self.vpn.restart()
    }

    pub fn set_external_core(&self, result: ExternalCore) -> ExternalCore {
        // 本程序自己的内核（路径与设置一致）不是外部内核；断开瞬间探测很容易命中它。
        let own_path = self
            .store
            .lock()
            .map(|store| store.settings.core_path.clone())
            .unwrap_or_default();
        let result = if result.found && !own_path.trim().is_empty() && result.core_path == own_path {
            ExternalCore::default()
        } else {
            result
        };
        if let Ok(mut slot) = self.external.lock() {
            *slot = Some(result.clone());
        }
        result
    }

    pub fn kill_external_core(&self, pid: u32) -> Result<(), String> {
        probe::kill(pid)?;
        if let Ok(mut slot) = self.external.lock() {
            *slot = None;
        }
        Ok(())
    }

    pub fn profiles_export(&self, path: &str) -> Result<usize, String> {
        let profiles = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.profiles.clone()
        };
        let json = serde_json::to_string_pretty(&profiles).map_err(|e| e.to_string())?;
        std::fs::write(path, json).map_err(|e| format!("写入文件失败：{e}"))?;
        Ok(profiles.len())
    }

    pub fn profiles_import(&self, path: &str) -> Result<Vec<Profile>, String> {
        let text = std::fs::read_to_string(path).map_err(|e| format!("读取文件失败：{e}"))?;
        let parsed: Vec<Profile> = match serde_json::from_str::<Vec<Profile>>(&text) {
            Ok(list) => list,
            Err(_) => {
                let wrapped: Value = serde_json::from_str(&text)
                    .map_err(|_| "文件内容不是有效的配置 JSON")?;
                let list = wrapped
                    .get("profiles")
                    .ok_or("文件内容不是 hppet 配置格式")?
                    .clone();
                serde_json::from_value(list).map_err(|e| format!("配置格式不匹配：{e}"))?
            }
        };

        if parsed.is_empty() {
            return Err("文件里没有可导入的配置".into());
        }

        let mut s = self.store.lock().map_err(|_| "读取配置失败")?;
        for mut profile in parsed {
            profile.id = gen_id();
            profile.created_at = now_ms();
            s.profiles.push(profile);
        }
        s.save_profiles();
        Ok(s.profiles.clone())
    }

    pub async fn app_update_check(
        &self,
        current_version: &str,
    ) -> Result<Option<update::AppUpdate>, String> {
        #[cfg(target_os = "android")]
        {
            update::check_android(&self.http, current_version).await
        }
        #[cfg(not(target_os = "android"))]
        {
            update::check_desktop(&self.http, current_version).await
        }
    }

    pub async fn desktop_update_download(
        &self,
        url: &str,
        version: &str,
        signature: &str,
    ) -> Result<String, String> {
        let data_dir = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.dir.clone()
        };
        update::download_desktop(
            &self.http,
            &data_dir,
            url,
            version,
            signature,
            self.sink.as_ref(),
        )
        .await
    }

    pub fn desktop_update_install(&self, version: &str) -> Result<String, String> {
        if let Ok(mut engine) = self.engine.lock() {
            engine.stop("安装更新");
        }
        let data_dir = {
            let s = self.store.lock().map_err(|_| "读取配置失败")?;
            s.dir.clone()
        };
        update::install_desktop(&data_dir, version)
    }

    pub fn restart_after_update(&self) -> Result<(), String> {
        if let Ok(mut engine) = self.engine.lock() {
            engine.stop("更新重启");
        }
        #[cfg(target_os = "android")]
        {
            // 界面进程重启即可重新加载内核；服务组件独立存活，不受影响。
            self.vpn.restart()
        }
        #[cfg(not(target_os = "android"))]
        {
            update::restart_desktop()?;
            Ok(())
        }
    }
}

#[cfg(not(target_os = "android"))]
fn text_field(value: &Value, key: &str) -> String {
    match value.get(key) {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Number(n)) => n.to_string(),
        _ => String::new(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reset_engines_dir_migrates_back() {
        let root = std::env::temp_dir().join(format!(
            "hppet-kernel-dir-test-{}-{}",
            std::process::id(),
            now_ms()
        ));
        let app = root.join("app");
        let custom = root.join("custom");
        std::fs::create_dir_all(app.join("engines").join("v1")).unwrap();
        std::fs::write(app.join("engines").join("v1").join("kernel.bin"), b"x").unwrap();

        let mut store = Store::load(app.clone());
        switch_engines_dir(&mut store, custom.clone(), true).unwrap();
        assert!(custom.join("v1").join("kernel.bin").exists());
        assert!(store.settings.engines_dir_custom);

        let default = store.default_engines_dir();
        switch_engines_dir(&mut store, default.clone(), false).unwrap();
        assert!(!store.settings.engines_dir_custom);
        assert_eq!(
            store.settings.engines_dir,
            default.to_string_lossy().to_string()
        );
        assert!(default.join("v1").join("kernel.bin").exists());

        std::fs::remove_dir_all(&root).ok();
    }
}
