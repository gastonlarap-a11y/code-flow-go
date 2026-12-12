// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Tooltip } from "./Tooltip";
import { TOOLTIP_CLASS, TOOLTIP_POSITIONER_CLASS } from "../../lib/ui/kitControls";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

/** Rests the pointer on `element` for `ms` milliseconds. */
async function hover(element: HTMLElement, ms: number) {
  fireEvent.pointerEnter(element, { pointerType: "mouse" });
  fireEvent.mouseEnter(element);
  fireEvent.mouseMove(element);
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

const bubble = (label: string) => screen.queryByText(label);

describe("Tooltip", () => {
  it("shows after the pointer rests 300ms, not before, and hides when it leaves", async () => {
    vi.useFakeTimers();
    render(
      <Tooltip label="Fetch" shortcut="⌘⇧F">
        <button type="button">fetch</button>
      </Tooltip>,
    );
    const trigger = screen.getByRole("button", { name: "fetch" });

    await hover(trigger, 200);
    expect(bubble("Fetch")).toBeNull();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(150);
    });
    expect(bubble("Fetch")).not.toBeNull();
    expect(screen.getByText("⌘⇧F")).toBeTruthy();

    fireEvent.pointerLeave(trigger, { pointerType: "mouse" });
    fireEvent.mouseLeave(trigger);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(50);
    });
    expect(bubble("Fetch")).toBeNull();
  });

  it("is hidden from assistive tech and describes nothing: the control's own label already says it", async () => {
    vi.useFakeTimers();
    render(
      <Tooltip label="Close">
        <button type="button" aria-label="Close">
          x
        </button>
      </Tooltip>,
    );
    const trigger = screen.getByRole("button", { name: "Close" });
    await hover(trigger, 400);

    const shown = screen.getByText("Close", { selector: "[data-slot=tooltip-content]" });
    expect(shown.getAttribute("aria-hidden")).toBe("true");
    expect(trigger.hasAttribute("aria-describedby")).toBe(false);
  });

  it("never shows when disabled or without a label", async () => {
    vi.useFakeTimers();
    render(
      <>
        <Tooltip label="Never" disabled>
          <button type="button">a</button>
        </Tooltip>
        <Tooltip label="">
          <button type="button">b</button>
        </Tooltip>
      </>,
    );
    await hover(screen.getByRole("button", { name: "a" }), 400);
    await hover(screen.getByRole("button", { name: "b" }), 400);

    expect(bubble("Never")).toBeNull();
    expect(document.querySelector("[data-slot=tooltip-content]")).toBeNull();
  });

  it("keeps the child's own element and handlers: no wrapper, and its click still runs", () => {
    const onClick = vi.fn();
    const { container } = render(
      <div>
        <Tooltip label="Run">
          <button type="button" className="mine" onClick={onClick}>
            run
          </button>
        </Tooltip>
      </div>,
    );
    const trigger = screen.getByRole("button", { name: "run" });

    expect(container.firstElementChild?.firstElementChild).toBe(trigger);
    expect(trigger.className).toBe("mine");
    fireEvent.click(trigger);
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("hides on a click, and the pointer resting there does not bring it back", async () => {
    vi.useFakeTimers();
    render(
      <Tooltip label="Save">
        <button type="button">save</button>
      </Tooltip>,
    );
    const trigger = screen.getByRole("button", { name: "save" });
    await hover(trigger, 400);
    expect(bubble("Save")).not.toBeNull();

    fireEvent.click(trigger);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(600);
    });
    expect(bubble("Save")).toBeNull();
  });

  it("lets nothing of the kit's look through but what is accounted for, and sits above every layer", async () => {
    vi.useFakeTimers();
    render(
      <Tooltip label="Look">
        <button type="button">look</button>
      </Tooltip>,
    );
    await hover(screen.getByRole("button", { name: "look" }), 400);

    const popup = screen.getByText("Look", { selector: "[data-slot=tooltip-content]" });
    const own = new Set(TOOLTIP_CLASS.split(/\s+/));
    expect([...popup.classList].filter((c) => !own.has(c) && !ACCOUNTED_FOR.has(c))).toEqual([]);
    expect(popup.closest("[data-slot=tooltip-positioner]")?.classList.contains(TOOLTIP_POSITIONER_CLASS)).toBe(true);
  });
});

/** The kit's classes that stay on the bubble and change nothing on screen, each for a stated reason. */
const ACCOUNTED_FOR = new Set([
  // `transition-none` leaves nothing for a duration or an easing to time.
  "duration-(--ui-duration-fast)",
  "ease-(--ui-ease-out)",
]);
