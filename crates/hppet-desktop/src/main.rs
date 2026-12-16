#![cfg_attr(all(windows, not(debug_assertions)), windows_subsystem = "windows")]

use cpui::Bitmap;
use hppet_ui::app::{AppConfig, HppetApp};
use hppet_ui::platform::desktop::{InstanceOutcome, acquire_instance, default_data_dir};

fn main() {
    if let Err(error) = run() {
        eprintln!("hppet: {error}");
        std::process::exit(1);
    }
}

fn run() -> Result<(), String> {
    let autostart_flag = std::env::args().any(|arg| arg == "--autostart");
    let instance = match acquire_instance() {
        InstanceOutcome::Forwarded => return Ok(()),
        other => other,
    };
    let data_dir = default_data_dir()?;
    let icon = Bitmap::from_png(include_bytes!("../assets/icon-32.png"))
        .map_err(|error| format!("加载应用图标失败：{error}"))?;
    let app = HppetApp::new(AppConfig {
        data_dir,
        icon,
        autostart_flag,
        instance,
    })?;
    let options = app.shared_options();
    cpui::run_in_background(options, app).map_err(|error| format!("启动界面失败：{error}"))
}
