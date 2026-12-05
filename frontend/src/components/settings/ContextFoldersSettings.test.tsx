// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { ContextFolder } from "../../types/domain";

const docs: ContextFolder = {
  id: "f1",
  workspace_id: "w1",
  path: "/work/docs",
  purpose: "Architecture",
  writable: false,
  closing_only: false,
  enabled: true,
  created_at: "2026-12-05T00:00:00Z",
};

vi.mock("../../lib/ipc/commands", () => ({
  listContextFolders: vi.fn(() => Promise.resolve([docs])),
  upsertContextFolder: vi.fn(() => Promise.resolve(docs)),
  deleteContextFolder: vi.fn(() => Promise.resolve(null)),
  pickFolder: vi.fn(() => Promise.resolve("/work/notes")),
}));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { ContextFoldersSettings } = await import("./ContextFoldersSettings");

const t = translate;
// The path is on the page twice: in its row and in the tooltip that shows it whole.
const listed = () => screen.findByText("/work/docs", { selector: "span.font-mono" });

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({ activeWorkspaceId: "w1" });
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("ContextFoldersSettings", () => {
  it("lists the workspace's folders and says their contents reach the AI engine", async () => {
    render(<ContextFoldersSettings />);

    expect(await listed()).toBeTruthy();
    expect(api.listContextFolders).toHaveBeenCalledWith("w1");
    expect(screen.getByText(t("settings.contextFoldersPrivacy"))).toBeTruthy();
    expect((screen.getByLabelText(t("settings.contextFolderPurpose")) as HTMLTextAreaElement).value).toBe("Architecture"); // a textarea by its label
  });

  it("adds the picked folder read-only and on", async () => {
    render(<ContextFoldersSettings />);
    await listed();

    await userEvent.click(screen.getByRole("button", { name: t("settings.contextFolderAdd") }));

    await vi.waitFor(() =>
      expect(api.upsertContextFolder).toHaveBeenCalledWith(undefined, {
        workspace_id: "w1",
        path: "/work/notes",
        purpose: "",
        writable: false,
        closing_only: false,
        enabled: true,
      }),
    );
  });

  // WS-013: who may change a folder is one choice of three.
  it("keeps a folder for a pipeline's closing step, or opens it to every agent", async () => {
    Element.prototype.scrollIntoView = () => {};
    render(<ContextFoldersSettings />);
    await listed();
    const mode = () => {
      const found = screen.getAllByRole("button").find((button) => button.getAttribute("aria-haspopup") === "listbox");
      if (!found) throw new Error("no select on screen");
      return found;
    };
    expect(mode().textContent).toContain(t("settings.contextFolderWriteNever"));

    await userEvent.click(mode());
    await userEvent.click(screen.getByRole("option", { name: t("settings.contextFolderWriteClosing") }));
    await vi.waitFor(() => expect(api.upsertContextFolder).toHaveBeenLastCalledWith("f1", { ...docs, writable: true, closing_only: true }));

    await userEvent.click(mode());
    await userEvent.click(screen.getByRole("option", { name: t("settings.contextFolderWriteAlways") }));
    await vi.waitFor(() => expect(api.upsertContextFolder).toHaveBeenLastCalledWith("f1", { ...docs, writable: true, closing_only: false }));
  });

  it("adds nothing when the picker is cancelled", async () => {
    api.pickFolder.mockResolvedValueOnce(null);
    render(<ContextFoldersSettings />);
    await listed();

    await userEvent.click(screen.getByRole("button", { name: t("settings.contextFolderAdd") }));

    expect(api.upsertContextFolder).not.toHaveBeenCalled();
  });

  it("saves the purpose when its field is left, and only if it changed", async () => {
    render(<ContextFoldersSettings />);
    const purpose = await screen.findByLabelText(t("settings.contextFolderPurpose"));

    await userEvent.click(purpose);
    await userEvent.tab();
    expect(api.upsertContextFolder).not.toHaveBeenCalled();

    await userEvent.type(purpose, " notes");
    await userEvent.tab();
    await vi.waitFor(() => expect(api.upsertContextFolder).toHaveBeenCalledWith("f1", { ...docs, purpose: "Architecture notes" }));
  });

  it("shows why a folder was refused", async () => {
    api.upsertContextFolder.mockRejectedValueOnce(new Error("that folder holds credentials and cannot be handed to an agent"));
    render(<ContextFoldersSettings />);
    await listed();

    await userEvent.click(screen.getByRole("button", { name: t("settings.contextFolderAdd") }));

    expect((await screen.findByRole("alert")).textContent).toContain("holds credentials");
  });

  it("removes a folder only after the person confirms", async () => {
    confirmAction.mockResolvedValueOnce(false);
    render(<ContextFoldersSettings />);
    await listed();
    const remove = screen.getByRole("button", { name: t("settings.contextFolderRemove") });

    await userEvent.click(remove);
    expect(api.deleteContextFolder).not.toHaveBeenCalled();

    await userEvent.click(remove);
    await vi.waitFor(() => expect(api.deleteContextFolder).toHaveBeenCalledWith("f1"));
  });
});
