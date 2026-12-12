// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Checkbox } from "./Checkbox";

afterEach(cleanup);

function labelled(props: Partial<Parameters<typeof Checkbox>[0]> = {}) {
  const onChange = vi.fn();
  render(
    <label>
      <Checkbox checked={false} onChange={onChange} {...props} />
      <span>Fetch on open</span>
    </label>,
  );
  return { onChange, box: screen.getByRole("checkbox", { name: "Fetch on open" }) };
}

describe("Checkbox", () => {
  it("is named by the label that wraps it", () => {
    const { box } = labelled({ checked: true });
    expect(box.getAttribute("aria-checked")).toBe("true");
  });

  it("reports the next state when the box is clicked", async () => {
    const { onChange, box } = labelled();
    await userEvent.click(box);
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("toggles from the label text too", async () => {
    const { onChange } = labelled({ checked: true });
    await userEvent.click(screen.getByText("Fetch on open"));
    expect(onChange).toHaveBeenCalledWith(false);
  });

  it("toggles with Space once focused from the keyboard", async () => {
    const { onChange, box } = labelled();
    await userEvent.tab();
    expect(document.activeElement).toBe(box);
    await userEvent.keyboard(" ");
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("does nothing while disabled", async () => {
    const { onChange, box } = labelled({ disabled: true });
    await userEvent.click(box);
    expect(onChange).not.toHaveBeenCalled();
    expect(box.getAttribute("aria-disabled")).toBe("true");
  });

  it("is drawn as CodeFlow's box, not the kit's", () => {
    const { box } = labelled({ className: "mt-1" });
    const classes = box.className.split(/\s+/);
    for (const own of ["inline-flex", "size-4", "rounded-[4px]", "border-[var(--cf-border)]", "bg-transparent", "data-checked:bg-[var(--cf-accent)]", "data-disabled:opacity-40", "mt-1"]) {
      expect(classes).toContain(own);
    }
    for (const kit of ["flex", "size-5", "rounded-(--ui-radius-sm)", "border-border-strong", "bg-surface", "data-checked:bg-accent", "data-checked:text-accent-fg", "data-disabled:opacity-50"]) {
      expect(classes).not.toContain(kit);
    }
  });
});
