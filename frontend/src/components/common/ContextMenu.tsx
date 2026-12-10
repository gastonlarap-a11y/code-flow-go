import { Fragment, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { LucideIcon } from "lucide-react";
import { menuKeyAction, type MenuItemState } from "../../lib/ui/menuNavigation";

export interface MenuItem extends MenuItemState {
  label: string;
  icon: LucideIcon;
  onClick: () => void;
  danger?: boolean;
  /** Draws a hairline above this item. */
  separated?: boolean;
}

/**
 * A floating menu at a point, portalled so no scroll container can clip it. Positioned after
 * mount because its size is only known once it's rendered — the clamp is what keeps a menu opened
 * near the bottom of the window from hanging off the edge.
 *
 * The API sidebar opens it two ways — right-clicking a tree row and pressing a "…" button — and both
 * have to land on the same menu, which is why those buttons do not use `RowActions` instead. Once
 * the button became reachable by Tab, this had to answer the keyboard too: arrows, Home/End and
 * Enter come from `lib/ui/menuNavigation.ts`, the same tested reducer `RowActions` runs on, and focus
 * moves to the active item so a screen reader announces each one as it is reached.
 */
export function ContextMenu({
  x,
  y,
  items,
  onClose,
}: {
  x: number;
  y: number;
  items: MenuItem[];
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: x, top: y });
  const [activeIndex, setActiveIndex] = useState(-1);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    setPos({
      left: Math.max(4, Math.min(x, window.innerWidth - rect.width - 4)),
      top: Math.max(4, Math.min(y, window.innerHeight - rect.height - 4)),
    });
  }, [x, y]);

  // Focus lands inside on open, so the menu is where the keyboard already is — and Escape can then
  // return it to the row, which `onClose` does on the caller's side by re-rendering the tree.
  useEffect(() => {
    ref.current?.focus();
  }, []);

  useEffect(() => {
    if (activeIndex < 0) return;
    ref.current?.querySelectorAll<HTMLElement>('[role="menuitem"]')[activeIndex]?.focus();
  }, [activeIndex]);

  useEffect(() => {
    const onPointerDown = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) onClose();
    };
    document.addEventListener("mousedown", onPointerDown);
    window.addEventListener("resize", onClose);
    // Capture phase: the scroll that matters happens inside the sidebar, not on the window, and
    // a menu left floating over rows that have moved on points at the wrong node.
    window.addEventListener("scroll", onClose, true);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      window.removeEventListener("resize", onClose);
      window.removeEventListener("scroll", onClose, true);
    };
  }, [onClose]);

  const onKeyDown = (event: React.KeyboardEvent) => {
    const action = menuKeyAction(event.key, items, activeIndex);
    if (action.kind === "none") return;
    event.preventDefault();
    if (action.kind === "close") return onClose();
    if (action.kind === "move") return setActiveIndex(action.index);
    onClose();
    items[action.index]!.onClick();
  };

  return createPortal(
    <div
      ref={ref}
      role="menu"
      // The menu itself is focusable so the first arrow key has somewhere to start from.
      tabIndex={-1}
      onKeyDown={onKeyDown}
      style={{ position: "fixed", left: pos.left, top: pos.top }}
      className="z-[9999] min-w-[172px] rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-1 shadow-[var(--cf-shadow)] outline-none"
    >
      {items.map((item, i) => (
        <Fragment key={`${item.label}-${i}`}>
          {item.separated && i > 0 && <div className="my-1 h-px bg-[var(--cf-border)]" role="separator" />}
          <button
            role="menuitem"
            type="button"
            // The menu owns arrow navigation; items are reached through it, not through Tab.
            tabIndex={-1}
            onClick={() => {
              onClose();
              item.onClick();
            }}
            className={`cf-focusable flex w-full items-center gap-2 rounded px-2 py-1 text-left text-ui hover:bg-[color-mix(in_oklab,var(--cf-accent)_16%,transparent)] ${
              item.danger ? "text-[var(--cf-danger)]" : "text-[var(--cf-text)]"
            }`}
          >
            <item.icon size={13} className="shrink-0 opacity-70" />
            <span className="truncate">{item.label}</span>
          </button>
        </Fragment>
      ))}
    </div>,
    document.body,
  );
}
