// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Copy, Pencil, Trash2 } from "lucide-react";
import { ContextMenu, type MenuItem } from "./ContextMenu";
import { CONTEXT_MENU_CLASS, contextMenuItemClass } from "../../lib/ui/kitControls";

afterEach(cleanup);

const classes = (s: string) => s.split(/\s+/).filter(Boolean);

/**
 * The kit's menu classes that survive the merge and change nothing on screen, each for a stated
 * reason. The kit exports no variants for its menus, so they are read off the rendered elements.
 */
const ACCOUNTED_FOR = new Set([
  // Timing for a transition that `transition-none` has switched off.
  "duration-(--ui-duration-fast)",
  "ease-(--ui-ease-out)",
  // Scrollbar colours for a popup that no longer scrolls (`overflow-y-visible`).
  "scrollbar-thin",
  "scrollbar-thumb-border-strong",
  "scrollbar-track-transparent",
  // The item's own: CodeFlow's button had the same default cursor and, through `.cf-focusable`
  // (unlayered), no outline.
  "cursor-default",
  "outline-none",
  // A disabled item, which no caller passes; the kit's look and refusal of the pointer stand.
  "data-disabled:pointer-events-none",
  "data-disabled:opacity-50",
]);

function setup(onEvent: (name: string) => void) {
  const items: MenuItem[] = [
    { label: "Rename", icon: Pencil, onClick: () => onEvent("rename") },
    { label: "Duplicate", icon: Copy, onClick: () => onEvent("duplicate") },
    { label: "Delete", icon: Trash2, onClick: () => onEvent("delete"), danger: true, separated: true },
  ];
  render(<ContextMenu x={40} y={60} items={items} onClose={() => onEvent("close")} />);
  return screen.findByRole("menu");
}

describe("ContextMenu", () => {
  it("lists its items in order, with a hairline above the one that starts a group", async () => {
    const menu = await setup(() => {});
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Rename", "Duplicate", "Delete"]);
    const separator = menu.querySelector('[role="separator"]');
    expect(separator?.nextElementSibling?.textContent).toBe("Delete");
  });

  // As it always has: an item that opens a dialog finds the menu gone.
  it("closes before the item runs", async () => {
    const events: string[] = [];
    await setup((name) => events.push(name));
    fireEvent.click(screen.getByRole("menuitem", { name: "Duplicate" }));
    expect(events).toEqual(["close", "duplicate"]);
  });

  it.each(["Escape", "Tab"])("closes on %s", async (key) => {
    const onEvent = vi.fn();
    const menu = await setup(onEvent);
    fireEvent.keyDown(menu, { key });
    await waitFor(() => expect(onEvent).toHaveBeenCalledWith("close"));
  });

  // A menu left floating over rows that have moved on points at the wrong node.
  it.each(["scroll", "resize"])("closes on a %s", async (type) => {
    const onEvent = vi.fn();
    await setup(onEvent);
    window.dispatchEvent(new Event(type));
    expect(onEvent).toHaveBeenCalledWith("close");
  });

  it("draws CodeFlow's popup and items over the kit's", async () => {
    const menu = await setup(() => {});
    const ours = new Set(classes(CONTEXT_MENU_CLASS));
    expect(classes(CONTEXT_MENU_CLASS).filter((c) => !menu.classList.contains(c))).toEqual([]);
    expect(classes(menu.className).filter((c) => !ours.has(c) && !ACCOUNTED_FOR.has(c))).toEqual([]);

    for (const [name, danger] of [["Rename", false], ["Delete", true]] as const) {
      const item = screen.getByRole("menuitem", { name });
      const itemClasses = new Set(classes(contextMenuItemClass(danger)));
      expect([...itemClasses].filter((c) => !item.classList.contains(c))).toEqual([]);
      expect(classes(item.className).filter((c) => !itemClasses.has(c) && !ACCOUNTED_FOR.has(c))).toEqual([]);
    }
  });
});
