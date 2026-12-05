// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { ContextFolder, FolderContextPreview, ReviewContext } from "../../types/domain";

const docs: ContextFolder = {
  id: "f1",
  workspace_id: "w1",
  path: "/work/docs",
  purpose: "",
  writable: false,
  closing_only: false,
  enabled: true,
  created_at: "2026-12-05T00:00:00Z",
};

const account: FolderContextPreview = {
  files: [
    { path: "decisions/ADR-001.md", chars: 1200, skipped: "", cut: false },
    { path: "decisions/big.md", chars: 27000, skipped: "", cut: true },
    { path: ".env", chars: 0, skipped: "secret", cut: false },
  ],
  chars: 28300,
  limit: 29000,
};

vi.mock("../../lib/ipc/commands", () => ({
  listContextFolders: vi.fn(() => Promise.resolve([docs])),
  previewFolderContext: vi.fn(() => Promise.resolve(account)),
}));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { FolderContextSource } = await import("./FolderContextSource");

const t = translate;
const context = (fields: Partial<ReviewContext>): ReviewContext => ({
  id: "c1",
  workspace_id: "w1",
  project_id: "",
  name: "Decisions",
  content: "",
  enabled: true,
  created_at: "2026-12-05T00:00:00Z",
  folder_id: "",
  patterns: "",
  ...fields,
});

beforeEach(() => {
  vi.clearAllMocks();
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("FolderContextSource", () => {
  it("a written context asks nothing of a folder", async () => {
    render(<FolderContextSource context={context({})} onChange={() => {}} />);
    await vi.waitFor(() => expect(api.listContextFolders).toHaveBeenCalledWith("w1"));

    expect(screen.queryByText(t("settings.contextPatterns"))).toBeNull();
    expect(api.previewFolderContext).not.toHaveBeenCalled();
  });

  it("a folder-fed context shows what its patterns match, what it weighs and what is left out", async () => {
    render(<FolderContextSource context={context({ folder_id: "f1", patterns: "decisions/*.md" })} onChange={() => {}} />);

    expect(await screen.findByText("decisions/ADR-001.md")).toBeTruthy();
    expect(api.previewFolderContext).toHaveBeenCalledWith("f1", "decisions/*.md");
    expect(
      screen.getByText(t("settings.contextFolderAccount", { read: 2, total: 3, chars: (28300).toLocaleString(), limit: (29000).toLocaleString() })),
    ).toBeTruthy();
    expect(screen.getByText(t("settings.contextFolderFileSecret"))).toBeTruthy();
    expect(screen.getByText(t("settings.contextFolderFileCut", { chars: (27000).toLocaleString() }))).toBeTruthy();
  });

  it("typing a pattern hands it up with the folder it belongs to", async () => {
    const onChange = vi.fn();
    render(<FolderContextSource context={context({ folder_id: "f1" })} onChange={onChange} />);

    fireEvent.change(await screen.findByPlaceholderText("*.md"), { target: { value: "ADR-*.md" } });

    expect(onChange).toHaveBeenCalledWith({ folder_id: "f1", patterns: "ADR-*.md" });
  });

  it("says when nothing matches, and why the folder could not be read", async () => {
    api.previewFolderContext.mockResolvedValueOnce({ files: [], chars: 0, limit: 29000 });
    const { unmount } = render(<FolderContextSource context={context({ folder_id: "f1", patterns: "*.rst" })} onChange={() => {}} />);
    expect(await screen.findByText(t("settings.contextFolderNoFiles"))).toBeTruthy();
    unmount();

    api.previewFolderContext.mockRejectedValueOnce(new Error("no such folder"));
    render(<FolderContextSource context={context({ folder_id: "f1" })} onChange={() => {}} />);
    expect((await screen.findByRole("alert")).textContent).toContain("no such folder");
  });

  it("a context whose folder was removed says so and reads nothing", async () => {
    render(<FolderContextSource context={context({ folder_id: "gone" })} onChange={() => {}} />);
    await vi.waitFor(() => expect(api.listContextFolders).toHaveBeenCalled());
    await screen.findByPlaceholderText("*.md");

    expect(api.previewFolderContext).not.toHaveBeenCalled();
  });
});
