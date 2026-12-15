import { invoke } from "@tauri-apps/api/core";

export interface Profile {
  id: string;
  name: string;
  networkName: string;
  networkSecret: string;
  ipv4: string;
  useDhcp: boolean;
  hostname: string;
  peers: string[];
  proxyNetworks: string[];
  portForwards: string[];
  listeners: string[];
  exitNodes: string[];
  manualRoutes: string[];
  relayNetworkWhitelist: string;
  socks5: string;
  multiThreadCount: string;
  encryptionAlgorithm: string;
  compressionAlgo: string;
  extraArgs: string;

  enableIpv6: boolean;
  noTun: boolean;
  bindDevice: boolean;
  acceptDns: boolean;
  udpBroadcastRelay: boolean;
  ipv6PublicAddrAuto: boolean;

  p2pOnly: boolean;
  disableP2p: boolean;
  lazyP2p: boolean;
  needP2p: boolean;
  disableTcpHolePunching: boolean;
  disableUdpHolePunching: boolean;
  disableSymHolePunching: boolean;
  disableUpnp: boolean;

  enableKcpProxy: boolean;
  disableKcpInput: boolean;
  enableQuicProxy: boolean;
  disableQuicInput: boolean;
  useSmoltcp: boolean;

  latencyFirst: boolean;
  multiThread: boolean;
  privateMode: boolean;
  disableEncryption: boolean;

  enableExitNode: boolean;
  relayAllPeerRpc: boolean;
  proxyForwardBySystem: boolean;
  noListener: boolean;

  createdAt: number;
}

export interface Settings {
  corePath: string;
  enginesDir: string;
  enginesDirCustom: boolean;
  vpnFollowAppExit: boolean;
  androidKernelPath: string;
  androidKernelVersion: string;
  autoStart: boolean;
  autoConnect: boolean;
  silentStart: boolean;
  minimizeToTray: boolean;
  lastProfileId: string | null;
  peerRefreshMs: number;
  peerColumns: string[];
  peerOrder: string[];
}

export interface EngineStatus {
  running: boolean;
  starting: boolean;
  vpnRecovery?: "waiting" | "restoring" | null;
  vpnIpv4?: string;
  pid: number | null;
  startedAt: number | null;
  profileId: string | null;
  corePath: string;
  logs: string[];
}

export interface VpnServiceStatus {
  installed: boolean;
  supportsRecovery?: boolean;
  version: string;
  running: boolean;
  error: string;
}

export interface Bootstrap {
  profiles: Profile[];
  settings: Settings;
  status: EngineStatus;
  autostart: boolean;
  elevated: boolean;
  appVersion: string;
}

export interface AppUpdateInfo {
  version: string;
  url: string;
  sha256: string;
  size: number;
  notes: string;
  publishedAt: string;
  assetName: string;
  signature?: string;
}

export interface AndroidUpdateStatus {
  status: "idle" | "downloading" | "downloaded" | "failed";
  progress: number;
  downloadedBytes: number;
  totalBytes: number;
  errorCode?: string;
}

export interface AndroidInstallResult {
  status: "install-started" | "permission-required";
}

export interface AndroidPermissionResult {
  opened: boolean;
  granted: boolean;
}

export interface MonitorItem {
  id: number;
  name: string;
  address: string | null;
  kind: string;
  online: boolean;
  ping: number | null;
  uptime: number | null;
  masked: boolean;
}

export interface MonitorGroup {
  name: string;
  monitors: MonitorItem[];
}

export interface PeerInfo {
  id: string;
  ipv4: string;
  cidr: string;
  hostname: string;
  cost: string;
  latMs: string;
  lossRate: string;
  rxBytes: string;
  txBytes: string;
  tunnelProto: string;
  natType: string;
  version: string;
}

export interface ExternalCore {
  found: boolean;
  verified: boolean;
  pid: number;
  rpc: string;
  corePath: string;
  version: string;
  networkName: string;
  hostname: string;
}

export interface KernelRelease {
  tag: string;
  name: string;
  prerelease: boolean;
  channel: string;
  publishedAt: string;
  downloadUrl: string | null;
  assetSize: number;
  installed: boolean;
  localDir: string | null;
}

export interface KernelDirResult {
  settings: Settings;
  migrated: number;
  warning: string | null;
}

export interface AndroidKernelRelease {
  tag: string;
  version: string;
  name: string;
  prerelease: boolean;
  channel: string;
  publishedAt: string;
  downloadUrl: string;
  assetSize: number;
  sha256: string;
  installed: boolean;
  current: boolean;
}

export const emptyProfile = (): Profile => ({
  id: "",
  name: "新配置",
  networkName: "",
  networkSecret: "",
  ipv4: "",
  useDhcp: true,
  hostname: "",
  peers: [],
  proxyNetworks: [],
  portForwards: [],
  listeners: [],
  exitNodes: [],
  manualRoutes: [],
  relayNetworkWhitelist: "",
  socks5: "",
  multiThreadCount: "",
  encryptionAlgorithm: "",
  compressionAlgo: "",
  extraArgs: "",
  enableIpv6: true,
  noTun: false,
  bindDevice: false,
  acceptDns: false,
  udpBroadcastRelay: false,
  ipv6PublicAddrAuto: false,
  p2pOnly: false,
  disableP2p: false,
  lazyP2p: false,
  needP2p: false,
  disableTcpHolePunching: false,
  disableUdpHolePunching: false,
  disableSymHolePunching: false,
  disableUpnp: false,
  enableKcpProxy: false,
  disableKcpInput: false,
  enableQuicProxy: false,
  disableQuicInput: false,
  useSmoltcp: false,
  latencyFirst: false,
  multiThread: true,
  privateMode: true,
  disableEncryption: false,
  enableExitNode: false,
  relayAllPeerRpc: false,
  proxyForwardBySystem: false,
  noListener: false,
  createdAt: 0,
});

export const api = {
  bootstrap: () => invoke<Bootstrap>("app_bootstrap"),
  saveProfile: (profile: Profile) => invoke<Profile[]>("profile_save", { profile }),
  deleteProfile: (profileId: string) =>
    invoke<Profile[]>("profile_delete", { profileId }),
  reorderProfiles: (ids: string[]) =>
    invoke<Profile[]>("profile_reorder", { ids }),
  saveSettings: (patch: Partial<Settings>) =>
    invoke<Settings>("settings_save", { patch }),
  start: (profileId: string) => invoke<EngineStatus>("engine_start", { profileId }),
  stop: () => invoke<EngineStatus>("engine_stop"),
  status: () => invoke<EngineStatus>("engine_status"),
  clearLogs: () => invoke<void>("engine_clear_logs"),
  setAutostart: (enabled: boolean) =>
    invoke<boolean>("set_autostart", { enabled }),
  relaunchAdmin: () => invoke<void>("relaunch_admin"),
  probeExternalCore: () => invoke<ExternalCore>("probe_external_core"),
  exportProfiles: (path: string) => invoke<number>("profiles_export", { path }),
  exportProxyScript: (script: string, copy: boolean) =>
    invoke<boolean>("proxy_script_export", { script, copy }),
  importProfiles: (path: string) => invoke<Profile[]>("profiles_import", { path }),
  killExternalCore: (pid: number) => invoke<void>("kill_external_core", { pid }),
  peers: () => invoke<PeerInfo[]>("fetch_peers"),
  // 公共节点监控数据来自社区 Uptime Kuma 站点 info.qtet.cn/uptime，
  // 由后端 fetch_monitor_nodes 读取并过滤，详见 README「公共节点监控数据来源」。
  nodes: () => invoke<MonitorGroup[]>("fetch_monitor_nodes"),
  kernels: () => invoke<KernelRelease[]>("kernel_list"),
  downloadKernel: (tag: string, url: string) =>
    invoke<string>("kernel_download", { tag, url }),
  deleteKernel: (tag: string) => invoke<void>("kernel_delete", { tag }),
  setKernelDir: (dir: string) =>
    invoke<KernelDirResult>("kernel_dir_set", { dir }),
  resetKernelDir: () => invoke<KernelDirResult>("kernel_dir_reset"),
  androidKernels: () => invoke<AndroidKernelRelease[]>("android_kernel_list"),
  installAndroidKernel: (version: string, url: string, sha256: string) =>
    invoke<Settings>("android_kernel_install", { version, url, sha256 }),
  deleteAndroidKernel: (version: string) =>
    invoke<Settings>("android_kernel_delete", { version }),
  useAndroidKernel: (version: string) =>
    invoke<Settings>("android_kernel_use", { version }),
  vpnServiceStatus: () => invoke<VpnServiceStatus>("vpn_service_status"),
  installVpnService: () => invoke<{ ok: boolean }>("vpn_install_service"),
  uninstallVpnService: () => invoke<{ ok: boolean }>("vpn_uninstall_service"),
  restartVpnService: () => invoke<void>("vpn_restart_service"),
  restartAndroid: () => invoke<void>("android_restart"),
  appUpdateCheck: () => invoke<AppUpdateInfo | null>("app_update_check"),
  desktopUpdateDownload: (url: string, version: string, signature: string) =>
    invoke<string>("desktop_update_download", { url, version, signature }),
  desktopUpdateInstall: (version: string) =>
    invoke<string>("desktop_update_install", { version }),
  restartApp: () => invoke<void>("restart_app"),
  androidUpdateStart: (url: string, sha256: string) =>
    invoke<AndroidUpdateStatus>("android_update_start", { url, sha256 }),
  androidUpdateStatus: (sha256: string) =>
    invoke<AndroidUpdateStatus>("android_update_status", { sha256 }),
  androidUpdateInstall: (sha256: string) =>
    invoke<AndroidInstallResult>("android_update_install", { sha256 }),
  androidUpdateRequestPermission: () =>
    invoke<AndroidPermissionResult>("android_update_request_permission"),
};
