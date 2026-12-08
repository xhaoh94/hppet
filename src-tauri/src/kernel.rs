use std::{
    fs,
    path::{Path, PathBuf},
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

fn matches_windows_asset(name: &str) -> bool {
    let n = name.to_lowercase();
    n.ends_with(".zip")
        && n.contains("windows")
        && (n.contains("x86_64") || n.contains("x64") || n.contains("amd64"))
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
                        .map(matches_windows_asset)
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
        let installed = local_dir.join("easytier-core.exe").exists();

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

    let core = dir.join("easytier-core.exe");
    if !core.exists() {
        return Err("压缩包里没有找到 easytier-core.exe".into());
    }

    Ok(core.to_string_lossy().to_string())
}

/// Android 内置的 EasyTier JNI 版本；升级内置库时同步修改。
pub const ANDROID_BUILTIN_VERSION: &str = "2.7.1";

const ANDROID_KERNEL_REPO: &str = "xhaoh94/hppet";
const ANDROID_ASSET_PREFIX: &str = "libeasytier_android_jni-";

#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct AndroidKernelRelease {
    pub tag: String,
    pub version: String,
    pub name: String,
    pub prerelease: bool,
    pub published_at: String,
    pub download_url: String,
    pub asset_size: u64,
    pub sha256: String,
    pub ffi_download_url: Option<String>,
    pub ffi_sha256: Option<String>,
    pub ffi_size: u64,
    pub installed: bool,
    pub current: bool,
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

pub async fn list_android(
    client: &reqwest::Client,
    data_dir: &Path,
    current_version: &str,
) -> Result<Vec<AndroidKernelRelease>, String> {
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
        if version.is_empty() {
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

        // 2.7.0 之前的 JNI 库把 FFI 符号作为未定义符号，需要同时加载 sidecar。
        let ffi_name = format!("libeasytier_ffi-{abi}-{version}.so");
        let ffi_asset = assets.iter().find(|asset| {
            asset
                .get("name")
                .and_then(|v| v.as_str())
                .map(|name| name == ffi_name)
                .unwrap_or(false)
        });
        let ffi_download_url = ffi_asset
            .and_then(|asset| asset.get("browser_download_url"))
            .and_then(|v| v.as_str())
            .map(|s| s.to_string());
        let ffi_sha256 = ffi_asset
            .and_then(|asset| asset.get("digest"))
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .strip_prefix("sha256:")
            .unwrap_or_default()
            .to_string();

        let installed_path = installed_android_path(data_dir, version);
        let installed = installed_path.exists();
        out.push(AndroidKernelRelease {
            tag: tag.clone(),
            version: version.to_string(),
            name: rel
                .get("name")
                .and_then(|v| v.as_str())
                .unwrap_or(&tag)
                .to_string(),
            prerelease: rel
                .get("prerelease")
                .and_then(|v| v.as_bool())
                .unwrap_or(false),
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
            ffi_download_url,
            ffi_sha256: (!ffi_sha256.is_empty()).then_some(ffi_sha256),
            ffi_size: ffi_asset
                .and_then(|asset| asset.get("size"))
                .and_then(|v| v.as_u64())
                .unwrap_or(0),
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
    if !url.starts_with("https://github.com/xhaoh94/hppet/releases/download/") {
        return Err(format!("{label}下载地址不在 hppet 仓库 Release 中"));
    }
    let expected = expected_sha256
        .trim()
        .trim_start_matches("sha256:")
        .to_ascii_lowercase();
    if expected.len() != 64 || !expected.chars().all(|c| c.is_ascii_hexdigit()) {
        return Err(format!("{label}缺少有效的 SHA256 校验值，已拒绝安装"));
    }

    // GitHub Release 资产在某些网络环境会被阻断；校验值来自 GitHub API，
    // 镜像只负责转发字节，下载后仍会强制校验 SHA256。
    let candidates = [
        (url.to_string(), 25_u64),
        (format!("https://gh-proxy.com/{url}"), 120),
        (format!("https://ghfast.top/{url}"), 120),
    ];
    let mut errors: Vec<String> = Vec::new();
    for (candidate, timeout) in candidates {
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
    ffi_url: Option<&str>,
    ffi_sha256: Option<&str>,
) -> Result<String, String> {
    if version.is_empty()
        || !version
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_'))
    {
        return Err("内核版本号不合法".into());
    }

    let jni_bytes = download_verified(client, url, expected_sha256, "JNI 内核").await?;
    let ffi_bytes = if let Some(ffi_url) = ffi_url {
        let expected = ffi_sha256.unwrap_or_default();
        if expected.trim().is_empty() {
            return Err("该内核的 FFI 组件缺少 SHA256 校验值，已拒绝安装".into());
        }
        Some(download_verified(client, ffi_url, expected, "FFI 内核").await?)
    } else {
        None
    };

    let path = installed_android_path(data_dir, version);
    let dir = path
        .parent()
        .ok_or_else(|| "内核保存路径无效".to_string())?;
    fs::create_dir_all(dir).map_err(|e| format!("创建内核目录失败：{e}"))?;

    let jni_temp = path.with_extension("so.part");
    fs::write(&jni_temp, &jni_bytes).map_err(|e| format!("写入 JNI 内核失败：{e}"))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(&jni_temp, fs::Permissions::from_mode(0o555));
    }
    fs::rename(&jni_temp, &path).map_err(|e| format!("保存 JNI 内核失败：{e}"))?;

    if let Some(ffi_bytes) = ffi_bytes {
        let ffi_path = dir.join("libeasytier_ffi.so");
        let ffi_temp = ffi_path.with_extension("so.part");
        fs::write(&ffi_temp, &ffi_bytes).map_err(|e| format!("写入 FFI 内核失败：{e}"))?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let _ = fs::set_permissions(&ffi_temp, fs::Permissions::from_mode(0o555));
        }
        fs::rename(&ffi_temp, &ffi_path).map_err(|e| format!("保存 FFI 内核失败：{e}"))?;
    }

    Ok(path.to_string_lossy().to_string())
}
