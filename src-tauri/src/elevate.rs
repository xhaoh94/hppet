#![allow(dead_code)]

#[cfg(windows)]
use std::{
    ffi::OsStr,
    os::windows::ffi::OsStrExt,
    ptr::{null, null_mut},
};

#[cfg(windows)]
#[link(name = "shell32")]
unsafe extern "system" {
    fn IsUserAnAdmin() -> i32;
    fn ShellExecuteW(
        hwnd: *mut core::ffi::c_void,
        op: *const u16,
        file: *const u16,
        parameters: *const u16,
        directory: *const u16,
        show: i32,
    ) -> *mut core::ffi::c_void;
}

#[cfg(windows)]
fn wide(value: &str) -> Vec<u16> {
    OsStr::new(value)
        .encode_wide()
        .chain(std::iter::once(0))
        .collect()
}

#[cfg(windows)]
pub fn is_elevated() -> bool {
    unsafe { IsUserAnAdmin() != 0 }
}

#[cfg(target_os = "linux")]
pub fn is_elevated() -> bool {
    std::fs::read_to_string("/proc/self/status")
        .ok()
        .and_then(|status| {
            status
                .lines()
                .find(|line| line.starts_with("Uid:"))
                .and_then(|line| line.split_whitespace().nth(2)?.parse::<u32>().ok())
        })
        .map(|uid| uid == 0)
        .unwrap_or(false)
}

#[cfg(not(any(windows, target_os = "linux")))]
pub fn is_elevated() -> bool {
    true
}

#[cfg(windows)]
pub fn relaunch_as_admin() -> Result<(), String> {
    const SW_SHOWNORMAL: i32 = 1;

    let exe = std::env::current_exe().map_err(|e| format!("获取程序路径失败：{e}"))?;
    let exe_w = wide(&exe.to_string_lossy());
    let op_w = wide("runas");

    let args: Vec<String> = std::env::args().skip(1).collect();
    let params_w = wide(&args.join(" "));

    let result = unsafe {
        ShellExecuteW(
            null_mut(),
            op_w.as_ptr(),
            exe_w.as_ptr(),
            params_w.as_ptr(),
            null(),
            SW_SHOWNORMAL,
        )
    };

    if (result as isize) <= 32 {
        Err("提权被取消，或系统拒绝了请求".into())
    } else {
        Ok(())
    }
}

#[cfg(target_os = "linux")]
pub fn relaunch_as_admin() -> Result<(), String> {
    use std::process::Command;
    let exe = std::env::current_exe().map_err(|e| format!("获取程序路径失败：{e}"))?;
    let mut cmd = Command::new("pkexec");
    cmd.arg(exe);
    cmd.args(std::env::args().skip(1));
    cmd.spawn()
        .map(|_| ())
        .map_err(|e| format!("启动 pkexec 失败：{e}（请安装 polkit 或在终端以 root 运行）"))
}

#[cfg(not(any(windows, target_os = "linux")))]
pub fn relaunch_as_admin() -> Result<(), String> {
    Err("当前平台不需要手动提权".into())
}
