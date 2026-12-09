mod commands;
mod elevate;
mod engine;
mod kernel;
mod models;
mod monitor;
mod probe;
mod store;
mod updater;
#[cfg(target_os = "android")]
mod vpn;

use std::sync::Mutex;

#[cfg(desktop)]
use tauri::{
    menu::{MenuBuilder, MenuItemBuilder},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
};
#[cfg(desktop)]
use tauri::Emitter;
use tauri::{Manager, WindowEvent};

use commands::AppState;

/// 托盘的「连接 / 断开」菜单项句柄，用于跟随内核状态改文案
#[cfg(desktop)]
pub struct TrayToggle(pub std::sync::Mutex<Option<tauri::menu::MenuItem<tauri::Wry>>>);

/// 托盘菜单的「连接 / 断开」文案跟随内核状态
#[cfg(desktop)]
pub fn sync_tray_toggle(app: &tauri::AppHandle, running: bool) {
    if let Some(state) = app.try_state::<TrayToggle>() {
        if let Ok(guard) = state.0.lock() {
            if let Some(item) = guard.as_ref() {
                let _ = item.set_text(if running { "断开连接" } else { "连接" });
            }
        }
    }
}

#[cfg(mobile)]
pub fn sync_tray_toggle(_app: &tauri::AppHandle, _running: bool) {}

#[cfg(desktop)]
fn show_main(app: &tauri::AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.show();
        #[cfg(desktop)]
        let _ = window.unminimize();
        let _ = window.set_focus();
    }
}

#[cfg(desktop)]
fn setup_tray(app: &tauri::App) -> tauri::Result<()> {
    let show = MenuItemBuilder::with_id("show", "显示主界面").build(app)?;
    let toggle = MenuItemBuilder::with_id("toggle", "连接").build(app)?;
    let quit = MenuItemBuilder::with_id("quit", "退出 hppet").build(app)?;

    let menu = MenuBuilder::new(app)
        .items(&[&show, &toggle, &quit])
        .build()?;

    let mut builder = TrayIconBuilder::with_id("hppet-tray")
        .menu(&menu)
        .tooltip("hppet")
        .show_menu_on_left_click(false);

    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }

    app.manage(TrayToggle(std::sync::Mutex::new(Some(toggle.clone()))));

    builder
        .on_menu_event(|app, event| match event.id().as_ref() {
            "show" => show_main(app),
            "toggle" => {
                let _ = app.emit("tray-toggle", ());
                show_main(app);
            }
            "quit" => app.exit(0),
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                ..
            } = event
            {
                show_main(tray.app_handle());
            }
        })
        .build(app)?;

    Ok(())
}

#[cfg(mobile)]
fn setup_tray(_app: &tauri::App) -> tauri::Result<()> {
    Ok(())
}

fn auto_connect(app: &tauri::AppHandle) {
    let state = app.state::<AppState>();

    let (enabled, profile, core_path) = {
        let Ok(s) = state.store.lock() else {
            return;
        };
        let profile = s
            .settings
            .last_profile_id
            .as_ref()
            .and_then(|id| s.profiles.iter().find(|p| &p.id == id).cloned());
        (
            s.settings.auto_connect,
            profile,
            s.settings.core_path.clone(),
        )
    };

    if !enabled {
        return;
    }
    let Some(profile) = profile else {
        return;
    };
    #[cfg(not(target_os = "android"))]
    if core_path.is_empty() {
        return;
    }

    #[cfg(target_os = "android")]
    {
        let _ = &core_path;
        if crate::engine::start_android(app, &state.engine, &profile).is_ok() {
            sync_tray_toggle(app, true);
        }
    }

    #[cfg(not(target_os = "android"))]
    {
        let core_path = match crate::commands::prepare_core(app, &core_path, profile.no_tun) {
            Ok(path) => path,
            Err(error) => {
                eprintln!("[hppet] 自动连接前准备内核权限失败：{error}");
                return;
            }
        };
        if let Ok(mut engine) = state.engine.lock() {
            if engine.start(app, &profile, &core_path).is_ok() {
                sync_tray_toggle(app, true);
            }
        }
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    #[allow(unused_mut)]
    let mut builder = tauri::Builder::default();

    #[cfg(desktop)]
    {
        builder = builder.plugin(tauri_plugin_single_instance::init(|app, _argv, _cwd| {
            show_main(app);
        }));
    }

    #[cfg(target_os = "android")]
    {
        builder = builder.plugin(vpn::init());
        builder = builder.plugin(updater::init());
    }

    #[cfg(desktop)]
    {
        builder = builder.plugin(tauri_plugin_updater::Builder::new().build());
    }

    let app = builder
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_dialog::init())
        .setup(|app| {
            let data_dir = app.path().app_data_dir()?;
            let store = store::Store::load(data_dir);
            let core_path = store.settings.core_path.clone();

            let http = reqwest::Client::builder()
                .user_agent("hppet/0.1")
                .timeout(std::time::Duration::from_secs(25))
                .build()
                .map_err(|e| e.to_string())?;

            app.manage(AppState {
                store: Mutex::new(store),
                engine: Mutex::new(engine::Engine {
                    core_path,
                    ..Default::default()
                }),
                http,
                external: Mutex::new(None),
            });

            if let Err(error) = setup_tray(app) {
                eprintln!("[hppet] 托盘初始化失败：{error}");
            }
            sync_tray_toggle(app.handle(), false);
            #[cfg(target_os = "android")]
            {
                let auto_connect_handle = app.handle().clone();
                std::thread::spawn(move || {
                    std::thread::sleep(std::time::Duration::from_secs(1));
                    auto_connect(&auto_connect_handle);
                });
            }
            #[cfg(not(target_os = "android"))]
            {
                let auto_connect_handle = app.handle().clone();
                std::thread::spawn(move || {
                    std::thread::sleep(std::time::Duration::from_secs(1));
                    auto_connect(&auto_connect_handle);
                });
            }

            if std::env::args().any(|arg| arg == "--autostart") {
                if let Some(window) = app.get_webview_window("main") {
                    let _ = window.hide();
                }
            }

            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                let minimize_to_tray = window
                    .app_handle()
                    .try_state::<AppState>()
                    .and_then(|state| {
                        state
                            .store
                            .lock()
                            .ok()
                            .map(|store| store.settings.minimize_to_tray)
                    })
                    .unwrap_or(true);

                if minimize_to_tray {
                    api.prevent_close();
                    let _ = window.hide();
                } else {
                    window.app_handle().exit(0);
                }
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::app_bootstrap,
            commands::profile_save,
            commands::profile_delete,
            commands::settings_save,
            commands::engine_start,
            commands::engine_stop,
            commands::engine_status,
            commands::engine_clear_logs,
            commands::set_autostart,
            commands::relaunch_admin,
            commands::fetch_monitor_nodes,
            commands::fetch_peers,
            commands::kernel_list,
            commands::kernel_download,
            commands::android_kernel_list,
            commands::android_kernel_install,
            commands::android_kernel_use,
            commands::android_restart,
            commands::app_update_check,
            commands::android_update_start,
            commands::android_update_status,
            commands::android_update_install,
            commands::android_update_request_permission,
            commands::profiles_export,
            commands::profiles_import,
            commands::probe_external_core,
            commands::kill_external_core,
        ])
        .build(tauri::generate_context!())
        .expect("error while building tauri application");

    app.run(|handle, event| {
        if let tauri::RunEvent::ExitRequested { .. } = event {
            if let Some(state) = handle.try_state::<AppState>() {
                if let Ok(mut engine) = state.engine.lock() {
                    engine.stop(handle, "应用退出");
                }
            }
        }
    });
}
