import { Globe2, LayoutDashboard, Layers, Settings2 } from "lucide-react";

import { cn } from "../lib/utils";
import { useApp, type Tab } from "../store/useApp";

const items: Array<{ key: Tab; label: string; icon: typeof LayoutDashboard }> = [
  { key: "overview", label: "组网", icon: LayoutDashboard },
  { key: "profiles", label: "配置", icon: Layers },
  { key: "nodes", label: "节点", icon: Globe2 },
  { key: "settings", label: "设置", icon: Settings2 },
];

export function MobileTabBar() {
  const tab = useApp((s) => s.tab);
  const setTab = useApp((s) => s.setTab);

  return (
    <nav
      className="fixed inset-x-0 bottom-0 z-30 border-t border-line/70 bg-panel/95 backdrop-blur md:hidden"
      style={{ paddingBottom: "env(safe-area-inset-bottom)" }}
    >
      <div className="flex h-14 items-stretch">
        {items.map(({ key, label, icon: Icon }) => {
          const active = tab === key;
          return (
            <button
              key={key}
              onClick={() => setTab(key)}
              className={cn(
                "flex flex-1 flex-col items-center justify-center gap-0.5 text-[11px] transition-colors",
                active ? "text-brand" : "text-muted",
              )}
            >
              <Icon size={19} />
              <span>{label}</span>
            </button>
          );
        })}
      </div>
    </nav>
  );
}
