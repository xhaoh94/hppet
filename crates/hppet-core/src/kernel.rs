use std::{
    collections::HashMap,
    fs,
    path::{Path, PathBuf},
    time::Duration,
};

use serde::Serialize;
use sha2::{Digest, Sha256};

#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct KernelRelease {
    pub tag: String,
    pub name: String,
    pub prerelease: bool,
    pub channel: String,
    pub published_at: String,
    pub download_url: Option<String>,
    pub asset_size: u64,
    pub installed: bool,
    pub local_dir: Option<String>,
}

fn platform_core_name() -> &'static str {
    if cfg!(windows) {
        "easytier-core.exe"
    } else {
        "easytier-core"
    }
}

fn platform_arch_token() -> &'static str {
    match std::env::consts::ARCH {
        "x86_64" => "x86_64",
        "aarch64" => "aarch64",
        "x86" => "i686",
        "arm" => "armv7",
        other => other,
    }
}

fn matches_platform_asset(name: &str) -> bool {
    let n = name.to_lowercase();
    if !n.ends_with(".zip") {
        return false;
    }
    let arch = platform_arch_token();
    match std::env::consts::OS {
        "windows" => n.starts_with("easytier-windows-") && n.contains(arch),
        "linux" => n.starts_with("easytier-linux-") && n.contains(arch),
        "macos" => n.starts_with("easytier-macos-") && n.contains(arch),
        "freebsd" => n.starts_with("easytier-freebsd-") && n.contains(arch),
        _ => false,
    }
}

pub async fn list(client: &reqwest::Client, engines: &Path) -> Result<Vec<KernelRelease>, String> {
    let res = client
        .get("https://api.github.com/repos/EasyTier/EasyTier/releases?per_page=60")
        .header("Accept", "application/vnd.github+json")
        .header("User-Agent", "hppet/0.1")
        .send()
        .await
        .map_err(|e| format!("访问 GitHub 失败：{e}"))?;

    if !res.status().is_success() {
        return Err(format!(
            "GitHub 返回 {}（可能触发了接口限流，稍后再试）",
            res.status()
        ));
    }

    let releases: Vec<serde_json::Value> = res
        .json()
        .await
        .map_err(|e| format!("解析版本列表失败：{e}"))?;

    let mut out = Vec::new();

    for rel in releases {
        let tag = rel
            .get("tag_name")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string();
        if tag.is_empty() {
            continue;
        }

        let prerelease = rel
            .get("prerelease")
            .and_then(|v| v.as_bool())
            .unwrap_or(false);
        let name = rel
            .get("name")
            .and_then(|v| v.as_str())
            .unwrap_or(&tag)
            .to_string();
        let published_at = rel
            .get("published_at")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string();

        let asset = rel
            .get("assets")
            .and_then(|v| v.as_array())
            .and_then(|arr| {
                arr.iter().find(|a| {
                    a.get("name")
                        .and_then(|v| v.as_str())
                        .map(matches_platform_asset)
                        .unwrap_or(false)
                })
            });

        let download_url = asset
            .and_then(|a| a.get("browser_download_url"))
            .and_then(|v| v.as_str())
            .map(|s| s.to_string());
        let asset_size = asset
            .and_then(|a| a.get("size"))
            .and_then(|v| v.as_u64())
            .unwrap_or(0);

        let local_dir = engines.join(&tag);
        let installed = local_dir.join(platform_core_name()).exists();

        let lower = tag.to_lowercase();
        let channel = if prerelease || lower.contains("nightly") || lower.contains("unstable") {
            "preview".to_string()
        } else {
            "stable".to_string()
        };

        out.push(KernelRelease {
            tag,
            name,
            prerelease,
            channel,
            published_at,
            download_url,
            asset_size,
            installed,
            local_dir: installed.then(|| local_dir.to_string_lossy().to_string()),
        });
    }

    Ok(out)
}

pub async fn download(
    client: &reqwest::Client,
    engines: &Path,
    tag: &str,
    url: &str,
) -> Result<String, String> {
    let bytes = client
        .get(url)
        .header("User-Agent", "hppet/0.1")
        .send()
        .await
        .map_err(|e| format!("下载失败：{e}"))?
        .bytes()
        .await
        .map_err(|e| format!("读取下载内容失败：{e}"))?;

    let dir: PathBuf = engines.join(tag);
    fs::create_dir_all(&dir).map_err(|e| format!("创建目录失败：{e}"))?;

    let cursor = std::io::Cursor::new(bytes);
    let mut archive =
        zip::ZipArchive::new(cursor).map_err(|e| format!("压缩包解析失败：{e}"))?;

    for i in 0..archive.len() {
        let mut entry = archive
            .by_index(i)
            .map_err(|e| format!("读取压缩包条目失败：{e}"))?;
        if entry.is_dir() {
            continue;
        }
        let raw = entry.name().to_string();
        let Some(file_name) = Path::new(&raw)
            .file_name()
            .and_then(|s| s.to_str())
            .map(|s| s.to_string())
        else {
            continue;
        };
        if file_name.is_empty() {
            continue;
        }
        let target = dir.join(&file_name);
        let mut file = fs::File::create(&target).map_err(|e| format!("写入失败：{e}"))?;
        std::io::copy(&mut entry, &mut file).map_err(|e| format!("解压失败：{e}"))?;
    }

    let core = dir.join(platform_core_name());
    if !core.exists() {
        return Err(format!("压缩包里没有找到 {}", platform_core_name()));
    }
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        for entry in fs::read_dir(&dir).map_err(|e| format!("读取内核目录失败：{e}"))?.flatten() {
            let target = entry.path();
            if target.is_file() {
                let _ = fs::set_permissions(&target, fs::Permissions::from_mode(0o755));
            }
        }
    }

    Ok(core.to_string_lossy().to_string())
}

fn files_equal(left: &Path, right: &Path) -> bool {
    let (Ok(left_meta), Ok(right_meta)) = (fs::metadata(left), fs::metadata(right)) else {
        return false;
    };
    if left_meta.len() != right_meta.len() {
        return false;
    }
    matches!((fs::read(left), fs::read(right)), (Ok(a), Ok(b)) if a == b)
}

fn copy_dir_all(src: &Path, dst: &Path) -> std::io::Result<()> {
    fs::create_dir_all(dst)?;
    for entry in fs::read_dir(src)? {
        let entry = entry?;
        let file_type = entry.file_type()?;
        let target = dst.join(entry.file_name());
        if file_type.is_dir() {
            copy_dir_all(&entry.path(), &target)?;
        } else if file_type.is_file() {
            // 目标版本可能已经完整存在，尤其是切回默认目录时。
            // 正在运行的 WinDivert64.sys 无法被覆盖，但内容一致时
            // 根本不需要覆盖，跳过即可避免 os error 32。
            if target.is_file() && files_equal(&entry.path(), &target) {
                continue;
            }
            fs::copy(entry.path(), &target)?;
        }
    }
    Ok(())
}

#[cfg(windows)]
fn is_file_in_use(error: &std::io::Error) -> bool {
    matches!(error.raw_os_error(), Some(32) | Some(33))
}

#[cfg(not(windows))]
fn is_file_in_use(_error: &std::io::Error) -> bool {
    false
}

/// 把 old 下已下载的版本目录复制到 new，随后删除 old。
///
/// 返回 `(迁移的版本数, 警告)`。删除失败通常是因为内核正在运行、
/// exe 被系统占用，此时旧目录保留但新目录已可用。
pub fn migrate(old: &Path, new: &Path) -> Result<(usize, Option<String>), String> {
    if old == new || !old.exists() {
        return Ok((0, None));
    }
    fs::create_dir_all(new).map_err(|e| format!("创建内核目录失败：{e}"))?;

    let mut migrated = 0usize;
    for entry in fs::read_dir(old)
        .map_err(|e| format!("读取内核目录失败：{e}"))?
        .flatten()
    {
        let path = entry.path();
        if !path.is_dir() {
            continue;
        }
        let name = entry.file_name();
        let target = new.join(&name);
        let mut last_error = None;
        // Windows 上刚结束的 easytier-core.exe 可能还有短暂的句柄残留，
        // 对 os error 32/33 重试几次，避免目录切换直接失败。
        for _ in 0..8 {
            if target.exists() {
                let _ = fs::remove_dir_all(&target);
            }
            match copy_dir_all(&path, &target) {
                Ok(()) => {
                    last_error = None;
                    break;
                }
                Err(error) => {
                    let retry = is_file_in_use(&error);
                    last_error = Some(error);
                    if !retry {
                        break;
                    }
                    std::thread::sleep(Duration::from_millis(150));
                }
            }
        }
        if let Some(error) = last_error {
            let _ = fs::remove_dir_all(&target);
            let hint = if cfg!(windows) && error.raw_os_error() == Some(32) {
                "；如果目标是默认目录且 WinDivert 驱动正在运行，可在管理员终端执行 `sc stop WinDivert` 后重试"
            } else {
                ""
            };
            return Err(format!(
                "迁移 {} 失败：{error}{hint}",
                name.to_string_lossy()
            ));
        }
        migrated += 1;
    }

    let warning = match fs::remove_dir_all(old) {
        Ok(()) => None,
        Err(e) => Some(format!("已复制到新目录，但旧目录未能删除（可能内核正在运行）：{e}")),
    };
    Ok((migrated, warning))
}

const ANDROID_KERNEL_REPO: &str = "xhaoh94/hppet_kernel";
const ANDROID_ASSET_PREFIX: &str = "libeasytier_android_jni-";
const OFFICIAL_KERNEL_REPO: &str = "EasyTier/EasyTier";
/// 官方 API 不可用时的稳定线；大于该 minor 的版本归为预览版。
/// 更新 Android 稳定内核基线时同步修改。
const ANDROID_STABLE_MINOR: (u32, u32) = (2, 6);

#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct AndroidKernelRelease {
    pub tag: String,
    pub version: String,
    pub name: String,
    pub prerelease: bool,
    pub channel: String,
    pub published_at: String,
    pub download_url: String,
    pub asset_size: u64,
    pub sha256: String,
    pub installed: bool,
    pub current: bool,
}

fn android_version_parts(version: &str) -> Option<(u32, u32, u32)> {
    let core = version.trim_start_matches('v');
    let core = core.split(['-', '+']).next()?;
    let mut parts = core.split('.');
    let major = parts.next()?.parse::<u32>().ok()?;
    let minor = parts.next()?.parse::<u32>().ok()?;
    let patch = parts.next().and_then(|v| v.parse::<u32>().ok()).unwrap_or(0);
    Some((major, minor, patch))
}

fn android_version_supported(version: &str) -> bool {
    android_version_parts(version)
        .map(|parts| parts >= (2, 6, 0))
        .unwrap_or(false)
}

pub fn android_abi() -> &'static str {
    match std::env::consts::ARCH {
        "aarch64" => "arm64-v8a",
        "arm" => "armeabi-v7a",
        "x86_64" => "x86_64",
        "x86" => "x86",
        _ => "arm64-v8a",
    }
}

pub fn installed_android_path(data_dir: &Path, version: &str) -> PathBuf {
    data_dir
        .join("kernels")
        .join(version)
        .join(android_abi())
        .join("libeasytier_android_jni.so")
}

/// 以 EasyTier 官方 Release 的 prerelease 标记为准，保持桌面与 Android 的频道一致。
async fn official_kernel_channels(client: &reqwest::Client) -> HashMap<String, String> {
    let mut channels = HashMap::new();
    let Ok(response) = client
        .get(format!(
            "https://api.github.com/repos/{OFFICIAL_KERNEL_REPO}/releases?per_page=100"
        ))
        .timeout(std::time::Duration::from_secs(3))
        .header("Accept", "application/vnd.github+json")
        .header("User-Agent", "hppet/0.1")
        .send()
        .await
    else {
        return channels;
    };
    if !response.status().is_success() {
        return channels;
    }
    let Ok(releases) = response.json::<Vec<serde_json::Value>>().await else {
        return channels;
    };

    for release in releases {
        let Some(tag) = release.get("tag_name").and_then(|v| v.as_str()) else {
            continue;
        };
        let version = tag.trim_start_matches('v');
        if version.is_empty() {
            continue;
        }
        let name = release.get("name").and_then(|v| v.as_str()).unwrap_or(tag);
        let lower = format!("{tag} {name}").to_lowercase();
        let prerelease = release
            .get("prerelease")
            .and_then(|v| v.as_bool())
            .unwrap_or(false);
        let channel = if prerelease || lower.contains("nightly") || lower.contains("unstable") {
            "preview"
        } else {
            "stable"
        };
        channels.insert(version.to_string(), channel.to_string());
    }

    channels
}

pub async fn list_android(
    client: &reqwest::Client,
    data_dir: &Path,
    current_version: &str,
) -> Result<Vec<AndroidKernelRelease>, String> {
    let official_channels = official_kernel_channels(client).await;

    let res = client
        .get(format!(
            "https://api.github.com/repos/{ANDROID_KERNEL_REPO}/releases?per_page=60"
        ))
        .header("Accept", "application/vnd.github+json")
        .header("User-Agent", "hppet/0.1")
        .send()
        .await
        .map_err(|e| format!("访问 GitHub 失败：{e}"))?;

    if !res.status().is_success() {
        return Err(format!(
            "GitHub 返回 {}（可能触发了接口限流，稍后再试）",
            res.status()
        ));
    }

    let releases: Vec<serde_json::Value> = res
        .json()
        .await
        .map_err(|e| format!("解析内核版本列表失败：{e}"))?;

    let abi = android_abi();
    let mut out = Vec::new();
    for rel in releases {
        let tag = rel
            .get("tag_name")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string();
        let Some(version) = tag.strip_prefix("kernel-") else {
            continue;
        };
        if version.is_empty() || !android_version_supported(version) {
            continue;
        }

        let assets = rel
            .get("assets")
            .and_then(|v| v.as_array())
            .cloned()
            .unwrap_or_default();
        let jni_name = format!("{ANDROID_ASSET_PREFIX}{abi}-{version}.so");
        let Some(asset) = assets.iter().find(|asset| {
            asset
                .get("name")
                .and_then(|v| v.as_str())
                .map(|name| name == jni_name)
                .unwrap_or(false)
        }) else {
            continue;
        };

        let download_url = asset
            .get("browser_download_url")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string();
        if download_url.is_empty() {
            continue;
        }

        let sha256 = asset
            .get("digest")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .strip_prefix("sha256:")
            .unwrap_or_default()
            .to_string();
        if sha256.is_empty() {
            continue;
        }

        let path = installed_android_path(data_dir, version);
        let installed = path.exists();
        let name = rel
            .get("name")
            .and_then(|v| v.as_str())
            .unwrap_or(&tag)
            .to_string();
        let prerelease = rel
            .get("prerelease")
            .and_then(|v| v.as_bool())
            .unwrap_or(false);
        let channel = official_channels
            .get(version.trim_start_matches('v'))
            .cloned()
            .unwrap_or_else(|| {
                let lower = format!("{tag} {name}").to_lowercase();
                let above_stable = android_version_parts(version)
                    .map(|(major, minor, _)| (major, minor) > ANDROID_STABLE_MINOR)
                    .unwrap_or(false);
                if prerelease
                    || above_stable
                    || lower.contains("nightly")
                    || lower.contains("unstable")
                {
                    "preview".to_string()
                } else {
                    "stable".to_string()
                }
            });
        out.push(AndroidKernelRelease {
            tag: tag.clone(),
            version: version.to_string(),
            name,
            prerelease,
            channel,
            published_at: rel
                .get("published_at")
                .and_then(|v| v.as_str())
                .unwrap_or_default()
                .to_string(),
            download_url,
            asset_size: asset
                .get("size")
                .and_then(|v| v.as_u64())
                .unwrap_or(0),
            sha256,
            installed,
            current: installed && current_version == version,
        });
    }

    Ok(out)
}

async fn download_verified(
    client: &reqwest::Client,
    url: &str,
    expected_sha256: &str,
    label: &str,
) -> Result<Vec<u8>, String> {
    let prefix = format!("https://github.com/{ANDROID_KERNEL_REPO}/releases/download/");
    if !url.starts_with(&prefix) {
        return Err(format!("{label}下载地址不在 hppet_kernel 仓库 Release 中"));
    }
    let expected = expected_sha256
        .trim()
        .trim_start_matches("sha256:")
        .to_ascii_lowercase();
    if expected.len() != 64 || !expected.chars().all(|c| c.is_ascii_hexdigit()) {
        return Err(format!("{label}缺少有效的 SHA256 校验值，已拒绝安装"));
    }

    // 镜像优先，随后尝试 GitHub 直连；校验值来自 GitHub API，
    // 镜像只负责转发字节，下载后仍会强制校验 SHA256。
    let candidates = [
        (format!("https://gh-proxy.com/{url}"), 120_u64),
        (url.to_string(), 20),
        (format!("https://ghfast.top/{url}"), 60),
    ];
    let mut errors: Vec<String> = Vec::new();
    for (candidate, timeout) in candidates {
        eprintln!("[hppet] {label} download: {candidate}");
        let result = client
            .get(&candidate)
            .header("User-Agent", "hppet/0.1")
            .timeout(std::time::Duration::from_secs(timeout))
            .send()
            .await;
        let body = match result {
            Ok(res) if res.status().is_success() => match res.bytes().await {
                Ok(body) => body,
                Err(e) => {
                    errors.push(format!("读取失败：{e}"));
                    continue;
                }
            },
            Ok(res) => {
                errors.push(format!("HTTP {}", res.status()));
                continue;
            }
            Err(e) => {
                errors.push(e.to_string());
                continue;
            }
        };
        let mut hasher = Sha256::new();
        hasher.update(&body);
        let actual = hex::encode(hasher.finalize());
        if actual != expected {
            errors.push(format!("校验失败：期望 {expected}，实际 {actual}"));
            continue;
        }
        eprintln!("[hppet] {label} downloaded {} bytes", body.len());
        return Ok(body.to_vec());
    }
    Err(format!("{label}下载失败：{}", errors.join("；")))
}

pub async fn download_android(
    client: &reqwest::Client,
    data_dir: &Path,
    version: &str,
    url: &str,
    expected_sha256: &str,
) -> Result<String, String> {
    if version.is_empty()
        || !version
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_'))
    {
        return Err("内核版本号不合法".into());
    }

    let bytes = download_verified(client, url, expected_sha256, "JNI 内核").await?;
    let path = installed_android_path(data_dir, version);
    save_android_so(&path, &bytes, "JNI 内核")?;
    Ok(path.to_string_lossy().to_string())
}

fn save_android_so(path: &Path, bytes: &[u8], label: &str) -> Result<(), String> {
    let dir = path
        .parent()
        .ok_or_else(|| "内核保存路径无效".to_string())?;
    fs::create_dir_all(dir).map_err(|e| format!("创建内核目录失败：{e}"))?;
    let temp = path.with_extension("so.part");
    fs::write(&temp, bytes).map_err(|e| format!("写入{label}失败：{e}"))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(&temp, fs::Permissions::from_mode(0o555));
    }
    fs::rename(&temp, path).map_err(|e| format!("保存{label}失败：{e}"))?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn android_version_parsing_and_support() {
        assert_eq!(android_version_parts("v2.6.1"), Some((2, 6, 1)));
        assert_eq!(android_version_parts("2.7"), Some((2, 7, 0)));
        assert_eq!(android_version_parts("bad"), None);
        assert!(android_version_supported("2.6.0"));
        assert!(android_version_supported("v2.10.0-rc.1"));
        assert!(!android_version_supported("2.5.9"));
    }

    #[test]
    fn installed_android_path_uses_abi() {
        let path = installed_android_path(Path::new("/data/app"), "2.6.1");
        let expected = Path::new("/data/app")
            .join("kernels")
            .join("2.6.1")
            .join(android_abi())
            .join("libeasytier_android_jni.so");
        assert_eq!(path, expected);
    }

    #[test]
    fn matches_current_platform_asset() {
        let asset = format!(
            "easytier-{}-{}.zip",
            std::env::consts::OS,
            platform_arch_token()
        );
        assert!(matches_platform_asset(&asset));
        assert!(!matches_platform_asset("easytier-other.zip"));
        assert!(!matches_platform_asset(&asset.replace(".zip", ".tar.gz")));
    }
}