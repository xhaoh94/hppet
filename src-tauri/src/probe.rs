use std::path::{Path, PathBuf};
use std::process::Command;

use serde::Serialize;
use sysinfo::{ProcessesToUpdate, System};

#[derive(Serialize, Default, Clone)]
#[serde(rename_all = "camelCase")]
pub struct ExternalCore {
    /// 是否发现正在运行的 easytier 内核
    pub found: bool,
    /// 是否通过了 RPC 协议验证（cli 能读到 node info）
    pub verified: bool,
    pub pid: u32,
    pub rpc: String,
    pub core_path: String,
    pub version: String,
    pub network_name: String,
    pub hostname: String,
}

/// 从内核命令行里解析 --rpc-portal，缺省 127.0.0.1:15888
fn parse_rpc(args: &[String]) -> String {
    let mut i = 0;
    while i < args.len() {
        let arg = &args[i];
        if arg == "--rpc-portal" {
            if let Some(value) = args.get(i + 1) {
                return value.clone();
            }
        }
        if let Some(value) = arg.strip_prefix("--rpc-portal=") {
            return value.to_string();
        }
        i += 1;
    }
    "127.0.0.1:15888".to_string()
}

/// 在 config 文本里取 network_name
fn extract_network(config: &str) -> String {
    for line in config.lines() {
        let line = line.trim();
        if let Some(rest) = line.strip_prefix("network_name") {
            let rest = rest.trim_start();
            let rest = rest.strip_prefix('=').unwrap_or(rest).trim();
            return rest.trim_matches('"').to_string();
        }
    }
    String::new()
}

fn cli_beside(core_path: &str) -> Option<PathBuf> {
    if core_path.is_empty() {
        return None;
    }
    let name = if cfg!(windows) {
        "easytier-cli.exe"
    } else {
        "easytier-cli"
    };
    let candidate = Path::new(core_path).with_file_name(name);
    candidate.exists().then_some(candidate)
}

/// 用官方 cli 做协议级验证：能返回带 version + config 的 node info，
/// 才说明该端口确实在说 EasyTier 的 RPC，而不是别的程序碰巧占了端口。
fn verify(cli: &Path, rpc: &str) -> Option<(String, String, String)> {
    let mut cmd = Command::new(cli);
    cmd.args(["-o", "json", "-p", rpc, "node", "info"]);

    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }

    let output = cmd.output().ok()?;
    if !output.status.success() {
        return None;
    }

    let value: serde_json::Value = serde_json::from_slice(&output.stdout).ok()?;
    let version = value.get("version")?.as_str()?.to_string();
    let config = value.get("config")?.as_str()?;
    let hostname = value
        .get("hostname")
        .and_then(|v| v.as_str())
        .unwrap_or("")
        .to_string();

    Some((version, extract_network(config), hostname))
}

pub fn probe() -> ExternalCore {
    let mut sys = System::new();
    sys.refresh_processes(ProcessesToUpdate::All, true);

    let mut candidate: Option<(u32, String, String)> = None;
    for (pid, process) in sys.processes() {
        let name = process.name().to_string_lossy().to_lowercase();
        if !name.starts_with("easytier-core") {
            continue;
        }
        let exe = process
            .exe()
            .map(|p| p.to_string_lossy().to_string())
            .unwrap_or_default();
        let args: Vec<String> = process
            .cmd()
            .iter()
            .map(|s| s.to_string_lossy().to_string())
            .collect();
        candidate = Some((pid.as_u32(), exe, parse_rpc(&args)));
        break;
    }

    let Some((pid, core_path, rpc)) = candidate else {
        return ExternalCore::default();
    };

    let mut result = ExternalCore {
        found: true,
        pid,
        rpc: rpc.clone(),
        core_path: core_path.clone(),
        ..Default::default()
    };

    if let Some(cli) = cli_beside(&core_path) {
        if let Some((version, network, hostname)) = verify(&cli, &rpc) {
            result.verified = true;
            result.version = version;
            result.network_name = network;
            result.hostname = hostname;
        }
    }

    result
}

/// 结束外部内核（仅当 PID 属于 easytier-core 时才执行）
pub fn kill(pid: u32) -> Result<(), String> {
    let mut sys = System::new();
    sys.refresh_processes(ProcessesToUpdate::All, true);

    let ok = sys.processes().iter().any(|(p, process)| {
        p.as_u32() == pid
            && process
                .name()
                .to_string_lossy()
                .to_lowercase()
                .starts_with("easytier-core")
    });

    if !ok {
        return Err("没有找到对应的 easytier-core 进程".into());
    }

    #[cfg(windows)]
    {
        let mut cmd = Command::new("taskkill");
        cmd.args(["/PID", &pid.to_string(), "/F"]);
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
        let output = cmd.output().map_err(|e| format!("结束进程失败：{e}"))?;
        if !output.status.success() {
            return Err(String::from_utf8_lossy(&output.stderr).trim().to_string());
        }
    }

    #[cfg(not(windows))]
    {
        let status = Command::new("kill")
            .args(["-9", &pid.to_string()])
            .status()
            .map_err(|e| format!("结束进程失败：{e}"))?;
        if !status.success() {
            return Err("kill 返回失败".into());
        }
    }

    Ok(())
}
