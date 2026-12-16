//! 平台适配层：桌面与 Android 的条件编译入口。

#[cfg(not(target_os = "android"))]
pub mod desktop;

#[cfg(target_os = "android")]
pub mod android;

#[cfg(not(target_os = "android"))]
pub use desktop::InstanceOutcome;
