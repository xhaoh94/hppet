#![cfg(target_os = "android")]
//! hppet cpui Android 入口：由 `CpuiActivity`（NativeActivity）加载 `libhppet_android.so`，
//! 系统在原生线程上调用 `android_main`。

use cpui::{AndroidApp, Bitmap, Options};
use hppet_ui::app::{AppConfig, HppetApp};

fn app_options(app: &HppetApp) -> Options {
    app.shared_options()
}

#[unsafe(no_mangle)]
fn android_main(android: AndroidApp) {
    let data_dir = match android.internal_data_path() {
        Some(path) => path,
        None => {
            eprintln!("hppet: 无法获取应用数据目录");
            return;
        }
    };
    let icon = match Bitmap::from_png(include_bytes!("../../hppet-desktop/assets/icon-32.png")) {
        Ok(icon) => icon,
        Err(error) => {
            eprintln!("hppet: 加载应用图标失败：{error}");
            return;
        }
    };
    let app = match HppetApp::new(AppConfig {
        data_dir,
        icon,
        autostart_flag: false,
    }) {
        Ok(app) => app,
        Err(error) => {
            eprintln!("hppet: 初始化失败：{error}");
            return;
        }
    };
    let options = app_options(&app);
    if let Err(error) = cpui::run(android, options, app) {
        eprintln!("hppet: 启动界面失败：{error}");
    }
}