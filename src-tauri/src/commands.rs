use std::{
    process::{Command, Stdio},
    sync::Mutex,
};

use tauri::{AppHandle, State};
#[cfg(target_os = "android")]
use tauri::Manager;
#[cfg(target_os = "linux")]
use tauri::Manager;

use crate::{
    elevate,
    sync_tray_toggle,
    engine::{now_ms, Engine},
    kernel,
    models::{Bootstrap, EngineStatus, Profile, Settings},
    monitor::{self, MonitorGroup},
    probe,
    store::Store,
    updater,
};

#[cfg(windows)]
const TASK_NAME: &str = "hppet-autostart";

#[cfg(windows)]
fn no_window(cmd: &mut Command) {
    use std::os::windows::process::CommandExt;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    cmd.creation_flags(CREATE_NO_WINDOW);
}

#[cfg(not(windows))]
fn no_window(_cmd: &mut Command) {}

#[cfg(windows)]
fn autostart_enabled() -> bool {
    let mut cmd = Command::new("schtasks");
    cmd.args(["/Query", "/TN", TASK_NAME])
        .stdout(Stdio::null())
        .stderr(Stdio::null());
    no_window(&mut cmd);
    cmd.status().map(|s| s.success()).unwrap_or(false)
}

#[cfg(target_os = "linux")]
fn autostart_desktop_path() -> Option<std::path::PathBuf> {
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(std::path::PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|home| std::path::PathBuf::from(home).join(".config")))?;
    Some(base.join("autostart").join("hppet.desktop"))
}

#[cfg(target_os = "linux")]
fn autostart_enabled() -> bool {
    autostart_desktop_path().map(|path| path.is_file()).unwrap_or(false)
}

#[cfg(not(any(windows, target_os = "linux")))]
fn autostart_enabled() -> bool {
    false
}

fn cli_name() -> &'static str {
    if cfg!(windows) {
        "easytier-cli.exe"
    } else {
        "easytier-cli"
    }
}

pub struct AppState {
    pub store: Mutex<Store>,
    pub engine: Mutex<Engine>,
    pub http: reqwest::Client,
    /// 最近一次探测到的外部内核，供 peer 拉取复用其 cli 与 rpc 端口
    pub external: Mutex<Option<probe::ExternalCore>>,
}

fn gen_id() -> String {
    format!("p{}", now_ms())
}

#[tauri::command]
pub fn app_bootstrap(app: AppHandle, state: State<'_, AppState>) -> Result<Bootstrap, String> {
    let (profiles, settings) = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        (s.profiles.clone(), s.settings.clone())
    };
    let status = {
        let mut e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
        e.status(&app)
    };
    let autostart = autostart_enabled();

    Ok(Bootstrap {
        profiles,
        settings,
        status,
        autostart,
        elevated: elevate::is_elevated(),
        app_version: env!("CARGO_PKG_VERSION").to_string(),
    })
}

#[tauri::command]
pub async fn app_update_check(
    app: AppHandle,
    state: State<'_, AppState>,
) -> Result<Option<updater::AppUpdate>, String> {
    #[cfg(target_os = "android")]
    {
        let current_version = app.package_info().version.to_string();
        updater::check(&state.http, &current_version).await
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = (&app, &state);
        Err("桌面端使用自动更新器".into())
    }
}

#[tauri::command]
pub fn android_update_start(
    app: AppHandle,
    url: String,
    sha256: String,
) -> Result<updater::AndroidUpdateStatus, String> {
    #[cfg(target_os = "android")]
    {
        updater::start_download(&app, &url, &sha256)
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = (&app, url, sha256);
        Err("仅 Android 支持系统下载更新".into())
    }
}

#[tauri::command]
pub fn android_update_status(
    app: AppHandle,
    sha256: String,
) -> Result<updater::AndroidUpdateStatus, String> {
    #[cfg(target_os = "android")]
    {
        updater::status(&app, &sha256)
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = (&app, sha256);
        Err("仅 Android 支持更新下载".into())
    }
}

#[tauri::command]
pub fn android_update_install(
    app: AppHandle,
    sha256: String,
) -> Result<updater::AndroidInstallResult, String> {
    #[cfg(target_os = "android")]
    {
        updater::install(&app, &sha256)
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = (&app, sha256);
        Err("仅 Android 支持安装更新".into())
    }
}

#[tauri::command]
pub fn android_update_request_permission(
    app: AppHandle,
) -> Result<updater::AndroidPermissionResult, String> {
    #[cfg(target_os = "android")]
    {
        updater::request_install_permission(&app)
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = &app;
        Err("仅 Android 支持安装更新".into())
    }
}

#[tauri::command]
pub fn profile_save(
    state: State<'_, AppState>,
    mut profile: Profile,
) -> Result<Vec<Profile>, String> {
    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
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

#[tauri::command]
pub fn profile_delete(
    app: AppHandle,
    state: State<'_, AppState>,
    profile_id: String,
) -> Result<Vec<Profile>, String> {
    let running_id = {
        let e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
        if e.is_running(&app) {
            e.profile_id.clone()
        } else {
            None
        }
    };

    if running_id.as_deref() == Some(profile_id.as_str()) {
        let mut e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
        e.stop(&app, "删除正在使用的配置");
    }

    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    s.profiles.retain(|p| p.id != profile_id);
    if s.settings.last_profile_id.as_deref() == Some(profile_id.as_str()) {
        s.settings.last_profile_id = None;
        s.save_settings();
    }
    s.save_profiles();
    Ok(s.profiles.clone())
}

/// 按前端拖拽后的 id 顺序重排配置卡片，未列出的保持原相对顺序。
#[tauri::command]
pub fn profile_reorder(
    state: State<'_, AppState>,
    ids: Vec<String>,
) -> Result<Vec<Profile>, String> {
    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    let mut ordered: Vec<Profile> = Vec::with_capacity(s.profiles.len());
    for id in &ids {
        if let Some(index) = s.profiles.iter().position(|p| &p.id == id) {
            ordered.push(s.profiles.remove(index));
        }
    }
    ordered.append(&mut s.profiles);
    s.profiles = ordered;
    s.save_profiles();
    Ok(s.profiles.clone())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_service_status(app: AppHandle) -> Result<serde_json::Value, String> {
    crate::vpn::service_status(&app)
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_service_status() -> Result<serde_json::Value, String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_install_service(app: AppHandle) -> Result<serde_json::Value, String> {
    crate::vpn::install_service(&app)
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_install_service() -> Result<serde_json::Value, String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_uninstall_service(app: AppHandle) -> Result<serde_json::Value, String> {
    crate::vpn::uninstall_service(&app)
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_uninstall_service() -> Result<serde_json::Value, String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_restart_service(app: AppHandle) -> Result<(), String> {
    crate::vpn::restart_service(&app)
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_restart_service() -> Result<(), String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[tauri::command]
pub fn settings_save(
    app: AppHandle,
    state: State<'_, AppState>,
    patch: serde_json::Value,
) -> Result<Settings, String> {
    #[cfg(not(target_os = "android"))]
    let _ = &app;
    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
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
        crate::vpn::set_follow_app_exit(&app, settings.vpn_follow_app_exit)?;
    }

    Ok(settings)
}

/// Linux：首次连接前把内核安装到 root 管理的目录并授予 CAP_NET_ADMIN。
/// 授权成功后 settings.corePath 会切换到 root 管理的路径，之后无需再次授权。
#[cfg(target_os = "linux")]
pub fn prepare_core(
    app: &AppHandle,
    core_path: &str,
    no_tun: bool,
) -> Result<String, String> {
    if core_path.trim().is_empty()
        || no_tun
        || elevate::is_elevated()
        || elevate::core_has_net_admin(core_path)
    {
        return Ok(core_path.to_string());
    }

    let installed = elevate::install_core_with_cap(core_path)?;
    if let Some(state) = app.try_state::<AppState>() {
        if let Ok(mut store) = state.store.lock() {
            store.settings.core_path = installed.clone();
            store.save_settings();
        }
    }
    Ok(installed)
}

#[cfg(not(target_os = "linux"))]
pub fn prepare_core(
    _app: &AppHandle,
    core_path: &str,
    _no_tun: bool,
) -> Result<String, String> {
    Ok(core_path.to_string())
}

#[tauri::command]
pub async fn engine_start(
    app: AppHandle,
    state: State<'_, AppState>,
    profile_id: String,
) -> Result<EngineStatus, String> {
    let (profile, core_path) = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        let profile = s
            .profiles
            .iter()
            .find(|p| p.id == profile_id)
            .cloned()
            .ok_or("配置不存在")?;
        (profile, s.settings.core_path.clone())
    };

    #[cfg(target_os = "android")]
    let _ = &core_path;

    #[cfg(target_os = "android")]
    {
        crate::engine::start_android(&app, &state.engine, &profile).await?;
        sync_tray_toggle(&app, true);
        if let Ok(mut s) = state.store.lock() {
            s.settings.last_profile_id = Some(profile_id);
            s.save_settings();
        }
        let mut e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
        return Ok(e.status(&app));
    }

    #[cfg(not(target_os = "android"))]
    {
        // Linux 首次连接时通过 pkexec 安装 CAP_NET_ADMIN；之后的连接直接启动内核。
        let core_path = prepare_core(&app, &core_path, profile.no_tun)?;
        let mut e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
        e.start(&app, &profile, &core_path)?;
        sync_tray_toggle(&app, true);

        if let Ok(mut s) = state.store.lock() {
            s.settings.last_profile_id = Some(profile_id);
            s.save_settings();
        }

        Ok(e.status(&app))
    }
}

#[tauri::command]
pub async fn engine_stop(app: AppHandle, state: State<'_, AppState>) -> Result<EngineStatus, String> {
    let mut e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
    e.stop(&app, "手动断开");
    sync_tray_toggle(&app, false);
    Ok(e.status(&app))
}

#[tauri::command]
pub async fn engine_status(app: AppHandle, state: State<'_, AppState>) -> Result<EngineStatus, String> {
    #[cfg(not(target_os = "android"))]
    let was_running = state
        .engine
        .lock()
        .map(|e| e.is_running(&app))
        .unwrap_or(false);
    let mut e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
    let mut status = e.status(&app);
    #[cfg(not(target_os = "android"))]
    if was_running && !status.running {
        drop(e);
        sync_tray_toggle(&app, false);
    }
    // 日志已通过 engine-log 事件实时推送，2 秒轮询不必重复传输整份日志
    status.logs.clear();
    Ok(status)
}

#[tauri::command]
pub fn engine_clear_logs(state: State<'_, AppState>) -> Result<(), String> {
    let e = state.engine.lock().map_err(|_| "读取内核状态失败")?;
    e.clear_logs();
    Ok(())
}

#[cfg(windows)]
#[tauri::command]
pub fn set_autostart(enabled: bool) -> Result<bool, String> {
    use std::os::windows::process::CommandExt;

    if enabled {
        if !elevate::is_elevated() {
            return Err(
                "创建开机自启需要管理员权限，请先点顶部提示条里的「以管理员身份重启」".into(),
            );
        }

        let exe = std::env::current_exe().map_err(|e| format!("获取程序路径失败：{e}"))?;
        let mut cmd = Command::new("schtasks");
        cmd.raw_arg(format!(
            "/Create /TN {TASK_NAME} /TR \"\\\"{}\\\" --autostart\" /SC ONLOGON /RL HIGHEST /F",
            exe.display()
        ));
        no_window(&mut cmd);
        let output = cmd
            .output()
            .map_err(|e| format!("调用 schtasks 失败：{e}"))?;
        if !output.status.success() {
            return Err(format!(
                "创建计划任务失败：{}",
                String::from_utf8_lossy(&output.stderr).trim()
            ));
        }
    } else {
        let mut cmd = Command::new("schtasks");
        cmd.args(["/Delete", "/TN", TASK_NAME, "/F"]);
        no_window(&mut cmd);
        let output = cmd
            .output()
            .map_err(|e| format!("调用 schtasks 失败：{e}"))?;
        if !output.status.success() && autostart_enabled() {
            return Err(format!(
                "删除计划任务失败（需要管理员权限）：{}",
                String::from_utf8_lossy(&output.stderr).trim()
            ));
        }
    }

    Ok(autostart_enabled())
}

#[cfg(target_os = "linux")]
#[tauri::command]
pub fn set_autostart(enabled: bool) -> Result<bool, String> {
    let path = autostart_desktop_path().ok_or("无法确定 Linux 自启动目录")?;
    if enabled {
        let exe = std::env::var_os("APPIMAGE")
            .map(std::path::PathBuf::from)
            .or_else(|| std::env::current_exe().ok())
            .ok_or("获取程序路径失败")?;
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent).map_err(|e| format!("创建自启动目录失败：{e}"))?;
        }
        let exec = exe.to_string_lossy();
        let content = format!(
            r#"[Desktop Entry]
Type=Application
Name=hppet
Comment=EasyTier 组网客户端
Exec="{exec}" --autostart
Terminal=false
X-GNOME-Autostart-enabled=true
"#
        );
        std::fs::write(&path, content).map_err(|e| format!("写入自启动文件失败：{e}"))?;
    } else if path.exists() {
        std::fs::remove_file(&path).map_err(|e| format!("删除自启动文件失败：{e}"))?;
    }
    Ok(autostart_enabled())
}

#[cfg(not(any(windows, target_os = "linux")))]
#[tauri::command]
pub fn set_autostart(_enabled: bool) -> Result<bool, String> {
    Ok(false)
}

#[tauri::command]
pub fn relaunch_admin(app: AppHandle) -> Result<(), String> {
    #[cfg(debug_assertions)]
    {
        let _ = &app;
        return Err(
            "开发模式（npm run tauri dev）无法自动提权重启：重启后旧进程退出会带走 vite，窗口会白屏。请使用打包后的程序，或手动以管理员/root 身份运行调试程序"
                .into(),
        );
    }

    #[cfg(not(debug_assertions))]
    {
        elevate::relaunch_as_admin()?;
        let handle = app.clone();
        std::thread::spawn(move || {
            std::thread::sleep(std::time::Duration::from_millis(900));
            handle.exit(0);
        });
        Ok(())
    }
}

#[tauri::command]
pub async fn fetch_monitor_nodes(
    state: State<'_, AppState>,
) -> Result<Vec<MonitorGroup>, String> {
    monitor::fetch_nodes(&state.http).await
}

#[derive(serde::Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct PeerInfo {
    pub id: String,
    pub ipv4: String,
    pub cidr: String,
    pub hostname: String,
    pub cost: String,
    pub lat_ms: String,
    pub loss_rate: String,
    pub rx_bytes: String,
    pub tx_bytes: String,
    pub tunnel_proto: String,
    pub nat_type: String,
    pub version: String,
}

fn text_field(value: &serde_json::Value, key: &str) -> String {
    match value.get(key) {
        Some(serde_json::Value::String(s)) => s.clone(),
        Some(serde_json::Value::Number(n)) => n.to_string(),
        _ => String::new(),
    }
}

#[tauri::command]
pub async fn fetch_peers(app: AppHandle, state: State<'_, AppState>) -> Result<Vec<PeerInfo>, String> {
    #[cfg(target_os = "android")]
    {
        let _ = &state;
        crate::vpn::peers(&app)
    }

    #[cfg(not(target_os = "android"))]
    {
        let _ = &app;
        fetch_peers_desktop(&state)
    }
}

#[cfg(not(target_os = "android"))]
fn fetch_peers_desktop(state: &AppState) -> Result<Vec<PeerInfo>, String> {
    let core_path = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        s.settings.core_path.clone()
    };
    if core_path.is_empty() {
        return Ok(Vec::new());
    }

    let external = state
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
        return Err(format!("当前内核目录里没有 {}，无法读取节点列表", cli_name()));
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
    let value: serde_json::Value = serde_json::from_str(text.trim())
        .map_err(|e| format!("解析节点数据失败：{e}"))?;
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

#[tauri::command]
pub async fn kernel_list(
    state: State<'_, AppState>,
) -> Result<Vec<kernel::KernelRelease>, String> {
    let engines = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        s.engines_dir()
    };
    kernel::list(&state.http, &engines).await
}

#[tauri::command]
pub async fn kernel_download(
    state: State<'_, AppState>,
    tag: String,
    url: String,
) -> Result<String, String> {
    let engines = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        s.engines_dir()
    };
    let path = kernel::download(&state.http, &engines, &tag, &url).await?;

    if let Ok(mut s) = state.store.lock() {
        s.settings.core_path = path.clone();
        s.save_settings();
    }

    Ok(path)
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
    target: std::path::PathBuf,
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
    let old_core = std::path::PathBuf::from(&s.settings.core_path);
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

fn ensure_kernel_dir_change_allowed(
    app: &AppHandle,
    state: &State<'_, AppState>,
) -> Result<(), String> {
    if let Ok(engine) = state.engine.lock() {
        if engine.is_running(app) {
            return Err("组网运行中，请先断开连接再更换内核目录".into());
        }
    }
    Ok(())
}

/// 切换桌面端内核下载目录，并把已下载的内核版本迁移到新目录。
#[tauri::command]
pub fn kernel_dir_set(
    app: AppHandle,
    state: State<'_, AppState>,
    dir: String,
) -> Result<KernelDirResult, String> {
    let text = dir.trim();
    if text.is_empty() {
        return Err("内核目录不能为空".into());
    }
    ensure_kernel_dir_change_allowed(&app, &state)?;

    let target = std::path::PathBuf::from(text);
    std::fs::create_dir_all(&target).map_err(|e| format!("创建内核目录失败：{e}"))?;

    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    switch_engines_dir(&mut s, target, true)
}

/// 恢复到应用数据目录下的 engines，并把已下载内核迁移回去。
#[tauri::command]
pub fn kernel_dir_reset(
    app: AppHandle,
    state: State<'_, AppState>,
) -> Result<KernelDirResult, String> {
    ensure_kernel_dir_change_allowed(&app, &state)?;

    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    let target = s.default_engines_dir();
    std::fs::create_dir_all(&target).map_err(|e| format!("创建默认内核目录失败：{e}"))?;
    switch_engines_dir(&mut s, target, false)
}


fn stop_engine_for_android_kernel(app: &AppHandle, state: &State<'_, AppState>) {
    if let Ok(mut engine) = state.engine.lock() {
        engine.stop(app, "切换 EasyTier 内核");
    }
    sync_tray_toggle(app, false);
}

#[tauri::command]
pub async fn android_kernel_list(
    state: State<'_, AppState>,
) -> Result<Vec<kernel::AndroidKernelRelease>, String> {
    let (data_dir, current_version) = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        (s.dir.clone(), s.settings.android_kernel_version.clone())
    };
    kernel::list_android(&state.http, &data_dir, &current_version).await
}

#[tauri::command]
pub async fn android_kernel_install(
    app: AppHandle,
    state: State<'_, AppState>,
    version: String,
    url: String,
    sha256: String,
) -> Result<Settings, String> {
    let data_dir = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        s.dir.clone()
    };
    let path = kernel::download_android(&state.http, &data_dir, &version, &url, &sha256).await?;

    stop_engine_for_android_kernel(&app, &state);

    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    s.settings.android_kernel_path = path;
    s.settings.android_kernel_version = version;
    s.save_settings();
    Ok(s.settings.clone())
}

#[tauri::command]
pub fn android_kernel_use(
    app: AppHandle,
    state: State<'_, AppState>,
    version: String,
) -> Result<Settings, String> {
    let path = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        kernel::installed_android_path(&s.dir, &version)
    };
    if !path.is_file() {
        return Err(format!("{version} 尚未下载"));
    }

    stop_engine_for_android_kernel(&app, &state);

    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    s.settings.android_kernel_path = path.to_string_lossy().to_string();
    s.settings.android_kernel_version = version;
    s.save_settings();
    Ok(s.settings.clone())
}

/// 删除桌面端已下载的内核版本目录。
#[tauri::command]
pub fn kernel_delete(state: State<'_, AppState>, tag: String) -> Result<(), String> {
    let s = state.store.lock().map_err(|_| "读取配置失败")?;
    let dir = s.engines_dir().join(&tag);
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

/// 删除 Android 端已下载的内核版本。
#[tauri::command]
pub fn android_kernel_delete(
    state: State<'_, AppState>,
    version: String,
) -> Result<Settings, String> {
    let s = state.store.lock().map_err(|_| "读取配置失败")?;
    if s.settings.android_kernel_version == version {
        return Err("当前正在使用这个内核，先切换到其他版本再删除".into());
    }
    let dir = s.dir.join("kernels").join(&version);
    if dir.is_dir() {
        std::fs::remove_dir_all(&dir).map_err(|e| format!("删除内核失败：{e}"))?;
    }
    s.save_settings();
    Ok(s.settings.clone())
}

#[tauri::command]
pub fn android_restart(app: AppHandle, state: State<'_, AppState>) -> Result<(), String> {
    #[cfg(target_os = "android")]
    {
        stop_engine_for_android_kernel(&app, &state);
        crate::vpn::restart(&app)
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = (&app, &state);
        Err("仅 Android 支持重启应用".into())
    }
}

#[tauri::command]
pub async fn probe_external_core(
    state: State<'_, AppState>,
) -> Result<probe::ExternalCore, String> {
    let result = tauri::async_runtime::spawn_blocking(probe::probe)
        .await
        .map_err(|e| e.to_string())?;
    if let Ok(mut slot) = state.external.lock() {
        *slot = Some(result.clone());
    }
    Ok(result)
}

#[tauri::command]
pub async fn kill_external_core(state: State<'_, AppState>, pid: u32) -> Result<(), String> {
    probe::kill(pid)?;
    if let Ok(mut slot) = state.external.lock() {
        *slot = None;
    }
    Ok(())
}

#[tauri::command]
pub async fn proxy_script_export(app: AppHandle, script: String, copy: bool) -> Result<bool, String> {
    #[cfg(target_os = "android")]
    {
        crate::vpn::export_script(&app, script, copy).await
    }
    #[cfg(not(target_os = "android"))]
    {
        use tauri_plugin_dialog::DialogExt;
        if copy {
            return Err("请使用系统剪贴板复制脚本".into());
        }
        let Some(file) = app.dialog().file()
            .set_title("保存代理扩展脚本")
            .set_file_name("hppet-easytier.js")
            .add_filter("JavaScript", &["js"])
            .blocking_save_file() else {
            return Ok(false);
        };
        let path = file.into_path().map_err(|e| format!("保存路径无效：{e}"))?;
        std::fs::write(path, script).map_err(|e| format!("写入脚本失败：{e}"))?;
        Ok(true)
    }
}

#[tauri::command]
pub fn profiles_export(state: State<'_, AppState>, path: String) -> Result<usize, String> {
    let profiles = {
        let s = state.store.lock().map_err(|_| "读取配置失败")?;
        s.profiles.clone()
    };
    let json = serde_json::to_string_pretty(&profiles).map_err(|e| e.to_string())?;
    std::fs::write(&path, json).map_err(|e| format!("写入文件失败：{e}"))?;
    Ok(profiles.len())
}

#[tauri::command]
pub fn profiles_import(state: State<'_, AppState>, path: String) -> Result<Vec<Profile>, String> {
    let text = std::fs::read_to_string(&path).map_err(|e| format!("读取文件失败：{e}"))?;
    let parsed: Vec<Profile> = match serde_json::from_str::<Vec<Profile>>(&text) {
        Ok(list) => list,
        Err(_) => {
            let wrapped: serde_json::Value =
                serde_json::from_str(&text).map_err(|_| "文件内容不是有效的配置 JSON")?;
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

    let mut s = state.store.lock().map_err(|_| "读取配置失败")?;
    for mut profile in parsed {
        profile.id = gen_id();
        profile.created_at = now_ms();
        s.profiles.push(profile);
    }
    s.save_profiles();
    Ok(s.profiles.clone())
}

#[tauri::command]
pub async fn desktop_update_download(
    app: AppHandle,
    state: State<'_, AppState>,
    url: String,
    version: String,
    signature: String,
) -> Result<String, String> {
    updater::download_desktop(&app, &state.http, &url, &version, &signature).await
}

#[tauri::command]
pub fn desktop_update_install(app: AppHandle, version: String) -> Result<String, String> {
    updater::install_desktop(&app, &version)
}

#[tauri::command]
pub fn restart_app(app: AppHandle, state: State<'_, AppState>) -> Result<(), String> {
    if let Ok(mut engine) = state.engine.lock() {
        engine.stop(&app, "更新重启");
    }
    updater::restart_desktop()?;
    app.exit(0);
    Ok(())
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
