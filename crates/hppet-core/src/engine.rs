use std::{
    collections::VecDeque,
    sync::{Arc, Mutex},
    time::{SystemTime, UNIX_EPOCH},
};

#[cfg(not(target_os = "android"))]
use std::{
    io::{BufRead, BufReader},
    process::{Child, Command, Stdio},
    thread,
};

use crate::event::{CoreEvent, EventSink};
use crate::models::{EngineStatus, Profile};

#[cfg(target_os = "android")]
use crate::vpn::{self, VpnPlatform};

pub fn now_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_millis() as u64)
        .unwrap_or(0)
}

#[cfg(not(target_os = "android"))]
pub fn build_args(profile: &Profile) -> Vec<String> {
    build_args_with_defaults(profile, None, None)
}

/// `build_args` 的可注入默认列表版本：内核升级后默认 STUN 列表可能变化，
/// 由 [`crate::stun::default_servers`] 从二进制里现取。
#[cfg(not(target_os = "android"))]
pub fn build_args_with_defaults(
    profile: &Profile,
    udp_defaults: Option<&[String]>,
    v6_defaults: Option<&[String]>,
) -> Vec<String> {
    let mut args: Vec<String> = Vec::new();

    if !profile.network_name.trim().is_empty() {
        args.push("--network-name".into());
        args.push(profile.network_name.trim().into());
    }
    if !profile.network_secret.trim().is_empty() {
        args.push("--network-secret".into());
        args.push(profile.network_secret.trim().into());
    }

    if profile.use_dhcp {
        args.push("-d".into());
    } else if !profile.ipv4.trim().is_empty() {
        args.push("-i".into());
        args.push(profile.ipv4.trim().into());
    }

    if !profile.hostname.trim().is_empty() {
        args.push("--hostname".into());
        args.push(profile.hostname.trim().into());
    }

    for peer in &profile.peers {
        let peer = peer.trim();
        if !peer.is_empty() {
            args.push("-p".into());
            args.push(peer.into());
        }
    }

    // STUN：内核的 --stun-servers 是覆盖语义，没有追加参数；
    // 勾选「追加」时把内置默认列表一起显式传给内核。
    let list = |servers: &[String], defaults: &[&str], append: bool| {
        let mut list: Vec<String> = Vec::new();
        if append {
            list.extend(defaults.iter().map(|server| (*server).to_string()));
        }
        for server in servers {
            let server = server.trim();
            if !server.is_empty() && !list.iter().any(|entry| entry == server) {
                list.push(server.to_string());
            }
        }
        list
    };
    let udp_defaults: Vec<String> = udp_defaults
        .map(|servers| servers.to_vec())
        .unwrap_or_else(|| {
            crate::models::DEFAULT_STUN_SERVERS
                .iter()
                .map(|server| (*server).to_string())
                .collect()
        });
    let udp_refs: Vec<&str> = udp_defaults.iter().map(String::as_str).collect();
    let stun = list(&profile.stun_servers, &udp_refs, profile.stun_append);
    if !stun.is_empty() {
        args.push("--stun-servers".into());
        args.extend(stun);
    }
    let v6_defaults: Vec<String> = v6_defaults
        .map(|servers| servers.to_vec())
        .unwrap_or_else(|| {
            crate::models::DEFAULT_STUN_V6_SERVERS
                .iter()
                .map(|server| (*server).to_string())
                .collect()
        });
    let v6_refs: Vec<&str> = v6_defaults.iter().map(String::as_str).collect();
    let stun_v6 = list(&profile.stun_servers_v6, &v6_refs, profile.stun_append);
    if !stun_v6.is_empty() {
        args.push("--stun-servers-v6".into());
        args.extend(stun_v6);
    }
    let tcp_stun = list(&profile.tcp_stun_servers, &[], false);
    if !tcp_stun.is_empty() {
        args.push("--tcp-stun-servers".into());
        args.extend(tcp_stun);
    }

    for net in &profile.proxy_networks {
        let net = net.trim();
        if !net.is_empty() {
            args.push("-n".into());
            args.push(net.into());
        }
    }

    push_bool(&mut args, "--disable-ipv6", !profile.enable_ipv6);
    push_bool(&mut args, "--no-tun", profile.no_tun);
    push_bool(&mut args, "--bind-device", profile.bind_device);
    push_bool(&mut args, "--accept-dns", profile.accept_dns);
    push_bool(
        &mut args,
        "--enable-udp-broadcast-relay",
        profile.udp_broadcast_relay,
    );
    push_bool(
        &mut args,
        "--ipv6-public-addr-auto",
        profile.ipv6_public_addr_auto,
    );

    push_bool(&mut args, "--p2p-only", profile.p2p_only);
    push_bool(&mut args, "--disable-p2p", profile.disable_p2p);
    push_bool(&mut args, "--lazy-p2p", profile.lazy_p2p);
    push_bool(&mut args, "--need-p2p", profile.need_p2p);
    push_bool(
        &mut args,
        "--disable-tcp-hole-punching",
        profile.disable_tcp_hole_punching,
    );
    push_bool(
        &mut args,
        "--disable-udp-hole-punching",
        profile.disable_udp_hole_punching,
    );
    push_bool(
        &mut args,
        "--disable-sym-hole-punching",
        profile.disable_sym_hole_punching,
    );
    push_bool(&mut args, "--disable-upnp", profile.disable_upnp);

    push_bool(&mut args, "--enable-kcp-proxy", profile.enable_kcp_proxy);
    push_bool(&mut args, "--disable-kcp-input", profile.disable_kcp_input);
    push_bool(&mut args, "--enable-quic-proxy", profile.enable_quic_proxy);
    push_bool(&mut args, "--disable-quic-input", profile.disable_quic_input);
    push_bool(&mut args, "--use-smoltcp", profile.use_smoltcp);

    push_bool(&mut args, "--latency-first", profile.latency_first);
    push_bool(&mut args, "--multi-thread", profile.multi_thread);
    push_bool(&mut args, "--private-mode", profile.private_mode);
    push_bool(
        &mut args,
        "--disable-encryption",
        profile.disable_encryption,
    );
    if !profile.multi_thread_count.trim().is_empty() {
        args.push("--multi-thread-count".into());
        args.push(profile.multi_thread_count.trim().into());
    }
    if !profile.encryption_algorithm.trim().is_empty() {
        args.push("--encryption-algorithm".into());
        args.push(profile.encryption_algorithm.trim().into());
    }
    let compression = profile.compression_algo.trim();
    if !compression.is_empty() && compression != "none" {
        args.push("--compression".into());
        args.push(compression.into());
    } else if profile.compression {
        args.push("--compression".into());
        args.push("zstd".into());
    }

    push_bool(&mut args, "--enable-exit-node", profile.enable_exit_node);
    push_bool(
        &mut args,
        "--relay-all-peer-rpc",
        profile.relay_all_peer_rpc,
    );
    push_bool(
        &mut args,
        "--proxy-forward-by-system",
        profile.proxy_forward_by_system,
    );
    if !profile.socks5.trim().is_empty() {
        args.push("--socks5".into());
        args.push(profile.socks5.trim().into());
    }
    if !profile.relay_network_whitelist.trim().is_empty() {
        args.push("--relay-network-whitelist".into());
        for item in profile.relay_network_whitelist.split_whitespace() {
            args.push(item.into());
        }
    }
    push_multi(&mut args, "--exit-nodes", &profile.exit_nodes);
    push_multi(&mut args, "--manual-routes", &profile.manual_routes);
    push_multi(&mut args, "--port-forward", &profile.port_forwards);

    if profile.no_listener {
        args.push("--no-listener".into());
    } else {
        push_multi(&mut args, "--listeners", &profile.listeners);
    }

    for extra in profile.extra_args.split_whitespace() {
        if !extra.is_empty() {
            args.push(extra.into());
        }
    }

    args.push("--rpc-portal".into());
    args.push("127.0.0.1:15888".into());

    args
}

#[cfg(not(target_os = "android"))]
fn push_bool(args: &mut Vec<String>, flag: &str, enabled: bool) {
    if enabled {
        args.push(flag.into());
        args.push("true".into());
    }
}

#[cfg(not(target_os = "android"))]
fn push_multi(args: &mut Vec<String>, flag: &str, values: &[String]) {
    let items: Vec<&str> = values
        .iter()
        .map(|v| v.trim())
        .filter(|v| !v.is_empty())
        .collect();
    if items.is_empty() {
        return;
    }
    args.push(flag.into());
    args.extend(items.into_iter().map(|v| v.to_string()));
}

#[cfg(target_os = "android")]
pub async fn start_android(
    engine: &Mutex<Engine>,
    profile: &Profile,
    kernel_path: Option<&str>,
    kernel_version: &str,
    follow_app_exit: bool,
) -> Result<(), String> {
    let kernel_path = kernel_path.map(str::trim).filter(|path| !path.is_empty());
    let Some(kernel_path) = kernel_path else {
        return Err("请先在设置中下载并选择 Android 内核".into());
    };

    {
        let mut guard = engine.lock().map_err(|_| "读取内核状态失败")?;
        if guard.android_starting {
            return Err("正在连接 VPN，请勿重复操作".into());
        }
        let session = guard.vpn.status();
        if !session.recovery.is_empty() {
            return Err("正在等待恢复原组网，请先取消恢复".into());
        }
        if session.running {
            guard.stop("重新启动内核");
        }
        guard.android_starting = true;
        guard.profile_id = Some(profile.id.clone());
        guard.started_at = Some(now_ms());
    }

    let payload =
        vpn::build_start_payload(profile, kernel_path, kernel_version, follow_app_exit);
    let platform = engine
        .lock()
        .map(|guard| guard.vpn.clone())
        .map_err(|_| "读取内核状态失败".to_string());
    let result = match (payload, platform) {
        (Ok(payload), Ok(platform)) => platform.start(&payload).await,
        (Err(error), _) | (_, Err(error)) => Err(error),
    };

    match result {
        Ok(()) => {
            if let Ok(mut guard) = engine.lock() {
                guard.core_path = kernel_path.to_string();
                guard.android_starting = false;
                guard.profile_id = Some(profile.id.clone());
                guard.started_at = Some(now_ms());
                guard.push_log(format!("[hppet] 已启动 EasyTier：{}", profile.network_name));
            }
            Ok(())
        }
        Err(error) => {
            if let Ok(mut guard) = engine.lock() {
                guard.android_starting = false;
                guard.profile_id = None;
                guard.started_at = None;
                guard.push_log(format!("[hppet] {error}"));
            }
            Err(error)
        }
    }
}

pub struct Engine {
    #[cfg(target_os = "android")]
    pub android_starting: bool,
    #[cfg(not(target_os = "android"))]
    pub child: Option<Child>,
    /// Windows Job 句柄：进程被杀时系统会连带结束内核子进程，避免残留成「外部内核」
    #[cfg(windows)]
    pub(crate) job: Option<isize>,
    pub profile_id: Option<String>,
    pub started_at: Option<u64>,
    pub core_path: String,
    pub logs: Arc<Mutex<VecDeque<String>>>,
    sink: Arc<dyn EventSink>,
    #[cfg(target_os = "android")]
    pub vpn: Arc<dyn VpnPlatform>,
}

impl Engine {
    #[cfg(not(target_os = "android"))]
    pub fn new(core_path: String, sink: Arc<dyn EventSink>) -> Self {
        Self {
            child: None,
            #[cfg(windows)]
            job: None,
            profile_id: None,
            started_at: None,
            core_path,
            logs: Arc::new(Mutex::new(VecDeque::new())),
            sink,
        }
    }

    #[cfg(target_os = "android")]
    pub fn new(core_path: String, sink: Arc<dyn EventSink>, vpn: Arc<dyn VpnPlatform>) -> Self {
        Self {
            android_starting: false,
            profile_id: None,
            started_at: None,
            core_path,
            logs: Arc::new(Mutex::new(VecDeque::new())),
            sink,
            vpn,
        }
    }

    fn push_log(&self, line: String) {
        push_log(&self.logs, &self.sink, line);
    }
}

/// 把子进程放进 Job Object，并设置「最后一个句柄关闭时结束全部进程」。
/// 这样即使 hppet 被安装器 / 任务管理器强杀，内核也会跟着退出。
#[cfg(windows)]
fn attach_kill_on_close_job(child: &Child) -> Option<isize> {
    use std::os::windows::io::AsRawHandle;
    use windows_sys::Win32::Foundation::{CloseHandle, HANDLE};
    use windows_sys::Win32::System::JobObjects::{
        AssignProcessToJobObject, CreateJobObjectW, JobObjectExtendedLimitInformation,
        SetInformationJobObject, JOBOBJECT_EXTENDED_LIMIT_INFORMATION,
        JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
    };

    unsafe {
        let job = CreateJobObjectW(std::ptr::null(), std::ptr::null());
        if job.is_null() {
            return None;
        }
        let mut info: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = std::mem::zeroed();
        info.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        let configured = SetInformationJobObject(
            job,
            JobObjectExtendedLimitInformation,
            &info as *const _ as *const core::ffi::c_void,
            std::mem::size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
        );
        if configured == 0 {
            CloseHandle(job);
            return None;
        }
        let assigned = AssignProcessToJobObject(job, child.as_raw_handle() as HANDLE);
        if assigned == 0 {
            CloseHandle(job);
            return None;
        }
        Some(job as isize)
    }
}

#[cfg(windows)]
fn close_job(job: Option<isize>) {
    use windows_sys::Win32::Foundation::{CloseHandle, HANDLE};
    if let Some(handle) = job {
        unsafe {
            CloseHandle(handle as HANDLE);
        }
    }
}

fn push_log(logs: &Arc<Mutex<VecDeque<String>>>, sink: &Arc<dyn EventSink>, line: String) {
    if line.trim().is_empty() {
        return;
    }
    if let Ok(mut buf) = logs.lock() {
        if buf.len() >= 600 {
            buf.pop_front();
        }
        buf.push_back(line.clone());
    }
    sink.emit(CoreEvent::EngineLog(line));
}

#[cfg(not(target_os = "android"))]
fn spawn_reader(
    logs: Arc<Mutex<VecDeque<String>>>,
    sink: Arc<dyn EventSink>,
    reader: impl std::io::Read + Send + 'static,
) {
    thread::spawn(move || {
        for line in BufReader::new(reader).lines().map_while(Result::ok) {
            push_log(&logs, &sink, line);
        }
    });
}

impl Engine {
    #[cfg(not(target_os = "android"))]
    pub fn start(&mut self, profile: &Profile, core_path: &str) -> Result<(), String> {
        self.stop("重新启动内核");

        if core_path.trim().is_empty() {
            return Err("还没有选择 Easytier 内核，请先到「设置」里选择或下载一个版本".into());
        }
        let path = std::path::Path::new(core_path);
        if !path.exists() {
            return Err(format!("内核文件不存在：{core_path}"));
        }

        let udp_defaults = crate::stun::default_servers(std::path::Path::new(core_path));
        let v6_defaults = crate::stun::default_servers_v6(std::path::Path::new(core_path));
        let args = build_args_with_defaults(profile, Some(&udp_defaults), Some(&v6_defaults));
        #[cfg(target_os = "linux")]
        let mut cmd = if crate::elevate::is_elevated()
            || profile.no_tun
            || crate::elevate::core_has_net_admin(core_path)
        {
            Command::new(core_path)
        } else {
            // GUI 本身以普通用户运行，通过 pkexec 只提权 EasyTier 内核，
            // 避免整个应用切到 root 后读不到用户配置。
            let mut elevated = Command::new("pkexec");
            elevated.arg(core_path);
            elevated
        };
        #[cfg(not(target_os = "linux"))]
        let mut cmd = Command::new(core_path);
        cmd.args(&args)
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());

        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            const CREATE_NO_WINDOW: u32 = 0x0800_0000;
            cmd.creation_flags(CREATE_NO_WINDOW);
        }

        self.push_log(format!(
            "[hppet] 启动内核：{core_path} {}",
            args.join(" ")
        ));

        let mut child = cmd.spawn().map_err(|e| {
            if cfg!(windows) {
                format!("启动内核失败：{e}（Windows 下需要以管理员身份运行）")
            } else {
                format!("启动内核失败：{e}（Linux 下需要 pkexec/polkit，或为内核授予 CAP_NET_ADMIN）")
            }
        })?;

        if let Some(stdout) = child.stdout.take() {
            spawn_reader(self.logs.clone(), self.sink.clone(), stdout);
        }
        if let Some(stderr) = child.stderr.take() {
            spawn_reader(self.logs.clone(), self.sink.clone(), stderr);
        }

        #[cfg(windows)]
        {
            // 旧 Job 先释放（旧子进程已在上面 stop 时杀掉）
            close_job(self.job.take());
            self.job = attach_kill_on_close_job(&child);
        }

        self.child = Some(child);
        self.profile_id = Some(profile.id.clone());
        self.started_at = Some(now_ms());
        self.core_path = core_path.to_string();

        Ok(())
    }

    #[cfg(not(target_os = "android"))]
    pub fn stop(&mut self, reason: &str) {
        if let Some(mut child) = self.child.take() {
            let pid = child.id();
            let _ = child.kill();
            let _ = child.wait();
            self.push_log(format!("[hppet] 已停止内核（PID {pid}）：{reason}"));
        }
        #[cfg(windows)]
        close_job(self.job.take());
        self.profile_id = None;
        self.started_at = None;
    }

    #[cfg(not(target_os = "android"))]
    pub fn status(&mut self) -> EngineStatus {
        if let Some(child) = self.child.as_mut() {
            match child.try_wait() {
                Ok(Some(code)) => {
                    let code = code.code().unwrap_or(-1);
                    self.child = None;
                    self.profile_id = None;
                    self.started_at = None;
                    self.push_log(format!("[hppet] 内核进程已退出（code {code}）"));
                }
                Ok(None) => {}
                Err(err) => self.push_log(format!("[hppet] 查询进程状态失败：{err}")),
            }
        }

        EngineStatus {
            running: self.child.is_some(),
            starting: false,
            pid: self.child.as_ref().map(|c| c.id()),
            started_at: self.started_at,
            profile_id: self.profile_id.clone(),
            core_path: self.core_path.clone(),
            logs: self
                .logs
                .lock()
                .map(|buf| buf.iter().cloned().collect())
                .unwrap_or_default(),
        }
    }

    #[cfg(target_os = "android")]
    pub fn stop(&mut self, reason: &str) {
        if self.profile_id.is_some() || self.vpn.status().has_session() {
            match self.vpn.stop() {
                Err(error) => self.push_log(format!("[hppet] 停止内置 EasyTier 失败：{error}")),
                Ok(()) => self.push_log(format!("[hppet] 已停止内置 EasyTier：{reason}")),
            }
        }
        self.android_starting = false;
        self.profile_id = None;
        self.started_at = None;
    }

    #[cfg(target_os = "android")]
    pub fn status(&mut self) -> EngineStatus {
        // 授权和内核启动期间不在持锁状态下向同一插件队列再次请求状态。
        let session = if self.android_starting {
            vpn::VpnStatus::default()
        } else {
            self.vpn.status()
        };
        if session.has_session() {
            if !session.profile_id.is_empty() {
                self.profile_id = Some(session.profile_id);
            }
            if !session.running {
                self.started_at = None;
            } else if self.started_at.is_none() {
                self.started_at = Some(now_ms());
            }
        } else if !self.android_starting {
            self.profile_id = None;
            self.started_at = None;
        }
        EngineStatus {
            running: session.running,
            starting: self.android_starting,
            vpn_recovery: (!session.recovery.is_empty()).then_some(session.recovery),
            vpn_ipv4: session.ipv4,
            pid: None,
            started_at: self.started_at,
            profile_id: self.profile_id.clone(),
            core_path: self.core_path.clone(),
            logs: self
                .logs
                .lock()
                .map(|buf| buf.iter().cloned().collect())
                .unwrap_or_default(),
        }
    }

    #[cfg(target_os = "android")]
    pub fn is_running(&self) -> bool {
        self.vpn.status().has_session()
    }

    #[cfg(not(target_os = "android"))]
    pub fn is_running(&self) -> bool {
        self.child.is_some()
    }

    pub fn clear_logs(&self) {
        if let Ok(mut buf) = self.logs.lock() {
            buf.clear();
        }
    }
}

#[cfg(all(test, not(target_os = "android")))]
mod tests {
    use super::*;
    use crate::models::Profile;

    fn has_flag(args: &[String], flag: &str) -> bool {
        args.iter().any(|arg| arg == flag)
    }

    fn has_pair(args: &[String], flag: &str, value: &str) -> bool {
        args.windows(2).any(|w| w[0] == flag && w[1] == value)
    }

    #[test]
    fn build_args_passes_stun_servers() {
        let mut profile = Profile::default();
        profile.network_name = "net".into();
        profile.stun_servers = vec![
            " stun.example.com:3478 ".into(),
            String::new(),
            "stun2.example.com:3478".into(),
        ];
        profile.stun_servers_v6 = vec!["[2001:db8::1]:3478".into()];
        profile.tcp_stun_servers = vec!["tcp.example.com:3478".into()];
        let args = build_args(&profile);
        let pos = args
            .iter()
            .position(|arg| arg == "--stun-servers")
            .expect("缺少 --stun-servers");
        assert_eq!(args[pos + 1], "stun.example.com:3478");
        assert_eq!(args[pos + 2], "stun2.example.com:3478");
        assert_eq!(
            args.iter().filter(|arg| *arg == "--stun-servers").count(),
            1
        );
        assert!(has_pair(&args, "--stun-servers-v6", "[2001:db8::1]:3478"));
        assert!(has_pair(&args, "--tcp-stun-servers", "tcp.example.com:3478"));
    }

    #[test]
    fn build_args_appends_builtin_stun_servers() {
        let mut profile = Profile::default();
        profile.network_name = "net".into();
        profile.stun_append = true;
        profile.stun_servers = vec![
            "stun.easytier.cn:3478".into(),
            "custom.example.com:3478".into(),
        ];
        let args = build_args(&profile);
        let pos = args
            .iter()
            .position(|arg| arg == "--stun-servers")
            .expect("缺少 --stun-servers");
        let list: Vec<&String> = args[pos + 1..]
            .iter()
            .take_while(|arg| !arg.starts_with("--"))
            .collect();
        assert_eq!(list.len(), crate::models::DEFAULT_STUN_SERVERS.len() + 1);
        assert_eq!(list.first().unwrap().as_str(), "stun.easytier.cn:3478");
        assert_eq!(list.last().unwrap().as_str(), "custom.example.com:3478");
    }

    #[test]
    fn build_args_uses_defaults() {
        let args = build_args(&Profile::default());
        assert!(has_flag(&args, "-d"));
        assert!(has_pair(&args, "--multi-thread", "true"));
        assert!(has_pair(&args, "--private-mode", "true"));
        assert!(!has_flag(&args, "--disable-ipv6"));
        assert!(has_pair(&args, "--rpc-portal", "127.0.0.1:15888"));
    }

    #[test]
    fn build_args_maps_profile_fields() {
        let mut profile = Profile::default();
        profile.network_name = " net ".into();
        profile.network_secret = " sec ".into();
        profile.use_dhcp = false;
        profile.ipv4 = "10.0.0.2/24".into();
        profile.hostname = "host".into();
        profile.peers = vec!["tcp://a:1".into(), "   ".into()];
        profile.enable_ipv6 = false;
        profile.compression = true;
        profile.extra_args = "--foo bar".into();

        let args = build_args(&profile);
        assert!(has_pair(&args, "--network-name", "net"));
        assert!(has_pair(&args, "--network-secret", "sec"));
        assert!(has_pair(&args, "-i", "10.0.0.2/24"));
        assert!(!has_flag(&args, "-d"));
        assert!(has_pair(&args, "--hostname", "host"));
        assert!(has_pair(&args, "-p", "tcp://a:1"));
        assert_eq!(args.iter().filter(|arg| *arg == "-p").count(), 1);
        assert!(has_pair(&args, "--disable-ipv6", "true"));
        assert!(has_pair(&args, "--compression", "zstd"));
        assert!(has_flag(&args, "--foo"));
        assert!(has_flag(&args, "bar"));
    }
}
