import { useEffect } from "react";

import { useApp, type Tab } from "../store/useApp";
import { isAndroid } from "./utils";

const TAB_ORDER: Tab[] = ["overview", "profiles", "nodes", "settings"];

type BackHandler = () => boolean;

const backHandlers: BackHandler[] = [];

/**
 * 注册 Android 返回键处理。
 * 返回 true 表示已消费（例如关闭弹窗），false/未注册则交回系统退到后台。
 */
export function registerBackHandler(handler: BackHandler) {
  backHandlers.push(handler);
  return () => {
    const index = backHandlers.indexOf(handler);
    if (index >= 0) backHandlers.splice(index, 1);
  };
}

/** 是否有弹窗/浮层处于打开状态（用于禁用手势） */
export function hasOpenOverlay() {
  return backHandlers.length > 0;
}

declare global {
  interface Window {
    __hppetHandleBack?: () => string;
  }
}

if (typeof window !== "undefined") {
  window.__hppetHandleBack = () => {
    for (let index = backHandlers.length - 1; index >= 0; index -= 1) {
      if (backHandlers[index]()) return "true";
    }
    return "false";
  };
}

/** 移动端左右滑动切换底部页签 */
export function useSwipeTabs() {
  const tab = useApp((s) => s.tab);
  const setTab = useApp((s) => s.setTab);

  useEffect(() => {
    if (!isAndroid) return;

    let startX = 0;
    let startY = 0;
    let tracking = false;

    const onStart = (event: TouchEvent) => {
      if (event.touches.length !== 1) {
        tracking = false;
        return;
      }
      const target = event.target as HTMLElement | null;
      if (target?.closest("input, textarea, select, [data-no-swipe]")) {
        tracking = false;
        return;
      }
      startX = event.touches[0].clientX;
      startY = event.touches[0].clientY;
      tracking = true;
    };

    const onEnd = (event: TouchEvent) => {
      if (!tracking) return;
      tracking = false;
      if (hasOpenOverlay()) return;
      const touch = event.changedTouches[0];
      if (!touch) return;
      const dx = touch.clientX - startX;
      const dy = touch.clientY - startY;
      // 水平位移足够大、且明显大于纵向位移，才算翻页手势
      if (Math.abs(dx) < 64 || Math.abs(dx) < Math.abs(dy) * 1.6) return;
      const index = TAB_ORDER.indexOf(tab);
      const next = dx < 0 ? index + 1 : index - 1;
      if (next >= 0 && next < TAB_ORDER.length) setTab(TAB_ORDER[next]);
    };

    const onCancel = () => {
      tracking = false;
    };

    window.addEventListener("touchstart", onStart, { passive: true });
    window.addEventListener("touchend", onEnd, { passive: true });
    window.addEventListener("touchcancel", onCancel, { passive: true });
    return () => {
      window.removeEventListener("touchstart", onStart);
      window.removeEventListener("touchend", onEnd);
      window.removeEventListener("touchcancel", onCancel);
    };
  }, [tab, setTab]);
}