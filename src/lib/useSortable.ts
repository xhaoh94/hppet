import { useEffect, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";

type DropPosition = "before" | "after";
type DropAxis = "x" | "y";

interface DragState {
  id: string;
  startX: number;
  startY: number;
  active: boolean;
  moved: boolean;
  targetId: string | null;
  position: DropPosition;
  axis: DropAxis;
}

interface DropTarget {
  id: string;
  position: DropPosition;
  axis: DropAxis;
}

/** 触摸长按多久后进入拖拽；短滑仍然交给列表滚动 */
const TOUCH_LONG_PRESS_MS = 260;
/** 长按前允许的手指抖动范围，超过就认为是在滚动 */
const TOUCH_SCROLL_SLOP = 8;

/** 卡片内的按钮、输入框等交互元素不参与拖拽 */
function isInteractive(target: EventTarget | null) {
  const element = target as HTMLElement | null;
  if (!element?.closest) return false;
  if (element.closest("[data-drag-handle]")) return false;
  return Boolean(
    element.closest("button, a, input, textarea, select, [data-no-drag]"),
  );
}

/**
 * 根据列表父容器的布局判断插入线方向：
 * 多列 grid / 横向 flex 用左右竖线，单列用上下横线。
 */
function resolveAxis(target: HTMLElement): DropAxis {
  const parent = target.parentElement;
  if (!parent) return "y";
  const style = window.getComputedStyle(parent);
  if (style.display === "grid") {
    const columns = style.gridTemplateColumns
      .trim()
      .split(/\s+/)
      .filter((value) => value && value !== "none");
    return columns.length > 1 ? "x" : "y";
  }
  if (style.display === "flex") {
    return style.flexDirection.startsWith("row") ? "x" : "y";
  }
  return "y";
}

/**
 * 轻量拖拽排序：用 Pointer Events 兼容鼠标与触摸。
 *
 * 用法：把 `handleProps(id)` 解构到整张卡片或拖拽把手上，
 * 被排序的元素需要带 `data-sortable-id={id}`；
 * 把手需要额外带 `data-drag-handle`，否则会被当成交互元素跳过。
 *
 * 鼠标：移动超过 6px 直接开始拖拽。
 * 触摸：整卡需要长按约 260ms 才进入拖拽，短滑仍然滚动列表；
 * 把手本身带 `touch-action: none`，按下即开始拖拽。
 *
 * 拖拽期间不立即重排，只记录目标卡片的左/右或上/下半区，
 * 由调用方在目标元素上渲染 `data-drop-position` / `data-drop-axis`
 * 插入线；目标位置与当前顺序一致时不显示线。
 */
export function useSortable(
  items: string[],
  onReorder: (next: string[]) => void,
  onCommit?: (next: string[]) => void,
) {
  const itemsRef = useRef(items);
  itemsRef.current = items;
  const dragRef = useRef<DragState | null>(null);
  const suppressClickRef = useRef(false);
  const longPressRef = useRef<number | null>(null);
  const preventScrollRef = useRef<((event: TouchEvent) => void) | null>(null);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<DropTarget | null>(null);

  const clearLongPress = () => {
    if (longPressRef.current !== null) {
      window.clearTimeout(longPressRef.current);
      longPressRef.current = null;
    }
  };

  const blockTouchScroll = () => {
    if (preventScrollRef.current) return;
    const handler = (event: TouchEvent) => {
      if (dragRef.current?.active) event.preventDefault();
    };
    document.addEventListener("touchmove", handler, { passive: false });
    preventScrollRef.current = handler;
  };

  const unblockTouchScroll = () => {
    if (!preventScrollRef.current) return;
    document.removeEventListener("touchmove", preventScrollRef.current);
    preventScrollRef.current = null;
  };

  useEffect(() => {
    return () => {
      if (longPressRef.current !== null) {
        window.clearTimeout(longPressRef.current);
      }
      if (preventScrollRef.current) {
        document.removeEventListener("touchmove", preventScrollRef.current);
      }
    };
  }, []);

  const handleProps = (id: string) => ({
    onPointerDown: (event: ReactPointerEvent<HTMLElement>) => {
      if (event.pointerType === "mouse" && event.button !== 0) return;
      if (isInteractive(event.target)) return;
      suppressClickRef.current = false;
      dragRef.current = {
        id,
        startX: event.clientX,
        startY: event.clientY,
        active: false,
        moved: false,
        targetId: null,
        position: "before",
        axis: "y",
      };
      event.currentTarget.setPointerCapture(event.pointerId);

      if (event.pointerType !== "touch") return;

      const fromHandle = Boolean(
        (event.target as HTMLElement | null)?.closest?.("[data-drag-handle]"),
      );
      if (fromHandle) {
        // 把手本身已经是 touch-none，不需要再等长按。
        const drag = dragRef.current;
        if (drag) {
          drag.active = true;
          setActiveId(drag.id);
          blockTouchScroll();
        }
        return;
      }

      clearLongPress();
      longPressRef.current = window.setTimeout(() => {
        const drag = dragRef.current;
        if (!drag || drag.active) return;
        longPressRef.current = null;
        drag.active = true;
        setActiveId(drag.id);
        blockTouchScroll();
      }, TOUCH_LONG_PRESS_MS);
    },
    onPointerMove: (event: ReactPointerEvent<HTMLElement>) => {
      const drag = dragRef.current;
      if (!drag) return;

      if (!drag.active) {
        const dx = Math.abs(event.clientX - drag.startX);
        const dy = Math.abs(event.clientY - drag.startY);

        if (event.pointerType === "touch") {
          // 长按前就开始滑动，说明用户是在滚列表，本次手势不拖拽。
          if (dx > TOUCH_SCROLL_SLOP || dy > TOUCH_SCROLL_SLOP) {
            clearLongPress();
          }
          return;
        }

        if (dx < 6 && dy < 6) return;
        drag.active = true;
        setActiveId(drag.id);
      }
      event.preventDefault();
      if (
        Math.abs(event.clientX - drag.startX) > 2 ||
        Math.abs(event.clientY - drag.startY) > 2
      ) {
        drag.moved = true;
      }

      const target = document
        .elementFromPoint(event.clientX, event.clientY)
        ?.closest<HTMLElement>("[data-sortable-id]");
      const targetId = target?.dataset.sortableId;

      // 指针在空白处或拖拽源本身时，隐藏插入线。
      if (!targetId || targetId === drag.id) {
        if (drag.targetId) {
          drag.targetId = null;
          setDropTarget(null);
        }
        return;
      }

      if (targetId !== drag.targetId) {
        drag.axis = resolveAxis(target as HTMLElement);
      }
      const rect = target.getBoundingClientRect();
      const position: DropPosition =
        drag.axis === "x"
          ? event.clientX >= rect.left + rect.width / 2
            ? "after"
            : "before"
          : event.clientY >= rect.top + rect.height / 2
            ? "after"
            : "before";

      // 目标位置和当前顺序一致时不需要画线，避免“拖了但没有变化”。
      const current = itemsRef.current;
      const from = current.indexOf(drag.id);
      const targetIndex = current.indexOf(targetId);
      if (from < 0 || targetIndex < 0) return;
      let insert = targetIndex + (position === "after" ? 1 : 0);
      if (from < insert) insert -= 1;
      if (insert === from) {
        if (drag.targetId) {
          drag.targetId = null;
          setDropTarget(null);
        }
        return;
      }

      if (targetId === drag.targetId && position === drag.position) return;

      drag.targetId = targetId;
      drag.position = position;
      setDropTarget({ id: targetId, position, axis: drag.axis });
    },
    onPointerUp: (event: ReactPointerEvent<HTMLElement>) => {
      const drag = dragRef.current;
      if (!drag) return;
      dragRef.current = null;
      clearLongPress();
      unblockTouchScroll();
      setActiveId(null);
      setDropTarget(null);
      if (event.currentTarget.hasPointerCapture?.(event.pointerId)) {
        event.currentTarget.releasePointerCapture(event.pointerId);
      }
      if (!drag.active) return;
      // 长按后移动过才抑制点击；只长按没拖动时仍然允许正常点击卡片。
      if (drag.moved) suppressClickRef.current = true;
      if (!drag.targetId) return;

      const current = itemsRef.current;
      const from = current.indexOf(drag.id);
      const targetIndex = current.indexOf(drag.targetId);
      if (from < 0 || targetIndex < 0) return;

      let insert = targetIndex + (drag.position === "after" ? 1 : 0);
      if (from < insert) insert -= 1;
      if (insert === from) return;

      const next = [...current];
      const [moved] = next.splice(from, 1);
      next.splice(insert, 0, moved);
      itemsRef.current = next;
      onReorder(next);
      onCommit?.(next);
    },
    onPointerCancel: () => {
      dragRef.current = null;
      clearLongPress();
      unblockTouchScroll();
      setActiveId(null);
      setDropTarget(null);
    },
  });

  /** 拖拽结束后的第一次 click 应当被忽略，避免误触发卡片的点击行为 */
  const consumeDragClick = () => {
    if (!suppressClickRef.current) return false;
    suppressClickRef.current = false;
    return true;
  };

  return {
    activeId,
    overId: dropTarget?.id ?? null,
    overPosition: dropTarget?.position ?? null,
    overAxis: dropTarget?.axis ?? null,
    handleProps,
    consumeDragClick,
  };
}