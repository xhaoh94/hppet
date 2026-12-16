//! Android 平台适配：VPN 桥（JNI 调用 Kotlin `HppetBridge`）。
//!
//! 阶段 5 会在这里通过 `jni` crate 附着线程并调用 Kotlin 静态方法；当前先提供可编译的
//! 占位实现，所有调用返回明确错误，便于 UI 层在模拟器上启动。

use async_trait::async_trait;
use hppet_core::models::PeerInfo;
use hppet_core::vpn::{StartPayload, VpnPlatform, VpnStatus};
use serde_json::Value;

pub struct AndroidVpn;

impl AndroidVpn {
    pub fn new() -> Self {
        Self
    }
}

impl Default for AndroidVpn {
    fn default() -> Self {
        Self::new()
    }
}

fn bridge_missing() -> String {
    "Android VPN 桥尚未接入".to_string()
}

#[async_trait]
impl VpnPlatform for AndroidVpn {
    async fn start(&self, _payload: &StartPayload) -> Result<(), String> {
        Err(bridge_missing())
    }

    fn stop(&self) -> Result<(), String> {
        Err(bridge_missing())
    }

    fn status(&self) -> VpnStatus {
        VpnStatus::default()
    }

    fn peers(&self) -> Result<Vec<PeerInfo>, String> {
        Ok(Vec::new())
    }

    async fn export_script(&self, _script: &str, _copy: bool) -> Result<bool, String> {
        Err(bridge_missing())
    }

    fn set_follow_app_exit(&self, _follow: bool) -> Result<(), String> {
        Err(bridge_missing())
    }

    fn service_status(&self) -> Result<Value, String> {
        Err(bridge_missing())
    }

    fn install_service(&self) -> Result<Value, String> {
        Err(bridge_missing())
    }

    fn uninstall_service(&self) -> Result<Value, String> {
        Err(bridge_missing())
    }

    fn restart_service(&self) -> Result<(), String> {
        Err(bridge_missing())
    }

    fn restart(&self) -> Result<(), String> {
        Err(bridge_missing())
    }
}