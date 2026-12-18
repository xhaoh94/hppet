//! Android 平台适配：通过 JNI 调用 Kotlin `HppetBridge`，由它管理独立 VPN 服务组件。
//!
//! UI 线程只读取缓存的状态；真正的 Binder 调用发生在后台刷新线程或 tokio 的
//! blocking 线程里，避免主线程被跨进程调用卡住。

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Condvar, Mutex};
use std::time::Duration;

use async_trait::async_trait;
use hppet_core::models::PeerInfo;
use hppet_core::vpn::{parse_peers, StartPayload, VpnPlatform, VpnStatus};
use jni::objects::{JClass, JObject, JString, JValue};
use jni::{JNIEnv, JavaVM};
use serde_json::Value;

const BRIDGE_CLASS_NAME: &str = "com.ylk.hppet.HppetBridge";

/// 应用是否在前台：Activity 的 onResume/onPause 会更新它，后台时状态线程挂起。
static FOREGROUND: Mutex<bool> = Mutex::new(true);
static FOREGROUND_CV: Condvar = Condvar::new();
/// 只有组网/节点页需要节点列表，其他页面不查。
static NEED_INFO: AtomicBool = AtomicBool::new(false);
/// 回到前台时刷新一次 VPN 服务组件状态：安装/卸载都要经过系统界面。
static SERVICE_CHECK: AtomicBool = AtomicBool::new(false);

pub(crate) fn is_foreground() -> bool {
    FOREGROUND.lock().map(|guard| *guard).unwrap_or(true)
}

pub(crate) fn set_need_info(need: bool) {
    NEED_INFO.store(need, Ordering::Relaxed);
}

/// Activity 前后台切换（`HppetBridge.nativeSetForeground` 的 JNI 入口在
/// `hppet-android` 的 cdylib 根，避免被链接器当作未使用代码丢弃）。
pub fn set_foreground(foreground: bool) {
    if let Ok(mut guard) = FOREGROUND.lock() {
        *guard = foreground;
    }
    if foreground {
        SERVICE_CHECK.store(true, Ordering::Relaxed);
        FOREGROUND_CV.notify_all();
    }
}

/// 取走一次待刷新的服务组件检查请求。
/// 服务组件安装/卸载后由 Kotlin 广播监听调用：下次 `update` 重查一次状态。
pub fn service_changed() {
    SERVICE_CHECK.store(true, Ordering::Relaxed);
}

pub(crate) fn take_service_check() -> bool {
    SERVICE_CHECK.swap(false, Ordering::Relaxed)
}

pub struct AndroidVpn {
    status: Arc<Mutex<VpnStatus>>,
    info: Arc<Mutex<String>>,
}

impl AndroidVpn {
    pub fn new() -> Self {
        let status = Arc::new(Mutex::new(VpnStatus::default()));
        let info = Arc::new(Mutex::new(String::new()));
        {
            let status = status.clone();
            let info = info.clone();
            std::thread::spawn(move || loop {
                // 后台时挂起：不查状态、不唤醒 CPU，回到前台会立即补一次
                let mut guard = match FOREGROUND.lock() {
                    Ok(guard) => guard,
                    Err(_) => return,
                };
                while !*guard {
                    guard = match FOREGROUND_CV.wait(guard) {
                        Ok(guard) => guard,
                        Err(_) => return,
                    };
                }
                drop(guard);
                if let Ok(raw) = call_no_args("status") {
                    if let Ok(parsed) = serde_json::from_str::<VpnStatus>(&raw) {
                        if let Ok(mut guard) = status.lock() {
                            *guard = parsed;
                        }
                    }
                }
                if NEED_INFO.load(Ordering::Relaxed) {
                    if let Ok(raw) = call_no_args("info") {
                        if let Ok(mut guard) = info.lock() {
                            *guard = raw;
                        }
                    }
                }
                std::thread::sleep(Duration::from_secs(2));
            });
        }
        Self { status, info }
    }
}

impl Default for AndroidVpn {
    fn default() -> Self {
        Self::new()
    }
}

fn with_env<R>(f: impl FnOnce(&mut JNIEnv<'_>) -> Result<R, String>) -> Result<R, String> {
    let vm = unsafe { JavaVM::from_raw(ndk_context::android_context().vm().cast()) }
        .map_err(|error| format!("获取 JavaVM 失败：{error}"))?;
    let mut env = vm
        .attach_current_thread()
        .map_err(|error| format!("附着 JNI 线程失败：{error}"))?;
    f(&mut env)
}

/// attach 出来的原生线程没有应用 ClassLoader，`FindClass` 会去系统路径找类；
/// 必须通过 Application Context 的 ClassLoader 加载 HppetBridge。
fn bridge_class<'local>(env: &mut JNIEnv<'local>) -> Result<JClass<'local>, String> {
    let context = unsafe { JObject::from_raw(ndk_context::android_context().context().cast()) };
    let loader = env
        .call_method(&context, "getClassLoader", "()Ljava/lang/ClassLoader;", &[])
        .map_err(|error| format!("获取 ClassLoader 失败：{error}"))?
        .l()
        .map_err(|error| format!("读取 ClassLoader 失败：{error}"))?;
    let name = env
        .new_string(BRIDGE_CLASS_NAME)
        .map_err(|error| format!("创建类名字符串失败：{error}"))?;
    let class = env
        .call_method(
            &loader,
            "loadClass",
            "(Ljava/lang/String;)Ljava/lang/Class;",
            &[JValue::Object(&name)],
        )
        .map_err(|error| format!("加载 HppetBridge 失败：{error}"))?
        .l()
        .map_err(|error| format!("读取 HppetBridge 类失败：{error}"))?;
    Ok(JClass::from(class))
}

fn call_static(
    env: &mut JNIEnv<'_>,
    method: &str,
    signature: &str,
    args: &[JValue<'_, '_>],
) -> Result<String, String> {
    let class = bridge_class(env)?;
    let result = match env.call_static_method(class, method, signature, args) {
        Ok(value) => value,
        Err(error) => {
            env.exception_describe().ok();
            env.exception_clear().ok();
            return Err(format!("调用 HppetBridge.{method} 失败：{error}"));
        }
    };
    let object = result
        .l()
        .map_err(|error| format!("读取 HppetBridge.{method} 返回值失败：{error}"))?;
    if object.is_null() {
        return Ok(String::new());
    }
    let text = unsafe { JString::from_raw(object.into_raw()) };
    env.get_string(&text)
        .map(Into::into)
        .map_err(|error| format!("读取 HppetBridge.{method} 字符串失败：{error}"))
}

fn call_no_args(method: &str) -> Result<String, String> {
    with_env(|env| call_static(env, method, "()Ljava/lang/String;", &[]))
}

/// 交给系统下载管理器下载更新包；返回 Kotlin 的 JSON 结果。
pub(crate) fn download_update(url: &str, sha256: &str, version: &str) -> Result<String, String> {
    with_env(|env| {
        let url = env
            .new_string(url)
            .map_err(|error| format!("创建 JNI 字符串失败：{error}"))?;
        let sha256 = env
            .new_string(sha256)
            .map_err(|error| format!("创建 JNI 字符串失败：{error}"))?;
        let version = env
            .new_string(version)
            .map_err(|error| format!("创建 JNI 字符串失败：{error}"))?;
        call_static(
            env,
            "downloadUpdate",
            "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;",
            &[
                JValue::Object(&url),
                JValue::Object(&sha256),
                JValue::Object(&version),
            ],
        )
    })
}

fn call_string_arg(method: &str, arg: &str) -> Result<String, String> {
    with_env(|env| {
        let param = env
            .new_string(arg)
            .map_err(|error| format!("创建 JNI 字符串失败：{error}"))?;
        call_static(
            env,
            method,
            "(Ljava/lang/String;)Ljava/lang/String;",
            &[JValue::Object(&param)],
        )
    })
}

fn call_bool_arg(method: &str, value: bool) -> Result<String, String> {
    with_env(|env| {
        call_static(
            env,
            method,
            "(Z)Ljava/lang/String;",
            &[JValue::Bool(value as u8)],
        )
    })
}

fn call_script(method: &str, script: &str, copy: bool) -> Result<String, String> {
    with_env(|env| {
        let param = env
            .new_string(script)
            .map_err(|error| format!("创建 JNI 字符串失败：{error}"))?;
        call_static(
            env,
            method,
            "(Ljava/lang/String;Z)Ljava/lang/String;",
            &[JValue::Object(&param), JValue::Bool(copy as u8)],
        )
    })
}

fn parse_ok(raw: &str, method: &str) -> Result<Value, String> {
    serde_json::from_str(raw)
        .map_err(|error| format!("解析 HppetBridge.{method} 结果失败：{error}"))
}

#[async_trait]
impl VpnPlatform for AndroidVpn {
    async fn start(&self, payload: &StartPayload) -> Result<(), String> {
        let json = serde_json::to_string(payload)
            .map_err(|error| format!("序列化 VPN 启动参数失败：{error}"))?;
        let raw = tokio::task::spawn_blocking(move || call_string_arg("start", &json))
            .await
            .map_err(|error| format!("VPN 启动任务失败：{error}"))??;
        let value = parse_ok(&raw, "start")?;
        if value.get("ok").and_then(Value::as_bool) == Some(true) {
            Ok(())
        } else {
            Err(value
                .get("error")
                .and_then(Value::as_str)
                .unwrap_or("安卓 VPN 启动失败")
                .to_string())
        }
    }

    fn stop(&self) -> Result<(), String> {
        let raw = call_no_args("stop")?;
        let value = parse_ok(&raw, "stop")?;
        if value.get("ok").and_then(Value::as_bool) == Some(true) {
            if let Ok(mut guard) = self.status.lock() {
                *guard = VpnStatus::default();
            }
            Ok(())
        } else {
            Err(value
                .get("error")
                .and_then(Value::as_str)
                .unwrap_or("停止 VPN 失败")
                .to_string())
        }
    }

    fn status(&self) -> VpnStatus {
        // 主包重启后缓存是空的，主动问一次服务组件，界面不用等下一次轮询才同步。
        if let Ok(raw) = call_no_args("status")
            && let Ok(value) = parse_ok(&raw, "status")
        {
            let status = VpnStatus {
                running: value.get("running").and_then(Value::as_bool).unwrap_or(false),
                recovery: value
                    .get("recovery")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .to_string(),
                profile_id: value
                    .get("profileId")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .to_string(),
                ipv4: value.get("ipv4").and_then(Value::as_str).unwrap_or("").to_string(),
            };
            if let Ok(mut guard) = self.status.lock() {
                *guard = status.clone();
            }
            return status;
        }
        self.status
            .lock()
            .map(|guard| guard.clone())
            .unwrap_or_default()
    }

    fn peers(&self) -> Result<Vec<PeerInfo>, String> {
        let raw = self
            .info
            .lock()
            .map(|guard| guard.clone())
            .unwrap_or_default();
        if raw.is_empty() || raw == "{}" {
            return Ok(Vec::new());
        }
        parse_peers(&raw)
    }

    async fn export_script(&self, script: &str, copy: bool) -> Result<bool, String> {
        let script = script.to_string();
        let raw = tokio::task::spawn_blocking(move || call_script("exportScript", &script, copy))
            .await
            .map_err(|error| format!("导出脚本任务失败：{error}"))??;
        Ok(raw == "true")
    }

    fn set_follow_app_exit(&self, follow: bool) -> Result<(), String> {
        let raw = call_bool_arg("setFollowAppExit", follow)?;
        let value = parse_ok(&raw, "setFollowAppExit")?;
        if value.get("ok").and_then(Value::as_bool) == Some(true) {
            Ok(())
        } else {
            Err("保存服务设置失败".into())
        }
    }

    fn service_status(&self) -> Result<Value, String> {
        let raw = call_no_args("serviceStatus")?;
        parse_ok(&raw, "serviceStatus")
    }

    fn install_service(&self) -> Result<Value, String> {
        let raw = call_no_args("installService")?;
        parse_ok(&raw, "installService")
    }

    fn uninstall_service(&self) -> Result<Value, String> {
        let raw = call_no_args("uninstallService")?;
        parse_ok(&raw, "uninstallService")
    }

    fn restart_service(&self) -> Result<(), String> {
        let raw = call_no_args("restartService")?;
        let value = parse_ok(&raw, "restartService")?;
        if value.get("ok").and_then(Value::as_bool) == Some(true) {
            Ok(())
        } else {
            Err("重启 VPN 服务组件失败".into())
        }
    }

    fn restart(&self) -> Result<(), String> {
        let _ = call_no_args("restart")?;
        Ok(())
    }
}