use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::event::EventSink;

use crate::event::{CoreEvent, UpdateProgress};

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
    /// 桌面更新清单中的 minisign 签名（Android 更新为空）
    #[serde(default)]
    pub signature: String,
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

fn android_asset_candidates() -> Vec<&'static str> {
    // 优先下载当前 ABI 的专用包（体积约为通用包的一半），没有时再回退到通用包。
    let mut names = Vec::new();
    match std::env::consts::ARCH {
        "aarch64" => names.push("hppet-android-arm64-release.apk"),
        "x86_64" => names.push("hppet-android-x86_64-release.apk"),
        "arm" => names.push("hppet-android-armv7-release.apk"),
        "x86" => names.push("hppet-android-i686-release.apk"),
        _ => {}
    }
    names.extend([
        "hppet-android-universal-release.apk",
        "hppet-android-universal.apk",
        "Hppet-Android.apk",
        "hppet-android-release.apk",
    ]);
    names
}

/// 查询 hppet 仓库最新的 app-v* Release，并按当前 Android ABI 选择 APK。
pub async fn check_android(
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
        assets
            .iter()
            .find(|asset| asset.get("name").and_then(|v| v.as_str()) == Some(*name))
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
        signature: String::new(),
    }))
}

// ---------------------------------------------------------------------------
// 桌面端自更新清单检查：按 tauri.conf.json 的三个镜像依次拉取 latest.json，
// 选择当前平台对应的安装包与签名。
// ---------------------------------------------------------------------------

#[cfg(not(target_os = "android"))]
pub const DESKTOP_UPDATE_ENDPOINTS: [&str; 3] = [
    "https://github.com/xhaoh94/hppet/releases/latest/download/latest.json",
    "https://raw.githubusercontent.com/xhaoh94/hppet/main/updates/latest.json",
    "https://cdn.jsdelivr.net/gh/xhaoh94/hppet@main/updates/latest.json",
];

#[cfg(not(target_os = "android"))]
pub fn desktop_platform_key() -> Result<&'static str, String> {
    match (std::env::consts::OS, std::env::consts::ARCH) {
        ("windows", "x86_64") => Ok("windows-x86_64"),
        ("linux", "x86_64") => Ok("linux-x86_64"),
        (os, arch) => Err(format!("当前平台（{os}-{arch}）暂不支持自动更新")),
    }
}

#[cfg(not(target_os = "android"))]
fn parse_desktop_manifest(
    text: &str,
    current_version: &str,
    platform_key: &str,
) -> Result<Option<AppUpdate>, String> {
    let value: Value =
        serde_json::from_str(text).map_err(|e| format!("解析更新清单失败：{e}"))?;
    let version = value
        .get("version")
        .and_then(|v| v.as_str())
        .map(str::trim)
        .unwrap_or_default();
    let remote = version_parts(version).ok_or_else(|| "更新清单版本号无效".to_string())?;
    let current = version_parts(current_version).unwrap_or((0, 0, 0));
    if remote <= current {
        return Ok(None);
    }
    let platform = value
        .get("platforms")
        .and_then(|p| p.get(platform_key))
        .ok_or_else(|| "更新清单缺少当前平台的安装包".to_string())?;
    let url = platform
        .get("url")
        .and_then(|v| v.as_str())
        .map(str::trim)
        .unwrap_or_default()
        .to_string();
    let signature = platform
        .get("signature")
        .and_then(|v| v.as_str())
        .map(str::trim)
        .unwrap_or_default()
        .to_string();
    if !url.starts_with("https://") || signature.is_empty() {
        return Err("更新清单缺少有效的下载地址或签名".into());
    }
    let asset_name = url
        .rsplit('/')
        .next()
        .unwrap_or_default()
        .split('?')
        .next()
        .unwrap_or_default()
        .to_string();
    Ok(Some(AppUpdate {
        version: version.trim_start_matches('v').to_string(),
        url,
        sha256: String::new(),
        size: 0,
        notes: value
            .get("notes")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string(),
        published_at: value
            .get("pub_date")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string(),
        asset_name,
        signature,
    }))
}

/// 依次尝试各镜像拉取桌面更新清单，返回有更新时的安装包信息。
#[cfg(not(target_os = "android"))]
pub async fn check_desktop(
    client: &reqwest::Client,
    current_version: &str,
) -> Result<Option<AppUpdate>, String> {
    let platform = desktop_platform_key()?;
    let mut last_error = String::new();
    for endpoint in DESKTOP_UPDATE_ENDPOINTS {
        let response = match client
            .get(endpoint)
            .header("Accept", "application/json")
            .header("User-Agent", "hppet/0.1")
            .send()
            .await
        {
            Ok(response) if response.status().is_success() => response,
            Ok(response) => {
                last_error = format!(
                    "检查更新失败：HTTP {}（可能触发接口限流，稍后再试）",
                    response.status()
                );
                continue;
            }
            Err(error) => {
                last_error = format!("检查更新失败：{error}");
                continue;
            }
        };
        let text = match response.text().await {
            Ok(text) => text,
            Err(error) => {
                last_error = format!("读取更新清单失败：{error}");
                continue;
            }
        };
        match parse_desktop_manifest(&text, current_version, platform) {
            Ok(result) => return Ok(result),
            Err(error) => last_error = error,
        }
    }
    Err(if last_error.is_empty() {
        "暂时无法获取更新信息，请稍后重试".into()
    } else {
        last_error
    })
}

#[cfg(not(target_os = "android"))]
pub fn desktop_package_name(version: &str) -> String {
    if cfg!(windows) {
        format!("hppet-{version}-setup.exe")
    } else {
        format!("hppet-{version}.AppImage")
    }
}

#[cfg(not(target_os = "android"))]
pub fn desktop_update_dir(data_dir: &std::path::Path) -> Result<std::path::PathBuf, String> {
    let dir = data_dir.join("updates");
    std::fs::create_dir_all(&dir).map_err(|e| format!("创建更新目录失败：{e}"))?;
    Ok(dir)
}

// ---------------------------------------------------------------------------
// 桌面（Windows 安装包 / Linux AppImage）自更新：自己下载、验签、安装，
// 安装完成后由界面提示重启（Windows 安装器会自行重启应用）。
// ---------------------------------------------------------------------------

/// 更新公钥，需与 `src-tauri/tauri.conf.json` 的 `plugins.updater.pubkey` 保持一致。
#[cfg(not(target_os = "android"))]
pub const UPDATER_PUBKEY: &str = "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk6IDQzREI3QzNDQURDNEExMTgKUldRWW9jU3RQSHpiUTNJOVpqRjBmNERldUs2S1cydlJqUFB4aGZRK0ZZRkZoOTZYbmpac25aekMK";

#[cfg(not(target_os = "android"))]
pub fn appimage_path() -> Result<std::path::PathBuf, String> {
    std::env::var_os("APPIMAGE")
        .map(std::path::PathBuf::from)
        .filter(|p| p.exists())
        .ok_or_else(|| "当前不是以 AppImage 方式运行，无法自动安装".to_string())
}

#[cfg(not(target_os = "android"))]
fn updater_pubkey() -> Result<minisign_verify::PublicKey, String> {
    use base64::Engine;
    let key = UPDATER_PUBKEY.trim();
    if let Ok(public_key) = minisign_verify::PublicKey::from_base64(key) {
        return Ok(public_key);
    }
    // Tauri 配置里的公钥是 minisign 公钥文件全文的 base64（两行），
    // 需要先解码出文本再按文件格式解析。
    let decoded = base64::engine::general_purpose::STANDARD
        .decode(key.as_bytes())
        .map_err(|e| format!("更新公钥解码失败：{e}"))?;
    let text = String::from_utf8(decoded).map_err(|e| format!("更新公钥格式无效：{e}"))?;
    minisign_verify::PublicKey::decode(&text).map_err(|e| format!("更新公钥无效：{e:?}"))
}

#[cfg(not(target_os = "android"))]
fn verify_signature(path: &std::path::Path, signature: &str) -> Result<(), String> {
    use base64::Engine;
    let public_key = updater_pubkey()?;
    let decoded = base64::engine::general_purpose::STANDARD
        .decode(signature.trim().as_bytes())
        .map_err(|e| format!("更新签名解码失败：{e}"))?;
    let signature_text =
        String::from_utf8(decoded).map_err(|e| format!("更新签名格式无效：{e}"))?;
    let sig = minisign_verify::Signature::decode(&signature_text)
        .map_err(|e| format!("更新签名无效：{e:?}"))?;
    let data = std::fs::read(path).map_err(|e| format!("读取更新包失败：{e}"))?;
    // 与旧版 Tauri 更新器一致：允许旧版 minisign 非预哈希签名。
    public_key
        .verify(&data, &sig, true)
        .map_err(|e| format!("更新包签名校验失败：{e:?}"))
}

#[cfg(not(target_os = "android"))]
pub async fn download_desktop(
    http: &reqwest::Client,
    data_dir: &std::path::Path,
    url: &str,
    version: &str,
    signature: &str,
    sink: &dyn EventSink,
) -> Result<String, String> {
    use futures_util::StreamExt;
    use std::io::Write;

    if !url.starts_with("https://") {
        return Err("更新地址不是 HTTPS".into());
    }

    let dir = desktop_update_dir(data_dir)?;
    let file_name = desktop_package_name(version);
    let dest = dir.join(&file_name);
    let tmp = dir.join(format!("{file_name}.part"));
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
    sink.emit(CoreEvent::UpdateProgress(UpdateProgress {
        downloaded,
        total,
    }));

    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|e| format!("下载更新失败：{e}"))?;
        file.write_all(&chunk)
            .map_err(|e| format!("写入更新文件失败：{e}"))?;
        downloaded += chunk.len() as u64;
        sink.emit(CoreEvent::UpdateProgress(UpdateProgress {
            downloaded,
            total,
        }));
    }
    file.flush().ok();
    drop(file);

    if let Err(error) = verify_signature(&tmp, signature) {
        let _ = std::fs::remove_file(&tmp);
        return Err(error);
    }
    let _ = std::fs::remove_file(&dest);
    std::fs::rename(&tmp, &dest).map_err(|e| format!("保存更新文件失败：{e}"))?;
    Ok(dest.to_string_lossy().to_string())
}

#[cfg(not(target_os = "android"))]
pub fn install_desktop(data_dir: &std::path::Path, version: &str) -> Result<String, String> {
    let src = desktop_update_dir(data_dir)?.join(desktop_package_name(version));
    if !src.exists() {
        return Err("更新包不存在，请重新下载".into());
    }

    #[cfg(windows)]
    {
        // 与 Tauri updater 默认的 passive 模式一致：显示进度窗口，安装后重启应用。
        // 用 ShellExecuteW 启动，安装器需要管理员权限时可正常触发 UAC。
        let src_text = src.to_string_lossy();
        crate::elevate::shell_open(&src_text, "/P /UPDATE /R")?;
        Ok(src_text.into_owned())
    }

    #[cfg(not(windows))]
    {
        let target = appimage_path()?;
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
}

#[cfg(target_os = "linux")]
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

#[cfg(windows)]
pub fn restart_desktop() -> Result<(), String> {
    let exe = std::env::current_exe().map_err(|e| format!("获取程序路径失败：{e}"))?;
    let mut cmd = std::process::Command::new(exe);
    cmd.args(std::env::args().skip(1))
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null());
    cmd.spawn().map_err(|e| format!("启动新版本失败：{e}"))?;
    Ok(())
}

#[cfg(all(
    not(windows),
    not(target_os = "linux"),
    not(target_os = "android")
))]
pub fn restart_desktop() -> Result<(), String> {
    Err("当前平台不支持自动重启".into())
}

#[cfg(target_os = "android")]
pub async fn download_desktop(
    _http: &reqwest::Client,
    _data_dir: &std::path::Path,
    _url: &str,
    _version: &str,
    _signature: &str,
    _sink: &dyn EventSink,
) -> Result<String, String> {
    Err("Android 请使用应用内更新".into())
}

/// 下载 Android 更新包到应用目录，返回本地 APK 路径。
#[cfg(target_os = "android")]
pub async fn download_android(
    http: &reqwest::Client,
    data_dir: &std::path::Path,
    url: &str,
    sha256: &str,
    version: &str,
    sink: &dyn EventSink,
) -> Result<String, String> {
    use futures_util::StreamExt;
    use std::io::Write;

    if !url.starts_with("https://") {
        return Err("更新地址不是 HTTPS".into());
    }

    let dir = data_dir.join("updates");
    std::fs::create_dir_all(&dir).map_err(|e| format!("创建更新目录失败：{e}"))?;
    let file_name = format!("hppet-{version}.apk");
    let dest = dir.join(&file_name);
    let tmp = dir.join(format!("{file_name}.part"));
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
    sink.emit(CoreEvent::UpdateProgress(UpdateProgress {
        downloaded,
        total,
    }));

    while let Some(chunk) = stream.next().await {
        let chunk = chunk.map_err(|e| format!("下载更新失败：{e}"))?;
        file.write_all(&chunk)
            .map_err(|e| format!("写入更新文件失败：{e}"))?;
        downloaded += chunk.len() as u64;
        sink.emit(CoreEvent::UpdateProgress(UpdateProgress {
            downloaded,
            total,
        }));
    }
    file.flush().ok();
    drop(file);

    if !sha256.trim().is_empty() {
        let actual = sha256_file(&tmp)?;
        if !actual.eq_ignore_ascii_case(sha256.trim()) {
            let _ = std::fs::remove_file(&tmp);
            return Err("更新包校验失败，请重新下载".into());
        }
    }

    let _ = std::fs::remove_file(&dest);
    std::fs::rename(&tmp, &dest).map_err(|e| format!("保存更新包失败：{e}"))?;
    Ok(dest.to_string_lossy().to_string())
}

#[cfg(target_os = "android")]
fn sha256_file(path: &std::path::Path) -> Result<String, String> {
    use sha2::{Digest, Sha256};
    use std::io::Read;

    let mut file = std::fs::File::open(path).map_err(|e| format!("读取更新包失败：{e}"))?;
    let mut hasher = Sha256::new();
    let mut buffer = [0u8; 64 * 1024];
    loop {
        let read = file
            .read(&mut buffer)
            .map_err(|e| format!("读取更新包失败：{e}"))?;
        if read == 0 {
            break;
        }
        hasher.update(&buffer[..read]);
    }
    Ok(format!("{:x}", hasher.finalize()))
}

#[cfg(target_os = "android")]
pub fn install_desktop(_data_dir: &std::path::Path, _version: &str) -> Result<String, String> {
    Err("Android 请使用应用内更新".into())
}

#[cfg(target_os = "android")]
pub fn restart_desktop() -> Result<(), String> {
    Err("Android 请使用应用内更新".into())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_versions_and_prerelease_suffixes() {
        assert_eq!(version_parts("v1.2.3"), Some((1, 2, 3)));
        assert_eq!(version_parts("0.1.16-rc.1"), Some((0, 1, 16)));
        assert_eq!(version_parts("bad"), None);
    }

    #[cfg(not(target_os = "android"))]
    #[test]
    fn picks_desktop_update_from_manifest() {
        let manifest = r#"{
            "version": "0.1.17",
            "notes": "bug fixes",
            "pub_date": "2026-12-16T03:26:06Z",
            "platforms": {
                "windows-x86_64": { "signature": "sig-win", "url": "https://example.com/hppet-windows-x64-setup.exe" },
                "linux-x86_64": { "signature": "sig-linux", "url": "https://example.com/hppet-linux-x86_64.AppImage" }
            }
        }"#;
        let update = parse_desktop_manifest(manifest, "0.1.16", "linux-x86_64")
            .unwrap()
            .expect("应有更新");
        assert_eq!(update.version, "0.1.17");
        assert_eq!(update.signature, "sig-linux");
        assert_eq!(update.asset_name, "hppet-linux-x86_64.AppImage");
        assert_eq!(update.notes, "bug fixes");
        assert!(parse_desktop_manifest(manifest, "0.1.17", "linux-x86_64")
            .unwrap()
            .is_none());
        assert!(parse_desktop_manifest(manifest, "0.1.16", "darwin-aarch64").is_err());

        let invalid = r#"{"version":"0.1.17","platforms":{"linux-x86_64":{"signature":"","url":"http://x"}}}"#;
        assert!(parse_desktop_manifest(invalid, "0.1.16", "linux-x86_64").is_err());
    }

    #[cfg(not(target_os = "android"))]
    #[test]
    fn parses_updater_public_key_and_rejects_invalid_signature() {
        assert!(updater_pubkey().is_ok(), "内置更新公钥应可解析");

        let path = std::env::temp_dir().join(format!("hppet-sig-test-{}", std::process::id()));
        std::fs::write(&path, b"payload").unwrap();
        let error = verify_signature(&path, "not-base64!").unwrap_err();
        assert!(error.contains("更新签名解码失败"), "{error}");
        let error = verify_signature(&path, "Z2FyYmFnZQ==").unwrap_err();
        assert!(error.contains("更新签名无效"), "{error}");
        let error = verify_signature(&path, "").unwrap_err();
        assert!(error.contains("更新签名"), "{error}");

        // 仓库里已发布的更新清单签名来自 Tauri CLI（base64 包装的 minisign 签名文本），
        // 用占位文件验签应能成功解析签名并走到密码学校验失败，证明格式兼容。
        let manifest_path =
            std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../../updates/latest.json");
        if let Ok(text) = std::fs::read_to_string(&manifest_path)
            && let Ok(value) = serde_json::from_str::<Value>(&text)
            && let Some(signature) = value
                .get("platforms")
                .and_then(|platforms| platforms.get(desktop_platform_key().unwrap()))
                .and_then(|platform| platform.get("signature"))
                .and_then(|signature| signature.as_str())
        {
            let error = verify_signature(&path, signature).unwrap_err();
            assert!(error.contains("更新包签名校验失败"), "{error}");
        }
        std::fs::remove_file(&path).ok();
    }

    #[cfg(not(target_os = "android"))]
    #[test]
    fn install_desktop_reports_missing_package() {
        let dir = std::env::temp_dir().join(format!(
            "hppet-update-missing-{}",
            std::process::id()
        ));
        let error = install_desktop(&dir, "9.9.9").unwrap_err();
        assert!(error.contains("更新包不存在"), "{error}");
        std::fs::remove_dir_all(&dir).ok();
    }
}
