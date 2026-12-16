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
        let settings_path = dir.join("settings.json");
        let first_install = !settings_path.exists();
        // 旧版本没有 vpnFollowAppExit 字段时沿用原来的 false；只有真正
        // 首次安装（settings.json 不存在）才使用新的默认值 true。
        let has_follow_key = fs::read_to_string(&settings_path)
            .ok()
            .and_then(|text| serde_json::from_str::<serde_json::Value>(&text).ok())
            .map(|value| value.get("vpnFollowAppExit").is_some())
            .unwrap_or(false);
        let mut settings: Settings = read_json(settings_path.clone());
        if !first_install && !has_follow_key {
            settings.vpn_follow_app_exit = false;
        }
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
            write_json(settings_path.clone(), &settings);
        }
        if first_install {
            write_json(settings_path, &settings);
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

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(name: &str) -> PathBuf {
        let unique = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_nanos())
            .unwrap_or(0);
        std::env::temp_dir().join(format!(
            "hppet-store-test-{name}-{}-{unique}",
            std::process::id()
        ))
    }

    #[test]
    fn migrates_vpn_follow_app_exit_for_existing_settings() {
        let dir = temp_dir("follow");
        fs::create_dir_all(&dir).unwrap();

        fs::write(dir.join("settings.json"), r#"{"vpnFollowAppExit":true}"#).unwrap();
        assert!(Store::load(dir.clone()).settings.vpn_follow_app_exit);

        fs::write(dir.join("settings.json"), r#"{"autoStart":false}"#).unwrap();
        assert!(!Store::load(dir.clone()).settings.vpn_follow_app_exit);

        let fresh = temp_dir("fresh");
        let store = Store::load(fresh.clone());
        assert!(store.settings.vpn_follow_app_exit);
        assert!(fresh.join("settings.json").is_file());

        fs::remove_dir_all(&dir).ok();
        fs::remove_dir_all(&fresh).ok();
    }

    #[test]
    fn migrates_old_default_peer_columns_once() {
        let dir = temp_dir("columns");
        fs::create_dir_all(&dir).unwrap();
        fs::write(
            dir.join("settings.json"),
            r#"{"peerColumns":["ipv4","hostname","tunnelProto","lossRate","latMs","version"]}"#,
        )
        .unwrap();

        let store = Store::load(dir.clone());
        assert!(store.settings.peer_columns.iter().any(|c| c == "cost"));
        let again = Store::load(dir.clone());
        assert_eq!(
            again
                .settings
                .peer_columns
                .iter()
                .filter(|c| *c == "cost")
                .count(),
            1
        );

        let custom = temp_dir("custom-columns");
        fs::create_dir_all(&custom).unwrap();
        fs::write(
            custom.join("settings.json"),
            r#"{"peerColumns":["hostname"]}"#,
        )
        .unwrap();
        let store = Store::load(custom.clone());
        assert_eq!(store.settings.peer_columns, vec!["hostname".to_string()]);
        assert_eq!(store.engines_dir(), custom.join("engines"));

        fs::remove_dir_all(&dir).ok();
        fs::remove_dir_all(&custom).ok();
    }

    #[test]
    fn detects_custom_engines_dir_from_legacy_settings() {
        let dir = temp_dir("engines");
        fs::create_dir_all(&dir).unwrap();
        let custom = dir.join("other-engines");
        fs::write(
            dir.join("settings.json"),
            serde_json::json!({ "enginesDir": custom.to_string_lossy() }).to_string(),
        )
        .unwrap();
        let store = Store::load(dir.clone());
        assert!(store.settings.engines_dir_custom);
        assert_eq!(store.engines_dir(), custom);

        fs::remove_dir_all(&dir).ok();
    }
}
