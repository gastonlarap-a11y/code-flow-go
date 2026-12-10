// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { FileEntry } from "../../types/domain";

// jsdom lays nothing out, so the windowing would show no rows: every row is shown instead.
vi.mock("../../lib/useTreeVirtualizer", () => ({
  useTreeVirtualizer: (rows: readonly unknown[]) => ({
    getTotalSize: () => rows.length * 22,
    getVirtualItems: () => rows.map((_, index) => ({ key: index, index, start: index * 22 })),
    measureElement: () => {},
  }),
}));
vi.mock("../../lib/ipc/commands", () => ({
  listDir: vi.fn(),
  movePath: vi.fn(),
  createDir: vi.fn(),
  createFile: vi.fn(),
  renamePath: vi.fn(),
  trashPath: vi.fn(() => Promise.resolve()),
  openInDefaultApp: vi.fn(() => Promise.resolve()),
  openInVsCode: vi.fn(() => Promise.resolve()),
  revealPath: vi.fn(() => Promise.resolve()),
  getStatus: vi.fn(() => Promise.resolve(null)),
}));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { translate: t } = await import("../../state/languageStore");
const { FileTree } = await import("./FileTree");

const entry = (path: string, isDir = false): FileEntry => ({ name: path.split("/").pop()!, path, is_dir: isDir }) as FileEntry;

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  api.listDir.mockReset();
  api.listDir.mockImplementation((_repo: string, sub?: string) =>
    Promise.resolve(sub === "src" ? [entry("src/main.go")] : [entry("src", true), entry("README.md")]),
  );
  api.renamePath.mockReset();
  api.trashPath.mockClear();
  confirmAction.mockClear();
});

afterEach(() => cleanup());

const tree = (props: Partial<Parameters<typeof FileTree>[0]> = {}) =>
  render(<FileTree repoPath="/repo" selectedPath={null} onSelectFile={() => {}} changedPaths={new Map()} {...props} />);

const rowOf = async (name: string) => (await screen.findByText(name)).closest("button")!;

describe("the explorer's menu (FILE-020..022)", () => {
  it("opens on a right-click, with what a file can be asked for", async () => {
    tree();
    fireEvent.contextMenu(await rowOf("README.md"));

    const items = screen.getAllByRole("menuitem").map((item) => item.textContent);
    expect(items).toEqual([
      t("editor.menu.open"),
      t("editor.menu.openDefault"),
      t("editor.newFile"),
      t("editor.newFolder"),
      t("editor.menu.reveal"),
      t("editor.menu.terminal"),
      t("editor.menu.vscode"),
      t("editor.menu.copyPath"),
      t("editor.menu.copyRelativePath"),
      t("editor.menu.rename"),
      t("editor.menu.trash"),
    ]);
  });

  it("offers the repository's own on the empty space, with nothing to rename or trash", async () => {
    tree();
    await rowOf("README.md");
    fireEvent.contextMenu(document.querySelector("[data-cf-treeroot]")!);

    const items = screen.getAllByRole("menuitem").map((item) => item.textContent);
    expect(items).not.toContain(t("editor.menu.rename"));
    expect(items).not.toContain(t("editor.menu.trash"));
    fireEvent.click(screen.getByRole("menuitem", { name: t("editor.menu.reveal") }));
    expect(api.revealPath).toHaveBeenCalledWith("/repo", "");
  });

  it("renames in place, and the editor's tabs follow", async () => {
    api.renamePath.mockResolvedValue("GUIDE.md");
    const onPathMoved = vi.fn();
    tree({ onPathMoved });
    fireEvent.contextMenu(await rowOf("README.md"));
    fireEvent.click(screen.getByRole("menuitem", { name: t("editor.menu.rename") }));

    const field = screen.getByRole("textbox", { name: t("editor.renamePlaceholder") });
    expect((field as HTMLInputElement).value).toBe("README.md");
    fireEvent.change(field, { target: { value: "GUIDE.md" } });
    fireEvent.keyDown(field, { key: "Enter" });

    await waitFor(() => expect(onPathMoved).toHaveBeenCalledWith("README.md", "GUIDE.md"));
    expect(api.renamePath).toHaveBeenCalledWith("/repo", "README.md", "GUIDE.md");
  });

  it("sends a folder to the trash once confirmed, and the editor closes what it had of it", async () => {
    const onPathDeleted = vi.fn();
    tree({ onPathDeleted });
    fireEvent.contextMenu(await rowOf("src"));
    fireEvent.click(screen.getByRole("menuitem", { name: t("editor.menu.trash") }));

    await waitFor(() => expect(onPathDeleted).toHaveBeenCalledWith("src"));
    expect(confirmAction).toHaveBeenCalledWith(t("editor.trashConfirmDir", { name: "src" }), true, t("editor.trashConfirmLabel"));
    expect(api.trashPath).toHaveBeenCalledWith("/repo", "src");
  });

  it("leaves it where it is when the question is answered no", async () => {
    confirmAction.mockResolvedValueOnce(false);
    const onPathDeleted = vi.fn();
    tree({ onPathDeleted });
    fireEvent.contextMenu(await rowOf("README.md"));
    fireEvent.click(screen.getByRole("menuitem", { name: t("editor.menu.trash") }));

    await waitFor(() => expect(confirmAction).toHaveBeenCalled());
    expect(api.trashPath).not.toHaveBeenCalled();
    expect(onPathDeleted).not.toHaveBeenCalled();
  });

  it("is reached from the keyboard too", async () => {
    tree();
    fireEvent.keyDown(await rowOf("README.md"), { key: "F10", shiftKey: true });
    expect(screen.getByRole("menu")).toBeTruthy();
  });
});
