import { Minus, Square, X } from "lucide-react";
import { getCurrentWindow } from "@tauri-apps/api/window";

import { cn } from "../lib/utils";
import { useApp } from "../store/useApp";

const win = getCurrentWindow();

const titles: Record<string, string> = {
  overview: "组网",
  profiles: "配置",
  nodes: "节点",
  settings: "设置",
};

export function TitleBar() {
  const tab = useApp((s) => s.tab);
  const running = useApp((s) => s.status.running);

  const call = (fn: () => Promise<unknown>) => () => {
    fn().catch(() => {});
  };

  return (
    <header
      data-tauri-drag-region
      className="hidden h-12 shrink-0 items-center justify-between border-b border-line/70 bg-panel/60 pl-5 pr-1 md:flex"
    >
      <div className="flex items-center gap-2 text-[13px] text-muted">
        <span className="text-dim">{titles[tab] ?? ""}</span>
        <span className="h-3 w-px bg-line" />
        <span
          className={cn(
            "flex items-center gap-1.5",
            running ? "text-ok" : "text-muted",
          )}
        >
          <span
            className={cn(
              "h-1.5 w-1.5 rounded-full",
              running ? "bg-ok pulse-dot" : "bg-muted/60",
            )}
          />
          {running ? "已连接" : "未连接"}
        </span>
      </div>

      <div className="no-drag flex items-center">
        <button
          onClick={call(() => win.minimize())}
          className="grid h-8 w-10 place-items-center rounded-md text-dim transition-colors hover:bg-hover hover:text-body"
          title="最小化"
        >
          <Minus size={14} />
        </button>
        <button
          onClick={call(() => win.toggleMaximize())}
          className="grid h-8 w-10 place-items-center rounded-md text-dim transition-colors hover:bg-hover hover:text-body"
          title="最大化"
        >
          <Square size={12} />
        </button>
        <button
          onClick={call(() => win.close())}
          className="grid h-8 w-10 place-items-center rounded-md text-dim transition-colors hover:bg-danger/80 hover:text-white"
          title="关闭到托盘"
        >
          <X size={15} />
        </button>
      </div>
    </header>
  );
}
