//! 与 `src/lib/utils.ts` 一致的展示格式化工具。

use std::time::{SystemTime, UNIX_EPOCH};

pub fn now_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_millis() as u64)
        .unwrap_or(0)
}

/// 对应 `formatBytes`：0 输出 `—`，最大到 GB。
pub fn format_bytes(bytes: i64) -> String {
    if bytes <= 0 {
        return "—".into();
    }
    let units = ["B", "KB", "MB", "GB"];
    let mut value = bytes as f64;
    let mut index = 0usize;
    while value >= 1024.0 && index < units.len() - 1 {
        value /= 1024.0;
        index += 1;
    }
    let decimals = if value >= 10.0 || index == 0 { 0 } else { 1 };
    format!("{value:.decimals$} {}", units[index])
}

/// 对应 `formatDuration`：`startedAt` 为毫秒时间戳。
pub fn format_duration(started_at: Option<u64>, now: u64) -> String {
    let Some(started_at) = started_at.filter(|value| *value > 0) else {
        return "—".into();
    };
    let seconds = now.saturating_sub(started_at) / 1000;
    let h = seconds / 3600;
    let m = (seconds % 3600) / 60;
    let s = seconds % 60;
    if h > 0 {
        format!("{h} 小时 {m} 分")
    } else if m > 0 {
        format!("{m} 分 {s} 秒")
    } else {
        format!("{s} 秒")
    }
}

/// 运行时长 `hh:mm:ss`；没有起点时 `--:--:--`。
pub fn format_duration_hms(started_at: Option<u64>, now: u64) -> String {
    let Some(started_at) = started_at.filter(|value| *value > 0) else {
        return "--:--:--".into();
    };
    let seconds = now.saturating_sub(started_at) / 1000;
    let h = seconds / 3600;
    let m = (seconds % 3600) / 60;
    let s = seconds % 60;
    format!("{h:02}:{m:02}:{s:02}")
}

/// ISO 8601 日期 → `YYYY-MM-DD`；无法解析时原样返回。
pub fn format_date(value: &str) -> String {
    let value = value.trim();
    if value.is_empty() {
        return String::new();
    }
    match chrono::DateTime::parse_from_rfc3339(value) {
        Ok(datetime) => datetime.format("%Y-%m-%d").to_string(),
        Err(_) => value.to_string(),
    }
}

/// 毫秒时间戳 → 本地时间 `HH:mm:ss`。
pub fn format_time_hms(ms: u64) -> String {
    use chrono::{Local, TimeZone};
    match Local.timestamp_millis_opt(ms as i64) {
        chrono::LocalResult::Single(datetime) => datetime.format("%H:%M:%S").to_string(),
        _ => String::new(),
    }
}

/// 对应 `shortPath`。
pub fn short_path(path: &str, keep: usize) -> String {
    if path.is_empty() {
        return "未选择".into();
    }
    let chars: Vec<char> = path.chars().collect();
    if chars.len() <= keep {
        return path.to_string();
    }
    let tail: String = chars[chars.len() - keep..].iter().collect();
    format!("…{tail}")
}

/// 把 `#rrggbb` 或 cpui `Color` 转成 `0xRRGGBB`。
pub fn color_to_hex(color: cpui::Color) -> u32 {
    let channel = |value: f32| (value.clamp(0.0, 1.0) * 255.0 + 0.5) as u32;
    (channel(color.r) << 16) | (channel(color.g) << 8) | channel(color.b)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn formats_bytes_and_duration_like_js() {
        assert_eq!(format_bytes(0), "—");
        assert_eq!(format_bytes(512), "512 B");
        assert_eq!(format_bytes(1024), "1.0 KB");
        assert_eq!(format_bytes(15 * 1024), "15 KB");
        assert_eq!(format_bytes(5 * 1024 * 1024), "5.0 MB");

        assert_eq!(format_duration(None, 10_000), "—");
        assert_eq!(format_duration(Some(0), 10_000), "—");
        assert_eq!(format_duration(Some(10_000), 15_500), "5 秒");
        assert_eq!(format_duration(Some(1_000), 126_000), "2 分 5 秒");
        assert_eq!(format_duration(Some(1_000), 3_726_000), "1 小时 2 分");
    }

    #[test]
    fn formats_dates_and_short_paths() {
        assert_eq!(format_date("2026-12-16T03:26:06Z"), "2026-12-16");
        assert_eq!(format_date(""), "");
        assert_eq!(format_date("not-a-date"), "not-a-date");
        assert_eq!(short_path("", 34), "未选择");
        assert_eq!(short_path("short", 34), "short");
        assert_eq!(short_path(&"a".repeat(40), 10), format!("…{}", "a".repeat(10)));
    }
}
