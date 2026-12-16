#![cfg(target_os = "android")]

use hppet_core::update::{AndroidInstallResult, AndroidPermissionResult, AndroidUpdateStatus};
use tauri::plugin::{Builder, PluginHandle, TauriPlugin};
use tauri::{AppHandle, Manager, Runtime, Wry};

/// 旧 Android 更新插件桥接；检查逻辑与数据结构已迁入 `hppet_core::update`。
pub struct AndroidUpdaterHandle<R: Runtime> {
    handle: PluginHandle<R>,
}

pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new("hppet-updater")
        .setup(|app, api| {
            let handle = api.register_android_plugin("com.ylk.hppet.updater", "HppetUpdaterPlugin")?;
            app.manage(AndroidUpdaterHandle::<R> { handle });
            Ok(())
        })
        .build()
}

fn handle(app: &AppHandle) -> Result<tauri::State<'_, AndroidUpdaterHandle<Wry>>, String> {
    app.try_state::<AndroidUpdaterHandle<Wry>>()
        .ok_or_else(|| "更新插件尚未初始化".to_string())
}

pub fn start_download(
    app: &AppHandle,
    url: &str,
    sha256: &str,
) -> Result<AndroidUpdateStatus, String> {
    let handle = handle(app)?;
    handle
        .handle
        .run_mobile_plugin(
            "startDownload",
            serde_json::json!({ "url": url, "sha256": sha256 }),
        )
        .map_err(|e| format!("启动更新下载失败：{e}"))
}

pub fn status(app: &AppHandle, sha256: &str) -> Result<AndroidUpdateStatus, String> {
    let handle = handle(app)?;
    handle
        .handle
        .run_mobile_plugin(
            "getUpdateStatus",
            serde_json::json!({ "sha256": sha256 }),
        )
        .map_err(|e| format!("读取更新下载状态失败：{e}"))
}

pub fn install(app: &AppHandle, sha256: &str) -> Result<AndroidInstallResult, String> {
    let handle = handle(app)?;
    handle
        .handle
        .run_mobile_plugin(
            "installDownloaded",
            serde_json::json!({ "sha256": sha256 }),
        )
        .map_err(|e| format!("打开系统安装器失败：{e}"))
}

pub fn request_install_permission(app: &AppHandle) -> Result<AndroidPermissionResult, String> {
    let handle = handle(app)?;
    handle
        .handle
        .run_mobile_plugin("requestInstallPermission", serde_json::json!({}))
        .map_err(|e| format!("请求安装权限失败：{e}"))
}
