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

/// schtasks /XML 默认输出 UTF-16LE（带 BOM），直接按 UTF-8 读会得到乱码。
#[cfg(windows)]
fn decode_output(bytes: &[u8]) -> String {
    if bytes.len() >= 2 && bytes[0] == 0xFF && bytes[1] == 0xFE {
        let units: Vec<u16> = bytes[2..]
            .chunks_exact(2)
            .map(|chunk| u16::from_le_bytes([chunk[0], chunk[1]]))
            .collect();
        String::from_utf16_lossy(&units)
    } else {
        String::from_utf8_lossy(bytes).into_owned()
    }
}

/// 计划任务实际要运行的程序路径；任务不存在或查询失败返回 None。
#[cfg(windows)]
fn task_command() -> Option<String> {
    let mut cmd = Command::new("schtasks");
    cmd.args(["/Query", "/TN", TASK_NAME, "/XML"])
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    no_window(&mut cmd);
    let output = cmd.output().ok()?;
    if !output.status.success() {
        return None;
    }
    let xml = decode_output(&output.stdout);
    let command = xml.split("<Command>").nth(1)?.split("</Command>").next()?.trim();
    Some(
        command
            .replace("&quot;", "\"")
            .replace("&apos;", "'")
            .replace("&lt;", "<")
            .replace("&gt;", ">")
            .replace("&amp;", "&"),
    )
}

#[cfg(windows)]
fn points_to_current(command: &str) -> bool {
    std::env::current_exe()
        .map(|exe| command.trim_matches('"').eq_ignore_ascii_case(&exe.to_string_lossy()))
        .unwrap_or(false)
}

/// 只认「任务存在且指向当前 exe」：升级或换安装目录后任务仍指向旧版，
/// 不能算开启，否则界面会显示已开启、开机却启动旧版本。
#[cfg(windows)]
pub fn enabled() -> bool {
    task_command().is_some_and(|command| points_to_current(&command))
}

/// 升级/换目录后计划任务仍指向旧版 exe：先删旧任务，再按当前路径重建。
/// 重建需要管理员权限；失败时保持「未开启」，至少不会开机启动旧版本。
#[cfg(windows)]
pub fn ensure_current() -> Result<bool, String> {
    let Some(command) = task_command() else {
        return Ok(false);
    };
    if points_to_current(&command) {
        return Ok(true);
    }
    let mut cmd = Command::new("schtasks");
    cmd.args(["/Delete", "/TN", TASK_NAME, "/F"])
        .stdout(Stdio::null())
        .stderr(Stdio::null());
    no_window(&mut cmd);
    let _ = cmd.status();
    match set(true) {
        Ok(enabled) => Ok(enabled),
        Err(error) => Err(format!("开机自启指向旧版本，旧任务已清理，重新开启失败：{error}")),
    }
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

#[cfg(not(windows))]
pub fn ensure_current() -> Result<bool, String> {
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
