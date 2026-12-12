import { Fragment, useEffect } from "react";
import type { LucideIcon } from "lucide-react";
import {
  DropdownMenu as KitMenu,
  DropdownMenuContent as KitMenuContent,
  DropdownMenuItem as KitMenuItem,
  DropdownMenuSeparator as KitMenuSeparator,
} from "@galarap/ui";
import type { MenuItemState } from "../../lib/ui/menuNavigation";
import {
  CONTEXT_MENU_CLASS,
  CONTEXT_MENU_POSITIONER_CLASS,
  CONTEXT_MENU_SEPARATOR_CLASS,
  contextMenuItemClass,
} from "../../lib/ui/kitControls";

export interface MenuItem extends MenuItemState {
  label: string;
  icon: LucideIcon;
  onClick: () => void;
  danger?: boolean;
  /** Draws a hairline above this item. */
  separated?: boolean;
}

/**
 * A floating menu at a point, on the kit's `DropdownMenu`: portalled so no scroll container can clip
 * it, and held inside the window 4px from its edges, as the clamp it replaces did.
 *
 * The API sidebar opens it two ways — right-clicking a tree row and pressing a "…" button — and both
 * have to land on the same menu, which is why it is opened at a point the caller gives rather than
 * by a trigger, and why those buttons do not use `RowActions` instead. The
 * keyboard is Base UI's: arrows, Home/End, Enter, typeahead, Escape and Tab, with focus on the item
 * reached so a screen reader announces it. Focus is not moved on closing: the caller decides where it
 * goes, by re-rendering the tree.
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
  useEffect(() => {
    window.addEventListener("resize", onClose);
    // Capture phase: the scroll that matters happens inside the sidebar, not on the window, and
    // a menu left floating over rows that have moved on points at the wrong node.
    window.addEventListener("scroll", onClose, true);
    return () => {
      window.removeEventListener("resize", onClose);
      window.removeEventListener("scroll", onClose, true);
    };
  }, [onClose]);

  return (
    <KitMenu
      open
      // Not modal, as it has never been: no layer over the page, so a click or a right click
      // elsewhere reaches what it lands on, a wheel still scrolls — and the scroll closes the menu.
      // The kit's `ContextMenu` is modal by design (Base UI's context menu cannot be made otherwise),
      // which is why this stands on its dropdown menu.
      modal={false}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <KitMenuContent
        finalFocus={false}
        // Tab leaves the menu and closes it, without moving focus on: the caller decides where it goes.
        onKeyDown={(event) => {
          if (event.key !== "Tab") return;
          event.preventDefault();
          onClose();
        }}
        positionerProps={{
          anchor: { getBoundingClientRect: () => DOMRect.fromRect({ x, y, width: 0, height: 0 }) },
          side: "bottom",
          align: "start",
          sideOffset: 0,
          alignOffset: 0,
          collisionPadding: 4,
          collisionAvoidance: { side: "shift", align: "shift", fallbackAxisSide: "none" },
          className: CONTEXT_MENU_POSITIONER_CLASS,
        }}
        className={CONTEXT_MENU_CLASS}
      >
        {items.map((item, i) => (
          <Fragment key={`${item.label}-${i}`}>
            {item.separated && i > 0 && <KitMenuSeparator className={CONTEXT_MENU_SEPARATOR_CLASS} />}
            <KitMenuItem
              // The menu closes before the item runs, as it always has: an item that opens a dialog
              // finds the menu gone.
              closeOnClick={false}
              disabled={item.disabled === true}
              onClick={() => {
                onClose();
                item.onClick();
              }}
              className={contextMenuItemClass(item.danger === true)}
            >
              <item.icon size={13} className="shrink-0 opacity-70" />
              <span className="truncate">{item.label}</span>
            </KitMenuItem>
          </Fragment>
        ))}
      </KitMenuContent>
    </KitMenu>
  );
}
