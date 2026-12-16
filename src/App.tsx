import { useEffect, useRef } from "react";
import { listen } from "@tauri-apps/api/event";
import { CheckCircle2, Info, ShieldAlert, X, XCircle } from "lucide-react";

import { MobileTabBar } from "./components/MobileTabBar";
import { Sidebar } from "./components/Sidebar";
import { TitleBar } from "./components/TitleBar";
import { applyAccent } from "./lib/accent";
import { cn, isAndroid, isLinux } from "./lib/utils";
import { useForegroundInterval } from "./lib/useForegroundInterval";
import { useSwipeTabs } from "./lib/mobileGestures";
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
    <div className="animate-rise fixed inset-x-3 bottom-[calc(3.5rem+env(safe-area-inset-bottom)+0.75rem)] z-50 md:inset-x-auto md:bottom-5 md:right-5">
      <div
        className={cn(
          "flex w-full max-w-[380px] items-start gap-2.5 rounded-xl border px-3.5 py-2.5 text-[13px] shadow-2xl backdrop-blur md:w-auto",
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
  const refreshVpnService = useApp((s) => s.refreshVpnService);
  const ready = useApp((s) => s.ready);
  const elevated = useApp((s) => s.elevated);
  const relaunch = useApp((s) => s.relaunch);
  const running = useApp((s) => s.status.running);
  const externalFound = useApp((s) => !!s.external?.found);
  const refreshPeers = useApp((s) => s.refreshPeers);
  const checkAppUpdate = useApp((s) => s.checkAppUpdate);
  const settings = useApp((s) => s.settings);
  const peerRefreshMs = settings.peerRefreshMs;
  const corePrepared =
    isLinux &&
    settings.corePath
      .split(String.fromCharCode(92))
      .join("/")
      .includes("/usr/local/lib/hppet/engines/");
  const theme = useApp((s) => s.theme);
  const accent = useApp((s) => s.accent);
  const inited = useRef(false);

  useEffect(() => {
    const resolved = resolveTheme(theme);
    document.documentElement.dataset.theme = resolved;
    applyAccent(accent, resolved);
    if (theme !== "system") return;
    const mq = window.matchMedia("(prefers-color-scheme: light)");
    const onChange = () => {
      const next = resolveTheme("system");
      document.documentElement.dataset.theme = next;
      applyAccent(accent, next);
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [theme, accent]);

  useEffect(() => {
    if (inited.current) return;
    inited.current = true;
    init();
  }, [init]);

  useEffect(() => {
    if (!ready) return;
    void checkAppUpdate(false);
  }, [ready, checkAppUpdate]);

  // Android 依赖 VPN 服务广播的状态事件刷新；桌面端轮询内核进程状态
  useForegroundInterval(refreshStatus, isAndroid ? 0 : 2000);
  // 仅在安装状态变更或从系统界面返回时读取，不用定时器猜安装器何时结束。
  useForegroundInterval(refreshVpnService, 0, isAndroid && ready);
  useEffect(() => {
    if (!isAndroid) return;
    const onPackageChanged = (event: Event) => {
      if (event instanceof CustomEvent && event.type === "hppet-vpn-state" && event.detail === true) {
        useApp.getState().notify("err", "自动恢复未完成，请确认 VPN 已释放并手动重新连接");
      }
      void refreshVpnService();
      void refreshStatus();
    };
    window.addEventListener("hppet-vpn-package", onPackageChanged);
    window.addEventListener("hppet-vpn-state", onPackageChanged);
    return () => {
      window.removeEventListener("hppet-vpn-package", onPackageChanged);
      window.removeEventListener("hppet-vpn-state", onPackageChanged);
    };
  }, [refreshVpnService, refreshStatus]);

  // 移动端左右滑动切换底部页签
  useSwipeTabs();

  // 节点列表只在总览页展示，其它页面不必持续拉取
  useForegroundInterval(
    refreshPeers,
    peerRefreshMs,
    tab === "overview" && (running || externalFound),
  );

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
      <div className="app-glow pointer-events-none absolute inset-0" />
      <Sidebar />
      <div className="relative flex min-w-0 flex-1 flex-col">
        <TitleBar />
        {ready && !elevated && !corePrepared && (
          <div className="flex shrink-0 items-center gap-2 border-b border-warn/15 bg-warn/[0.05] px-4 py-2">
            <ShieldAlert size={13} className="shrink-0 text-warn" />
            <span className="text-[12px] leading-tight text-warn/90">
              {isLinux
                ? "首次连接会通过 pkexec 安装内核 TUN 权限，之后不再询问；不会重启整个应用。"
                : "当前没有管理员权限，创建虚拟网卡（TUN）会失败。"}
            </span>
            {!isLinux && (
              <button
                onClick={relaunch}
                className="ml-auto shrink-0 rounded-md border border-warn/30 px-2.5 py-1 text-[12px] text-warn transition-colors hover:bg-warn/10"
              >
                以管理员身份重启
              </button>
            )}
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
