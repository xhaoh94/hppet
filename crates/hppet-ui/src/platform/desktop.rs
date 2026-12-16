//! 桌面平台适配：数据目录、单实例与托盘。

use std::path::PathBuf;

use cpui::{Bitmap, Waker};
use cpui_desktop::{Acquired, SingleInstance, Tray, TrayEvent, TrayItem, TrayMenu};

use crate::APP_ID;

/// 与旧 Tauri 2 的 `app.path().app_data_dir()` 保持相同的目录：
/// Windows `%APPDATA%\com.ylk.hppet`，Linux `$XDG_DATA_HOME/com.ylk.hppet` 或 `~/.local/share/com.ylk.hppet`。
pub fn default_data_dir() -> Result<PathBuf, String> {
    let base = base_data_dir().ok_or("无法确定系统数据目录")?;
    Ok(base.join(APP_ID))
}

#[cfg(windows)]
fn base_data_dir() -> Option<PathBuf> {
    std::env::var_os("APPDATA").map(PathBuf::from)
}

#[cfg(target_os = "linux")]
fn base_data_dir() -> Option<PathBuf> {
    std::env::var_os("XDG_DATA_HOME")
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|home| PathBuf::from(home).join(".local").join("share")))
}

#[cfg(all(not(windows), not(target_os = "linux")))]
fn base_data_dir() -> Option<PathBuf> {
    std::env::var_os("HOME").map(|home| PathBuf::from(home).join(".local").join("share"))
}

pub enum InstanceOutcome {
    /// 当前进程是主实例，需要持有句柄直到退出（重启前必须先 drop）。
    Held(SingleInstance),
    /// 已有实例在运行，本次启动的参数已转发给它，本进程应直接退出。
    Forwarded,
    /// 单实例机制不可用，继续运行但失去单实例保证。
    Unavailable(String),
}

pub fn acquire_instance() -> InstanceOutcome {
    match SingleInstance::acquire(APP_ID) {
        Ok(Acquired::Held(instance)) => InstanceOutcome::Held(instance),
        Ok(Acquired::Forwarded) => InstanceOutcome::Forwarded,
        Err(error) => InstanceOutcome::Unavailable(error.to_string()),
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TrayAction {
    Show,
    Toggle,
    Quit,
}

/// 托盘生命周期：只尝试创建一次，失败时降级并保留错误信息。
pub struct TrayController {
    tray: Option<Tray>,
    tried: bool,
    menu_running: Option<bool>,
}

impl Default for TrayController {
    fn default() -> Self {
        Self::new()
    }
}

impl TrayController {
    pub fn new() -> Self {
        Self {
            tray: None,
            tried: false,
            menu_running: None,
        }
    }

    /// 首次调用时创建托盘并设置初始菜单；返回托盘是否可用。
    pub fn ensure(&mut self, icon: &Bitmap, running: bool) -> bool {
        if !self.tried {
            self.tried = true;
            match Tray::new(APP_ID, icon) {
                Ok(tray) => {
                    tray.set_tooltip("hppet");
                    tray.set_menu(&tray_menu(running));
                    self.menu_running = Some(running);
                    self.tray = Some(tray);
                }
                Err(error) => {
                    eprintln!("[hppet] 托盘初始化失败（降级为窗口入口）：{error}");
                }
            }
        }
        self.tray.is_some()
    }

    pub fn wake_with(&self, waker: Waker) {
        if let Some(tray) = &self.tray {
            tray.wake_with(waker);
        }
    }

    pub fn is_ready(&self) -> bool {
        self.tray.is_some()
    }

    /// 内核运行状态变化时同步「连接 / 断开连接」菜单项。
    pub fn sync_menu(&mut self, running: bool) {
        if self.menu_running == Some(running) {
            return;
        }
        if let Some(tray) = &self.tray {
            tray.set_menu(&tray_menu(running));
            self.menu_running = Some(running);
        }
    }

    pub fn poll(&self) -> Vec<TrayAction> {
        let Some(tray) = &self.tray else {
            return Vec::new();
        };
        let mut actions = Vec::new();
        for event in tray.events() {
            match event {
                TrayEvent::Clicked => actions.push(TrayAction::Show),
                TrayEvent::Menu(id) => match id.as_str() {
                    "show" => actions.push(TrayAction::Show),
                    "toggle" => actions.push(TrayAction::Toggle),
                    "quit" => actions.push(TrayAction::Quit),
                    _ => {}
                },
                _ => {}
            }
        }
        actions
    }
}

/// 在文件管理器里定位并选中文件（对应旧版 `revealItemInDir`）。
pub fn reveal_item_in_dir(path: &str) -> Result<(), String> {
    let path = path.trim();
    if path.is_empty() {
        return Err("路径为空".into());
    }
    #[cfg(windows)]
    {
        std::process::Command::new("explorer")
            .arg(format!("/select,{path}"))
            .spawn()
            .map_err(|error| format!("打开文件管理器失败：{error}"))?;
        Ok(())
    }
    #[cfg(not(windows))]
    {
        let parent = std::path::Path::new(path)
            .parent()
            .filter(|parent| !parent.as_os_str().is_empty())
            .unwrap_or_else(|| std::path::Path::new(path));
        open_dir(&parent.to_string_lossy())
    }
}

/// 用系统文件管理器打开目录（对应旧版 `revealItemInDir` 对目录的用法）。
pub fn open_dir(path: &str) -> Result<(), String> {
    let path = path.trim();
    if path.is_empty() {
        return Err("目录为空".into());
    }
    std::fs::create_dir_all(path).map_err(|error| format!("创建目录失败：{error}"))?;
    #[cfg(windows)]
    {
        std::process::Command::new("explorer")
            .arg(path)
            .spawn()
            .map_err(|error| format!("打开目录失败：{error}"))?;
        Ok(())
    }
    #[cfg(target_os = "linux")]
    {
        std::process::Command::new("xdg-open")
            .arg(path)
            .spawn()
            .map_err(|error| format!("打开目录失败：{error}"))?;
        Ok(())
    }
    #[cfg(all(not(windows), not(target_os = "linux")))]
    {
        std::process::Command::new("open")
            .arg(path)
            .spawn()
            .map_err(|error| format!("打开目录失败：{error}"))?;
        Ok(())
    }
}

/// 用系统默认浏览器打开 HTTP(S) 链接。
pub fn open_url(url: &str) -> Result<(), String> {
    let url = url.trim();
    if !(url.starts_with("https://") || url.starts_with("http://")) {
        return Err("只支持打开 http/https 链接".into());
    }
    #[cfg(windows)]
    {
        hppet_core::elevate::shell_open(url, "")
    }
    #[cfg(target_os = "linux")]
    {
        std::process::Command::new("xdg-open")
            .arg(url)
            .spawn()
            .map_err(|error| format!("打开链接失败：{error}"))?;
        Ok(())
    }
    #[cfg(all(not(windows), not(target_os = "linux")))]
    {
        std::process::Command::new("open")
            .arg(url)
            .spawn()
            .map_err(|error| format!("打开链接失败：{error}"))?;
        Ok(())
    }
}

pub fn tray_menu(running: bool) -> TrayMenu {
    TrayMenu::new()
        .item(TrayItem::new("show", "显示主界面"))
        .item(TrayItem::new(
            "toggle",
            if running { "断开连接" } else { "连接" },
        ))
        .separator()
        .item(TrayItem::new("quit", "退出 hppet"))
}
