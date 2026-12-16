#![cfg(target_os = "android")]

use serde::Deserialize;
use serde_json::Value;
use tauri::plugin::{Builder, PluginHandle, TauriPlugin};
use tauri::{AppHandle, Manager, Runtime, Wry};

use hppet_core::models::PeerInfo;
use hppet_core::vpn::{parse_peers, StartPayload, VpnPlatform, VpnStatus};

pub struct VpnHandle<R: Runtime> {
    handle: PluginHandle<R>,
}

pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new("vpn")
        .setup(|app, api| {
            let handle = api.register_android_plugin("com.ylk.hppet.vpn", "VpnPlugin")?;
            app.manage(VpnHandle::<R> { handle });
            Ok(())
        })
        .build()
}

#[derive(Deserialize, Default)]
struct StartResponse {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    ipv4: Option<String>,
}

#[derive(Deserialize, Default)]
struct InfoResponse {
    #[serde(default)]
    info: Option<String>,
}

/// Tauri 平台实现：通过旧 Android 插件调用 `VpnPlugin` 的 VPN 能力。
pub struct TauriVpn {
    app: AppHandle,
}

impl TauriVpn {
    pub fn new(app: AppHandle) -> Self {
        Self { app }
    }

    fn plugin(&self) -> Result<tauri::State<'_, VpnHandle<Wry>>, String> {
        self.app
            .try_state::<VpnHandle<Wry>>()
            .ok_or_else(|| "VPN 插件尚未初始化".to_string())
    }

    fn collect_info(&self) -> Result<String, String> {
        let handle = self.plugin()?;
        let response: InfoResponse = handle
            .handle
            .run_mobile_plugin("info", serde_json::json!({}))
            .map_err(|e| format!("读取组网信息失败：{e}"))?;
        Ok(response.info.unwrap_or_else(|| "{}".into()))
    }
}

#[async_trait::async_trait]
impl VpnPlatform for TauriVpn {
    async fn start(&self, payload: &StartPayload) -> Result<(), String> {
        let handle = self.plugin()?;
        let response: StartResponse = handle
            .handle
            .run_mobile_plugin_async("start", payload)
            .await
            .map_err(|e| format!("启动安卓 VPN 失败：{e}"))?;
        if !response.ok {
            return Err(response
                .ipv4
                .unwrap_or_else(|| "安卓 VPN 启动失败".into()));
        }
        Ok(())
    }

    fn stop(&self) -> Result<(), String> {
        let handle = self.plugin()?;
        let _: Value = handle
            .handle
            .run_mobile_plugin("stop", serde_json::json!({}))
            .map_err(|e| format!("停止安卓 VPN 失败：{e}"))?;
        Ok(())
    }

    fn status(&self) -> VpnStatus {
        let Ok(handle) = self.plugin() else {
            return VpnStatus::default();
        };
        handle
            .handle
            .run_mobile_plugin::<VpnStatus>("status", serde_json::json!({}))
            .unwrap_or_default()
    }

    fn peers(&self) -> Result<Vec<PeerInfo>, String> {
        let raw = self.collect_info()?;
        parse_peers(&raw)
    }

    async fn export_script(&self, script: &str, copy: bool) -> Result<bool, String> {
        let handle = self.plugin()?;
        let result: Value = handle
            .handle
            .run_mobile_plugin_async(
                "exportScript",
                serde_json::json!({ "script": script, "copy": copy }),
            )
            .await
            .map_err(|e| format!("导出脚本失败：{e}"))?;
        Ok(result["ok"].as_bool().unwrap_or(false))
    }

    fn set_follow_app_exit(&self, follow: bool) -> Result<(), String> {
        let handle = self.plugin()?;
        let _: Value = handle
            .handle
            .run_mobile_plugin("setFollowAppExit", serde_json::json!({ "value": follow }))
            .map_err(|e| format!("同步 VPN 服务设置失败：{e}"))?;
        Ok(())
    }

    fn service_status(&self) -> Result<Value, String> {
        let handle = self.plugin()?;
        handle
            .handle
            .run_mobile_plugin("serviceStatus", serde_json::json!({}))
            .map_err(|e| format!("读取 VPN 服务组件状态失败：{e}"))
    }

    fn install_service(&self) -> Result<Value, String> {
        let handle = self.plugin()?;
        handle
            .handle
            .run_mobile_plugin("installService", serde_json::json!({}))
            .map_err(|e| format!("打开 VPN 服务组件安装器失败：{e}"))
    }

    fn uninstall_service(&self) -> Result<Value, String> {
        let handle = self.plugin()?;
        handle
            .handle
            .run_mobile_plugin("uninstallService", serde_json::json!({}))
            .map_err(|e| format!("打开 VPN 服务组件卸载页失败：{e}"))
    }

    fn restart_service(&self) -> Result<(), String> {
        let handle = self.plugin()?;
        let _: Value = handle
            .handle
            .run_mobile_plugin("restartService", serde_json::json!({}))
            .map_err(|e| format!("重启 VPN 服务组件失败：{e}"))?;
        Ok(())
    }

    fn restart(&self) -> Result<(), String> {
        let handle = self.plugin()?;
        let _: Value = handle
            .handle
            .run_mobile_plugin("restart", serde_json::json!({}))
            .map_err(|e| format!("重启应用失败：{e}"))?;
        Ok(())
    }
}
