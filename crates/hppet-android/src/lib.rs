#![cfg(target_os = "android")]
//! hppet cpui Android 入口：由 `CpuiActivity`（NativeActivity）加载 `libhppet_android.so`，
//! 系统在原生线程上调用 `android_main`。

use cpui::{AndroidApp, Bitmap, Options};
use hppet_ui::app::{AppConfig, HppetApp};

fn app_options(app: &HppetApp) -> Options {
    app.shared_options()
}

/// `HppetBridge.nativeSetForeground`：Activity 前后台切换时由 Kotlin 调用。
///
/// 必须定义在 cdylib 根：放在依赖库里的 `no_mangle` 符号在 release（LTO）链接时
/// 会因为没有 Rust 侧引用而被丢弃，运行时就会抛 UnsatisfiedLinkError。
#[unsafe(no_mangle)]
pub extern "system" fn Java_com_ylk_hppet_HppetBridge_nativeSetForeground(
    _env: *mut core::ffi::c_void,
    _class: *mut core::ffi::c_void,
    value: u8,
) {
    hppet_ui::platform::android::set_foreground(value != 0);
}

/// `HppetBridge.nativeServiceChanged`：服务组件安装/卸载后由 Kotlin 广播调用。
#[unsafe(no_mangle)]
pub extern "system" fn Java_com_ylk_hppet_HppetBridge_nativeServiceChanged(
    _env: *mut core::ffi::c_void,
    _class: *mut core::ffi::c_void,
) {
    hppet_ui::platform::android::service_changed();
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