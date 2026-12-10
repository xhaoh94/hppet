import { useEffect, useMemo, useState } from "react";
import {
  Check,
  Copy,
  Globe2,
  Plus,
  RefreshCw,
  Signal,
} from "lucide-react";

import { Badge, Button, Card, Spinner } from "../components/ui";
import { cn, pingTone } from "../lib/utils";
import { useApp } from "../store/useApp";

function cleanName(name: string, address: string | null) {
  if (!address) return name;
  let value = name.replace(address, "").trim();
  value = value.replace(/^[\s（(·\-—]+/, "").replace(/[\s）)]+$/, "").trim();
  return value || address;
}

const NODE_GRID_CLASS =
  "grid-cols-[14px_minmax(0,1fr)_68px_52px] md:grid-cols-[16px_minmax(0,1fr)_84px_62px_58px]";

export function Nodes() {
  const nodes = useApp((s) => s.nodes);
  const loading = useApp((s) => s.nodesLoading);
  const updatedAt = useApp((s) => s.nodesAt);
  const pullNodes = useApp((s) => s.pullNodes);
  const appendPeer = useApp((s) => s.appendPeer);
  const notify = useApp((s) => s.notify);
  const selectedProfile = useApp((s) =>
    s.profiles.find((p) => p.id === s.selectedId),
  );

  const [copied, setCopied] = useState<string | null>(null);

  useEffect(() => {
    if (!updatedAt || Date.now() - updatedAt > 60_000) {
      pullNodes();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const flat = useMemo(() => nodes.flatMap((g) => g.monitors), [nodes]);
  const online = flat.filter((m) => m.online).length;

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(text);
      window.setTimeout(() => setCopied(null), 1400);
    } catch {
      notify("err", "复制失败");
    }
  };

  return (
    <div className="flex h-full flex-col">
      <div className="mb-3 flex items-center justify-between gap-3">
        <div className="flex min-w-0 items-baseline gap-2 md:gap-3">
          <h1 className="shrink-0 text-[17px] font-semibold tracking-tight text-body md:text-[18px]">
            节点
          </h1>
          <span className="hidden truncate text-[12px] text-muted md:inline">
            {selectedProfile
              ? `点击 + 加入「${selectedProfile.name}」（已有 ${selectedProfile.peers.length} 个节点）`
              : "点击 + 加入当前配置，先选择一个配置"}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-3">
          <div className="flex items-center gap-1.5">
            <span className="h-2 w-2 rounded-full bg-ok pulse-dot" />
            <span className="text-[12.5px] text-dim">
              在线 <span className="font-semibold text-body">{online}</span>
              <span className="text-muted"> / {flat.length}</span>
            </span>
          </div>
          {updatedAt && (
            <span className="hidden font-mono text-[11.5px] text-muted/70 md:inline">
              {new Date(updatedAt).toLocaleTimeString("zh-CN", { hour12: false })}
            </span>
          )}
          <Button
            variant="outline"
            size="sm"
            icon={<RefreshCw size={13} className={loading ? "animate-spin" : ""} />}
            onClick={pullNodes}
          >
            刷新
          </Button>
        </div>
      </div>

      {loading && nodes.length === 0 && (
        <Card className="flex flex-1 items-center justify-center gap-2 text-[13px] text-muted">
          <Spinner /> 正在获取监控数据…
        </Card>
      )}

      {!loading && nodes.length === 0 && (
        <Card className="flex flex-1 flex-col items-center justify-center gap-3 text-center">
          <Globe2 size={22} className="text-muted" />
          <div className="text-[13.5px] text-dim">暂时没有拿到节点数据</div>
          <Button size="sm" onClick={pullNodes} icon={<RefreshCw size={13} />}>
            重试
          </Button>
        </Card>
      )}

      {nodes.length > 0 && (
        <Card className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <div
            className={`grid shrink-0 items-center gap-x-2 border-b border-line/60 px-3 md:gap-x-3 md:px-4 ${NODE_GRID_CLASS}`}

          >
            <span />
            <span className="py-1 text-[11.5px] font-medium text-muted">节点</span>
            <span className="py-1.5 text-right text-[11.5px] font-medium text-muted">延迟</span>
            <span className="hidden py-1.5 text-right text-[11.5px] font-medium text-muted md:block">24h</span>
            <span className="py-1.5 text-right text-[11.5px] font-medium text-muted">操作</span>
          </div>

          <div className="min-h-0 flex-1 overflow-y-auto">
            {nodes.map((group) => (
              <div key={group.name}>
                <div className="flex items-center justify-between border-b border-line/40 bg-hover-weak px-4 py-[2px]">
                  <div className="flex min-w-0 items-center gap-1.5 text-[12px] font-medium text-dim">
                    <Globe2 size={12} className="shrink-0" />
                    <span className="truncate">{group.name}</span>
                  </div>
                  <span className="shrink-0 pl-3 text-[11px] text-muted">
                    {group.monitors.filter((m) => m.online).length}/{group.monitors.length} 在线
                  </span>
                </div>

                {group.monitors.map((monitor) => {
                  const usable = !!monitor.address && !monitor.masked;
                  return (
                    <div
                      key={monitor.id}
                      className={`group grid items-center gap-x-2 border-b border-line/30 px-3 py-1 transition-colors last:border-b-0 hover:bg-hover-weak md:gap-x-3 md:px-4 md:py-[2px] ${NODE_GRID_CLASS}`}
                    >
                      <span
                        className={cn(
                          "h-1.5 w-1.5 rounded-full",
                          monitor.online ? "bg-ok" : "bg-danger/70",
                        )}
                      />

                      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                        <span
                          className="max-w-[62%] shrink-0 truncate text-[12.5px] text-body md:max-w-[42%]"
                          title={monitor.name}
                        >
                          {cleanName(monitor.name, monitor.address)}
                        </span>
                        <Badge className="shrink-0 uppercase">{monitor.kind}</Badge>
                        {monitor.masked && (
                          <Badge tone="warn" className="shrink-0">
                            打码
                          </Badge>
                        )}
                        <span
                          className="w-full min-w-0 truncate font-mono text-[11px] text-muted md:w-auto md:flex-1 md:text-[11.5px]"
                          title={monitor.address ?? ""}
                        >
                          {monitor.address ?? "—"}
                        </span>
                      </div>

                      <div
                        className={cn(
                          "truncate text-right font-mono text-[12px] tabular-nums",
                          pingTone(monitor.ping),
                        )}
                      >
                        {monitor.ping != null ? `${monitor.ping} ms` : "—"}
                      </div>

                      <div className="hidden truncate text-right font-mono text-[12px] text-dim tabular-nums md:block">
                        {monitor.uptime != null
                          ? `${(monitor.uptime * 100).toFixed(1)}%`
                          : "—"}
                      </div>

                      <div className="flex items-center justify-end gap-0.5">
                        <button
                          title="复制地址"
                          disabled={!monitor.address}
                          onClick={() => monitor.address && copy(monitor.address)}
                          className="grid h-6 w-6 place-items-center rounded-md text-muted transition-colors hover:bg-hover hover:text-body disabled:pointer-events-none disabled:opacity-30"
                        >
                          {copied === monitor.address ? (
                            <Check size={12} className="text-ok" />
                          ) : (
                            <Copy size={12} />
                          )}
                        </button>
                        <button
                          title={
                            usable
                              ? "加入当前配置"
                              : monitor.masked
                                ? "地址被打码，无法直接使用"
                                : "缺少地址"
                          }
                          disabled={!usable}
                          onClick={() => monitor.address && appendPeer(monitor.address)}
                          className="grid h-6 w-6 place-items-center rounded-md text-muted transition-colors hover:bg-brand/15 hover:text-brand disabled:pointer-events-none disabled:opacity-30"
                        >
                          <Plus size={13} />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            ))}
          </div>

          <div className="flex shrink-0 items-center gap-1.5 border-t border-line/60 px-4 py-1 text-[11.5px] text-muted">
            <Signal size={11} className="shrink-0" />
            <span className="truncate">
              数据来自社区监控站 info.qtet.cn/uptime，标「打码」的节点地址不完整，需自行补全后才能使用
            </span>
          </div>
        </Card>
      )}
    </div>
  );
}
