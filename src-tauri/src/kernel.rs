use std::{
    fs,
    path::{Path, PathBuf},
};

use serde::Serialize;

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
