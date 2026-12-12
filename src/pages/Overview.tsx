import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ArrowRight,
  ChevronDown,
  Clock3,
  Copy,
  Check,
  Cpu,
  Network,
  Power,
  ShieldCheck,
  Terminal,
  Trash2,
  Waypoints,
} from "lucide-react";

import {
  DEFAULT_PEER_COLUMNS,
  isLocalPeer,
  isServerPeer,
  PeerTable,
} from "../components/PeerTable";
import { Badge, Button, Card } from "../components/ui";
import { api } from "../lib/api";
import { cn, formatDuration, isAndroid, isLinux } from "../lib/utils";
import { useApp } from "../store/useApp";

/** 文字在容器内自适应缩小，保证 IP / 路径等长文本完整显示 */
function FitText({
  text,
  className,
  minSize = 9.5,
  maxSize = 15.5,
  title,
}: {
  text: string;
  className?: string;
  minSize?: number;
  maxSize?: number;
  title?: string;
}) {
  const wrapRef = useRef<HTMLSpanElement>(null);
  const probeRef = useRef<HTMLSpanElement>(null);
  const [size, setSize] = useState(maxSize);

  useLayoutEffect(() => {
    const wrap = wrapRef.current;
    const probe = probeRef.current;
    if (!wrap || !probe) return;

    const measure = () => {
      const available = wrap.clientWidth;
      const needed = probe.getBoundingClientRect().width;
      if (available <= 0 || needed <= 0) return;
      const next =
        needed <= available
          ? maxSize
          : Math.max(minSize, (maxSize * available) / needed - 0.3);
      setSize(Math.round(next * 10) / 10);
    };

    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(wrap);
    return () => observer.disconnect();
  }, [text, maxSize, minSize]);

  return (
    <span ref={wrapRef} className="relative block">
      <span
        className={cn("block truncate font-medium text-body", className)}
        style={{ fontSize: `${size}px`, lineHeight: 1.4 }}
        title={title ?? text}
      >
        {text}
      </span>
      <span
        ref={probeRef}
        aria-hidden
        className="pointer-events-none absolute left-0 top-0 whitespace-nowrap font-medium"
        style={{ fontSize: `${maxSize}px`, visibility: "hidden" }}
      >
        {text}
      </span>
    </span>
  );
}

function Stat({
  icon: Icon,
  label,
  value,
  hint,
  className,
}: {
  icon: typeof Cpu;
  label: string;
  value: string;
  hint?: string;
  className?: string;
}) {
  return (
    <Card className={cn("px-4 py-3", className)}>
      <div className="flex items-center gap-1.5 text-[12px] text-muted">
        <Icon size={13} />
        {label}
      </div>
      <div className="mt-2">
        <FitText text={value} />
      </div>
      {hint && <div className="mt-0.5 truncate text-[11.5px] text-muted">{hint}</div>}
    </Card>
  );
}

function PeerCountCard({ normal, server }: { normal: number; server: number }) {
  const rows = [
    { label: "普通", value: normal, dot: "bg-ok" },
    { label: "服务器", value: server, dot: "bg-brand" },
  ];
  return (
    <Card className="px-4 py-3">
      <div className="flex items-center gap-1.5 text-[12px] text-muted">
        <Waypoints size={13} />
        <span>节点数</span>
        <span className="ml-auto font-mono text-[11.5px] tabular-nums text-muted/70">
          {normal + server}
        </span>
      </div>
      <div className="mt-2 space-y-[3px]">
        {rows.map((row) => (
          <div key={row.label} className="flex items-center justify-between gap-2">
            <span className="flex min-w-0 items-center gap-1.5 text-[12.5px] text-muted">
              <span className={cn("h-1.5 w-1.5 shrink-0 rounded-full", row.dot)} />
              <span className="truncate">{row.label}</span>
            </span>
            <span className="shrink-0 font-mono text-[13.5px] font-medium tabular-nums text-body">
              {row.value}
            </span>
          </div>
        ))}
      </div>
    </Card>
  );
}

function LogsCard() {
  const logs = useApp((s) => s.logs);
  const notify = useApp((s) => s.notify);
  const [showLogs, setShowLogs] = useState(false);
  const [copiedLogs, setCopiedLogs] = useState(false);
  const logRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!showLogs) return;
    const el = logRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [logs.length, showLogs]);

  return (
    <Card className="overflow-hidden">
      <div className="flex items-center justify-between gap-2 border-b border-line/70 px-4 py-2.5">
        <button
          onClick={() => setShowLogs((v) => !v)}
          className="group flex min-w-0 flex-1 items-center gap-2 text-left text-[13px] text-dim transition-colors hover:text-body"
          title={showLogs ? "收起日志" : "展开日志"}
        >
          <Terminal size={14} className="shrink-0" />
          <span className="shrink-0">运行日志</span>
          <span className="shrink-0 text-[11.5px] text-muted">{logs.length} 行</span>
          <ChevronDown
            size={13}
            className={cn(
              "shrink-0 text-muted transition-transform duration-200",
              showLogs && "rotate-180",
            )}
          />
        </button>
        {showLogs && (
          <div className="flex shrink-0 items-center gap-1">
            <button
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(logs.join("\n"));
                  setCopiedLogs(true);
                  window.setTimeout(() => setCopiedLogs(false), 1400);
                } catch {
                  notify("err", "复制失败，剪贴板不可用");
                }
              }}
              className="flex items-center gap-1 rounded-md px-2 py-1 text-[12px] text-muted transition-colors hover:bg-hover hover:text-dim"
            >
              {copiedLogs ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
              {copiedLogs ? "已复制" : "复制"}
            </button>
            <button
              onClick={() => {
                api.clearLogs().catch(() => {});
                useApp.setState({ logs: [] });
              }}
              className="flex items-center gap-1 rounded-md px-2 py-1 text-[12px] text-muted transition-colors hover:bg-hover hover:text-dim"
            >
              <Trash2 size={12} />
              清空
            </button>
          </div>
        )}
      </div>
      {showLogs && (
        <div
          ref={logRef}
          className="h-[240px] overflow-y-auto bg-ink/40 p-3 font-mono text-[12px] leading-[1.7]"
        >
          {logs.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center gap-1 text-muted">
              <Clock3 size={16} />
              <span className="text-[12.5px]">还没有日志，连接后这里会实时显示内核输出</span>
            </div>
          ) : (
            logs.map((line, index) => (
              <div
                key={index}
                className={cn(
                  "whitespace-pre-wrap break-all",
                  /error|failed|panic/i.test(line)
                    ? "text-danger/90"
                    : line.startsWith("[hppet]")
                      ? "text-brand/80"
                      : "text-dim",
                )}
              >
                {line}
              </div>
            ))
          )}
        </div>
      )}
    </Card>
  );
}

export function Overview() {
  const profiles = useApp((s) => s.profiles);
  const selectedId = useApp((s) => s.selectedId);
  const statusProfileId = useApp((s) => s.status.profileId);
  const settings = useApp((s) => s.settings);
  const busy = useApp((s) => s.busy);
  const elevated = useApp((s) => s.elevated);
  const peersAt = useApp((s) => s.peersAt);
  const peersError = useApp((s) => s.peersError);
  const refreshPeers = useApp((s) => s.refreshPeers);
  const external = useApp((s) => s.external);
  const loadExternal = useApp((s) => s.loadExternal);
  const killExternal = useApp((s) => s.killExternal);
  const updateSettings = useApp((s) => s.updateSettings);
  const selectProfile = useApp((s) => s.select);
  const startProfile = useApp((s) => s.startProfile);
  const toggleConnection = useApp((s) => s.toggleConnection);
  const setTab = useApp((s) => s.setTab);
  const notify = useApp((s) => s.notify);

  const peers = useApp((s) => s.peers);
  const [now, setNow] = useState(Date.now());

  useEffect(() => {
    // 运行时长仅在桌面端显示，移动端没必要每秒重建整棵组件树
    if (isAndroid) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  const profile = useMemo(
    () => profiles.find((p) => p.id === (statusProfileId ?? selectedId)) ?? null,
    [profiles, statusProfileId, selectedId],
  );

  // 拆分 status 选择器，避免每次 2 秒轮询都让整页重渲染
  const running = useApp((s) => s.status.running);
  const starting = useApp((s) => s.status.starting) && !running;
  const pid = useApp((s) => s.status.pid);
  const startedAt = useApp((s) => s.status.startedAt);
  const externalActive = !running && !!external?.found;
  const localPeer = peers.find((item) => isLocalPeer(item));
  const peerCounts = useMemo(() => {
    let normal = 0;
    let server = 0;
    for (const peer of peers) {
      if (isServerPeer(peer)) server += 1;
      else normal += 1;
    }
    return { normal, server };
  }, [peers]);
  const kernelMissing = !isAndroid && !settings.corePath;

  // 稳定引用，避免 PeerTable 的 memo 失效
  const serverAddrs = useMemo(() => profile?.peers ?? [], [profile?.peers]);

  const changeRefresh = useCallback(
    (ms: number) => {
      void updateSettings({ peerRefreshMs: ms });
    },
    [updateSettings],
  );

  const toggleHideServers = useCallback(
    (next: boolean) => {
      void updateSettings({ hideServerPeers: next });
    },
    [updateSettings],
  );

  const toggleColumn = useCallback(
    (key: string) => {
      const current = useApp.getState().settings.peerColumns;
      const next = current.includes(key)
        ? current.filter((item) => item !== key)
        : [...current, key];
      void updateSettings({ peerColumns: next });
    },
    [updateSettings],
  );

  const resetColumns = useCallback(() => {
    void updateSettings({ peerColumns: DEFAULT_PEER_COLUMNS });
  }, [updateSettings]);

  /** 顶部配置下拉框：未连接时只切选中；运行中切换则需确认并重启组网 */
  const switchProfile = (event: React.ChangeEvent<HTMLSelectElement>) => {
    const id = event.target.value;
    const target = profiles.find((item) => item.id === id);
    if (!target || id === profile?.id) {
      event.target.value = profile?.id ?? "";
      return;
    }
    if (running) {
      const label = target.name || target.networkName || "未命名配置";
      if (
        !window.confirm(
          `切换到「${label}」会重启组网，当前连接将断开。继续？`,
        )
      ) {
        event.target.value = profile?.id ?? "";
        return;
      }
      void startProfile(id);
      return;
    }
    selectProfile(id);
  };

  const connect = () => {
    if (!profile) {
      notify("err", "还没有配置，先去「配置」创建一个");
      setTab("profiles");
      return;
    }
    if (kernelMissing) {
      notify("err", "还没有选择 Easytier 内核，先去「设置」下载");
      setTab("settings");
      return;
    }
    if (externalActive) {
      notify("err", "已有外部内核占用 RPC 端口，先结束它再连接");
      return;
    }
    if (!isAndroid && !elevated && !profile.noTun && !isLinux) {
      notify("err", "创建虚拟网卡需要管理员权限，请点窗口顶部的「以管理员身份重启」");
      return;
    }
    toggleConnection();
  };

  // 用径向渐变代替 filter: blur()：WebKitGTK（尤其 niri/Wayland）会把大半径
  // blur 的合成层渲染成黑色矩形并溢出裁剪，盖住左侧导航。
  const glowColor = running
    ? "var(--c-ok)"
    : externalActive
      ? "var(--c-warn)"
      : "var(--c-brand)";

  return (
    <div className="space-y-4">
      <Card className="relative overflow-hidden p-5">
        <div
          className="pointer-events-none absolute -right-20 -top-24 h-64 w-64 rounded-full"
          style={{
            background: `radial-gradient(circle closest-side, ${glowColor}, transparent 72%)`,
            opacity: starting ? 0.07 : 0.15,
          }}
        />
        <div className="relative flex flex-wrap items-center gap-4 md:gap-5">
          <div
            className={cn(
              "grid h-[64px] w-[64px] shrink-0 place-items-center rounded-full border transition-all duration-300",
              running
                ? "border-ok/40 bg-ok/10 glow-ok"
                : starting
                  ? "border-brand/40 bg-brand/10"
                  : externalActive
                    ? "border-warn/40 bg-warn/10"
                    : "border-line bg-hover-weak",
            )}
          >
            <Power
              size={28}
              className={cn(
                "transition-colors",
                running
                  ? "text-ok"
                  : starting
                    ? "text-brand"
                    : externalActive
                      ? "text-warn"
                      : "text-muted",
              )}
            />
          </div>

          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <h2 className="text-[19px] font-semibold tracking-tight text-body">
                {running
                  ? "已连接到虚拟网络"
                  : starting
                    ? "正在连接虚拟网络"
                    : externalActive
                      ? "检测到外部内核"
                      : "当前未连接"}
              </h2>
              {running && <Badge tone="ok">运行中</Badge>}
              {starting && <Badge tone="brand">连接中</Badge>}
              {externalActive && <Badge tone="warn">非本程序启动</Badge>}
            </div>
            {externalActive ? (
              <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-muted">
                <span className="text-dim">
                  {external.networkName ? `网络 ${external.networkName}` : "网络名未知"}
                </span>
                <span className="h-3 w-px bg-line" />
                <span>PID {external.pid}</span>
                {external.version && (
                  <>
                    <span className="h-3 w-px bg-line" />
                    <span>内核 {external.version.split("-")[0]}</span>
                  </>
                )}
                <span className="h-3 w-px bg-line" />
                <span className="text-warn/80">
                  {external.verified
                    ? "RPC 已验证，可只读监控"
                    : "仅识别到进程，RPC 未响应"}
                </span>
              </div>
            ) : (
              <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-muted">
                {profiles.length > 1 ? (
                  <select
                    value={profile?.id ?? ""}
                    onChange={switchProfile}
                    title="切换配置"
                    className="h-7 max-w-[200px] cursor-pointer rounded-md border border-line bg-ink/60 px-1.5 text-[12.5px] text-dim outline-none transition-colors hover:border-brand/40"
                  >
                    {!profile && <option value="">未选择配置</option>}
                    {profiles.map((item) => (
                      <option key={item.id} value={item.id}>
                        {item.name || item.networkName || "未命名配置"}
                      </option>
                    ))}
                  </select>
                ) : (
                  <span className="text-dim">{profile?.name ?? "未选择配置"}</span>
                )}
                {profile?.networkName && (
                  <>
                    <span className="h-3 w-px bg-line" />
                    <span>网络 {profile.networkName}</span>
                  </>
                )}
                <span className="h-3 w-px bg-line" />
                <span>
                  {profile?.useDhcp ? "DHCP 自动分配" : profile?.ipv4 || "未设置 IP"}
                </span>
              </div>
            )}
          </div>

          <div className="flex w-full items-center gap-3 md:w-auto">
            {running && (
              <div className="hidden text-right md:block">
                <div className="text-[11.5px] text-muted">已运行</div>
                <div className="mt-0.5 text-[13.5px] text-dim">
                  {formatDuration(startedAt, now)}
                </div>
              </div>
            )}
            {!running && !externalActive && (
              <button
                onClick={loadExternal}
                className="hidden text-[12px] text-muted underline-offset-4 transition-colors hover:text-body hover:underline md:inline"
                title="扫描本机是否已有 easytier-core 在运行"
              >
                检测已有内核
              </button>
            )}
            {externalActive ? (
              <Button
                variant="danger"
                className="h-10 w-full md:w-auto md:min-w-[112px]"
                onClick={killExternal}
                icon={<Power size={15} />}
              >
                结束外部内核
              </Button>
            ) : (
              <Button
                variant={running ? "danger" : "primary"}
                className="h-10 w-full md:w-auto md:min-w-[112px]"
                loading={busy || starting}
                onClick={connect}
                icon={<Power size={15} />}
              >
                {running ? "断开连接" : starting ? "连接中" : "连接"}
              </Button>
            )}
          </div>
        </div>
      </Card>

      <div className="grid grid-cols-3 gap-3 lg:grid-cols-4">
        <Stat
          icon={Cpu}
          label="进程 PID"
          value={pid ? String(pid) : externalActive ? String(external?.pid) : "—"}
          hint={
            running
              ? isAndroid
                ? "内置 EasyTier"
                : "easytier-core"
              : externalActive
                ? "外部内核"
                : "内核未运行"
          }
          className="hidden lg:block"
        />
        <PeerCountCard normal={peerCounts.normal} server={peerCounts.server} />
        <Stat
          icon={Network}
          label="虚拟 IP"
          value={
            running && localPeer?.ipv4
              ? localPeer.ipv4
              : profile?.useDhcp
                ? "DHCP"
                : profile?.ipv4 || "—"
          }
          hint={
            profile?.hostname ||
            (running && localPeer?.ipv4
              ? "当前实际分配"
              : "hostname 未设置")
          }
        />
        <Stat
          icon={ShieldCheck}
          label="内核"
          value={
            isAndroid
              ? settings.androidKernelVersion || "未选择"
              : settings.corePath
                ? settings.corePath.replace(/\\/g, "/").split("/").slice(-2, -1)[0] ?? "已选择"
                : "未安装"
          }
          hint={
            running
              ? "内核运行中"
              : isAndroid
                ? settings.androidKernelVersion
                  ? "已选择下载内核"
                  : "请先在设置中下载"
                : settings.corePath
                  ? "内核已就绪"
                  : "未配置内核"
          }
        />
      </div>

      <PeerTable
        peers={peers}
        running={running}
        updatedAt={peersAt}
        error={peersError}
        columns={settings.peerColumns}
        refreshMs={settings.peerRefreshMs}
        hideServers={settings.hideServerPeers}
        onRefresh={refreshPeers}
        onChangeRefresh={changeRefresh}
        onToggleHideServers={toggleHideServers}
        onToggleColumn={toggleColumn}
        onResetColumns={resetColumns}
        serverAddrs={serverAddrs}
      />

      <LogsCard />

      {!profile && (
        <Card className="flex items-center justify-between p-4">
          <div className="text-[13px] text-muted">
            还没有任何配置。先填写网络名称和密钥，就能开始组网。
          </div>
          <Button size="sm" variant="outline" onClick={() => setTab("profiles")} icon={<ArrowRight size={13} />}>
            去创建
          </Button>
        </Card>
      )}
    </div>
  );
}
