//! 界面偏好（主题与强调色）：替代旧版 WebView 的 `localStorage`，存到数据目录的 `ui.json`。

use std::{fs, path::Path};

use cpui::Appearance;
use serde::{Deserialize, Serialize};

pub const UI_PREFS_FILE: &str = "ui.json";

#[derive(Serialize, Deserialize, Clone, Copy, Debug, Default, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ThemePref {
    #[default]
    System,
    Light,
    Dark,
}

impl ThemePref {
    pub const ALL: [ThemePref; 3] = [ThemePref::System, ThemePref::Light, ThemePref::Dark];

    pub fn appearance(self) -> Appearance {
        match self {
            ThemePref::System => Appearance::System,
            ThemePref::Light => Appearance::Light,
            ThemePref::Dark => Appearance::Dark,
        }
    }

    pub fn label(self) -> &'static str {
        match self {
            ThemePref::System => "跟随系统",
            ThemePref::Light => "浅色",
            ThemePref::Dark => "深色",
        }
    }
}

/// 校验并解析 `#rrggbb` 颜色。
pub fn parse_hex_color(value: &str) -> Option<u32> {
    let hex = value.strip_prefix('#')?;
    if hex.len() != 6 || !hex.bytes().all(|byte| byte.is_ascii_hexdigit()) {
        return None;
    }
    u32::from_str_radix(hex, 16).ok()
}

pub fn format_hex_color(color: u32) -> String {
    format!("#{:06x}", color & 0x00ff_ffff)
}

#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq, Eq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiPrefs {
    pub theme: ThemePref,
    /// `#rrggbb`；`None` 表示跟随 `index.css` 的默认品牌色。
    pub accent: Option<String>,
    /// 在节点列表里隐藏的节点标识（hostname，缺省回退到节点 ID）。
    pub hidden_peers: Vec<String>,
    /// 上次启动时的应用版本，用于识别升级后遗留的内核进程。
    pub last_version: Option<String>,
}

impl UiPrefs {
    pub fn load(dir: &Path) -> Self {
        let path = dir.join(UI_PREFS_FILE);
        let mut prefs: UiPrefs = fs::read_to_string(path)
            .ok()
            .and_then(|text| serde_json::from_str(&text).ok())
            .unwrap_or_default();
        prefs.accent = prefs
            .accent
            .as_deref()
            .and_then(parse_hex_color)
            .map(format_hex_color);
        let mut seen = std::collections::HashSet::new();
        prefs.hidden_peers = prefs
            .hidden_peers
            .into_iter()
            .map(|key| key.trim().to_string())
            .filter(|key| !key.is_empty() && seen.insert(key.clone()))
            .collect();
        prefs
    }

    pub fn hide_peer(&mut self, key: &str) -> bool {
        let key = key.trim();
        if key.is_empty() || self.hidden_peers.iter().any(|item| item == key) {
            return false;
        }
        self.hidden_peers.push(key.to_string());
        true
    }

    pub fn unhide_peer(&mut self, key: &str) -> bool {
        let before = self.hidden_peers.len();
        self.hidden_peers.retain(|item| item != key);
        self.hidden_peers.len() != before
    }

    pub fn save(&self, dir: &Path) -> Result<(), String> {
        fs::create_dir_all(dir).map_err(|error| format!("创建数据目录失败：{error}"))?;
        let text = serde_json::to_string_pretty(self).map_err(|error| error.to_string())?;
        fs::write(dir.join(UI_PREFS_FILE), text).map_err(|error| format!("写入界面偏好失败：{error}"))
    }

    pub fn accent_u32(&self) -> Option<u32> {
        self.accent.as_deref().and_then(parse_hex_color)
    }

    pub fn set_accent(&mut self, accent: Option<u32>) {
        self.accent = accent.map(format_hex_color);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(name: &str) -> PathBuf {
        let unique = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|duration| duration.as_nanos())
            .unwrap_or(0);
        std::env::temp_dir().join(format!(
            "hppet-ui-prefs-test-{name}-{}-{unique}",
            std::process::id()
        ))
    }

    #[test]
    fn parses_and_formats_hex_colors() {
        assert_eq!(parse_hex_color("#06b6d4"), Some(0x06b6d4));
        assert_eq!(parse_hex_color("#06B6D4"), Some(0x06b6d4));
        assert_eq!(parse_hex_color("06b6d4"), None);
        assert_eq!(parse_hex_color("#06b6d"), None);
        assert_eq!(parse_hex_color("#06b6dg"), None);
        assert_eq!(format_hex_color(0x06b6d4), "#06b6d4");
        assert_eq!(format_hex_color(0x3b82f6), "#3b82f6");
    }

    #[test]
    fn defaults_when_file_is_missing_or_broken() {
        let dir = temp_dir("defaults");
        fs::create_dir_all(&dir).unwrap();
        let prefs = UiPrefs::load(&dir);
        assert_eq!(prefs.theme, ThemePref::System);
        assert_eq!(prefs.accent, None);
        assert_eq!(prefs.theme.appearance(), Appearance::System);

        fs::write(dir.join(UI_PREFS_FILE), b"{not json").unwrap();
        let broken = UiPrefs::load(&dir);
        assert_eq!(broken, UiPrefs::default());

        fs::remove_dir_all(&dir).ok();
    }

    #[test]
    fn saves_reloads_and_sanitizes_prefs() {
        let dir = temp_dir("roundtrip");
        let mut prefs = UiPrefs::default();
        prefs.theme = ThemePref::Dark;
        prefs.set_accent(Some(0x3b82f6));
        prefs.save(&dir).unwrap();

        let loaded = UiPrefs::load(&dir);
        assert_eq!(loaded, prefs);
        assert_eq!(loaded.accent_u32(), Some(0x3b82f6));
        assert_eq!(loaded.theme.appearance(), Appearance::Dark);

        fs::write(
            dir.join(UI_PREFS_FILE),
            r##"{"theme":"light","accent":"#ABCDEF"}"##,
        )
        .unwrap();
        let normalized = UiPrefs::load(&dir);
        assert_eq!(normalized.theme, ThemePref::Light);
        assert_eq!(normalized.accent.as_deref(), Some("#abcdef"));

        fs::write(
            dir.join(UI_PREFS_FILE),
            r##"{"theme":"system","accent":"not-a-color"}"##,
        )
        .unwrap();
        let sanitized = UiPrefs::load(&dir);
        assert_eq!(sanitized.accent, None);
        assert_eq!(sanitized.accent_u32(), None);

        fs::remove_dir_all(&dir).ok();
    }
}
