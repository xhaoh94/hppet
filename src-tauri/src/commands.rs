use tauri::{AppHandle, State};

use hppet_core::{
    app::{AppCore, KernelDirResult},
    autostart, kernel,
    models::{Bootstrap, EngineStatus, PeerInfo, Profile, Settings},
    monitor::MonitorGroup,
    probe, update,
};

use crate::sync_tray_toggle;

pub type AppState = AppCore;

#[tauri::command]
pub fn app_bootstrap(_app: AppHandle, state: State<'_, AppState>) -> Result<Bootstrap, String> {
    state.bootstrap(env!("CARGO_PKG_VERSION"))
}

#[tauri::command]
pub async fn app_update_check(
    app: AppHandle,
    state: State<'_, AppState>,
) -> Result<Option<update::AppUpdate>, String> {
    #[cfg(target_os = "android")]
    {
        let current_version = app.package_info().version.to_string();
        update::check_android(&state.http, &current_version).await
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
) -> Result<update::AndroidUpdateStatus, String> {
    #[cfg(target_os = "android")]
    {
        crate::updater::start_download(&app, &url, &sha256)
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
) -> Result<update::AndroidUpdateStatus, String> {
    #[cfg(target_os = "android")]
    {
        crate::updater::status(&app, &sha256)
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
) -> Result<update::AndroidInstallResult, String> {
    #[cfg(target_os = "android")]
    {
        crate::updater::install(&app, &sha256)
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
) -> Result<update::AndroidPermissionResult, String> {
    #[cfg(target_os = "android")]
    {
        crate::updater::request_install_permission(&app)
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
    profile: Profile,
) -> Result<Vec<Profile>, String> {
    state.profile_save(profile)
}

#[tauri::command]
pub fn profile_delete(
    state: State<'_, AppState>,
    profile_id: String,
) -> Result<Vec<Profile>, String> {
    state.profile_delete(&profile_id)
}

/// 按前端拖拽后的 id 顺序重排配置卡片，未列出的保持原相对顺序。
#[tauri::command]
pub fn profile_reorder(
    state: State<'_, AppState>,
    ids: Vec<String>,
) -> Result<Vec<Profile>, String> {
    state.profile_reorder(&ids)
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_service_status(state: State<'_, AppState>) -> Result<serde_json::Value, String> {
    state.vpn().service_status()
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_service_status() -> Result<serde_json::Value, String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_install_service(state: State<'_, AppState>) -> Result<serde_json::Value, String> {
    state.vpn().install_service()
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_install_service() -> Result<serde_json::Value, String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_uninstall_service(state: State<'_, AppState>) -> Result<serde_json::Value, String> {
    state.vpn().uninstall_service()
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_uninstall_service() -> Result<serde_json::Value, String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[cfg(target_os = "android")]
#[tauri::command]
pub fn vpn_restart_service(state: State<'_, AppState>) -> Result<(), String> {
    state.vpn().restart_service()
}

#[cfg(not(target_os = "android"))]
#[tauri::command]
pub fn vpn_restart_service() -> Result<(), String> {
    Err("仅 Android 支持独立 VPN 服务组件".into())
}

#[tauri::command]
pub fn settings_save(
    state: State<'_, AppState>,
    patch: serde_json::Value,
) -> Result<Settings, String> {
    state.settings_save(patch)
}

#[tauri::command]
pub async fn engine_start(
    app: AppHandle,
    state: State<'_, AppState>,
    profile_id: String,
) -> Result<EngineStatus, String> {
    let status = state.engine_start(&profile_id).await?;
    sync_tray_toggle(&app, true);
    Ok(status)
}

#[tauri::command]
pub async fn engine_stop(
    app: AppHandle,
    state: State<'_, AppState>,
) -> Result<EngineStatus, String> {
    let status = state.engine_stop()?;
    sync_tray_toggle(&app, false);
    Ok(status)
}

#[tauri::command]
pub async fn engine_status(
    app: AppHandle,
    state: State<'_, AppState>,
) -> Result<EngineStatus, String> {
    #[cfg(not(target_os = "android"))]
    let was_running = state.is_engine_running();
    let status = state.engine_status()?;
    #[cfg(not(target_os = "android"))]
    if was_running && !status.running {
        sync_tray_toggle(&app, false);
    }
    #[cfg(target_os = "android")]
    let _ = &app;
    Ok(status)
}

#[tauri::command]
pub fn engine_clear_logs(state: State<'_, AppState>) -> Result<(), String> {
    state.engine_clear_logs()
}

#[tauri::command]
pub fn set_autostart(enabled: bool) -> Result<bool, String> {
    autostart::set(enabled)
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
        hppet_core::elevate::relaunch_as_admin()?;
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
    state.fetch_monitor_nodes().await
}

#[tauri::command]
pub async fn fetch_peers(state: State<'_, AppState>) -> Result<Vec<PeerInfo>, String> {
    state.fetch_peers().await
}

#[tauri::command]
pub async fn kernel_list(
    state: State<'_, AppState>,
) -> Result<Vec<kernel::KernelRelease>, String> {
    state.kernel_list().await
}

#[tauri::command]
pub async fn kernel_download(
    state: State<'_, AppState>,
    tag: String,
    url: String,
) -> Result<String, String> {
    state.kernel_download(&tag, &url).await
}

/// 切换桌面端内核下载目录，并把已下载的内核版本迁移到新目录。
#[tauri::command]
pub fn kernel_dir_set(
    state: State<'_, AppState>,
    dir: String,
) -> Result<KernelDirResult, String> {
    state.kernel_dir_set(&dir)
}

/// 恢复到应用数据目录下的 engines，并把已下载内核迁移回去。
#[tauri::command]
pub fn kernel_dir_reset(state: State<'_, AppState>) -> Result<KernelDirResult, String> {
    state.kernel_dir_reset()
}

#[tauri::command]
pub async fn android_kernel_list(
    state: State<'_, AppState>,
) -> Result<Vec<kernel::AndroidKernelRelease>, String> {
    state.android_kernel_list().await
}

#[tauri::command]
pub async fn android_kernel_install(
    app: AppHandle,
    state: State<'_, AppState>,
    version: String,
    url: String,
    sha256: String,
) -> Result<Settings, String> {
    let settings = state
        .android_kernel_install(&version, &url, &sha256)
        .await?;
    sync_tray_toggle(&app, false);
    Ok(settings)
}

#[tauri::command]
pub fn android_kernel_use(
    app: AppHandle,
    state: State<'_, AppState>,
    version: String,
) -> Result<Settings, String> {
    let settings = state.android_kernel_use(&version)?;
    sync_tray_toggle(&app, false);
    Ok(settings)
}

/// 删除桌面端已下载的内核版本目录。
#[tauri::command]
pub fn kernel_delete(state: State<'_, AppState>, tag: String) -> Result<(), String> {
    state.kernel_delete(&tag)
}

/// 删除 Android 端已下载的内核版本。
#[tauri::command]
pub fn android_kernel_delete(
    state: State<'_, AppState>,
    version: String,
) -> Result<Settings, String> {
    state.android_kernel_delete(&version)
}

#[tauri::command]
pub fn android_restart(app: AppHandle, state: State<'_, AppState>) -> Result<(), String> {
    #[cfg(target_os = "android")]
    {
        let result = state.android_restart();
        sync_tray_toggle(&app, false);
        result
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
    Ok(state.set_external_core(result))
}

#[tauri::command]
pub async fn kill_external_core(state: State<'_, AppState>, pid: u32) -> Result<(), String> {
    state.kill_external_core(pid)
}

#[tauri::command]
pub async fn proxy_script_export(
    app: AppHandle,
    state: State<'_, AppState>,
    script: String,
    copy: bool,
) -> Result<bool, String> {
    #[cfg(target_os = "android")]
    {
        let _ = &app;
        state.vpn().export_script(&script, copy).await
    }
    #[cfg(not(target_os = "android"))]
    {
        use tauri_plugin_dialog::DialogExt;
        let _ = &state;
        if copy {
            return Err("请使用系统剪贴板复制脚本".into());
        }
        let Some(file) = app
            .dialog()
            .file()
            .set_title("保存代理扩展脚本")
            .set_file_name("hppet-easytier.js")
            .add_filter("JavaScript", &["js"])
            .blocking_save_file()
        else {
            return Ok(false);
        };
        let path = file
            .into_path()
            .map_err(|e| format!("保存路径无效：{e}"))?;
        std::fs::write(path, script).map_err(|e| format!("写入脚本失败：{e}"))?;
        Ok(true)
    }
}

#[tauri::command]
pub fn profiles_export(state: State<'_, AppState>, path: String) -> Result<usize, String> {
    state.profiles_export(&path)
}

#[tauri::command]
pub fn profiles_import(state: State<'_, AppState>, path: String) -> Result<Vec<Profile>, String> {
    state.profiles_import(&path)
}

#[tauri::command]
pub async fn desktop_update_download(
    state: State<'_, AppState>,
    url: String,
    version: String,
    signature: String,
) -> Result<String, String> {
    state
        .desktop_update_download(&url, &version, &signature)
        .await
}

#[tauri::command]
pub fn desktop_update_install(
    state: State<'_, AppState>,
    version: String,
) -> Result<String, String> {
    state.desktop_update_install(&version)
}

#[tauri::command]
pub fn restart_app(app: AppHandle, state: State<'_, AppState>) -> Result<(), String> {
    state.restart_after_update()?;
    app.exit(0);
    Ok(())
}
