// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Select } from "./Select";
import { openSelect } from "./selectTesting";

const options = [
  { value: "blank", label: "Blank diagram" },
  { value: "ai", label: "Diagram with AI…" },
];

beforeEach(() => {
  // jsdom has no layout, so nothing to scroll: the list keeps its chosen option in view.
  Element.prototype.scrollIntoView = () => {};
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

/** The open list's positioner: where Base UI says it put the list. */
function positioner(): HTMLElement {
  const found = screen.getByRole("listbox").closest<HTMLElement>('[data-slot="select-positioner"]');
  if (!found) throw new Error("the list is not inside the select positioner");
  return found;
}

/** The surface around the list, which carries the width classes. */
function popup(): HTMLElement {
  const found = screen.getByRole("listbox").closest<HTMLElement>('[data-slot="select-content"]');
  if (!found) throw new Error("the list is not inside the select popup");
  return found;
}

describe("Select", () => {
  it("opens a list below its trigger, as wide as it, and answers the option picked", async () => {
    const onChange = vi.fn();
    render(<Select value="" ariaLabel="Kind" options={options} onChange={onChange} />);

    await openSelect(screen.getByRole("combobox", { name: "Kind" }));
    // Beside the trigger, not over it: Base UI marks the item-aligned mode with `data-side="none"`.
    // Which side jsdom cannot say — its window measures 0×0 — so the placement itself is measured
    // in a browser (dev-harness `select.mjs`).
    expect(positioner().getAttribute("data-side")).not.toBe("none");
    expect(popup().className).toContain("w-(--anchor-width)");

    await userEvent.click(screen.getByRole("option", { name: "Diagram with AI…" }));
    expect(onChange).toHaveBeenCalledWith("ai");
    await waitFor(() => expect(screen.queryByRole("listbox")).toBeNull());
  });

  it("shows the label of the option chosen, and the placeholder for a value no option has", () => {
    render(<Select value="ai" ariaLabel="Kind" options={options} onChange={vi.fn()} />);
    expect(screen.getByRole("combobox", { name: "Kind" }).textContent).toBe("Diagram with AI…");

    cleanup();
    render(<Select value="gone" ariaLabel="Kind" placeholder="Choose one" options={options} onChange={vi.fn()} />);
    expect(screen.getByRole("combobox", { name: "Kind" }).textContent).toBe("Choose one");
  });

  it("heads each group with its label, and offers no disabled option", async () => {
    const onChange = vi.fn();
    render(
      <Select
        value="eu"
        ariaLabel="Region"
        onChange={onChange}
        options={[
          { label: "Europe", options: [{ value: "eu", label: "Ireland" }, { value: "de", label: "Frankfurt", disabled: true }] },
          { label: "Americas", options: [{ value: "us", label: "Virginia" }] },
        ]}
      />,
    );
    await openSelect(screen.getByRole("combobox", { name: "Region" }));
    expect(screen.getByRole("group", { name: "Europe" })).toBeTruthy();
    expect(screen.getByRole("group", { name: "Americas" })).toBeTruthy();
    expect(screen.getByRole("option", { name: "Frankfurt" }).getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByRole("option", { name: "Ireland" }).getAttribute("aria-selected")).toBe("true");
  });

  // A select used as a menu: the trigger is as wide as its verb, and its options are longer.
  it("fits the list to its options when asked, never narrower than the trigger", async () => {
    render(<Select value="" ariaLabel="New" fitOptions options={options} onChange={vi.fn()} />);

    await openSelect(screen.getByRole("combobox", { name: "New" }));
    expect(popup().className).toContain("w-max");
    // The kit's own floor: never narrower than the trigger.
    expect(popup().className).toContain("min-w-[var(--anchor-width)]");
  });
});
