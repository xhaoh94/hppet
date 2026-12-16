//! hppet cpui 界面层（桌面 / Android 共享）。

pub mod actions;
pub mod app;
pub mod format;
pub mod layout;
pub mod pages;
pub mod platform;
pub mod prefs;
pub mod theme;
pub mod widgets;

/// 与旧 Tauri 配置一致的桌面标识符，同时用于数据目录与 cpui `app_id`。
pub const APP_ID: &str = "com.ylk.hppet";
