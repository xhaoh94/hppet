import { Globe2, LayoutDashboard, Layers, Settings2 } from "lucide-react";

import { cn } from "../lib/utils";
import { useApp, type Tab } from "../store/useApp";

const items: Array<{ key: Tab; label: string; icon: typeof LayoutDashboard }> = [
  { key: "overview", label: "组网", icon: LayoutDashboard },
  { key: "profiles", label: "配置", icon: Layers },
  { key: "nodes", label: "节点", icon: Globe2 },
  { key: "settings", label: "设置", icon: Settings2 },
];

function kernelVersion(path: string) {
  if (!path) return "未安装内核";
  const parts = path.replace(/\\/g, "/").split("/");
  const tag = parts.find((p) => /^v?\d+\.\d+/.test(p));
  return tag ?? parts[parts.length - 2] ?? "内核";
}

export function Sidebar() {
  const tab = useApp((s) => s.tab);
  const setTab = useApp((s) => s.setTab);
  const running = useApp((s) => s.status.running);
  const corePath = useApp((s) => s.settings.corePath);

  return (
    <aside className="hidden w-[196px] shrink-0 flex-col border-r border-line/70 bg-panel md:flex">
      <div
        data-tauri-drag-region
        className="flex h-12 items-center gap-2.5 px-4"
      >
        <div className="brand-gradient grid h-6 w-6 place-items-center rounded-[7px] text-[11.5px] font-bold text-white shadow-[0_4px_14px_-4px_rgba(77,141,255,0.8)]">
          H
        </div>
        <div className="text-[14.5px] font-semibold tracking-tight text-body">
          hppet
        </div>
        <span className="ml-auto rounded border border-line px-1.5 py-0.5 text-[11px] text-muted">
          beta
        </span>
      </div>

      <nav className="mt-2 flex flex-col gap-0.5 px-2">
        {items.map(({ key, label, icon: Icon }) => {
          const active = tab === key;
          return (
            <button
              key={key}
              onClick={() => setTab(key)}
              className={cn(
                "relative flex h-9 items-center gap-2.5 rounded-lg px-3 text-[13.5px] transition-colors",
                active
                  ? "bg-hover font-medium text-body"
                  : "text-dim hover:bg-hover-weak hover:text-body",
              )}
            >
              {active && (
                <span className="absolute left-0 top-1/2 h-3.5 w-[2px] -translate-y-1/2 rounded-full bg-brand" />
              )}
              <Icon size={15} className={active ? "text-brand" : ""} />
              {label}
            </button>
          );
        })}
      </nav>

      <div className="mt-auto px-3 pb-3">
        <div
          className="flex items-center gap-1.5 truncate text-[11.5px] text-muted"
          title={corePath || "未安装内核"}
        >
          <span
            className={cn(
              "h-1.5 w-1.5 shrink-0 rounded-full",
              running ? "bg-ok pulse-dot" : "bg-muted/50",
            )}
          />
          <span className="truncate">内核 {kernelVersion(corePath)}</span>
        </div>
      </div>
    </aside>
  );
}
