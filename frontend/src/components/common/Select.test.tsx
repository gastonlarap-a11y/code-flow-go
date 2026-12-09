// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Select } from "./Select";

const options = [
  { value: "blank", label: "Blank diagram" },
  { value: "ai", label: "Diagram with AI…" },
];

/** Where the trigger sits in the window: jsdom lays nothing out, so the test says. */
function triggerAt(left: number, width: number) {
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
    left,
    right: left + width,
    width,
    top: 100,
    bottom: 124,
    height: 24,
    x: left,
    y: 100,
    toJSON: () => ({}),
  });
}

beforeEach(() => {
  // jsdom has no layout, so nothing to scroll: the list keeps its highlighted option in view.
  Element.prototype.scrollIntoView = () => {};
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("Select", () => {
  it("opens a list as wide as its trigger, and answers the option picked", async () => {
    triggerAt(200, 320);
    const onChange = vi.fn();
    render(<Select value="" ariaLabel="Kind" options={options} onChange={onChange} />);

    await userEvent.click(screen.getByRole("button", { name: "Kind" }));
    const list = screen.getByRole("listbox");
    expect(list.style.width).toBe("320px");
    expect(list.style.left).toBe("200px");

    await userEvent.click(screen.getByRole("option", { name: "Diagram with AI…" }));
    expect(onChange).toHaveBeenCalledWith("ai");
    expect(screen.queryByRole("listbox")).toBeNull();
  });

  // A select used as a menu: the trigger is as wide as its verb, and its options are longer.
  it("fits the list to its options when asked, never narrower than the trigger", async () => {
    triggerAt(200, 80);
    render(<Select value="" ariaLabel="New" fitOptions options={options} onChange={vi.fn()} />);

    await userEvent.click(screen.getByRole("button", { name: "New" }));
    const list = screen.getByRole("listbox");
    expect(list.style.width).toBe("max-content");
    expect(list.style.minWidth).toBe("80px");
    expect(list.style.left).toBe("200px");
    expect(list.style.right).toBe("");
  });

  it("grows a fitted list away from the window's right edge", async () => {
    triggerAt(window.innerWidth - 100, 80);
    render(<Select value="" ariaLabel="Export" fitOptions options={options} onChange={vi.fn()} />);

    await userEvent.click(screen.getByRole("button", { name: "Export" }));
    const list = screen.getByRole("listbox");
    expect(list.style.right).toBe("20px");
    expect(list.style.left).toBe("");
    expect(list.style.width).toBe("max-content");
  });
});
