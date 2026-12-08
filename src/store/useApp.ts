import { create } from "zustand";

import {
  api,
  emptyProfile,
  type AndroidKernelRelease,
  type EngineStatus,
  type ExternalCore,
  type KernelRelease,
  type MonitorGroup,
  type PeerInfo,
  type Profile,
  type Settings,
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
  androidKernelPath: "",
  androidKernelVersion: "",
  autoStart: false,
  autoConnect: false,
  minimizeToTray: true,
  lastProfileId: null,
  peerRefreshMs: 2000,
  peerColumns: ["ipv4", "hostname", "tunnelProto", "lossRate", "latMs", "version"],
  hideServerPeers: false,
};

interface State {
  ready: boolean;
  profiles: Profile[];
  settings: Settings;
  status: EngineStatus;
  autostart: boolean;
  elevated: boolean;
  androidBuiltinVersion: string;
  logs: string[];
  tab: Tab;
  theme: Theme;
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
  androidKernelRestartPending: boolean;

  init: () => Promise<void>;
  setTab: (tab: Tab) => void;
  setTheme: (theme: Theme) => void;
  select: (id: string) => void;
  notify: (kind: Toast["kind"], text: string) => void;
  dismiss: () => void;
  refreshStatus: () => Promise<void>;
  loadExternal: () => Promise<void>;
  killExternal: () => Promise<void>;
  toggleConnection: () => Promise<void>;
  startProfile: (id: string) => Promise<void>;
  saveProfile: (profile: Profile) => Promise<void>;
  deleteProfile: (id: string) => Promise<void>;
  updateSettings: (patch: Partial<Settings>) => Promise<void>;
  toggleAutostart: () => Promise<void>;
  relaunch: () => Promise<void>;
  pullNodes: () => Promise<void>;
  refreshPeers: () => Promise<void>;
  loadKernels: () => Promise<void>;
  installKernel: (tag: string, url: string) => Promise<void>;
  loadAndroidKernels: () => Promise<void>;
  installAndroidKernel: (
    version: string,
    url: string,
    sha256: string,
    ffiUrl: string | null,
    ffiSha256: string | null,
  ) => Promise<void>;
  useAndroidKernel: (version: string) => Promise<void>;
  resetAndroidKernel: () => Promise<void>;
  restartAndroid: () => Promise<void>;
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
  androidBuiltinVersion: "2.7.1",
  logs: [],
  tab: "overview",
  theme: ((): Theme => {
    if (typeof localStorage === "undefined") return "dark";
    const saved = localStorage.getItem("hppet-theme");
    return saved === "light" || saved === "system" ? saved : "dark";
  })(),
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
  androidKernelRestartPending: false,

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
        androidBuiltinVersion: boot.androidBuiltinVersion,
        logs: boot.status.logs,
        selectedId:
          boot.settings.lastProfileId ??
          boot.profiles[0]?.id ??
          null,
      });
      if (!boot.status.running) {
        get().loadExternal();
      }
    } catch (err) {
      set({ ready: true });
      get().notify("err", String(err));
    }
  },

  setTab: (tab) => set({ tab }),
  setTheme: (theme) => {
    localStorage.setItem("hppet-theme", theme);
    document.documentElement.dataset.theme = resolveTheme(theme);
    set({ theme });
  },
  select: (id) => set({ selectedId: id }),

  notify: (kind, text) => set({ toast: { id: Date.now(), kind, text } }),
  dismiss: () => set({ toast: null }),

  refreshStatus: async () => {
    if (!get().ready) return;
    try {
      const status = await api.status();
      set((s) => ({
        status: { ...status, logs: s.status.logs },
        peers: status.running ? s.peers : [],
        peersAt: status.running ? s.peersAt : null,
        peersError: status.running ? s.peersError : null,
        settings: status.profileId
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
      set({ external: null, peers: [], peersAt: null, peersError: null });
      get().notify("ok", "已结束外部内核");
    } catch (err) {
      get().notify("err", String(err));
    }
  },

  startProfile: async (id) => {
    set({ busy: true });
    try {
      const status = await api.start(id);
      set((s) => ({
        status: { ...status, logs: s.status.logs },
        selectedId: id,
        settings: { ...s.settings, lastProfileId: id },
      }));
      get().notify("ok", "内核已启动");
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ busy: false });
    }
  },

  toggleConnection: async () => {
    const { status, selectedId } = get();
    set({ busy: true });
    try {
      if (status.running) {
        const next = await api.stop();
        set((s) => ({ status: { ...next, logs: s.status.logs } }));
        get().notify("info", "已断开连接");
        return;
      }
      if (!selectedId) {
        get().notify("err", "请先创建并选择一个配置");
        return;
      }
      const next = await api.start(selectedId);
      set((s) => ({
        status: { ...next, logs: s.status.logs },
        settings: { ...s.settings, lastProfileId: selectedId },
      }));
      get().notify("ok", "内核已启动");
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ busy: false });
    }
  },

  saveProfile: async (profile) => {
    try {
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
    } catch (err) {
      get().notify("err", String(err));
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
      get().notify("info", "正在以管理员身份重启…");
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
      set({ peers: [], peersAt: null });
      return;
    }
    try {
      const peers = await api.peers();
      set({ peers, peersAt: Date.now(), peersError: null });
    } catch (err) {
      set({ peersError: String(err) });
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

  installAndroidKernel: async (version, url, sha256, ffiUrl, ffiSha256) => {
    set({ androidDownloading: version });
    try {
      const settings = await api.installAndroidKernel(
        version,
        url,
        sha256,
        ffiUrl,
        ffiSha256,
      );
      set({ settings, androidKernelRestartPending: true });
      await get().loadAndroidKernels();
      get().notify("ok", `已下载 ${version}，重启应用后生效`);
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
      set({ settings, androidKernelRestartPending: true });
      await get().loadAndroidKernels();
      get().notify("ok", `已选择 ${version}，重启应用后生效`);
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ androidDownloading: null });
    }
  },

  resetAndroidKernel: async () => {
    set({ androidDownloading: "builtin" });
    try {
      const settings = await api.resetAndroidKernel();
      set({ settings, androidKernelRestartPending: true });
      await get().loadAndroidKernels();
      get().notify("ok", "已切回内置内核，重启应用后生效");
    } catch (err) {
      get().notify("err", String(err));
    } finally {
      set({ androidDownloading: null });
    }
  },

  restartAndroid: async () => {
    try {
      await api.restartAndroid();
    } catch (err) {
      get().notify("err", String(err));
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
