import { useEffect, useRef } from "react";
import { listen } from "@tauri-apps/api/event";
import { CheckCircle2, Info, ShieldAlert, X, XCircle } from "lucide-react";

import { MobileTabBar } from "./components/MobileTabBar";
import { Sidebar } from "./components/Sidebar";
import { TitleBar } from "./components/TitleBar";
import { cn, isLinux } from "./lib/utils";
import { Nodes } from "./pages/Nodes";
import { Overview } from "./pages/Overview";
import { Profiles } from "./pages/Profiles";
import { Settings } from "./pages/Settings";
import { resolveTheme, useApp } from "./store/useApp";

function Toast() {
  const toast = useApp((s) => s.toast);
  const dismiss = useApp((s) => s.dismiss);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(dismiss, 3400);
    return () => window.clearTimeout(timer);
  }, [toast, dismiss]);

  if (!toast) return null;

  const styles = {
    ok: "border-ok/30 bg-panel text-ok",
    err: "border-danger/30 bg-panel text-danger",
    info: "border-brand/30 bg-panel text-brand",
  }[toast.kind];

  const Icon = { ok: CheckCircle2, err: XCircle, info: Info }[toast.kind];

  return (
    <div className="animate-rise fixed bottom-5 right-5 z-50">
      <div
        className={cn(
          "flex max-w-[380px] items-start gap-2.5 rounded-xl border px-3.5 py-2.5 text-[13px] shadow-2xl backdrop-blur",
          styles,
        )}
      >
        <Icon size={15} className="mt-0.5 shrink-0" />
        <span className="leading-relaxed">{toast.text}</span>
        <button
          onClick={dismiss}
          className="ml-1 shrink-0 rounded p-0.5 opacity-60 hover:opacity-100"
        >
          <X size={12} />
        </button>
      </div>
    </div>
  );
}

export default function App() {
  const tab = useApp((s) => s.tab);
  const init = useApp((s) => s.init);
  const pushLog = useApp((s) => s.pushLog);
  const refreshStatus = useApp((s) => s.refreshStatus);
  const ready = useApp((s) => s.ready);
  const elevated = useApp((s) => s.elevated);
  const relaunch = useApp((s) => s.relaunch);
  const running = useApp((s) => s.status.running);
  const externalFound = useApp((s) => !!s.external?.found);
  const refreshPeers = useApp((s) => s.refreshPeers);
  const peerRefreshMs = useApp((s) => s.settings.peerRefreshMs);
  const theme = useApp((s) => s.theme);
  const inited = useRef(false);

  useEffect(() => {
    document.documentElement.dataset.theme = resolveTheme(theme);
    if (theme !== "system") return;
    const mq = window.matchMedia("(prefers-color-scheme: light)");
    const onChange = () => {
      document.documentElement.dataset.theme = resolveTheme("system");
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [theme]);

  useEffect(() => {
    if (inited.current) return;
    inited.current = true;
    init();
  }, [init]);

  useEffect(() => {
    const timer = window.setInterval(() => {
      refreshStatus();
    }, 2000);
    return () => window.clearInterval(timer);
  }, [refreshStatus]);

  useEffect(() => {
    if (!running && !externalFound) return;
    refreshPeers();
    if (!peerRefreshMs) return;
    const timer = window.setInterval(() => {
      refreshPeers();
    }, peerRefreshMs);
    return () => window.clearInterval(timer);
  }, [running, externalFound, peerRefreshMs, refreshPeers]);

  useEffect(() => {
    const offLog = listen<string>("engine-log", (event) => {
      pushLog(event.payload);
    });
    const offTray = listen("tray-toggle", () => {
      useApp.getState().toggleConnection();
    });
    return () => {
      offLog.then((fn) => fn());
      offTray.then((fn) => fn());
    };
  }, [pushLog]);

  return (
    <div className="relative flex h-full w-full overflow-hidden bg-ink text-body">
      <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(1100px_520px_at_72%_-12%,rgba(77,141,255,0.07),transparent_62%)]" />
      <Sidebar />
      <div className="relative flex min-w-0 flex-1 flex-col">
        <TitleBar />
        {ready && !elevated && (
          <div className="flex shrink-0 items-center gap-2 border-b border-warn/15 bg-warn/[0.05] px-4 py-2">
            <ShieldAlert size={13} className="shrink-0 text-warn" />
            <span className="text-[12px] leading-tight text-warn/90">
              {isLinux
                ? "当前没有 root 权限；连接时会通过 pkexec 请求授权，若系统没有 polkit 请以 root 运行。"
                : "当前没有管理员权限，创建虚拟网卡（TUN）会失败。"}
            </span>
            <button
              onClick={relaunch}
              className="ml-auto shrink-0 rounded-md border border-warn/30 px-2.5 py-1 text-[12px] text-warn transition-colors hover:bg-warn/10"
            >
              {isLinux ? "以 root 重启" : "以管理员身份重启"}
            </button>
          </div>
        )}
        <main className="app-main min-h-0 flex-1 overflow-hidden pb-[calc(3.5rem+env(safe-area-inset-bottom))] md:pb-0">
          {tab === "overview" && (
            <div className="h-full overflow-y-auto p-3 md:p-5">
              <Overview />
            </div>
          )}
          {tab === "profiles" && (
            <div className="h-full p-3 md:p-6">
              <Profiles />
            </div>
          )}
          {tab === "nodes" && (
            <div className="h-full overflow-hidden p-3 md:p-5">
              <Nodes />
            </div>
          )}
          {tab === "settings" && (
            <div className="h-full overflow-y-auto p-3 md:p-6">
              <Settings />
            </div>
          )}
        </main>
      </div>
      <MobileTabBar />
      <Toast />
    </div>
  );
}
