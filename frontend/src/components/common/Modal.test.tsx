// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import { Modal } from "./Modal";

afterEach(cleanup);

const viewport = () => {
  const el = screen.getByRole("dialog").closest("[data-slot=dialog-viewport]");
  if (!(el instanceof HTMLElement)) throw new Error("the dialog has no viewport");
  return el;
};

describe("Modal", () => {
  it("is a modal dialog named by its heading, with a labelled close button", async () => {
    const onClose = vi.fn();
    render(
      <Modal titleText="Rename the collection" onClose={onClose}>
        body
      </Modal>,
    );
    const dialog = await screen.findByRole("dialog", { name: "Rename the collection" });
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: translate("common.close") }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  // Rendered where it is declared, not at the end of <body>: it stacks among its neighbours as the
  // inline overlay it always was, so the toasts that come later in the document stay above it.
  it("renders its dialog in its own place in the tree", async () => {
    render(
      <div data-testid="parent">
        <Modal titleText="In place" onClose={() => {}}>
          body
        </Modal>
      </div>,
    );
    const dialog = await screen.findByRole("dialog");
    expect(screen.getByTestId("parent").contains(dialog)).toBe(true);
  });

  it("closes on Escape, unless something inside already took it", async () => {
    const onClose = vi.fn();
    render(
      <Modal titleText="Escape" onClose={onClose}>
        <input
          aria-label="Field"
          onKeyDown={(event) => {
            if (event.key === "Escape") event.preventDefault();
          }}
        />
      </Modal>,
    );
    const field = await screen.findByRole("textbox", { name: "Field" });
    fireEvent.keyDown(field, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it("closes on a click on the scrim, not on a click inside, and keeps its clicks to itself", async () => {
    const onClose = vi.fn();
    const outer = vi.fn();
    render(
      // A row that renders a modal must not see the modal's clicks as its own.
      <div onClick={outer}>
        <Modal titleText="Scrim" onClose={onClose}>
          <p>inside</p>
        </Modal>
      </div>,
    );
    fireEvent.click(await screen.findByText("inside"));
    expect(onClose).not.toHaveBeenCalled();
    expect(outer).not.toHaveBeenCalled();
    const scrim = viewport();
    fireEvent.pointerDown(scrim);
    fireEvent.mouseDown(scrim);
    fireEvent.pointerUp(scrim);
    fireEvent.mouseUp(scrim);
    fireEvent.click(scrim);
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("while not dismissible, has no close button and ignores Escape and the scrim", async () => {
    const onClose = vi.fn();
    render(
      <Modal titleText="Cloning" dismissible={false} onClose={onClose}>
        <button type="button">Stop</button>
      </Modal>,
    );
    await screen.findByRole("dialog");
    expect(screen.queryByRole("button", { name: translate("common.close") })).toBeNull();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    const scrim = viewport();
    fireEvent.pointerDown(scrim);
    fireEvent.mouseDown(scrim);
    fireEvent.click(scrim);
    // Base UI dismisses on a later tick; give it one before asserting nothing happened.
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(onClose).not.toHaveBeenCalled();
  });

  // The webview reports a file drop only over an element carrying this attribute, and the one modal
  // that wants it has always accepted a drop anywhere over the window.
  it("marks the whole window as a file drop target when asked", async () => {
    const { rerender } = render(
      <Modal titleText="Import" onClose={() => {}}>
        body
      </Modal>,
    );
    await screen.findByRole("dialog");
    expect(viewport().hasAttribute("data-file-drop-target")).toBe(false);
    rerender(
      <Modal titleText="Import" fileDropTarget onClose={() => {}}>
        body
      </Modal>,
    );
    expect(viewport().hasAttribute("data-file-drop-target")).toBe(true);
  });

  it("leaves focus in an autofocused field, and gives it back to the opener on closing", async () => {
    const opener = document.createElement("button");
    document.body.append(opener);
    opener.focus();
    const { unmount } = render(
      <Modal titleText="Focus" onClose={() => {}}>
        {/* eslint-disable-next-line jsx-a11y/no-autofocus -- the case under test */}
        <input aria-label="Name" autoFocus />
      </Modal>,
    );
    const field = await screen.findByRole("textbox", { name: "Name" });
    await waitFor(() => expect(document.activeElement).toBe(field));
    unmount();
    await waitFor(() => expect(document.activeElement).toBe(opener));
    opener.remove();
  });
});
