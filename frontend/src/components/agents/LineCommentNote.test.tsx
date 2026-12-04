// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { LineCommentNote } from "./LineCommentNote";

afterEach(cleanup);

describe("LineCommentNote", () => {
  it("saves what was written on Enter, and keeps Shift+Enter as a line break", async () => {
    const onSave = vi.fn();
    render(<LineCommentNote text="" editing onEdit={vi.fn()} onSave={onSave} />);

    await userEvent.type(screen.getByRole("textbox"), "Use the clock{Shift>}{Enter}{/Shift}of the store{Enter}");

    expect(onSave).toHaveBeenCalledExactlyOnceWith("Use the clock\nof the store");
  });

  it("leaves the comment as it was on Escape", async () => {
    const onSave = vi.fn();
    render(<LineCommentNote text="Rename this." editing onEdit={vi.fn()} onSave={onSave} />);

    await userEvent.type(screen.getByRole("textbox"), " And more.{Escape}");

    expect(onSave).toHaveBeenCalledExactlyOnceWith("Rename this.");
  });

  it("shows a saved comment with a way to edit it and a way to remove it", async () => {
    const onSave = vi.fn();
    const onEdit = vi.fn();
    render(<LineCommentNote text="Rename this." editing={false} onEdit={onEdit} onSave={onSave} />);

    expect(screen.getByText("Rename this.")).toBeTruthy();
    expect(screen.queryByRole("textbox")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: translate("agents.comment.edit") }));
    expect(onEdit).toHaveBeenCalledOnce();

    // Removing is saving nothing: the dialog drops a comment left blank.
    await userEvent.click(screen.getByRole("button", { name: translate("agents.comment.remove") }));
    expect(onSave).toHaveBeenCalledExactlyOnceWith("");
  });
});
