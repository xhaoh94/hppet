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

/// 用系统默认方式打开文件、安装包或 URL（Windows 走 ShellExecuteW，可触发 UAC 提权）。
#[cfg(windows)]
pub fn shell_open(file: &str, params: &str) -> Result<(), String> {
    const SW_SHOWNORMAL: i32 = 1;
    let file_w = wide(file);
    let op_w = wide("open");
    let params_w = wide(params);
    let result = unsafe {
        ShellExecuteW(
            null_mut(),
            op_w.as_ptr(),
            file_w.as_ptr(),
            params_w.as_ptr(),
            null(),
            SW_SHOWNORMAL,
        )
    };
    if (result as isize) <= 32 {
        Err(format!("启动外部程序失败（错误码 {}）", result as isize))
    } else {
        Ok(())
    }
}

#[cfg(not(windows))]
pub fn shell_open(_file: &str, _params: &str) -> Result<(), String> {
    Err("当前平台不支持 ShellExecute".into())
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

/// Linux：检查内核文件是否带有 CAP_NET_ADMIN，可在普通用户下直接创建 TUN。
#[cfg(target_os = "linux")]
pub fn core_has_net_admin(path: &str) -> bool {
    let path = path.trim();
    if path.is_empty() || !std::path::Path::new(path).is_file() {
        return false;
    }
    let Ok(output) = std::process::Command::new("getcap").arg(path).output() else {
        return false;
    };
    if !output.status.success() {
        return false;
    }
    output.stdout.split(|byte| *byte == b'\n').any(|line| {
        let line = String::from_utf8_lossy(line).to_lowercase();
        line.contains("cap_net_admin=")
            && line
                .split_once("cap_net_admin=")
                .map(|(_, flags)| flags.split_whitespace().next().unwrap_or(""))
                .map(|flags| flags.contains('e'))
                .unwrap_or(false)
    })
}

/// Linux：把用户目录里的内核复制到 root 管理的目录并设置 CAP_NET_ADMIN。
/// 首次调用会弹出一次 pkexec 授权；之后内核可在普通用户下直接运行。
#[cfg(target_os = "linux")]
pub fn install_core_with_cap(source_core: &str) -> Result<String, String> {
    use std::path::{Path, PathBuf};
    use std::process::Command;

    const INSTALL_ROOT: &str = "/usr/local/lib/hppet/engines";

    let source = Path::new(source_core.trim());
    if !source.is_file() {
        return Err(format!("内核文件不存在：{source_core}"));
    }
    if core_has_net_admin(source_core) {
        return Ok(source.to_string_lossy().into_owned());
    }

    let source_dir = source
        .parent()
        .ok_or_else(|| "无法确定内核所在目录".to_string())?;
    let raw_version = source_dir
        .file_name()
        .and_then(|name| name.to_str())
        .unwrap_or("");
    let version: String = raw_version
        .chars()
        .filter(|ch| ch.is_ascii_alphanumeric() || matches!(ch, '.' | '-' | '_'))
        .collect();
    let version = if version.is_empty() || version == "." || version == ".." {
        "custom".to_string()
    } else {
        version
    };

    let dest_dir = PathBuf::from(INSTALL_ROOT).join(version);
    let dest_core = dest_dir.join("easytier-core");
    let dest_dir_text = dest_dir.to_string_lossy().into_owned();
    let source_dir_text = source_dir.to_string_lossy().into_owned();

    // 参数通过位置参数传入，避免路径被 shell 解释。
    let script = r#"
set -eu
src="$1"
dest="$2"
if [ "$src" != "$dest" ]; then
  rm -rf -- "$dest"
  mkdir -p -- "$dest"
  cp -a -- "$src"/. "$dest"/
fi
chown -R root:root "$dest"
chmod 0755 "$dest"
chmod 0755 "$dest/easytier-core"
if [ -f "$dest/easytier-cli" ]; then chmod 0755 "$dest/easytier-cli"; fi
if ! command -v setcap >/dev/null 2>&1; then
  echo 'setcap 不可用，请先安装 libcap' >&2
  exit 20
fi
setcap cap_net_admin+ep "$dest/easytier-core"
"#;

    let output = Command::new("pkexec")
        .arg("sh")
        .arg("-c")
        .arg(script)
        .arg("hppet-install")
        .arg(&source_dir_text)
        .arg(&dest_dir_text)
        .output()
        .map_err(|e| format!("启动 pkexec 失败：{e}（请安装 polkit）"))?;

    if !output.status.success() {
        let err = String::from_utf8_lossy(&output.stderr);
        let err = err.trim();
        return Err(if err.is_empty() {
            "安装内核权限失败，授权可能被取消".to_string()
        } else {
            format!("安装内核权限失败：{err}")
        });
    }

    let dest = dest_core.to_string_lossy().into_owned();
    if !core_has_net_admin(&dest) {
        return Err("安装完成，但没有检测到 CAP_NET_ADMIN；请确认已安装 libcap".into());
    }
    Ok(dest)
}

#[cfg(not(target_os = "linux"))]
pub fn core_has_net_admin(_path: &str) -> bool {
    false
}

#[cfg(not(target_os = "linux"))]
pub fn install_core_with_cap(source_core: &str) -> Result<String, String> {
    Ok(source_core.to_string())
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
    // Linux 下不要让整个 GUI 以 root 运行：WebKit/DBus 会话和用户配置都会出问题。
    // 连接时由 Engine 通过 pkexec 只提权 EasyTier 内核即可。
    Err("Linux 不需要以 root 重启整个应用；连接时会通过 pkexec 只提权 EasyTier 内核".into())
}

#[cfg(not(any(windows, target_os = "linux")))]
pub fn relaunch_as_admin() -> Result<(), String> {
    Err("当前平台不需要手动提权".into())
}
