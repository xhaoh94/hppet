use std::{fs, path::PathBuf};

use crate::models::{Profile, Settings};

pub struct Store {
    pub dir: PathBuf,
    pub profiles: Vec<Profile>,
    pub settings: Settings,
}

fn read_json<T: serde::de::DeserializeOwned + Default>(path: PathBuf) -> T {
    fs::read_to_string(&path)
        .ok()
        .and_then(|s| serde_json::from_str(&s).ok())
        .unwrap_or_default()
}

fn write_json<T: serde::Serialize>(path: PathBuf, value: &T) {
    if let Ok(text) = serde_json::to_string_pretty(value) {
        let _ = fs::write(path, text);
    }
}

impl Store {
    pub fn load(dir: PathBuf) -> Self {
        let _ = fs::create_dir_all(&dir);
        let profiles = read_json(dir.join("profiles.json"));
        let mut settings: Settings = read_json(dir.join("settings.json"));
        // 桌面端内核下载目录：旧配置没有该字段时落到默认的 <数据目录>/engines
        let default_engines_dir = dir.join("engines");
        if settings.engines_dir.trim().is_empty() {
            settings.engines_dir = default_engines_dir.to_string_lossy().to_string();
        } else if !settings.engines_dir_custom
            && std::path::PathBuf::from(&settings.engines_dir) != default_engines_dir
        {
            // 旧配置没有 engines_dir_custom 字段；路径不是默认目录就视为自定义。
            settings.engines_dir_custom = true;
        }
        // 旧版本默认列里没有「链路」；仅迁移仍使用旧默认组合的配置，
        // 避免用户主动取消勾选后每次启动又被加回来。
        const OLD_DEFAULT_COLUMNS: [&str; 6] =
            ["ipv4", "hostname", "tunnelProto", "lossRate", "latMs", "version"];
        if settings
            .peer_columns
            .iter()
            .map(String::as_str)
            .eq(OLD_DEFAULT_COLUMNS)
        {
            settings.peer_columns.push("cost".to_string());
            write_json(dir.join("settings.json"), &settings);
        }
        Self {
            dir,
            profiles,
            settings,
        }
    }

    pub fn save_profiles(&self) {
        write_json(self.dir.join("profiles.json"), &self.profiles);
    }

    pub fn save_settings(&self) {
        write_json(self.dir.join("settings.json"), &self.settings);
    }

    pub fn engines_dir(&self) -> PathBuf {
        let custom = self.settings.engines_dir.trim();
        if custom.is_empty() {
            self.default_engines_dir()
        } else {
            PathBuf::from(custom)
        }
    }

    /// 默认内核目录：应用数据目录下的 engines。
    pub fn default_engines_dir(&self) -> PathBuf {
        self.dir.join("engines")
    }
}
