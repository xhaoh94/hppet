use serde::{Deserialize, Serialize};
#[cfg(target_os = "android")]
use serde_json::Value;

#[cfg(target_os = "android")]
use tauri::plugin::{Builder, PluginHandle, TauriPlugin};
#[cfg(target_os = "android")]
use tauri::{AppHandle, Manager, Runtime, Wry};

#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct AppUpdate {
    pub version: String,
    pub url: String,
    pub sha256: String,
    pub size: u64,
    pub notes: String,
    pub published_at: String,
    pub asset_name: String,
}

#[derive(Serialize, Deserialize, Clone, Debug, Default)]
#[serde(rename_all = "camelCase")]
pub struct AndroidUpdateStatus {
    #[serde(default)]
    pub status: String,
    #[serde(default)]
    pub progress: i32,
    #[serde(default)]
    pub downloaded_bytes: i64,
    #[serde(default)]
    pub total_bytes: i64,
    #[serde(default)]
    pub error_code: Option<String>,
}

#[derive(Serialize, Deserialize, Clone, Debug, Default)]
#[serde(rename_all = "camelCase")]
pub struct AndroidInstallResult {
    #[serde(default)]
    pub status: String,
}

#[derive(Serialize, Deserialize, Clone, Debug, Default)]
#[serde(rename_all = "camelCase")]
pub struct AndroidPermissionResult {
    #[serde(default)]
    pub opened: bool,
    #[serde(default)]
    pub granted: bool,
}

#[cfg(target_os = "android")]
fn version_parts(version: &str) -> Option<(u32, u32, u32)> {
    let core = version
        .trim()
        .trim_start_matches('v')
        .split(['-', '+'])
        .next()?;
    let mut parts = core.split('.');
    let major = parts.next()?.parse::<u32>().ok()?;
    let minor = parts.next()?.parse::<u32>().ok()?;
    let patch = parts.next().and_then(|v| v.parse::<u32>().ok()).unwrap_or(0);
    Some((major, minor, patch))
}

#[cfg(target_os = "android")]
fn android_asset_candidates() -> Vec<&'static str> {
    let mut names = vec![
        "hppet-android-universal-release.apk",
        "hppet-android-universal.apk",
        "Hppet-Android.apk",
        "hppet-android-release.apk",
    ];
    match std::env::consts::ARCH {
        "aarch64" => names.push("hppet-android-arm64-release.apk"),
        "x86_64" => names.push("hppet-android-x86_64-release.apk"),
        "arm" => names.push("hppet-android-armv7-release.apk"),
        "x86" => names.push("hppet-android-i686-release.apk"),
        _ => {}
    }
    names
}

/// 查询 hppet 仓库最新的 app-v* Release，并按当前 Android ABI 选择 APK。
#[cfg(target_os = "android")]
pub async fn check(
    client: &reqwest::Client,
    current_version: &str,
) -> Result<Option<AppUpdate>, String> {
    let response = client
        .get("https://api.github.com/repos/xhaoh94/hppet/releases?per_page=100")
        .header("Accept", "application/vnd.github+json")
        .header("User-Agent", "hppet/0.1")
        .send()
        .await
        .map_err(|e| format!("检查更新失败：{e}"))?;

    if !response.status().is_success() {
        return Err(format!(
            "GitHub 返回 {}（可能触发了接口限流，稍后再试）",
            response.status()
        ));
    }

    let releases = response
        .json::<Vec<Value>>()
        .await
        .map_err(|e| format!("解析更新信息失败：{e}"))?;

    let current = version_parts(current_version).unwrap_or((0, 0, 0));
    let mut best: Option<((u32, u32, u32), String, Value)> = None;

    for release in releases {
        if release
            .get("prerelease")
            .and_then(|v| v.as_bool())
            .unwrap_or(false)
        {
            continue;
        }
        let Some(tag) = release.get("tag_name").and_then(|v| v.as_str()) else {
            continue;
        };
        let Some(version) = tag.strip_prefix("app-v") else {
            continue;
        };
        let Some(parts) = version_parts(version) else {
            continue;
        };
        if parts <= current {
            continue;
        }
        if best
            .as_ref()
            .map(|(best_parts, _, _)| parts > *best_parts)
            .unwrap_or(true)
        {
            best = Some((parts, version.to_string(), release));
        }
    }

    let Some((_, version, release)) = best else {
        return Ok(None);
    };

    let assets = release
        .get("assets")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();
    let candidate_names = android_asset_candidates();
    let Some(asset) = candidate_names.iter().find_map(|name| {
        assets.iter().find(|asset| {
            asset.get("name").and_then(|v| v.as_str()) == Some(*name)
        })
    }) else {
        return Err("最新版本没有适合当前设备的 Android 安装包".into());
    };

    let asset_name = asset
        .get("name")
        .and_then(|v| v.as_str())
        .unwrap_or_default()
        .to_string();
    let url = asset
        .get("browser_download_url")
        .and_then(|v| v.as_str())
        .unwrap_or_default()
        .to_string();
    let digest = asset
        .get("digest")
        .and_then(|v| v.as_str())
        .unwrap_or_default()
        .trim()
        .strip_prefix("sha256:")
        .unwrap_or_default()
        .to_lowercase();
    if !url.starts_with("https://") || digest.len() != 64 {
        return Err("更新包缺少有效的下载地址或校验值".into());
    }

    Ok(Some(AppUpdate {
        version,
        url,
        sha256: digest,
        size: asset.get("size").and_then(|v| v.as_u64()).unwrap_or(0),
        notes: release
            .get("body")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string(),
        published_at: release
            .get("published_at")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string(),
        asset_name,
    }))
}

#[cfg(target_os = "android")]
pub struct AndroidUpdaterHandle<R: Runtime> {
    handle: PluginHandle<R>,
}

#[cfg(target_os = "android")]
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new("hppet-updater")
        .setup(|app, api| {
            let handle = api.register_android_plugin(
                "com.ylk.hppet.updater",
                "HppetUpdaterPlugin",
            )?;
            app.manage(AndroidUpdaterHandle::<R> { handle });
            Ok(())
        })
        .build()
}

#[cfg(target_os = "android")]
fn handle(app: &AppHandle) -> Result<tauri::State<'_, AndroidUpdaterHandle<Wry>>, String> {
    app.try_state::<AndroidUpdaterHandle<Wry>>()
        .ok_or_else(|| "更新插件尚未初始化".to_string())
}

#[cfg(target_os = "android")]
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

#[cfg(target_os = "android")]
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

#[cfg(target_os = "android")]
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

#[cfg(target_os = "android")]
pub fn request_install_permission(app: &AppHandle) -> Result<AndroidPermissionResult, String> {
    let handle = handle(app)?;
    handle
        .handle
        .run_mobile_plugin("requestInstallPermission", serde_json::json!({}))
        .map_err(|e| format!("请求安装权限失败：{e}"))
}

// ---------------------------------------------------------------------------
// 桌面（AppImage）自更新：自己下载、验签、替换，安装完成后由前端提示重启。
// Tauri plugin updater 的 install() 在 Linux 上替换文件后直接退出进程，
// 前端拿不到结果，也无法显示“安装完成 / 重启”。
// ---------------------------------------------------------------------------

#[cfg(not(target_os = "android"))]
#[derive(serde::Serialize, Clone)]
#[serde(rename_all = "camelCase")]
pub struct DesktopUpdateProgress {
    pub downloaded: u64,
    pub total: u64,
}

#[cfg(not(target_os = "android"))]
pub fn appimage_path() -> Result<std::path::PathBuf, String> {
    std::env::var_os("APPIMAGE")
        .map(std::path::PathBuf::from)
        .filter(|p| p.exists())
        .ok_or_else(|| "当前不是以 AppImage 方式运行，无法自动安装".to_string())
}

#[cfg(not(target_os = "android"))]
fn updater_pubkey() -> Result<String, String> {
    const CONF: &str = include_str!("../tauri.conf.json");
    let value: serde_json::Value =
        serde_json::from_str(CONF).map_err(|e| format!("读取更新配置失败：{e}"))?;
    value["plugins"]["updater"]["pubkey"]
        .as_str()
        .map(str::to_string)
        .ok_or_else(|| "缺少更新公钥".to_string())
}

#[cfg(not(target_os = "android"))]
fn update_dir(app: &tauri::AppHandle) -> Result<std::path::PathBuf, String> {
    use tauri::Manager;
    let dir = app
        .path()
        .app_data_dir()
        .map_err(|e| format!("定位数据目录失败：{e}"))?
        .join("updates");
    std::fs::create_dir_all(&dir).map_err(|e| format!("创建更新目录失败：{e}"))?;
    Ok(dir)
}

#[cfg(not(target_os = "android"))]
fn verify_signature(path: &std::path::Path, signature: &str) -> Result<(), String> {
    use base64::Engine;
    let key = updater_pubkey()?;
    let public_key = minisign_verify::PublicKey::from_base64(key.trim())
        .map_err(|e| format!("更新公钥无效：{e:?}"))?;
    let decoded = base64::engine::general_purpose::STANDARD
        .decode(signature.trim().as_bytes())
        .map_err(|e| format!("更新签名解码失败：{e}"))?;
    let signature_text =
        String::from_utf8(decoded).map_err(|e| format!("更新签名格式无效：{e}"))?;
    let sig = minisign_verify::Signature::decode(&signature_text)
        .map_err(|e| format!("更新签名无效：{e:?}"))?;
    let data = std::fs::read(path).map_err(|e| format!("读取更新包失败：{e}"))?;
    public_key
        .verify(&data, &sig, false)
        .map_err(|e| format!("更新包签名校验失败：{e:?}"))
}

#[cfg(not(target_os = "android"))]
pub async fn download_desktop(
    app: &tauri::AppHandle,
    http: &reqwest::Client,
    url: &str,
    version: &str,
    signature: &str,
) -> Result<String, String> {
    use futures_util::StreamExt;
    use std::io::Write;
    use tauri::Emitter;

    if !url.starts_with("https://") {
        return Err("更新地址不是 HTTPS".into());
    }

    let dir = update_dir(app)?;
    let dest = dir.join(format!("hppet-{version}.AppImage"));
    let tmp = dir.join(format!("hppet-{version}.AppImage.part"));
    let _ = std::fs::remove_file(&tmp);

    let response = http
        .get(url)
        .send()
        .await
        .map_err(|e| format!("下载更新失败：{e}"))?;
    if !response.status().is_success() {
        return Err(format!("下载更新失败：HTTP {}", response.status()));
    }

    let total = response.content_length().unwrap_or(0);
    let mut file = std::fs::File::create(&tmp).map_err(|e| format!("创建更新文件失败：{e}"))?;
    let mut downloaded: u64 = 0;
    let mut stream = response.bytes_stream();
    let _ = app.emit("update-progress", DesktopUpdateProgress { downloaded, total });

    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|e| format!("下载更新失败：{e}"))?;
        file.write_all(&chunk)
            .map_err(|e| format!("写入更新文件失败：{e}"))?;
        downloaded += chunk.len() as u64;
        let _ = app.emit("update-progress", DesktopUpdateProgress { downloaded, total });
    }
    file.flush().ok();
    drop(file);

    verify_signature(&tmp, signature)?;
    let _ = std::fs::remove_file(&dest);
    std::fs::rename(&tmp, &dest).map_err(|e| format!("保存更新文件失败：{e}"))?;
    Ok(dest.to_string_lossy().to_string())
}

#[cfg(not(target_os = "android"))]
pub fn install_desktop(app: &tauri::AppHandle, version: &str) -> Result<String, String> {
    let target = appimage_path()?;
    let src = update_dir(app)?.join(format!("hppet-{version}.AppImage"));
    if !src.exists() {
        return Err("更新包不存在，请重新下载".into());
    }

    let backup = std::path::PathBuf::from(format!("{}.bak", target.to_string_lossy()));
    let staging = std::path::PathBuf::from(format!("{}.new", target.to_string_lossy()));
    let _ = std::fs::remove_file(&staging);
    std::fs::copy(&src, &staging).map_err(|e| format!("写入新版本失败：{e}"))?;

    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&staging, std::fs::Permissions::from_mode(0o755))
            .map_err(|e| format!("设置执行权限失败：{e}"))?;
    }

    let _ = std::fs::remove_file(&backup);
    let _ = std::fs::copy(&target, &backup);
    std::fs::rename(&staging, &target).map_err(|e| format!("替换 AppImage 失败：{e}"))?;
    Ok(target.to_string_lossy().to_string())
}

#[cfg(not(target_os = "android"))]
pub fn restart_desktop() -> Result<(), String> {
    let target = appimage_path()?;
    std::process::Command::new(&target)
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .spawn()
        .map_err(|e| format!("启动新版本失败：{e}"))?;
    Ok(())
}

#[cfg(target_os = "android")]
pub async fn download_desktop(
    _app: &tauri::AppHandle,
    _http: &reqwest::Client,
    _url: &str,
    _version: &str,
    _signature: &str,
) -> Result<String, String> {
    Err("Android 请使用应用内更新".into())
}

#[cfg(target_os = "android")]
pub fn install_desktop(_app: &tauri::AppHandle, _version: &str) -> Result<String, String> {
    Err("Android 请使用应用内更新".into())
}

#[cfg(target_os = "android")]
pub fn restart_desktop() -> Result<(), String> {
    Err("Android 请使用应用内更新".into())
}
