// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import { ResizeHandle } from "./ResizeHandle";

afterEach(() => {
  cleanup();
});

describe("ResizeHandle", () => {
  it("is a focusable separator that says its size and bounds", () => {
    render(<ResizeHandle axis="x" value={300} min={200} max={600} onChange={() => {}} onCommit={() => {}} />);
    const handle = screen.getByRole("separator", { name: translate("common.resizeHandle") });

    expect(handle.getAttribute("tabindex")).toBe("0");
    expect(handle.getAttribute("aria-orientation")).toBe("vertical");
    expect(handle.getAttribute("aria-valuenow")).toBe("300");
    expect(handle.getAttribute("aria-valuemin")).toBe("200");
    expect(handle.getAttribute("aria-valuemax")).toBe("600");
  });

  it("resizes and commits from the keyboard", () => {
    const onChange = vi.fn();
    const onCommit = vi.fn();
    render(<ResizeHandle axis="y" value={240} min={120} max={480} onChange={onChange} onCommit={onCommit} />);
    const handle = screen.getByRole("separator");

    fireEvent.keyDown(handle, { key: "ArrowDown" });
    expect(onChange).toHaveBeenLastCalledWith(256);
    expect(onCommit).toHaveBeenLastCalledWith(256);

    fireEvent.keyDown(handle, { key: "ArrowLeft" });
    expect(onCommit).toHaveBeenCalledTimes(1);
  });
});
