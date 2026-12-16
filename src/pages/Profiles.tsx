import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  ChevronDown,
  Download,
  Eye,
  EyeOff,
  Gauge,
  Globe2,
  GripVertical,
  Layers,
  Monitor,
  Network,
  Pencil,
  Plus,
  Radio,
  RefreshCw,
  Save,
  Server,
  Share2,
  Upload,
  Trash2,
  Waypoints,
  Wifi,
} from "lucide-react";

import {
  Badge,
  Button,
  Card,
  Check,
  Empty,
  Field,
  Input,
  PageHeader,
  Switch,
  Textarea,
} from "../components/ui";
import { open, save } from "@tauri-apps/plugin-dialog";

import { api, emptyProfile, type Profile } from "../lib/api";
import { cn, isAndroid, isWindows } from "../lib/utils";
import { registerBackHandler } from "../lib/mobileGestures";
import { useSortable } from "../lib/useSortable";
import { useApp } from "../store/useApp";
import { ProxyScriptExport } from "../components/ProxyScriptExport";

type BoolKey = {
  [K in keyof Profile]: Profile[K] extends boolean ? K : never;
}[keyof Profile];

/** 判断两份配置是否改动了会影响组网的字段（显示名称、创建时间等不算） */
function affectsNetworking(prev: Profile, next: Profile) {
  const normalize = (value: unknown) => {
    if (typeof value === "string") return value.trim();
    if (Array.isArray(value)) {
      return value.map((item) => String(item).trim()).filter(Boolean);
    }
    return value;
  };
  const ignored = new Set(["id", "name", "createdAt"]);
  const keys = new Set([...Object.keys(prev), ...Object.keys(next)]);
  for (const key of keys) {
    if (ignored.has(key)) continue;
    const before = normalize(
      (prev as unknown as Record<string, unknown>)[key],
    );
    const after = normalize(
      (next as unknown as Record<string, unknown>)[key],
    );
    if (JSON.stringify(before) !== JSON.stringify(after)) return true;
  }
  return false;
}

function Section({
  title,
  icon: Icon,
  children,
  open: defaultOpen,
}: {
  title: string;
  icon: typeof Monitor;
  children: ReactNode;
  open?: boolean;
}) {
  const [open, setOpen] = useState(!!defaultOpen);
  return (
    <div className="col-span-full overflow-hidden rounded-lg border border-line/70 bg-ink/30">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center gap-2 px-3.5 py-3 text-left transition-colors hover:bg-hover-weak"
      >
        <Icon size={14} className="shrink-0 text-brand" />
        <span className="text-[13px] font-medium text-body">{title}</span>
        <ChevronDown
          size={14}
          className={cn(
            "ml-auto shrink-0 text-muted transition-transform duration-200",
            open && "rotate-180",
          )}
        />
      </button>
      {open && (
        <div className="border-t border-line/50 px-3.5 pb-4 pt-3.5">{children}</div>
      )}
    </div>
  );
}

function Grid3({ children }: { children: ReactNode }) {
  return (
    <div className="grid grid-cols-2 gap-x-3 gap-y-3 md:grid-cols-3">
      {children}
    </div>
  );
}

function Select({
  value,
  onChange,
  children,
}: {
  value: string;
  onChange: (value: string) => void;
  children: ReactNode;
}) {
  return (
    <select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className="h-9 w-full cursor-pointer rounded-lg border border-line bg-ink/60 px-2.5 text-[13px] text-body outline-none transition-colors focus:border-brand/60 focus:ring-2 focus:ring-brand/15"
    >
      {children}
    </select>
  );
}

const toLines = (value: string) =>
  value
    .split("\n")
    .map((s) => s.trim())
    .filter(Boolean);

/** "PublicServer hzh-sh-101 tcp://host:11010" → "PublicServer hzh-sh-101" */
function cleanNodeName(name: string, address: string) {
  const cleaned = name
    .replace(address, "")
    .replace(/^[\s（(·\-—]+/, "")
    .replace(/[\s）)]+$/, "")
    .trim();
  return cleaned || address;
}

export function Profiles() {
  const profiles = useApp((s) => s.profiles);
  const selectedId = useApp((s) => s.selectedId);
  const select = useApp((s) => s.select);
  const saveProfile = useApp((s) => s.saveProfile);
  const startProfile = useApp((s) => s.startProfile);
  const deleteProfile = useApp((s) => s.deleteProfile);
  const runningId = useApp((s) => s.status.running ? s.status.profileId : null);
  const reorderProfiles = useApp((s) => s.reorderProfiles);
  const notify = useApp((s) => s.notify);

  const exportAll = async () => {
    try {
      const path = await save({
        title: "导出配置",
        defaultPath: "hppet-profiles.json",
        filters: [{ name: "JSON", extensions: ["json"] }],
      });
      if (!path) return;
      const count = await api.exportProfiles(path);
      notify("ok", `已导出 ${count} 个配置`);
    } catch (err) {
      notify("err", String(err));
    }
  };

  const importAll = async () => {
    try {
      const picked = await open({
        title: "导入配置",
        multiple: false,
        filters: [{ name: "JSON", extensions: ["json"] }],
      });
      if (!picked || Array.isArray(picked)) return;
      const before = profiles.length;
      const list = await api.importProfiles(picked as string);
      useApp.setState({ profiles: list });
      const last = list[list.length - 1];
      if (last) select(last.id);
      notify("ok", `已导入 ${Math.max(list.length - before, 0)} 个配置`);
    } catch (err) {
      notify("err", String(err));
    }
  };


  const [draft, setDraft] = useState<Profile | null>(null);
  const [creating, setCreating] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [showSecret, setShowSecret] = useState(false);
  const [showPublic, setShowPublic] = useState(false);
  const [restartPrompt, setRestartPrompt] = useState<{
    id: string;
    name: string;
  } | null>(null);
  const formRef = useRef<HTMLDivElement>(null);

  const nodes = useApp((s) => s.nodes);
  const nodesLoading = useApp((s) => s.nodesLoading);
  const nodesAt = useApp((s) => s.nodesAt);
  const pullNodes = useApp((s) => s.pullNodes);

  // 弹窗打开时，Android 返回键先关弹窗，而不是直接退到后台
  useEffect(() => {
    if (!modalOpen) return;
    return registerBackHandler(() => {
      closeEditor();
      return true;
    });
    // closeEditor 只改本地状态，闭包内引用稳定
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [modalOpen]);

  useEffect(() => {
    if (!restartPrompt) return;
    return registerBackHandler(() => {
      setRestartPrompt(null);
      return true;
    });
  }, [restartPrompt]);

  useEffect(() => {
    if (!modalOpen) return;
    const frame = requestAnimationFrame(() => {
      formRef.current?.scrollTo({ top: 0 });
    });
    return () => cancelAnimationFrame(frame);
  }, [draft?.id, creating, modalOpen]);

  useEffect(() => {
    if (creating || !modalOpen) return;
    setDraft((prev) => {
      if (!prev?.id) return prev;
      const found = profiles.find((p) => p.id === prev.id);
      return found ? { ...found } : prev;
    });
  }, [profiles, creating, modalOpen]);

  const patch = (value: Partial<Profile>) =>
    setDraft((prev) => (prev ? { ...prev, ...value } : prev));

  const flag = (key: BoolKey) => (next: boolean) =>
    patch({ [key]: next } as Partial<Profile>);

  const updatePeer = (index: number, value: string) =>
    setDraft((prev) =>
      prev
        ? {
            ...prev,
            peers: prev.peers.map((peer, i) => (i === index ? value : peer)),
          }
        : prev,
    );

  const removePeer = (index: number) =>
    setDraft((prev) =>
      prev
        ? { ...prev, peers: prev.peers.filter((_, i) => i !== index) }
        : prev,
    );

  const addPeer = () =>
    setDraft((prev) => (prev ? { ...prev, peers: [...prev.peers, ""] } : prev));

  const applyLocalProfileOrder = (ids: string[]) => {
    useApp.setState((state) => {
      const rank = new Map(ids.map((id, index) => [id, index]));
      const ordered = state.profiles
        .filter((profile) => rank.has(profile.id))
        .sort((a, b) => (rank.get(a.id) ?? 0) - (rank.get(b.id) ?? 0));
      const rest = state.profiles.filter((profile) => !rank.has(profile.id));
      return { profiles: [...ordered, ...rest] };
    });
  };

  const {
    activeId: draggingProfileId,
    overId: overProfileId,
    overPosition: overProfilePosition,
    overAxis: overProfileAxis,
    handleProps: profileHandleProps,
    consumeDragClick: consumeProfileDragClick,
  } = useSortable(
    profiles.map((profile) => profile.id),
    applyLocalProfileOrder,
    (ids) => void reorderProfiles(ids),
  );

  const {
    activeId: draggingPeerId,
    overId: overPeerId,
    overPosition: overPeerPosition,
    overAxis: overPeerAxis,
    handleProps: peerHandleProps,
  } = useSortable(
    draft?.peers ?? [],
    (next) => patch({ peers: next }),
  );

  /** 社区监控里的在线公共节点（地址完整、未打码） */
  const publicPeers = useMemo(() => {
    const seen = new Set<string>();
    const out: Array<{
      group: string;
      name: string;
      address: string;
      ping: number | null;
    }> = [];
    for (const group of nodes) {
      for (const monitor of group.monitors) {
        if (!monitor.online || monitor.masked || !monitor.address) continue;
        if (seen.has(monitor.address)) continue;
        seen.add(monitor.address);
        out.push({
          group: group.name,
          name: monitor.name,
          address: monitor.address,
          ping: monitor.ping,
        });
      }
    }
    return out.slice(0, 30);
  }, [nodes]);

  const togglePublic = () => {
    const next = !showPublic;
    setShowPublic(next);
    if (next && (!nodesAt || Date.now() - nodesAt > 60_000)) {
      void pullNodes();
    }
  };

  const addPublicPeer = (address: string) => {
    setDraft((prev) => {
      if (!prev) return prev;
      if (prev.peers.some((peer) => peer.trim() === address)) return prev;
      return { ...prev, peers: [...prev.peers, address] };
    });
  };

  const startCreate = () => {
    setCreating(true);
    setDraft(emptyProfile());
    setShowSecret(false);
    setModalOpen(true);
  };

  const openEditor = (profile: Profile) => {
    setCreating(false);
    setDraft({ ...profile });
    setShowSecret(false);
    setModalOpen(true);
  };

  const closeEditor = () => {
    setModalOpen(false);
    setCreating(false);
    setShowSecret(false);
    setShowPublic(false);
    setDraft(null);
  };

  const isNew = draft !== null && draft.id === "";

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader
        title="配置"
        desc="每套配置对应一个 EasyTier 网络，可保存多套随时切换"
        right={
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              icon={<Download size={14} />}
              onClick={exportAll}
              disabled={profiles.length === 0}
            >
              导出
            </Button>
            <Button
              variant="outline"
              size="sm"
              icon={<Upload size={14} />}
              onClick={importAll}
            >
              导入
            </Button>
            <Button variant="primary" icon={<Plus size={14} />} onClick={startCreate}>
              新建配置
            </Button>
          </div>
        }
      />

      <div className="min-h-0 flex-1 overflow-y-auto pb-2">
        {profiles.length === 0 ? (
          <Card className="grid h-full min-h-[280px] place-items-center border-dashed bg-card/40">
            <Empty
              icon={<Layers size={20} />}
              title="还没有配置"
              desc="新建一套配置，填写网络名称和密钥后即可连接。"
            />
          </Card>
        ) : (
          <div className="divide-y divide-line/60 rounded-xl border border-line bg-card">
            {profiles.map((profile) => {
              const active = profile.id === selectedId;
              const running = profile.id === runningId;
              const hostname = profile.hostname.trim() || "自动";
              const ipText = profile.useDhcp ? "DHCP" : profile.ipv4.trim() || "未设置";
              const activate = () => select(profile.id);
              return (
                <div
                  key={profile.id}
                  role="button"
                  tabIndex={0}
                  data-sortable-id={profile.id}
                  data-drop-position={
                    overProfileId === profile.id
                      ? overProfilePosition ?? undefined
                      : undefined
                  }
                  data-drop-axis={
                    overProfileId === profile.id
                      ? overProfileAxis ?? undefined
                      : undefined
                  }
                  aria-label={`配置 ${profile.name || profile.networkName || "未命名"}`}
                  onClick={() => {
                    if (consumeProfileDragClick()) return;
                    activate();
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      activate();
                    }
                  }}
                  className={cn(
                    "group relative flex cursor-pointer select-none items-center gap-2.5 text-left outline-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-brand/35",
                    isAndroid ? "px-2.5 py-2" : "px-3 py-2.5",
                    "first:rounded-t-xl last:rounded-b-xl",
                    active ? "bg-brand/[0.07]" : "hover:bg-card-hover",
                    overProfileId === profile.id && "z-10",
                    draggingProfileId === profile.id &&
                      "z-20 ring-2 ring-brand/50 opacity-60",
                  )}
                >
                  <button
                    {...profileHandleProps(profile.id)}
                    data-drag-handle
                    type="button"
                    title="拖动调整配置顺序"
                    aria-label="拖动调整配置顺序"
                    onClick={(e) => e.stopPropagation()}
                    onKeyDown={(e) => e.stopPropagation()}
                    className={cn(
                      "grid h-8 w-5 shrink-0 touch-none place-items-center rounded-lg text-muted/50 transition-colors hover:bg-hover hover:text-body",
                      draggingProfileId === profile.id
                        ? "cursor-grabbing"
                        : "cursor-grab",
                    )}
                  >
                    <GripVertical size={14} />
                  </button>
                  <div
                    className={cn(
                      "grid h-7 w-7 shrink-0 place-items-center rounded-lg transition-colors",
                      active ? "bg-brand/10 text-brand" : "bg-hover-weak text-muted",
                    )}
                  >
                    <Wifi size={13} />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className="max-w-[60%] shrink-0 truncate text-[13px] font-medium text-body">
                        {profile.name || "未命名配置"}
                      </span>
                      {running && (
                        <span
                          className="h-1.5 w-1.5 shrink-0 rounded-full bg-ok pulse-dot"
                          title="运行中"
                        />
                      )}
                      <span className="flex min-w-0 flex-1 items-center gap-1 text-[11.5px] text-muted">
                        <Network size={10} className="shrink-0 opacity-70" />
                        <span className="truncate">
                          {profile.networkName || "未命名网络"}
                        </span>
                      </span>
                    </div>
                    <div className="mt-0.5 flex min-w-0 items-center gap-2 text-[11px] text-muted">
                      <span
                        className="flex min-w-0 items-center gap-1"
                        title={`Hostname：${hostname}`}
                      >
                        <Server size={10} className="shrink-0 opacity-70" />
                        <span className="truncate text-dim">{hostname}</span>
                      </span>
                      <span className="shrink-0 opacity-40">·</span>
                      <span
                        className="flex min-w-0 items-center gap-1"
                        title={`IP：${ipText}`}
                      >
                        <Globe2 size={10} className="shrink-0 opacity-70" />
                        <span className="truncate font-mono text-dim">{ipText}</span>
                      </span>
                    </div>
                  </div>
                  <div
                    className={cn(
                      "flex shrink-0 items-center gap-0.5 transition-opacity",
                      !isAndroid &&
                        "pointer-events-none opacity-0 group-hover:pointer-events-auto group-hover:opacity-100 group-focus-within:pointer-events-auto group-focus-within:opacity-100",
                    )}
                    onClick={(e) => e.stopPropagation()}
                    onKeyDown={(e) => e.stopPropagation()}
                  >
                    <button
                      type="button"
                      aria-label="删除配置"
                      title="删除"
                      onClick={() => {
                        if (
                          window.confirm(
                            `确定删除「${profile.name || "未命名配置"}」？`,
                          )
                        ) {
                          void deleteProfile(profile.id);
                        }
                      }}
                      className="grid h-8 w-8 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-danger/10 hover:text-danger"
                    >
                      <Trash2 size={15} />
                    </button>
                    <ProxyScriptExport profile={profile} />
                    <button
                      type="button"
                      aria-label="编辑配置"
                      title="编辑"
                      onClick={() => openEditor(profile)}
                      className="grid h-8 w-8 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-hover hover:text-body"
                    >
                      <Pencil size={15} />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {modalOpen && draft && (
        <div
          className={cn(
            "fixed inset-0 z-50 flex",
            isAndroid
              ? "items-center justify-center bg-black/70 p-3 pb-[max(12px,env(safe-area-inset-bottom))]"
              : "items-center justify-center bg-black/55 p-4 backdrop-blur-sm md:p-6",
          )}
        >
          <div
            className={cn(
              "flex w-full flex-col overflow-hidden bg-ink/95 shadow-2xl",
              isAndroid
                ? "max-h-[88dvh] max-w-2xl rounded-2xl p-3"
                : "max-h-[88vh] max-w-4xl rounded-2xl border border-line/80 p-5",
            )}
          >
            <div className="animate-rise flex min-h-0 flex-1 flex-col">
              <div className="mb-3 flex shrink-0 items-center gap-2">
                <Server size={15} className="text-brand" />
                <span className="text-[14px] font-medium text-body">
                  {isNew ? "新建配置" : draft.name || "未命名配置"}
                </span>
                {!isNew && <Badge>ID {draft.id.slice(-6)}</Badge>}
              </div>

              <div
                ref={formRef}
                className="min-h-0 flex-1 overflow-y-auto pr-1"
              >
                <div className="grid grid-cols-1 gap-x-4 gap-y-3.5 md:grid-cols-2">
                <Field label="配置名称">
                  <Input
                    value={draft.name}
                    placeholder="例如：家里、公司"
                    onChange={(e) => patch({ name: e.target.value })}
                  />
                </Field>
                <Field label="网络名称" hint="支持中文">
                  <Input
                    value={draft.networkName}
                    placeholder="与其它节点保持一致"
                    onChange={(e) => patch({ networkName: e.target.value })}
                  />
                </Field>

                <Field label="网络密钥">
                  <div className="relative">
                    <Input
                      type={showSecret ? "text" : "password"}
                      value={draft.networkSecret}
                      placeholder="网络密码"
                      className="pr-9"
                      onChange={(e) => patch({ networkSecret: e.target.value })}
                    />
                    <button
                      type="button"
                      onClick={() => setShowSecret((v) => !v)}
                      className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-1 text-muted hover:text-dim"
                    >
                      {showSecret ? <EyeOff size={14} /> : <Eye size={14} />}
                    </button>
                  </div>
                </Field>

                <Field label="Hostname" hint="可选">
                  <Input
                    value={draft.hostname}
                    placeholder="在虚拟网中显示的名字"
                    onChange={(e) => patch({ hostname: e.target.value })}
                  />
                </Field>

                <div className="col-span-full rounded-lg border border-line/70 bg-ink/30 p-3.5">
                  <div className="flex items-center justify-between">
                    <div>
                      <div className="text-[13px] font-medium text-body">自动分配虚拟 IP</div>
                      <div className="mt-0.5 text-[12px] text-muted">
                        {isAndroid
                          ? "首次分配可能需要 20-30 秒；填写固定 IP 可更快连接"
                          : "使用 DHCP 时由 EasyTier 自动分配，冲突会自动变更"}
                      </div>
                    </div>
                    <Switch
                      checked={draft.useDhcp}
                      onChange={(next) => patch({ useDhcp: next })}
                    />
                  </div>
                  {!isAndroid && draft.noTun && (
                    <div className="mt-2.5 rounded-md border border-warn/25 bg-warn/10 px-2.5 py-2 text-[11.5px] leading-relaxed text-warn">
                      已开启无 TUN 模式，本机不会创建虚拟网卡，虚拟 IP 也不会生效；此时只能通过子网代理访问其他节点。
                    </div>
                  )}
                  {!draft.useDhcp && (
                    <div className="mt-3">
                      <Field label="虚拟 IPv4" hint="需与网络内其它节点同网段">
                        <Input
                          value={draft.ipv4}
                          placeholder="例如 10.144.144.1/24"
                          onChange={(e) => patch({ ipv4: e.target.value })}
                        />
                      </Field>
                    </div>
                  )}
                </div>

                <div className="col-span-full">
                  <div className="mb-1.5 flex items-center justify-between text-[12.5px] font-medium text-dim">
                    <span>初始节点 peers</span>
                    <button
                      type="button"
                      onClick={togglePublic}
                      className={cn(
                        "flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] font-normal transition-colors",
                        showPublic
                          ? "bg-brand/10 text-brand"
                          : "text-muted hover:bg-hover hover:text-dim",
                      )}
                    >
                      <Globe2 size={12} />
                      公共节点
                      <ChevronDown
                        size={11}
                        className={cn("transition-transform", showPublic && "rotate-180")}
                      />
                    </button>
                  </div>

                  {showPublic && (
                    <div className="mb-2 rounded-lg border border-line/70 bg-ink/30 p-2">
                      <div className="flex items-center justify-between px-1 pb-1">
                        <span className="text-[11.5px] text-muted">
                          {nodesLoading
                            ? "正在获取公共节点…"
                            : `在线公共节点 ${publicPeers.length}`}
                        </span>
                        <button
                          type="button"
                          onClick={() => void pullNodes()}
                          title="刷新公共节点"
                          className="grid h-6 w-6 place-items-center rounded-md text-muted transition-colors hover:bg-hover hover:text-body"
                        >
                          <RefreshCw size={11} className={nodesLoading ? "animate-spin" : ""} />
                        </button>
                      </div>
                      <div className="max-h-52 overflow-y-auto">
                        {publicPeers.length === 0 && !nodesLoading && (
                          <div className="px-2 py-3 text-center text-[11.5px] text-muted">
                            没有拿到在线公共节点，可稍后刷新或手动填写地址
                          </div>
                        )}
                        {publicPeers.map((node) => {
                          const added = draft.peers.some(
                            (peer) => peer.trim() === node.address,
                          );
                          const label = cleanNodeName(node.name, node.address);
                          return (
                            <div
                              key={node.address}
                              className="flex items-center gap-2 rounded-md px-2 py-1.5 transition-colors hover:bg-hover"
                            >
                              <div className="min-w-0 flex-1">
                                <div
                                  className="truncate text-[12.5px] text-body"
                                  title={node.group}
                                >
                                  {label}
                                </div>
                                <div
                                  className="truncate font-mono text-[11px] text-muted"
                                  title={node.address}
                                >
                                  {node.address}
                                </div>
                              </div>
                              {node.ping != null && (
                                <span className="shrink-0 font-mono text-[11px] text-muted">
                                  {node.ping} ms
                                </span>
                              )}
                              <Button
                                type="button"
                                size="sm"
                                variant={added ? "ghost" : "outline"}
                                disabled={added}
                                onClick={() => addPublicPeer(node.address)}
                              >
                                {added ? "已添加" : "添加"}
                              </Button>
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  )}

                  <div className="space-y-2">
                    {draft.peers.map((peer, index) => (
                      <div
                        key={index}
                        data-sortable-id={peer}
                        data-drop-position={
                          overPeerId === peer
                            ? overPeerPosition ?? undefined
                            : undefined
                        }
                        data-drop-axis={
                          overPeerId === peer ? overPeerAxis ?? undefined : undefined
                        }
                        className={cn(
                          "relative flex items-center gap-2 rounded-lg",
                          draggingPeerId === peer &&
                            "opacity-50 ring-2 ring-inset ring-brand/40",
                        )}
                      >
                        <button
                          {...peerHandleProps(peer)}
                          data-drag-handle
                          type="button"
                          title="拖动调整节点顺序"
                          className="grid h-9 w-5 shrink-0 cursor-grab touch-none place-items-center rounded-lg text-muted/50 transition-colors hover:bg-hover hover:text-body"
                        >
                          <GripVertical size={14} />
                        </button>
                        <Input
                          value={peer}
                          placeholder="tcp://1.2.3.4:11010"
                          onChange={(e) => updatePeer(index, e.target.value)}
                        />
                        <button
                          type="button"
                          aria-label={`删除节点 ${index + 1}`}
                          onClick={() => removePeer(index)}
                          className="grid h-9 w-9 shrink-0 place-items-center rounded-lg border border-line bg-ink/60 text-muted transition-colors hover:border-danger/30 hover:bg-danger/10 hover:text-danger"
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    ))}
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      icon={<Plus size={13} />}
                      onClick={addPeer}
                    >
                      添加节点
                    </Button>
                  </div>
                </div>

                <Section title="本机信息" icon={Monitor} open>
                  <Grid3>
                    <Check
                      checked={draft.enableIpv6}
                      onChange={flag("enableIpv6")}
                      label="启用 IPv6"
                      hint="关闭后添加 --disable-ipv6，只使用 IPv4 建立连接"
                    />
                    {!isAndroid && (
                      <Check
                        checked={draft.noTun}
                        onChange={flag("noTun")}
                        label="无 TUN 模式"
                        hint="不创建虚拟网卡，仅参与转发和子网代理；不需要管理员权限"
                      />
                    )}
                    {!isAndroid && (
                      <Check
                        checked={draft.bindDevice}
                        onChange={flag("bindDevice")}
                        label="仅使用物理网卡"
                        hint="把连接套接字绑定到物理网卡，避免与 Clash 等 TUN 的路由冲突"
                      />
                    )}
                    <Check
                      checked={draft.acceptDns}
                      onChange={flag("acceptDns")}
                      label="启用魔法 DNS"
                      hint="可以用 hostname.et.net 访问其他节点，会修改系统 DNS 设置"
                    />
                    {isWindows && (
                      <Check
                        checked={draft.udpBroadcastRelay}
                        onChange={flag("udpBroadcastRelay")}
                        label="UDP 广播中继"
                        hint="仅 Windows：捕获物理网卡上的 UDP 广播并转发，帮助局域网游戏发现房间"
                      />
                    )}
                    {!isAndroid && (
                      <Check
                        checked={draft.ipv6PublicAddrAuto}
                        onChange={flag("ipv6PublicAddrAuto")}
                        label="自动获取公网 IPv6"
                        hint="从共享了公网 IPv6 子网的对等节点获取一个地址"
                      />
                    )}
                  </Grid3>
                </Section>

                <Section title="连接方式" icon={Network}>
                  <Grid3>
                    <Check
                      checked={draft.p2pOnly}
                      onChange={flag("p2pOnly")}
                      label="仅 P2P"
                      hint="只与已经建立 P2P 连接的对等节点通信"
                    />
                    <Check
                      checked={draft.disableP2p}
                      onChange={flag("disableP2p")}
                      label="禁用 P2P"
                      hint="禁用普通自动 P2P，强制走中继转发"
                    />
                    <Check
                      checked={draft.lazyP2p}
                      onChange={flag("lazyP2p")}
                      label="延迟 P2P"
                      hint="只有实际流量需要某节点时才尝试建立 P2P"
                    />
                    <Check
                      checked={draft.needP2p}
                      onChange={flag("needP2p")}
                      label="需要 P2P"
                      hint="声明其他节点应主动与本节点建立 P2P"
                    />
                    <Check
                      checked={draft.disableTcpHolePunching}
                      onChange={flag("disableTcpHolePunching")}
                      label="禁用 TCP 打洞"
                      hint="关闭 TCP 打洞，仅保留 UDP 打洞"
                    />
                    <Check
                      checked={draft.disableUdpHolePunching}
                      onChange={flag("disableUdpHolePunching")}
                      label="禁用 UDP 打洞"
                      hint="关闭 UDP 打洞；UDP 被代理接管时可以试试"
                    />
                    <Check
                      checked={draft.disableSymHolePunching}
                      onChange={flag("disableSymHolePunching")}
                      label="禁用对称 NAT 打洞"
                      hint="对称 NAT 打洞可能被运营商封锁，禁用后更稳但可能连不上 NAT4 对端"
                    />
                    <Check
                      checked={draft.disableUpnp}
                      onChange={flag("disableUpnp")}
                      label="禁用 UPnP"
                      hint="关闭运行时 UPnP/NAT-PMP 自动端口映射"
                    />
                  </Grid3>
                </Section>

                <Section title="连接代理" icon={Waypoints}>
                  <Grid3>
                    <Check
                      checked={draft.enableKcpProxy}
                      onChange={flag("enableKcpProxy")}
                      label="启用 KCP 代理"
                      hint="用 KCP 代理 TCP 流，改善丢包网络下的延迟与吞吐"
                    />
                    <Check
                      checked={draft.disableKcpInput}
                      onChange={flag("disableKcpInput")}
                      label="禁用 KCP 输入"
                      hint="不允许其他节点用 KCP 代理访问本节点"
                    />
                    <Check
                      checked={draft.enableQuicProxy}
                      onChange={flag("enableQuicProxy")}
                      label="启用 QUIC 代理"
                      hint="用 QUIC 代理 TCP 流，改善丢包网络下的延迟与吞吐"
                    />
                    <Check
                      checked={draft.disableQuicInput}
                      onChange={flag("disableQuicInput")}
                      label="禁用 QUIC 输入"
                      hint="不允许其他节点用 QUIC 代理访问本节点"
                    />
                    <Check
                      checked={draft.useSmoltcp}
                      onChange={flag("useSmoltcp")}
                      label="使用用户态协议栈"
                      hint="为子网代理和 KCP 代理启用 smoltcp，配合无 TUN 模式使用"
                    />
                  </Grid3>
                </Section>

                <Section title="性能与安全" icon={Gauge}>
                  <Grid3>
                    <Check
                      checked={draft.latencyFirst}
                      onChange={flag("latencyFirst")}
                      label="延迟优先"
                      hint="优先使用最低延迟路径，而不是最短跳数"
                    />
                    <Check
                      checked={draft.multiThread}
                      onChange={flag("multiThread")}
                      label="启用多线程"
                      hint="多线程可提高吞吐，默认开启"
                    />
                    <Check
                      checked={draft.privateMode}
                      onChange={flag("privateMode")}
                      label="启用私有模式"
                      hint="只允许能验证相同 network secret 的节点接入"
                    />
                    <Check
                      checked={draft.disableEncryption}
                      onChange={flag("disableEncryption")}
                      label="禁用加密"
                      hint="关闭对等节点通信加密，必须与对端设置一致；能省 CPU 但不安全"
                    />
                  </Grid3>

                  <div className="mt-3.5 grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <Field label="线程数">
                      <Input
                        value={draft.multiThreadCount}
                        inputMode="numeric"
                        placeholder="留空默认为 2"
                        onChange={(e) => patch({ multiThreadCount: e.target.value })}
                      />
                    </Field>
                    <Field label="加密算法">
                      <Select
                        value={draft.encryptionAlgorithm}
                        onChange={(value) => patch({ encryptionAlgorithm: value })}
                      >
                        <option value="">默认 aes-gcm</option>
                        <option value="aes-gcm">aes-gcm</option>
                        <option value="aes-256-gcm">aes-256-gcm</option>
                        <option value="chacha20">chacha20</option>
                        <option value="xor">xor</option>
                      </Select>
                    </Field>
                    {!isAndroid && (
                      <Field label="压缩算法">
                        <Select
                          value={draft.compressionAlgo}
                          onChange={(value) => patch({ compressionAlgo: value })}
                        >
                          <option value="">无压缩</option>
                          <option value="zstd">zstd</option>
                        </Select>
                      </Field>
                    )}
                  </div>
                </Section>

                <Section title="代理与转发" icon={Share2}>
                  <Grid3>
                    <Check
                      checked={draft.enableExitNode}
                      onChange={flag("enableExitNode")}
                      label="启用出口节点"
                      hint="允许本节点转发其他节点的全部流量"
                    />
                    <Check
                      checked={draft.relayAllPeerRpc}
                      onChange={flag("relayAllPeerRpc")}
                      label="转发 RPC 包"
                      hint="即使不在转发白名单中，也转发对等节点的 RPC，帮助其建立 P2P"
                    />
                    <Check
                      checked={draft.proxyForwardBySystem}
                      onChange={flag("proxyForwardBySystem")}
                      label="系统转发"
                      hint="通过系统内核转发子网代理数据包，禁用内置 NAT"
                    />
                  </Grid3>

                  <div className="mt-3.5 grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <Field label="Socks5 端口">
                      <Input
                        value={draft.socks5}
                        inputMode="numeric"
                        placeholder="留空不开启，例如 1080"
                        onChange={(e) => patch({ socks5: e.target.value })}
                      />
                    </Field>
                    <Field label="转发白名单网络">
                      <Input
                        value={draft.relayNetworkWhitelist}
                        placeholder="支持 *，例如 net1 net2"
                        onChange={(e) => patch({ relayNetworkWhitelist: e.target.value })}
                      />
                    </Field>
                    <Field label="出口节点">
                      <Textarea
                        rows={2}
                        value={draft.exitNodes.join("\n")}
                        placeholder={"每行一个虚拟 IP，例如\n10.126.126.1"}
                        onChange={(e) => patch({ exitNodes: toLines(e.target.value) })}
                      />
                    </Field>
                    <Field label="自定义路由">
                      <Textarea
                        rows={2}
                        value={draft.manualRoutes.join("\n")}
                        placeholder={"每行一个网段，例如\n192.168.0.0/16"}
                        onChange={(e) => patch({ manualRoutes: toLines(e.target.value) })}
                      />
                    </Field>
                    <Field
                      label="子网代理"
                      hint="每行一个，支持 A->B 映射"
                      className="col-span-full"
                    >
                      <Textarea
                        rows={2}
                        value={draft.proxyNetworks.join("\n")}
                        placeholder={"192.168.1.0/24\n10.0.0.0/24->192.168.0.0/24"}
                        onChange={(e) => patch({ proxyNetworks: toLines(e.target.value) })}
                      />
                    </Field>
                    <Field label="端口转发" hint="每行一条规则" className="col-span-full">
                      <Textarea
                        rows={2}
                        value={draft.portForwards.join("\n")}
                        placeholder="udp://0.0.0.0:12345/10.126.126.1:23456"
                        onChange={(e) => patch({ portForwards: toLines(e.target.value) })}
                      />
                    </Field>
                  </div>
                </Section>

                <Section title="监听地址" icon={Radio}>
                  <div className="mb-3 flex items-center justify-between rounded-md bg-hover-weak px-3 py-2">
                    <span className="text-[12.5px] text-dim">不监听任何端口</span>
                    <Switch checked={draft.noListener} onChange={flag("noListener")} />
                  </div>
                  <Field label="监听地址" hint="每行一个，留空用默认 11010">
                    <Textarea
                      rows={2}
                      disabled={draft.noListener}
                      value={draft.listeners.join("\n")}
                      placeholder={"tcp://0.0.0.0:11010\nwss://0.0.0.0:11011"}
                      onChange={(e) => patch({ listeners: toLines(e.target.value) })}
                    />
                  </Field>
                </Section>

                {!isAndroid && (
                  <Field label="额外参数" hint="高级，会追加到命令末尾" className="col-span-full">
                    <Input
                      value={draft.extraArgs}
                      placeholder="--instance-name my-node"
                      onChange={(e) => patch({ extraArgs: e.target.value })}
                    />
                  </Field>
                )}
                </div>
              </div>

              <div className="mt-3 flex shrink-0 items-center justify-end gap-2 border-t border-line/70 pt-3">
                <Button variant="ghost" size="sm" onClick={closeEditor}>
                  取消
                </Button>
                <Button
                  variant="primary"
                  icon={<Save size={14} />}
                  onClick={async () => {
                    if (!draft.networkName.trim()) {
                      useApp.getState().notify("err", "网络名称不能为空");
                      return;
                    }
                    const profile: Profile = {
                      ...draft,
                      peers: draft.peers.map((peer) => peer.trim()).filter(Boolean),
                    };
                    const previous = useApp
                      .getState()
                      .profiles.find((item) => item.id === draft.id);
                    const networkChanged =
                      !!previous && affectsNetworking(previous, profile);
                    const saved = await saveProfile(profile);
                    if (!saved) return;
                    const state = useApp.getState();
                    const savedId = profile.id || state.selectedId;
                    closeEditor();
                    if (!networkChanged || !savedId) return;
                    await state.refreshStatus();
                    const latest = useApp.getState();
                    if (
                      latest.status.running &&
                      latest.status.profileId === savedId
                    ) {
                      setRestartPrompt({ id: savedId, name: profile.name });
                    }
                  }}
                >
                  {isNew ? "创建配置" : "保存修改"}
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}

      {restartPrompt && (
        <div
          className={cn(
            "fixed inset-0 z-[60] grid place-items-center p-4",
            isAndroid ? "bg-black/70" : "bg-black/55 backdrop-blur-sm",
          )}
        >
          <Card className="w-full max-w-sm p-5">
            <div className="text-[14px] font-medium text-body">重启组网？</div>
            <p className="mt-2 text-[12.5px] leading-relaxed text-muted">
              配置「{restartPrompt.name}」正在运行，保存的修改需要重启组网后生效。
            </p>
            <div className="mt-4 flex justify-end gap-2">
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setRestartPrompt(null)}
              >
                稍后
              </Button>
              <Button
                variant="primary"
                size="sm"
                onClick={() => {
                  const id = restartPrompt.id;
                  setRestartPrompt(null);
                  void startProfile(id);
                }}
              >
                重启组网
              </Button>
            </div>
          </Card>
        </div>
      )}
    </div>
  );
}
