mod commands;
#[cfg(target_os = "android")]
mod updater;
#[cfg(target_os = "android")]
mod vpn;

use std::sync::Arc;

use hppet_core::app::{AppCore, CoreDeps};
use hppet_core::event::{CoreEvent, EventSink};

#[cfg(desktop)]
use tauri::{
    menu::{MenuBuilder, MenuItemBuilder},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
};
use tauri::{Emitter, Manager, WindowEvent};

use commands::AppState;

/// 把 core 的 `CoreEvent` 转发为 Tauri 事件。
struct TauriEventSink(tauri::AppHandle);

impl EventSink for TauriEventSink {
    fn emit(&self, event: CoreEvent) {
        match event {
            CoreEvent::EngineLog(line) => {
                let _ = self.0.emit("engine-log", line);
            }
            CoreEvent::UpdateProgress(progress) => {
                let _ = self.0.emit("update-progress", progress);
            }
        }
    }
}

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
            let sink: Arc<dyn EventSink> = Arc::new(TauriEventSink(app.handle().clone()));
            #[cfg(target_os = "android")]
            let deps = CoreDeps {
                sink,
                vpn: Arc::new(vpn::TauriVpn::new(app.handle().clone())),
            };
            #[cfg(not(target_os = "android"))]
            let deps = CoreDeps { sink };
            let core = AppCore::new(data_dir, deps)?;
            app.manage(core);

            let tray_ready = match setup_tray(app) {
                Ok(()) => true,
                Err(error) => {
                    eprintln!("[hppet] 托盘初始化失败：{error}");
                    false
                }
            };
            sync_tray_toggle(app.handle(), false);
            // 自动连接统一由前端 init() 触发：那里有内核就绪判断、界面即时刷新，
            // 也避免与前端同时启动造成内核启动竞争、主线程卡死。

            if std::env::args().any(|arg| arg == "--autostart") {
                let silent_start = app
                    .try_state::<AppState>()
                    .and_then(|state| {
                        state
                            .store
                            .lock()
                            .ok()
                            .map(|store| store.settings.silent_start)
                    })
                    .unwrap_or(true);
                if silent_start && tray_ready {
                    if let Some(window) = app.get_webview_window("main") {
                        let _ = window.hide();
                    }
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
            commands::profile_reorder,
            commands::settings_save,
            commands::vpn_service_status,
            commands::vpn_install_service,
            commands::vpn_uninstall_service,
            commands::vpn_restart_service,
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
            commands::kernel_delete,
            commands::kernel_dir_set,
            commands::kernel_dir_reset,
            commands::android_kernel_list,
            commands::android_kernel_install,
            commands::android_kernel_delete,
            commands::android_kernel_use,
            commands::android_restart,
            commands::app_update_check,
            commands::desktop_update_download,
            commands::desktop_update_install,
            commands::restart_app,
            commands::android_update_start,
            commands::android_update_status,
            commands::android_update_install,
            commands::android_update_request_permission,
            commands::profiles_export,
            commands::proxy_script_export,
            commands::profiles_import,
            commands::probe_external_core,
            commands::kill_external_core,
        ])
        .build(tauri::generate_context!())
        .expect("error while building tauri application");

    app.run(|handle, event| {
        if let tauri::RunEvent::ExitRequested { .. } = event {
            if let Some(state) = handle.try_state::<AppState>() {
                // Android：关闭「服务跟随应用退出」时，UI 进程退出不应停止 :vpn 服务。
                #[cfg(target_os = "android")]
                {
                    let follow = state
                        .store
                        .lock()
                        .map(|s| s.settings.vpn_follow_app_exit)
                        .unwrap_or(false);
                    if !follow {
                        return;
                    }
                }
                if let Ok(mut engine) = state.engine.lock() {
                    engine.stop("应用退出");
                }
            }
        }
    });
}
