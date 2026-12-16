#[cfg(windows)]
use std::process::Command;

#[cfg(windows)]
use std::process::Stdio;

#[cfg(windows)]
const TASK_NAME: &str = "hppet-autostart";

#[cfg(windows)]
fn no_window(cmd: &mut Command) {
    use std::os::windows::process::CommandExt;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    cmd.creation_flags(CREATE_NO_WINDOW);
}

#[cfg(windows)]
pub fn enabled() -> bool {
    let mut cmd = Command::new("schtasks");
    cmd.args(["/Query", "/TN", TASK_NAME])
        .stdout(Stdio::null())
        .stderr(Stdio::null());
    no_window(&mut cmd);
    cmd.status().map(|s| s.success()).unwrap_or(false)
}

#[cfg(windows)]
pub fn set(enable: bool) -> Result<bool, String> {
    use std::os::windows::process::CommandExt;

    if enable {
        if !crate::elevate::is_elevated() {
            return Err(
                "创建开机自启需要管理员权限，请先点顶部提示条里的「以管理员身份重启」".into(),
            );
        }

        let exe = std::env::current_exe().map_err(|e| format!("获取程序路径失败：{e}"))?;
        let mut cmd = Command::new("schtasks");
        cmd.raw_arg(format!(
            "/Create /TN {TASK_NAME} /TR \"\\\"{}\\\" --autostart\" /SC ONLOGON /RL HIGHEST /F",
            exe.display()
        ));
        no_window(&mut cmd);
        let output = cmd
            .output()
            .map_err(|e| format!("调用 schtasks 失败：{e}"))?;
        if !output.status.success() {
            return Err(format!(
                "创建计划任务失败：{}",
                String::from_utf8_lossy(&output.stderr).trim()
            ));
        }
    } else {
        let mut cmd = Command::new("schtasks");
        cmd.args(["/Delete", "/TN", TASK_NAME, "/F"]);
        no_window(&mut cmd);
        let output = cmd
            .output()
            .map_err(|e| format!("调用 schtasks 失败：{e}"))?;
        if !output.status.success() && enabled() {
            return Err(format!(
                "删除计划任务失败（需要管理员权限）：{}",
                String::from_utf8_lossy(&output.stderr).trim()
            ));
        }
    }

    Ok(enabled())
}

#[cfg(target_os = "linux")]
fn autostart_desktop_path() -> Option<std::path::PathBuf> {
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(std::path::PathBuf::from)
        .or_else(|| {
            std::env::var_os("HOME").map(|home| std::path::PathBuf::from(home).join(".config"))
        })?;
    Some(base.join("autostart").join("hppet.desktop"))
}

#[cfg(target_os = "linux")]
pub fn enabled() -> bool {
    autostart_desktop_path()
        .map(|path| path.is_file())
        .unwrap_or(false)
}

#[cfg(target_os = "linux")]
pub fn set(enable: bool) -> Result<bool, String> {
    let path = autostart_desktop_path().ok_or("无法确定 Linux 自启动目录")?;
    if enable {
        let exe = std::env::var_os("APPIMAGE")
            .map(std::path::PathBuf::from)
            .or_else(|| std::env::current_exe().ok())
            .ok_or("获取程序路径失败")?;
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent).map_err(|e| format!("创建自启动目录失败：{e}"))?;
        }
        let exec = exe.to_string_lossy();
        let content = format!(
            r#"[Desktop Entry]
Type=Application
Name=hppet
Comment=EasyTier 组网客户端
Exec="{exec}" --autostart
Terminal=false
X-GNOME-Autostart-enabled=true
"#
        );
        std::fs::write(&path, content).map_err(|e| format!("写入自启动文件失败：{e}"))?;
    } else if path.exists() {
        std::fs::remove_file(&path).map_err(|e| format!("删除自启动文件失败：{e}"))?;
    }
    Ok(enabled())
}

#[cfg(not(any(windows, target_os = "linux")))]
pub fn enabled() -> bool {
    false
}

#[cfg(not(any(windows, target_os = "linux")))]
pub fn set(_enable: bool) -> Result<bool, String> {
    Ok(false)
}
