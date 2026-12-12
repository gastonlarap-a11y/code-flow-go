// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { createRef } from "react";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { TextArea } from "./TextArea";
import { TextField } from "./TextField";

afterEach(cleanup);

const classesOf = (element: Element | null) => (element?.getAttribute("class") ?? "").split(/\s+/);

describe("TextField", () => {
  it("is an <input> named by its label, and the box around it carries the look and the caller's layout", () => {
    render(
      <label>
        Branch
        <TextField look="settings" className="flex-1 font-mono" defaultValue="main" />
      </label>,
    );
    const input = screen.getByRole("textbox", { name: "Branch" });
    expect(input.tagName).toBe("INPUT");
    const box = input.closest('[data-slot="input-wrapper"]');
    expect(classesOf(box)).toEqual(expect.arrayContaining(["px-2.5", "py-1.5", "bg-transparent", "flex-1", "font-mono"]));
  });

  it("hands every other prop to the <input>: the ref, the value, the handlers and the attributes", async () => {
    const ref = createRef<HTMLInputElement>();
    const onChange = vi.fn();
    render(<TextField look="dialog" ref={ref} aria-label="Name" maxLength={4} onChange={onChange} />);
    const input = screen.getByRole("textbox", { name: "Name" });
    expect(ref.current).toBe(input);
    await userEvent.type(input, "abcdef");
    expect((input as HTMLInputElement).value).toBe("abcd");
    expect(onChange).toHaveBeenCalledTimes(4);
  });

  it("stays disabled and out of the tab order when disabled", async () => {
    render(
      <>
        <TextField look="panel" aria-label="Path" disabled />
        <TextField look="panel" aria-label="Namespace" />
      </>,
    );
    await userEvent.tab();
    expect(document.activeElement).toBe(screen.getByRole("textbox", { name: "Namespace" }));
  });
});

describe("TextArea", () => {
  it("is the <textarea> itself, with the look, the rows and the caller's class", async () => {
    const ref = createRef<HTMLTextAreaElement>();
    render(<TextArea look="compact" ref={ref} aria-label="Note" rows={3} className="resize-y" />);
    const area = screen.getByRole("textbox", { name: "Note" });
    expect(ref.current).toBe(area);
    expect(area.getAttribute("rows")).toBe("3");
    expect(classesOf(area)).toEqual(expect.arrayContaining(["font-mono", "py-1", "resize-y"]));
    await userEvent.type(area, "one{Enter}two");
    expect((area as HTMLTextAreaElement).value).toBe("one\ntwo");
  });
});
