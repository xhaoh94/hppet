import { memo, useEffect, useMemo, useState } from "react";
import { Check, Columns3, Eye, EyeOff, RefreshCw, RotateCcw, Users } from "lucide-react";

import type { PeerInfo } from "../lib/api";
import { useSortable } from "../lib/useSortable";
import { cn, formatBytes, isAndroid } from "../lib/utils";
import { Card } from "./ui";

/**
 * 本机节点判定。
 * Android 直接给出 Local；桌面 easytier-cli 的 cost_to_str 只有 p2p / relay(n)，
 * 本机（cost = 0）会输出 relay(0)，两种写法都要识别。
 */
export function isLocalPeer(peer: PeerInfo) {
  const cost = (peer.cost || "").trim().toLowerCase();
  return cost === "local" || cost === "relay(0)";
}

interface ColumnMeta {
  key: keyof PeerInfo;
  label: string;
}

export const PEER_COLUMNS: ColumnMeta[] = [
  { key: "cost", label: "链路" },
  { key: "latMs", label: "延迟" },
  { key: "natType", label: "NAT" },
  { key: "ipv4", label: "地址" },
  { key: "hostname", label: "主机名" },
  { key: "tunnelProto", label: "协议" },
  { key: "lossRate", label: "丢包率" },
  { key: "version", label: "内核版本" },
  { key: "rxBytes", label: "接收" },
  { key: "txBytes", label: "发送" },
];

/** 主机名是卡片的固定标题，不参与字段开关；地址固定放在菜单首位 */
const MENU_COLUMNS = [
  PEER_COLUMNS.find((column) => column.key === "ipv4")!,
  ...PEER_COLUMNS.filter(
    (column) => column.key !== "hostname" && column.key !== "ipv4",
  ),
];

const HIDDEN_PEERS_KEY = "hppet-hidden-peers";

/** 隐藏节点用主机名作为稳定标识；主机名为空时退回节点 ID */
function peerHideKey(peer: PeerInfo) {
  return (peer.hostname || peer.id || "").trim();
}

export const DEFAULT_PEER_COLUMNS = [
  "ipv4",
  "hostname",
  "cost",
  "latMs",
  "natType",
  "version",
  "tunnelProto",
  "lossRate",
];

/** EasyTier NAT 类型枚举 → 中文 */
const NAT_LABELS: Record<string, string> = {
  unknown: "未知",
  openinternet: "开放互联网",
  nopat: "无 NAT",
  fullcone: "全锥形",
  restricted: "地址受限",
  portrestricted: "端口受限",
  symmetric: "对称型",
  symudpfirewall: "对称型 UDP 防火墙",
  symmetriceasyinc: "对称型（易增）",
  symmetriceasydec: "对称型（易减）",
};

function natLabel(value: string) {
  const key = value.trim().toLowerCase();
  return NAT_LABELS[key] ?? value;
}

const REFRESH_OPTIONS = [
  { value: 1000, label: "1 秒" },
  { value: 2000, label: "2 秒" },
  { value: 3000, label: "3 秒" },
  { value: 5000, label: "5 秒" },
  { value: 10000, label: "10 秒" },
  { value: 0, label: "手动" },
];

function isBlank(value: string) {
  return !value || value === "-";
}

/** tcp://host:port → host:port；无法去掉 scheme 时原样返回 */
function cleanServerAddr(addr: string) {
  const cleaned = addr.trim().replace(/^[a-z][a-z0-9+.-]*:\/\//i, "");
  return cleaned.length > 0 ? cleaned : addr.trim();
}

/** 配置里的初始节点（服务器地址），按顺序分配给没有虚拟 IP 的节点 */
function useServerAddrByPeer(peers: PeerInfo[], serverAddrs?: string[]) {
  return useMemo(() => {
    const addrs = (serverAddrs ?? []).map((a) => a.trim()).filter(Boolean);
    if (addrs.length === 0) return new Map<string, string>();
    const map = new Map<string, string>();
    let index = 0;
    for (const peer of peers) {
      if (!isBlank(peer.ipv4)) continue;
      const addr = addrs[index++];
      if (!addr) break;
      map.set(peerAddrKey(peer), cleanServerAddr(addr));
    }
    return map;
  }, [peers, serverAddrs]);
}

function peerAddrKey(peer: PeerInfo) {
  return peer.id || peer.hostname || "";
}

function latencyClass(value: string) {
  const ms = Number.parseFloat(value);
  if (!Number.isFinite(ms)) return "text-muted";
  if (ms < 120) return "text-ok";
  if (ms < 300) return "text-warn";
  return "text-danger";
}

function Dash() {
  return <span className="text-muted/60">—</span>;
}

function renderCell(
  peer: PeerInfo,
  key: keyof PeerInfo,
  serverAddrMap: Map<string, string>,
) {
  switch (key) {
    case "ipv4":
      if (!isBlank(peer.ipv4)) {
        return <span className="font-mono tabular-nums">{peer.ipv4}</span>;
      }
      const serverAddr = serverAddrMap.get(peerAddrKey(peer));
      if (serverAddr) {
        return (
          <span className="font-mono text-[11px] text-brand" title="服务器节点地址">
            {serverAddr}
          </span>
        );
      }
      if (!isBlank(peer.id)) {
        return (
          <span className="font-mono text-[11px] text-muted" title="节点 ID">
            #{peer.id}
          </span>
        );
      }
      return <Dash />;
    case "natType":
      return isBlank(peer.natType) ? (
        <Dash />
      ) : (
        <span title={peer.natType}>{natLabel(peer.natType)}</span>
      );
    case "tunnelProto":
      return isBlank(peer.tunnelProto) ? (
        <Dash />
      ) : (
        <span className="uppercase tracking-wide text-dim">
          {peer.tunnelProto}
        </span>
      );
    case "latMs":
      return isBlank(peer.latMs) ? (
        <Dash />
      ) : (
        <span
          className={cn(
            "font-mono font-medium tabular-nums",
            latencyClass(peer.latMs),
          )}
        >
          {peer.latMs}
          <span className="ml-0.5 text-[10.5px] font-normal opacity-70">ms</span>
        </span>
      );
    case "lossRate": {
      if (isBlank(peer.lossRate)) return <Dash />;
      const loss = Number.parseFloat(peer.lossRate);
      return (
        <span
          className={cn(
            "font-mono tabular-nums",
            loss > 0 ? "text-warn" : "text-dim",
          )}
        >
          {peer.lossRate}
        </span>
      );
    }
    case "version":
      return peer.version ? (
        <span className="font-mono text-dim tabular-nums">
          {peer.version.split("-")[0]}
        </span>
      ) : (
        <Dash />
      );
    case "cost":
      if (isLocalPeer(peer)) return <span className="text-dim">本机</span>;
      if (isBlank(peer.cost)) return <Dash />;
      return (
        <span
          className={cn(
            peer.cost === "p2p" ? "text-ok" : "text-warn",
          )}
        >
          {peer.cost}
        </span>
      );
    case "rxBytes":
    case "txBytes": {
      const raw = key === "rxBytes" ? peer.rxBytes : peer.txBytes;
      const num = Number.parseInt(raw, 10);
      return (
        <span className="font-mono text-dim tabular-nums">
          {Number.isFinite(num) ? formatBytes(num) : "—"}
        </span>
      );
    }
    default:
      return isBlank(peer[key] as string) ? <Dash /> : String(peer[key]);
  }
}

interface Props {
  peers: PeerInfo[];
  running: boolean;
  updatedAt: number | null;
  error: string | null;
  columns: string[];
  refreshMs: number;
  onChangeRefresh: (ms: number) => void;
  onToggleColumn: (key: string) => void;
  onResetColumns: () => void;
  onRefresh: () => Promise<void>;
  serverAddrs?: string[];
  /** 用户拖拽后的节点顺序（peer id / hostname） */
  order: string[];
  onReorder: (order: string[]) => void;
}

function PeerTableImpl({
  peers,
  running,
  updatedAt,
  error,
  columns,
  refreshMs,
  onChangeRefresh,
  onToggleColumn,
  onResetColumns,
  onRefresh,
  serverAddrs,
  order,
  onReorder,
}: Props) {
  const [open, setOpen] = useState(false);
  const [hiddenOpen, setHiddenOpen] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [hiddenKeys, setHiddenKeys] = useState<string[]>(() => {
    try {
      const raw = localStorage.getItem(HIDDEN_PEERS_KEY);
      const parsed = raw ? JSON.parse(raw) : [];
      return Array.isArray(parsed)
        ? parsed.filter((value): value is string => typeof value === "string")
        : [];
    } catch {
      return [];
    }
  });

  useEffect(() => {
    try {
      localStorage.setItem(HIDDEN_PEERS_KEY, JSON.stringify(hiddenKeys));
    } catch {
      // 忽略隐私模式下的写入失败
    }
  }, [hiddenKeys]);

  const showAddress = columns.includes("ipv4");

  const fields = useMemo(
    () =>
      PEER_COLUMNS.filter(
        (c) => c.key !== "hostname" && c.key !== "ipv4" && columns.includes(c.key),
      ),
    [columns],
  );

  const hiddenSet = useMemo(() => new Set(hiddenKeys), [hiddenKeys]);

  const visible = useMemo(
    () => peers.filter((peer) => !hiddenSet.has(peerHideKey(peer))),
    [peers, hiddenSet],
  );

  const hiddenPeers = useMemo(
    () => peers.filter((peer) => hiddenSet.has(peerHideKey(peer))),
    [peers, hiddenSet],
  );

  const hidePeer = (peer: PeerInfo) => {
    const key = peerHideKey(peer);
    if (!key) return;
    setHiddenKeys((keys) => (keys.includes(key) ? keys : [...keys, key]));
  };

  const unhidePeer = (peer: PeerInfo) => {
    const key = peerHideKey(peer);
    setHiddenKeys((keys) => keys.filter((item) => item !== key));
  };

  const [localOrder, setLocalOrder] = useState(order);
  useEffect(() => {
    setLocalOrder(order);
  }, [order]);

  const orderIndex = useMemo(
    () => new Map(localOrder.map((key, index) => [key, index])),
    [localOrder],
  );

  const sorted = useMemo(
    () =>
      [...visible].sort((a, b) => {
        const aKey = peerAddrKey(a);
        const bKey = peerAddrKey(b);
        const ai = orderIndex.get(aKey);
        const bi = orderIndex.get(bKey);
        if (ai !== undefined || bi !== undefined) {
          if (ai === undefined) return 1;
          if (bi === undefined) return -1;
          if (ai !== bi) return ai - bi;
        }
        return (
          Number(isLocalPeer(b)) - Number(isLocalPeer(a)) ||
          a.hostname.localeCompare(b.hostname)
        );
      }),
    [visible, orderIndex],
  );

  const { activeId, overId, overPosition, overAxis, handleProps } = useSortable(
    sorted.map((peer) => peerAddrKey(peer)),
    setLocalOrder,
    onReorder,
  );

  const serverAddrByPeer = useServerAddrByPeer(sorted, serverAddrs);

  return (
    <Card className="relative">
      <div className="flex items-center justify-between gap-3 border-b border-line/70 px-4 py-2">
        <div className="flex min-w-0 items-center gap-2 text-[13px] text-dim">
          <Users size={14} className="shrink-0" />
          <span className="shrink-0">已组网节点</span>
          <span className="shrink-0 rounded-md bg-hover-weak px-1.5 py-0.5 text-[11.5px] text-muted">
            {sorted.length}
          </span>
          {hiddenPeers.length > 0 && (
            <button
              onClick={() => setHiddenOpen((v) => !v)}
              title="查看已隐藏节点"
              className={cn(
                "flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11.5px] transition-colors",
                hiddenOpen
                  ? "bg-brand/10 text-brand"
                  : "text-muted hover:bg-hover-weak hover:text-dim",
              )}
            >
              <EyeOff size={11} />
              隐藏 {hiddenPeers.length}
            </button>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1">
          <select
            value={refreshMs}
            onChange={(e) => onChangeRefresh(Number(e.target.value))}
            className="h-8 cursor-pointer rounded-md border border-line bg-ink/60 px-1.5 text-[12px] text-dim outline-none hover:border-brand/40"
            title="刷新频率"
          >
            {REFRESH_OPTIONS.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>

          <button
            onClick={async () => {
              setRefreshing(true);
              try {
                await onRefresh();
              } finally {
                setRefreshing(false);
              }
            }}
            title="立即刷新"
            className="grid h-8 w-8 place-items-center rounded-md text-muted transition-colors hover:bg-hover hover:text-body"
          >
            <RefreshCw
              size={14}
              className={cn(refreshing && "animate-spin")}
            />
          </button>

          <button
            onClick={() => setOpen((v) => !v)}
            title="显示设置"
            className={cn(
              "grid h-8 w-8 place-items-center rounded-md transition-colors",
              open
                ? "bg-brand/15 text-brand"
                : "text-muted hover:bg-hover hover:text-body",
            )}
          >
            <Columns3 size={14} />
          </button>
        </div>
      </div>

      {open && (
        <>
          <div className="fixed inset-0 z-10" onClick={() => setOpen(false)} />
          <div className="animate-fade absolute right-3 top-10 z-20 w-[252px] rounded-lg border border-line bg-card p-1.5 shadow-[0_16px_48px_-12px_rgba(0,0,0,0.7)]">
            <div className="flex items-center justify-between px-2 py-1">
              <span className="text-[11.5px] font-medium text-muted">显示列</span>
              <span className="font-mono text-[11px] text-muted/70">
                {`${MENU_COLUMNS.filter((column) => columns.includes(column.key)).length}/${MENU_COLUMNS.length}`}
              </span>
            </div>

            <div className="grid grid-cols-2 gap-x-1">
              {MENU_COLUMNS.map((column) => {
                const active = columns.includes(column.key);
                return (
                  <button
                    key={column.key}
                    onClick={() => onToggleColumn(column.key)}
                    className="flex w-full items-center gap-1.5 rounded-md px-2 py-[5px] text-left text-[12px] text-dim transition-colors hover:bg-hover hover:text-body"
                  >
                    <span
                      className={cn(
                        "grid h-[13px] w-[13px] shrink-0 place-items-center rounded-[3px] border transition-colors",
                        active
                          ? "border-brand bg-brand"
                          : "border-muted/50 bg-transparent",
                      )}
                    >
                      {active && <Check size={9} className="text-white" strokeWidth={3.5} />}
                    </span>
                    <span className="truncate">{column.label}</span>
                  </button>
                );
              })}
            </div>

            <div className="my-1 h-px bg-line/60" />

            <button
              onClick={onResetColumns}
              className="flex w-full items-center gap-1.5 rounded-md px-2 py-[5px] text-left text-[12px] text-muted transition-colors hover:bg-hover hover:text-body"
            >
              <RotateCcw size={12} className="shrink-0" />
              <span className="truncate">恢复默认</span>
            </button>
          </div>
        </>
      )}

      {hiddenOpen && (
        <>
          <div className="fixed inset-0 z-10" onClick={() => setHiddenOpen(false)} />
          <div className="animate-fade absolute left-4 top-10 z-20 w-max min-w-[136px] max-w-[260px] rounded-lg border border-line bg-card p-1.5 shadow-[0_16px_48px_-12px_rgba(0,0,0,0.7)]">
            <div className="flex items-center justify-between px-2 py-1">
              <span className="text-[11.5px] font-medium text-muted">已隐藏节点</span>
              <span className="font-mono text-[11px] text-muted/70">
                {hiddenPeers.length}
              </span>
            </div>
            <div className="max-h-[240px] overflow-y-auto">
              {hiddenPeers.map((peer) => (
                <div
                  key={peerHideKey(peer)}
                  className="flex items-center gap-2 rounded-md px-2 py-1.5 hover:bg-hover-weak"
                >
                  <span
                    className="min-w-0 max-w-[180px] flex-1 truncate text-[12px] text-dim"
                    title={peer.hostname || peer.ipv4}
                  >
                    {peer.hostname || peer.ipv4 || "未知主机"}
                  </span>
                  <button
                    onClick={() => unhidePeer(peer)}
                    title="取消隐藏"
                    className="grid h-6 w-6 shrink-0 place-items-center rounded-md border border-line text-muted transition-colors hover:border-brand/40 hover:text-brand"
                  >
                    <Eye size={13} />
                  </button>
                </div>
              ))}
            </div>
          </div>
        </>
      )}

      {sorted.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-1 py-6 text-center">
          <div className="text-[13px] text-muted">
            {hiddenPeers.length > 0
              ? `所有节点都已隐藏（${hiddenPeers.length} 个），点击「隐藏 ${hiddenPeers.length}」可恢复`
              : running
                ? "已连接，正在等待其他节点加入"
                : "连接后这里会显示已组网的节点"}
          </div>
          {error && <div className="mt-1 text-[11.5px] text-danger/80">{error}</div>}
        </div>
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-2 p-3">
          {sorted.map((peer) => {
            const local = isLocalPeer(peer);
            // 没有值的字段不占位置；本机已有「本机」标记，链路也省略
            const cardFields = fields.filter(
              (f) => !(local && f.key === "cost") && !isBlank(peer[f.key] as string),
            );
            return (
              <div
                {...handleProps(peerAddrKey(peer))}
                key={peerAddrKey(peer)}
                data-sortable-id={peerAddrKey(peer)}
                data-drop-position={
                  overId === peerAddrKey(peer)
                    ? overPosition ?? undefined
                    : undefined
                }
                data-drop-axis={
                  overId === peerAddrKey(peer) ? overAxis ?? undefined : undefined
                }
                className={cn(
                  "group relative min-w-0 cursor-grab select-none rounded-lg border px-3 py-2.5 transition-colors",
                  local
                    ? "border-brand/35 bg-brand/[0.06]"
                    : "border-line/60 bg-hover-weak hover:border-brand/25",
                  activeId === peerAddrKey(peer) &&
                    "cursor-grabbing opacity-50 ring-2 ring-inset ring-brand/40",
                )}
              >
                <button
                  onClick={() => hidePeer(peer)}
                  title="隐藏此节点"
                  className={cn(
                    "absolute right-1.5 top-1.5 grid h-6 w-6 place-items-center rounded-md text-muted/60 transition-all duration-150 hover:bg-hover hover:text-body",
                    !isAndroid &&
                      "pointer-events-none opacity-0 group-hover:pointer-events-auto group-hover:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100",
                  )}
                >
                  <EyeOff size={13} />
                </button>
                <div className="flex min-w-0 items-center gap-1.5 pr-7">
                  <span
                    className={cn(
                      "h-1.5 w-1.5 shrink-0 rounded-full",
                      local ? "bg-brand" : "bg-ok",
                    )}
                  />
                  <span
                    className="min-w-0 flex-1 truncate pr-1 text-[13px] font-medium text-body"
                    title={peer.hostname}
                  >
                    {peer.hostname || "未知主机"}
                  </span>
                  {local && (
                    <span className="ml-auto shrink-0 rounded bg-brand/15 px-1.5 py-[1px] text-[10.5px] font-medium text-brand">
                      本机
                    </span>
                  )}
                </div>

                {showAddress && (
                  <div
                    className="mt-1 truncate font-mono text-[12px] text-dim"
                    title={
                      isBlank(peer.ipv4)
                        ? serverAddrByPeer.get(peerAddrKey(peer)) ||
                          (isBlank(peer.id)
                            ? "未分配地址"
                            : `节点 ID ${peer.id}`)
                        : peer.ipv4
                    }
                  >
                    {isBlank(peer.ipv4) ? (
                      serverAddrByPeer.get(peerAddrKey(peer)) ? (
                        <span className="font-mono text-[11.5px] text-brand">
                          {serverAddrByPeer.get(peerAddrKey(peer))}
                        </span>
                      ) : isBlank(peer.id) ? (
                        <span className="font-sans text-[11.5px] text-muted/60">未分配地址</span>
                      ) : (
                        <span className="font-sans text-[11.5px] text-muted/70">
                          节点 ID <span className="font-mono">{peer.id}</span>
                        </span>
                      )
                    ) : (
                      peer.ipv4
                    )}
                  </div>
                )}

                {cardFields.length > 0 && (
                  <div className="mt-2 flex flex-wrap gap-1">
                    {cardFields.map((field) => (
                      <span
                        key={field.key}
                        className="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-md bg-hover px-1.5 py-[2px] text-[11.5px] text-body"
                      >
                        <span className="shrink-0 text-[11px] text-muted">{field.label}</span>
                        <span className="min-w-0 truncate">{renderCell(peer, field.key, serverAddrByPeer)}</span>
                      </span>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      {updatedAt && (
        <div className="flex justify-end border-t border-line/70 px-4 py-1.5">
          <span className="font-mono text-[11px] text-muted/70">
            更新于 {new Date(updatedAt).toLocaleTimeString("zh-CN", { hour12: false })}
          </span>
        </div>
      )}
    </Card>
  );
}

export const PeerTable = memo(PeerTableImpl);
