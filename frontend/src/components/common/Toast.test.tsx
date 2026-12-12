// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ToastContainer } from "./Toast";
import { TOAST_CLASS, TOAST_CONTENT_CLASS, TOAST_MESSAGE_CLASS, TOAST_VIEWPORT_CLASS } from "../../lib/ui/kitControls";
import { pushErrorToast, toastManager, useToastStore } from "../../state/toastStore";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const push = (message: string, type?: "error" | "success" | "info") =>
  act(() => useToastStore.getState().pushToast(message, type));

/**
 * The toast showing `message`: Base UI's root, the element carrying the toast's role. An error's text
 * is also in a visually hidden `alert` beside the viewport — what announces it — so the toast is the
 * one match inside `[data-slot=toast]`.
 */
const toastOf = (message: string) => {
  const root = screen
    .getAllByText(message)
    .map((el) => el.closest("[data-slot=toast]"))
    .find((el) => el instanceof HTMLElement);
  if (!(root instanceof HTMLElement)) throw new Error(`no toast shows "${message}"`);
  return root;
};

/** The hidden `alert` Base UI announces an error through. */
const alertOf = (message: string) =>
  screen.getAllByRole("alert").find((el) => el.textContent?.includes(message)) ?? null;

describe("ToastContainer", () => {
  it("shows an error with its message, a copy button and a close button, and closes it", async () => {
    render(<ToastContainer />);
    push("Push rejected: the remote has new commits");

    const toast = toastOf("Push rejected: the remote has new commits");
    // An error is high priority: Base UI announces it through an `alert` and names the toast an
    // `alertdialog`; anything else is a `dialog` announced by the viewport's polite live region.
    expect(toast.getAttribute("role")).toBe("alertdialog");
    expect(alertOf("Push rejected: the remote has new commits")).not.toBeNull();
    expect(toast.style.borderLeftColor).toBe("var(--cf-danger)");
    expect(toast.style.borderLeftWidth).toBe("3px");
    expect(screen.getByRole("button", { name: "Copy", hidden: true })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Close", hidden: true }));
    await waitFor(() => expect(screen.queryByText("Push rejected: the remote has new commits")).toBeNull());
  });

  it("offers no copy on a success or an info note, and colours each by its type", () => {
    render(<ToastContainer />);
    push("Connected to GitHub", "success");
    push("Fetching origin…", "info");

    expect(toastOf("Connected to GitHub").getAttribute("role")).toBe("dialog");
    expect(toastOf("Connected to GitHub").style.borderLeftColor).toBe("var(--cf-success)");
    expect(toastOf("Fetching origin…").style.borderLeftColor).toBe("var(--cf-info)");
    expect(screen.queryByRole("button", { name: "Copy", hidden: true })).toBeNull();
  });

  it("keeps every toast up, oldest first, not only the newest three", () => {
    render(<ToastContainer />);
    for (const n of [1, 2, 3, 4, 5]) push(`Toast ${n}`, "info");

    const order = [...document.querySelectorAll("[data-slot=toast-description]")].map((el) => el.textContent);
    expect(order).toEqual(["Toast 1", "Toast 2", "Toast 3", "Toast 4", "Toast 5"]);
    for (const n of [1, 2, 3, 4, 5]) {
      expect(toastOf(`Toast ${n}`).hasAttribute("inert")).toBe(false);
      expect(toastOf(`Toast ${n}`).hasAttribute("data-limited")).toBe(false);
    }
  });

  it("shows a toast raised before it mounted", async () => {
    act(() => pushErrorToast("Raised during start-up"));
    render(<ToastContainer />);

    await waitFor(() => expect(toastOf("Raised during start-up")).toBeTruthy());
  });

  it("closes a toast through the store, as callers dismiss one", async () => {
    render(<ToastContainer />);
    const id = "known-id";
    act(() => {
      toastManager.add({ id, description: "Dismiss me", type: "info", timeout: 0 });
    });
    expect(screen.getByText("Dismiss me")).toBeTruthy();

    act(() => useToastStore.getState().dismissToast(id));
    await waitFor(() => expect(screen.queryByText("Dismiss me")).toBeNull());
  });

  it("lets a toast go after five seconds", async () => {
    vi.useFakeTimers();
    render(<ToastContainer />);
    push("Short-lived", "success");
    expect(screen.getByText("Short-lived")).toBeTruthy();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(4900);
    });
    expect(screen.queryByText("Short-lived")).not.toBeNull();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(screen.queryByText("Short-lived")).toBeNull();
  });

  it("renders in its own place in the tree, not at the end of <body>", () => {
    const { container } = render(
      <div>
        <ToastContainer />
        <p>after</p>
      </div>,
    );
    push("Where am I", "info");

    const viewport = container.querySelector("[data-slot=toast-viewport]");
    expect(viewport).not.toBeNull();
    expect(viewport?.contains(screen.getByText("Where am I"))).toBe(true);
  });

  it("lets nothing of the kit's look through but what is accounted for", () => {
    render(<ToastContainer />);
    push("Classes", "error");

    const toast = toastOf("Classes");
    const content = toast.querySelector("[data-slot=toast-content]");
    const message = toast.querySelector("[data-slot=toast-description]");
    const viewport = toast.closest("[data-slot=toast-viewport]");
    const leftover = (el: Element | null, ours: string) => {
      const own = new Set(ours.split(/\s+/));
      return [...(el?.classList ?? [])].filter((c) => !own.has(c) && !ACCOUNTED_FOR.has(c));
    };

    expect(leftover(viewport, TOAST_VIEWPORT_CLASS)).toEqual([]);
    expect(leftover(toast, TOAST_CLASS)).toEqual([]);
    expect(leftover(content, TOAST_CONTENT_CLASS)).toEqual([]);
    expect(leftover(message, TOAST_MESSAGE_CLASS)).toEqual([]);
  });
});

/** The kit's classes that stay on a toast and change nothing on screen, each for a stated reason. */
const ACCOUNTED_FOR = new Set([
  // CodeFlow's toast had these very classes.
  "flex",
  "border",
  // Nothing inside a toast is positioned against it.
  "relative",
  // A single child, `ToastContent`, which fills the width either way.
  "flex-col",
  // `transition-none` leaves nothing for a duration or an easing to time.
  "duration-(--ui-duration-base)",
  "ease-(--ui-ease-out)",
  // CodeFlow is never right-to-left.
  "rtl:data-starting-style:-translate-x-full",
]);
