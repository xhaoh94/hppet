import { useEffect, useRef } from "react";

import { isAndroid } from "./utils";

/**
 * 仅在应用处于前台时执行的轮询。
 * 窗口失焦、最小化、隐藏到托盘或 Android 切后台时停止计时器；
 * 回到前台时立即执行一次，再恢复轮询。
 */
export function useForegroundInterval(
  callback: () => void,
  delayMs: number,
  enabled = true,
) {
  const callbackRef = useRef(callback);
  callbackRef.current = callback;

  useEffect(() => {
    if (!enabled) return;

    let timer: number | undefined;
    let disposed = false;

    // Android Tauri webview 的 document.hasFocus() 不可靠，只依赖 visibilityState
    const inForeground = isAndroid
      ? () => document.visibilityState === "visible"
      : () => document.visibilityState === "visible" && document.hasFocus();

    const stop = () => {
      if (timer !== undefined) {
        window.clearInterval(timer);
        timer = undefined;
      }
    };

    const tick = () => {
      if (disposed) return;
      if (!inForeground()) {
        stop();
        return;
      }
      callbackRef.current();
    };

    const start = () => {
      if (disposed || timer !== undefined) return;
      if (document.visibilityState !== "visible") return;
      callbackRef.current();
      if (delayMs > 0) timer = window.setInterval(tick, delayMs);
    };

    const onVisibility = () => {
      if (document.visibilityState === "visible") start();
      else stop();
    };
    const onFocus = () => start();
    const onBlur = () => stop();

    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onBlur);
    start();

    return () => {
      disposed = true;
      stop();
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onBlur);
    };
  }, [delayMs, enabled]);
}