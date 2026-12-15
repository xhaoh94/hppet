import { create } from "zustand";
import { listen } from "@tauri-apps/api/event";
import {
  check as checkDesktopUpdate,
  type Update as DesktopUpdate,
} from "@tauri-apps/plugin-updater";

import { applyAccent, readAccent, type ResolvedTheme } from "../lib/accent";
import { isAndroid, isLinux } from "../lib/utils";
import {
  api,
  emptyProfile,
  type AndroidKernelRelease,
  type AndroidUpdateStatus,
  type AppUpdateInfo,
  type EngineStatus,
  type ExternalCore,
  type KernelRelease,
  type MonitorGroup,
  type PeerInfo,
  type Profile,
  type Settings,
  type VpnServiceStatus,
} from "../lib/api";

export type Tab = "overview" | "profiles" | "nodes" | "settings";
export type Theme = "dark" | "light" | "system";

export function resolveTheme(pref: Theme): "dark" | "light" {
  if (pref !== "system") return pref;
  if (typeof window === "undefined") return "dark";
  return window.matchMedia("(prefers-color-scheme: light)").matches
    ? "light"
    : "dark";
}

export interface Toast {
  id: number;
  kind: "ok" | "err" | "info";
  text: string;
}

export type UpdateStage =
  | "idle"
  | "checking"
  | "available"
  | "up-to-date"
  | "downloading"
  | "downloaded"
  | "installed"
  | "installing"
  | "permission"
  | "error";

let desktopUpdate: DesktopUpdate | null = null;
let androidUpdateTimer: number | undefined;
let notifiedUpdateVersion: string | null = null;
/** 连续观察到「未运行」的次数，避免状态轮询偶发抖动清空节点列表 */
let runningFalseStreak = 0;
let vpnRefreshId = 0;
let statusRefreshId = 0;
/** 节点拉取进行中，防止高频刷新堆积请求 */
let peersFetching = false;

const UPDATE_ERROR_MESSAGES: Record<string, string> = {
  CHECKSUM_MISMATCH: "安装包校验失败，请重新下载",
  DOWNLOAD_TOO_LARGE: "安装包大小异常，已停止下载",
  DOWNLOAD_FAILED: "安装包下载失败，请检查网络后重试",
  INSTALL_FILE_MISSING: "安装包已失效，请重新下载",
  INSTALL_PERMISSION_REQUIRED: "请先允许 hppet 安装未知应用",
  UPDATE_REQUEST_INVALID: "更新请求无效，请稍后重试",
  UPDATE_METADATA_INVALID: "更新信息格式异常，请稍后重试",
};

function describeUpdateError(error: unknown): string {
  const raw =
    typeof error === "string"
      ? error
      : error instanceof Error
        ? error.message
        : String(error);
  const upper = raw.toUpperCase();
  for (const [code, message] of Object.entries(UPDATE_ERROR_MESSAGES)) {
    if (upper.includes(code)) return message;
  }
  if (/timeout|timed out|network|failed to fetch|connect|dns/i.test(raw)) {
    return "无法连接更新服务器，请检查网络后重试";
  }
  if (/404|not found|valid release json|failed to fetch/i.test(raw)) {
    return "暂时无法获取更新信息，请稍后重试";
  }
  return raw || "更新失败，请稍后重试";
}

function stopAndroidUpdatePolling() {
  if (androidUpdateTimer !== undefined) {
    window.clearInterval(androidUpdateTimer);
    androidUpdateTimer = undefined;
  }
}

function beginAndroidUpdatePolling() {
  stopAndroidUpdatePolling();
  const tick = () => {
    void useApp.getState().refreshAndroidUpdate();
  };
  void tick();
  // 系统下载器进度变化不需要 1 秒内多次查询，1.5 秒兼硕流畅与耗电
  androidUpdateTimer = window.setInterval(tick, 1500);
}

function applyAndroidUpdateStatus(status: AndroidUpdateStatus) {
  if (status.status === "downloading") {
    useApp.setState({
      updateStage: "downloading",
      updateProgress: status.progress,
      updateError: "",
    });
    return;
  }
  if (status.status === "downloaded") {
    stopAndroidUpdatePolling();
    useApp.setState({
      updateStage: "downloaded",
      updateProgress: 100,
      updateError: "",
    });
    return;
  }
  if (status.status === "failed") {
    stopAndroidUpdatePolling();
    useApp.setState({
      updateStage: "error",
      updateError: describeUpdateError(status.errorCode || "DOWNLOAD_FAILED"),
    });
    return;
  }
  if (useApp.getState().updateStage === "downloading") {
    stopAndroidUpdatePolling();
    useApp.setState({
      updateStage: "error",
      updateError: "下载已中断，请重新下载",
    });
  }
}

const emptyStatus: EngineStatus = {
  running: false,
  starting: false,
  pid: null,
  startedAt: null,
  profileId: null,
  corePath: "",
  logs: [],
};

const emptySettings: Settings = {
  corePath: "",
  enginesDir: "",
  enginesDirCustom: false,
  vpnFollowAppExit: true,
  androidKernelPath: "",
  androidKernelVersion: "",
  autoStart: false,
  autoConnect: false,
  silentStart: true,
  minimizeToTray: true,
  lastProfileId: null,
  peerRefreshMs: 5000,
  peerColumns: ["ipv4", "hostname", "cost", "latMs", "natType", "version", "tunnelProto", "lossRate"],
  peerOrder: [],
};

interface State {
  ready: boolean;
  profiles: Profile[];
  settings: Settings;
  status: EngineStatus;
  autostart: boolean;
  elevated: boolean;
  appVersion: string;
  logs: string[];
  tab: Tab;
  theme: Theme;
  accent: string | null;
  selectedId: string | null;
  toast: Toast | null;
  busy: boolean;
  nodes: MonitorGroup[];
  nodesLoading: boolean;
  nodesAt: number | null;
  peers: PeerInfo[];
  peersAt: number | null;
  peersError: string | null;
  external: ExternalCore | null;
  kernels: KernelRelease[];
  kernelsLoading: boolean;
  downloading: string | null;
  androidKernels: AndroidKernelRelease[];
  androidKernelsLoading: boolean;
  androidDownloading: string | null;
  vpnService: VpnServiceStatus;
  vpnServiceLoading: boolean;
  updateStage: UpdateStage;
  updateInfo: AppUpdateInfo | null;
  updateProgress: number;
  updateError: string;

  init: () => Promise<void>;
  setTab: (tab: Tab) => void;
  setTheme: (theme: Theme) => void;
  setAccent: (accent: string | null) => void;
  select: (id: string) => void;
  notify: (kind: Toast["kind"], text: string) => void;
  dismiss: () => void;
  refreshStatus: () => Promise<void>;
  loadExternal: () => Promise<void>;
  killExternal: () => Promise<void>;
  toggleConnection: () => Promise<void>;
  startProfile: (id: string) => Promise<void>;
  saveProfile: (profile: Profile) => Promise<boolean>;
  deleteProfile: (id: string) => Promise<void>;
  reorderProfiles: (ids: string[]) => Promise<void>;
  updateSettings: (patch: Partial<Settings>) => Promise<void>;
  toggleAutostart: () => Promise<void>;
  relaunch: () => Promise<void>;
  pullNodes: () => Promise<void>;
  refreshPeers: () => Promise<void>;
  loadKernels: () => Promise<void>;
  installKernel: (tag: string, url: string) => Promise<void>;
  deleteKernel: (tag: string) => Promise<void>;
  setKernelDir: (dir: string) => Promise<void>;
  resetKernelDir: () => Promise<void>;
  loadAndroidKernels: () => Promise<void>;
  installAndroidKernel: (version: string, url: string, sha256: string) => Promise<void>;
  deleteAndroidKernel: (version: string) => Promise<void>;
  useAndroidKernel: (version: string) => Promise<void>;
  refreshVpnService: () => Promise<void>;
  installVpnService: () => Promise<void>;
  uninstallVpnService: () => Promise<void>;
  restartAndroid: () => Promise<void>;
  checkAppUpdate: (manual?: boolean) => Promise<void>;
  downloadAppUpdate: () => Promise<void>;
  installAppUpdate: () => Promise<void>;
  requestUpdatePermission: () => Promise<void>;
  restartApp: () => Promise<void>;
  refreshAndroidUpdate: () => Promise<void>;
  pushLog: (line: string) => void;
  appendPeer: (address: string) => Promise<void>;
}

export const useApp = create<State>()((set, get) => ({
  ready: false,
  profiles: [],
  settings: emptySettings,
  status: emptyStatus,
  autostart: false,
  elevated: false,
  appVersion: "",
  logs: [],
  tab: "overview",
  theme: ((): Theme => {
    if (typeof localStorage === "undefined") return "system";
    const saved = localStorage.getItem("hppet-theme");
    return saved === "light" || saved === "dark" ? saved : "system";
  })(),
  accent: readAccent(),
  selectedId: null,
  toast: null,
  busy: false,
  nodes: [],
  nodesLoading: false,
  nodesAt: null,
  peers: [],
  peersAt: null,
  peersError: null,
  external: null,
  kernels: [],
  kernelsLoading: false,
  downloading: null,
  androidKernels: [],
  androidKernelsLoading: false,
  androidDownloading: null,
  vpnService: { installed: false, version: "", running: false, error: "" },
  vpnServiceLoading: false,
  updateStage: "idle",
  updateInfo: null,
  updateProgress: -1,
  updateError: "",

  init: async () => {
    try {
      const boot = await api.bootstrap();
      set({
        ready: true,
        profiles: boot.profiles,
        settings: boot.settings,
        status: boot.status,
        autostart: boot.autostart,
        elevated: boot.elevated,
        appVersion: boot.appVersion,
        logs: boot.status.logs,
        selectedId:
          boot.settings.lastProfileId ??
          boot.profiles[0]?.id ??
          null,
      });
      if (!boot.status.running) {
        await get().loadExternal();
        // 升级后首次启动：上一版被安装器强杀时可能留下内核进程，
        // 如果它就是当前使用的内核文件，直接清理，避免卡在「外部内核」。
        const previousVersion = localStorage.getItem("hppet-last-version");
        if (boot.appVersion) localStorage.setItem("hppet-last-version", boot.appVersion);
        const upgraded = !!previousVersion && previousVersion !== boot.appVersion;
        const leftover = get().external;
        if (
          upgraded &&
          leftover?.found &&
          leftover.verified &&
          leftover.corePath &&
          boot.settings.corePath &&
          leftover.corePath.toLowerCase() === boot.settings.corePath.toLowerCase()
        ) {
          try {
            await api.killExternalCore(leftover.pid);
            set({ external: null });
            get().notify("info", "已清理上次升级遗留的内核进程");
          } catch {
            // 清理失败时保留「外部内核」提示，交给用户手动处理
          }
        }
      }
      const autoId = boot.settings.lastProfileId ?? boot.profiles[0]?.id ?? null;
      const coreReady = isAndroid
        ? boot.settings.androidKernelVersion.length > 0
        : boot.settings.corePath.length > 0;
      if (boot.settings.autoConnect && autoId && coreReady && !boot.status.running && !boot.status.vpnRecovery) {
        void get().refreshStatus();
        void get().startProfile(autoId);
      }
    } catch (err) {
      set({ ready: true });
      get().notify("err", String(err));
    }
  },

  setTab: (tab) => set({ tab }),
  setTheme: (theme) => {
    localStorage.setItem("hppet-theme", theme);
    const resolved = resolveTheme(theme);
    document.documentElement.dataset.theme = resolved;
    applyAccent(get().accent, resolved);
    set({ theme });
  },
  setAccent: (accent) => {
    const next = accent && /^#[0-9a-f]{6}$/i.test(accent) ? accent.toLowerCase() : null;
    if (next) localStorage.setItem("hppet-accent", next);
    else localStorage.removeItem("hppet-accent");
    applyAccent(next, resolveTheme(get().theme) as ResolvedTheme);
    set({ accent: next });
  },
  select: (id) => set({ selectedId: id }),

  notify: (kind, text) => set({ toast: { id: Date.now(), kind, text } }),
  dismiss: () => set({ toast: null }),

  refreshStatus: async () => {
    if (!get().ready) return;
    const requestId = ++statusRefreshId;
    try {
      const status = await api.status();
      if (isAndroid && requestId !== statusRefreshId) return;
      runningFalseStreak = status.running ? 0 : runningFalseStreak + 1;
      // 切后台/刚启动时 status 可能瞬时返回未运行，连续两次才认定已停止
      const confirmedStopped = !status.running && (!!status.vpnRecovery || runningFalseStreak >= 2);
      set((s) => ({
        status: { ...status, logs: s.status.logs },
        peers: status.running || !confirmedStopped ? s.peers : [],
        peersAt: status.running || !confirmedStopped ? s.peersAt : null,
        peersError: status.running || !confirmedStopped ? s.peersError : null,
        settings:
          status.profileId && status.profileId !== s.settings.lastProfileId
            ? { ...s.settings, lastProfileId: status.profileId }
            : s.settings,
      }));
    } catch {
      // 内核尚未初始化时静默失败
    }
  },

  loadExternal: async () => {
    if (get().status.running) {
      set({ external: null });
      return;
    }
    try {
      set({ external: await api.probeExternalCore() });
    } catch {
      set({ external: null });
    }
  },

  killExternal: async () => {
    const external = get().external;
    if (!external?.found) return;
    try {
      await api.killExternalCore(external.pid);
      runningFalseStreak = 0;
      set({ external: null, peers: [], peersAt: null, peersError: null });
      get().notify("ok", "已结束外部内核");
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  startProfile: async (id) => {
    if (get().busy) return;
    set({ busy: true });
    try {
      const status = await api.start(id);
      set((s) => ({
        status: { ...status, logs: s.status.logs },
        selectedId: id,
        settings: { ...s.settings, corePath: status.corePath || s.settings.corePath, lastProfileId: id },
      }));
      await get().refreshStatus();
      get().notify("ok", "内核已启动");
    } catch (err) {
      if (isAndroid) {
        // 丢弃启动期间在途的旧状态，失败提示出现时立即结束「连接中」。
        ++statusRefreshId;
        set((s) => ({ status: { ...s.status, starting: false } }));
        void get().refreshStatus();
        void get().refreshVpnService();
      }
      get().notify("err", String(err));
    } finally {
      set({ busy: false });
    }
  },

  toggleConnection: async () => {
    const { busy, status, selectedId } = get();
    if (busy) return;
    if (!status.running && !status.vpnRecovery) {
      if (!selectedId) {
        get().notify("err", "请先创建并选择一个配置");
        return;
      }
      return get().startProfile(selectedId);
    }
    set({ busy: true });
    try {
      const next = await api.stop();
      ++statusRefreshId;
      runningFalseStreak = 0;
      set((s) => ({
        status: { ...next, logs: s.status.logs },
        peers: [],
        peersAt: null,
        peersError: null,
      }));
      get().notify("info", status.vpnRecovery ? "已取消恢复" : "已断开连接");
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ busy: false });
    }
  },

  saveProfile: async (profile) => {
    try {
      const { status } = get();
      if (status.vpnRecovery && profile.id === status.profileId) {
        get().notify("err", "请先取消恢复，再修改该组网配置");
        return false;
      }
      const isNew = !profile.id;
      const profiles = await api.saveProfile(profile);
      const nextId = isNew
        ? profiles[profiles.length - 1]?.id ?? null
        : profile.id;
      set((s) => ({
        profiles,
        selectedId: nextId ?? s.selectedId,
        settings: isNew
          ? { ...s.settings, lastProfileId: nextId ?? s.settings.lastProfileId }
          : s.settings,
      }));
      get().notify("ok", isNew ? "配置已创建" : "配置已保存");
      return true;
    } catch (err) {
      get().notify("err", String(err));
      return false;
    }
  },

  deleteProfile: async (id) => {
    try {
      const profiles = await api.deleteProfile(id);
      set((s) => {
        const nextSelected =
          s.selectedId === id ? profiles[0]?.id ?? null : s.selectedId;
        return {
          profiles,
          selectedId: nextSelected,
          settings: {
            ...s.settings,
            lastProfileId:
              s.settings.lastProfileId === id ? null : s.settings.lastProfileId,
          },
        };
      });
      get().notify("info", "配置已删除");
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  reorderProfiles: async (ids) => {
    const rank = new Map(ids.map((id, index) => [id, index]));
    set((s) => {
      const ordered = s.profiles
        .filter((profile) => rank.has(profile.id))
        .sort((a, b) => (rank.get(a.id) ?? 0) - (rank.get(b.id) ?? 0));
      const rest = s.profiles.filter((profile) => !rank.has(profile.id));
      return { profiles: [...ordered, ...rest] };
    });
    try {
      await api.reorderProfiles(ids);
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  updateSettings: async (patch) => {
    set({ settings: { ...get().settings, ...patch } });
    try {
      const saved = await api.saveSettings(patch);
      set({ settings: saved });
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  toggleAutostart: async () => {
    const next = !get().autostart;
    try {
      const enabled = await api.setAutostart(next);
      set({ autostart: enabled });
      get().notify("ok", enabled ? "已开启开机自启" : "已关闭开机自启");
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  relaunch: async () => {
    try {
      await api.relaunchAdmin();
      get().notify("info", "正在请求重启…");
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  pullNodes: async () => {
    set({ nodesLoading: true });
    try {
      const nodes = await api.nodes();
      set({ nodes, nodesAt: Date.now() });
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ nodesLoading: false });
    }
  },

  refreshPeers: async () => {
    if (!get().status.running) {
      const { peers, peersAt, peersError } = get();
      // 已经是空状态时不要新建空数组，避免轮询触发无意义重渲染
      if (peers.length || peersAt !== null || peersError !== null) {
        set({ peers: [], peersAt: null, peersError: null });
      }
      return;
    }
    if (peersFetching) return;
    peersFetching = true;
    try {
      const peers = await api.peers();
      // 请求期间可能已经断开，别把结果写回去
      if (!get().status.running) return;
      // 内核瞬时无数据时会返回空列表（实例重建/RPC 忙）；
      // 此时保留旧列表，避免界面闪成「等待其他节点加入」
      if (peers.length === 0 && get().peers.length > 0) {
        set({ peersError: null });
        return;
      }
      set({ peers, peersAt: Date.now(), peersError: null });
    } catch (err) {
      set({ peersError: String(err) });
    } finally {
      peersFetching = false;
    }
  },

  loadKernels: async () => {
    set({ kernelsLoading: true });
    try {
      const kernels = await api.kernels();
      set({ kernels });
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ kernelsLoading: false });
    }
  },

  installKernel: async (tag, url) => {
    set({ downloading: tag });
    try {
      const path = await api.downloadKernel(tag, url);
      set((s) => ({ settings: { ...s.settings, corePath: path } }));
      await get().loadKernels();
      get().notify("ok", `已安装 ${tag} 并设为当前内核`);
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ downloading: null });
    }
  },

  deleteKernel: async (tag) => {
    try {
      await api.deleteKernel(tag);
      await get().loadKernels();
      get().notify("ok", `已删除内核 ${tag}`);
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  setKernelDir: async (dir) => {
    if (get().status.running) {
      get().notify("err", "组网运行中，请先断开连接再更换内核目录");
      return;
    }
    try {
      const result = await api.setKernelDir(dir);
      set({ settings: result.settings });
      await get().loadKernels();
      await get().refreshStatus();
      const detail = result.migrated > 0 ? `，已迁移 ${result.migrated} 个内核版本` : "";
      if (result.warning) {
        get().notify("info", result.warning);
      } else {
        get().notify("ok", `内核目录已切换${detail}`);
      }
    } catch (err) {
      void get().refreshStatus();
      get().notify("err", String(err));
    }
  },

  resetKernelDir: async () => {
    if (get().status.running) {
      get().notify("err", "组网运行中，请先断开连接再重置内核目录");
      return;
    }
    try {
      const result = await api.resetKernelDir();
      set({ settings: result.settings });
      await get().loadKernels();
      await get().refreshStatus();
      const detail = result.migrated > 0 ? `，已迁移 ${result.migrated} 个内核版本` : "";
      if (result.warning) {
        get().notify("info", result.warning);
      } else {
        get().notify("ok", `已恢复默认内核目录${detail}`);
      }
    } catch (err) {
      void get().refreshStatus();
      get().notify("err", String(err));
    }
  },

  loadAndroidKernels: async () => {
    set({ androidKernelsLoading: true });
    try {
      const kernels = await api.androidKernels();
      set({ androidKernels: kernels });
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ androidKernelsLoading: false });
    }
  },

  deleteAndroidKernel: async (version) => {
    try {
      const settings = await api.deleteAndroidKernel(version);
      set({ settings });
      await get().loadAndroidKernels();
      get().notify("ok", `已删除内核 ${version}`);
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  installAndroidKernel: async (version, url, sha256) => {
    set({ androidDownloading: version });
    try {
      const settings = await api.installAndroidKernel(version, url, sha256);
      set({ settings });
      await get().loadAndroidKernels();
      if (get().vpnService.installed) {
        try {
          await api.restartVpnService();
          set({ vpnService: { ...get().vpnService, running: false } });
          get().notify("ok", `已下载并切换到 ${version}，服务组件已重启，请重新连接`);
        } catch (err) {
          get().notify("err", `内核已切换，但重启服务组件失败：${err}`);
        }
      } else {
        get().notify("ok", `已下载 ${version}，连接时生效`);
      }
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ androidDownloading: null });
    }
  },

  useAndroidKernel: async (version) => {
    set({ androidDownloading: version });
    try {
      const settings = await api.useAndroidKernel(version);
      set({ settings });
      await get().loadAndroidKernels();
      if (get().vpnService.installed) {
        try {
          await api.restartVpnService();
          set({ vpnService: { ...get().vpnService, running: false } });
          get().notify("ok", `已选择 ${version}，服务组件已重启，请重新连接`);
        } catch (err) {
          get().notify("err", `内核已切换，但重启服务组件失败：${err}`);
        }
      } else {
        get().notify("ok", `已选择 ${version}，连接时生效`);
      }
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ androidDownloading: null });
    }
  },

  refreshVpnService: async () => {
    if (!isAndroid) return;
    const requestId = ++vpnRefreshId;
    try {
      const vpnService = await api.vpnServiceStatus();
      if (requestId === vpnRefreshId) set({ vpnService });
    } catch (err) {
      if (requestId !== vpnRefreshId) return;
      // 读取失败不等于卸载，仍保留已有的卸载入口。
      set((s) => ({ vpnService: { ...s.vpnService, error: String(err) } }));
    }
  },

  installVpnService: async () => {
    set({ vpnServiceLoading: true });
    try {
      await api.installVpnService();
      get().notify("info", "请在系统安装界面确认安装 VPN 服务组件");
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ vpnServiceLoading: false });
    }
  },

  uninstallVpnService: async () => {
    set({ vpnServiceLoading: true });
    try {
      await api.uninstallVpnService();
      get().notify("info", "请在系统卸载界面确认卸载 VPN 服务组件");
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ vpnServiceLoading: false });
    }
  },

  restartAndroid: async () => {
    try {
      await api.restartAndroid();
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  checkAppUpdate: async (manual = false) => {
    if (get().updateStage === "checking") return;
    set({ updateStage: "checking", updateError: "" });
    try {
      if (isAndroid) {
        const info = await api.appUpdateCheck();
        if (!info) {
          set({ updateStage: manual ? "up-to-date" : "idle", updateInfo: null });
          if (manual) get().notify("ok", "已是最新版本");
          return;
        }
        set({ updateInfo: info });
        const status = await api.androidUpdateStatus(info.sha256);
        applyAndroidUpdateStatus(status);
        if (status.status === "downloading") beginAndroidUpdatePolling();
        else if (status.status === "idle") set({ updateStage: "available" });

        const stage = get().updateStage;
        if (
          !manual &&
          (stage === "available" || stage === "downloaded") &&
          notifiedUpdateVersion !== info.version
        ) {
          notifiedUpdateVersion = info.version;
          get().notify(
            "info",
            stage === "downloaded"
              ? `更新包 ${info.version} 已下载，可在设置中安装`
              : `发现新版本 ${info.version}，可在设置中更新`,
          );
        }
      } else {
        if (desktopUpdate) {
          await desktopUpdate.close().catch(() => {});
          desktopUpdate = null;
        }
        const update = await checkDesktopUpdate();
        if (!update) {
          set({ updateStage: manual ? "up-to-date" : "idle", updateInfo: null });
          if (manual) get().notify("ok", "已是最新版本");
          return;
        }
        desktopUpdate = update;
        const raw = (update.rawJson ?? {}) as {
          platforms?: Record<string, { url?: string; signature?: string }>;
        };
        const platform = isLinux ? raw.platforms?.["linux-x86_64"] : undefined;
        set({
          updateInfo: {
            version: update.version,
            url: platform?.url ?? "",
            sha256: "",
            size: 0,
            notes: update.body ?? "",
            publishedAt: update.date ?? "",
            assetName: "",
            signature: platform?.signature ?? "",
          },
          updateStage: "available",
        });
        if (!manual && notifiedUpdateVersion !== update.version) {
          notifiedUpdateVersion = update.version;
          get().notify("info", `发现新版本 ${update.version}，可在设置中更新`);
        }
      }
    } catch (err) {
      set(
        manual
          ? { updateStage: "error", updateError: describeUpdateError(err) }
          : { updateStage: "idle" },
      );
      console.warn("[hppet] 检查更新失败", err);
    }
  },

  downloadAppUpdate: async () => {
    const info = get().updateInfo;
    if (!info) {
      await get().checkAppUpdate(true);
      return;
    }
    set({ updateStage: "downloading", updateProgress: 0, updateError: "" });
    try {
      if (isAndroid) {
        const status = await api.androidUpdateStart(info.url, info.sha256);
        applyAndroidUpdateStatus(status);
        if (status.status === "downloading") beginAndroidUpdatePolling();
      } else {
        if (!desktopUpdate) throw new Error("更新信息已失效，请重新检查");
        if (isLinux && info.url && info.signature) {
          let total = 0;
          const unlisten = await listen<{ downloaded: number; total: number }>(
            "update-progress",
            (event) => {
              total = event.payload.total;
              set({
                updateProgress:
                  total > 0
                    ? Math.min(100, Math.round((event.payload.downloaded * 100) / total))
                    : -1,
              });
            },
          );
          try {
            await api.desktopUpdateDownload(info.url, info.version, info.signature);
          } finally {
            unlisten();
          }
          set({ updateStage: "downloaded", updateProgress: 100 });
          return;
        }
        let total = 0;
        let downloaded = 0;
        await desktopUpdate.download((event) => {
          if (event.event === "Started") {
            total = event.data.contentLength ?? 0;
            downloaded = 0;
            set({ updateProgress: total > 0 ? 0 : -1 });
          } else if (event.event === "Progress") {
            downloaded += event.data.chunkLength;
            set({
              updateProgress:
                total > 0
                  ? Math.min(100, Math.round((downloaded * 100) / total))
                  : -1,
            });
          } else {
            set({ updateProgress: 100 });
          }
        });
        set({ updateStage: "downloaded", updateProgress: 100 });
      }
    } catch (err) {
      stopAndroidUpdatePolling();
      set({ updateStage: "error", updateError: describeUpdateError(err) });
    }
  },

  installAppUpdate: async () => {
    const info = get().updateInfo;
    set({ updateError: "" });
    try {
      if (isAndroid) {
        if (!info) throw new Error("更新信息已失效，请重新检查");
        const result = await api.androidUpdateInstall(info.sha256);
        if (result.status === "permission-required") {
          set({ updateStage: "permission", updateError: "请允许 hppet 安装未知应用" });
          return;
        }
        set({ updateStage: "installing" });
      } else {
        if (!desktopUpdate) throw new Error("更新信息已失效，请重新检查");
        set({ updateStage: "installing" });
        if (isLinux && info) {
          await api.desktopUpdateInstall(info.version);
          set({ updateStage: "installed" });
          return;
        }
        await desktopUpdate.install();
        get().notify("ok", "更新已启动，如应用未自动重启请手动打开");
      }
    } catch (err) {
      set({ updateStage: "error", updateError: describeUpdateError(err) });
    }
  },

  restartApp: async () => {
    try {
      await api.restartApp();
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  requestUpdatePermission: async () => {
    try {
      const result = await api.androidUpdateRequestPermission();
      if (result.granted) {
        await get().installAppUpdate();
      } else {
        set({ updateStage: "permission", updateError: "请允许 hppet 安装未知应用" });
      }
    } catch (err) {
      set({ updateStage: "error", updateError: describeUpdateError(err) });
    }
  },

  refreshAndroidUpdate: async () => {
    const info = get().updateInfo;
    if (!isAndroid || !info) return;
    try {
      const status = await api.androidUpdateStatus(info.sha256);
      applyAndroidUpdateStatus(status);
    } catch (err) {
      stopAndroidUpdatePolling();
      set({ updateStage: "error", updateError: describeUpdateError(err) });
    }
  },

  pushLog: (line) =>
    set((s) => {
      if (s.logs[s.logs.length - 1] === line) return s;
      const next = [...s.logs, line];
      return { logs: next.length > 600 ? next.slice(next.length - 600) : next };
    }),

  appendPeer: async (address) => {
    const { selectedId, profiles, saveProfile } = get();
    const profile = profiles.find((p) => p.id === selectedId);
    if (!profile) {
      get().notify("err", "请先在「配置」里选择一个配置");
      return;
    }
    if (profile.peers.includes(address)) {
      get().notify("info", "该节点已在当前配置中");
      return;
    }
    await saveProfile({ ...profile, peers: [...profile.peers, address] });
    get().notify("ok", `已加入 ${profile.name}`);
  },
}));

export { emptyProfile };
