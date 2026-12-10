// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { RepoStatusInfo } from "../../types/domain";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  getStatus: vi.fn(),
  getWorkingDiff: vi.fn(() => Promise.resolve([])),
  getStagedDiff: vi.fn(() => Promise.resolve([])),
  unstageFile: vi.fn(() => Promise.resolve()),
  stagePaths: vi.fn(() => Promise.resolve()),
  unstagePaths: vi.fn(() => Promise.resolve()),
  discardPaths: vi.fn(() => Promise.resolve()),
  generateCommitMessage: vi.fn(),
  scanStagedSecrets: vi.fn(() => Promise.resolve([])),
  setSetting: vi.fn(() => Promise.resolve()),
}));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { useRepoStore } = await import("../../state/repoStore");
const { usePreferencesStore } = await import("../../state/preferencesStore");
const { useUiStore } = await import("../../state/uiStore");
const { ChangesPanel } = await import("./ChangesPanel");

const t = translate;
const REPO = "/work/shop";

const modified = (path: string) => ({ path, status: "modified" });

/** Shown as: src/ { lib/ { c.ts }, a.ts, b.ts }, README.md — and one staged file. */
const status = {
  current_branch: "main",
  staged: [modified("x.ts")],
  unstaged: [modified("src/a.ts"), modified("src/b.ts"), modified("src/lib/c.ts")],
  untracked: [{ path: "README.md", status: "untracked" }],
  conflicted: [],
} as unknown as RepoStatusInfo; // only the lists the panel reads

/** A click with the platform's toggle modifier, whichever platform jsdom reports. */
const toggleClick = { metaKey: true, ctrlKey: true };

beforeEach(() => {
  vi.clearAllMocks();
  api.getStatus.mockResolvedValue(status);
  usePreferencesStore.setState({ changesViewMode: "tree" });
  useRepoStore.setState({ repoPath: REPO, status, workingDiff: [], stagedDiff: [], unpushedCommits: [] });
});

afterEach(() => {
  cleanup();
});

describe("ChangesPanel", () => {
  // UX-REDESIGN IV.14: one side column, switched by the view's rail.
  it("shows the list or the repository in one column, and folds it from the rail", () => {
    useUiStore.setState({ contextPanelOpen: true });
    render(<ChangesPanel />);
    const list = () => screen.queryByRole("button", { name: t("changes.stageFolder", { n: 3 }) });
    const repoButton = screen.getByRole("button", { name: t("editor.repoPanel") });
    const changesButton = screen.getByRole("button", { name: t("changes.changes") });
    expect(list()).toBeTruthy();
    expect(changesButton.getAttribute("aria-pressed")).toBe("true");

    fireEvent.click(repoButton);
    expect(list()).toBeNull();
    expect(repoButton.getAttribute("aria-pressed")).toBe("true");

    fireEvent.click(repoButton);
    expect(useUiStore.getState().contextPanelOpen).toBe(false);
    expect(api.setSetting).toHaveBeenCalledWith("layout_side_open", "false");

    fireEvent.click(changesButton);
    expect(useUiStore.getState().contextPanelOpen).toBe(true);
    expect(list()).toBeTruthy();
  });

  it("stages every file under a folder from the folder's own row", async () => {
    render(<ChangesPanel />);

    fireEvent.click(screen.getByRole("button", { name: t("changes.stageFolder", { n: 3 }) }));

    await waitFor(() =>
      expect(api.stagePaths).toHaveBeenCalledWith(REPO, ["src/lib/c.ts", "src/a.ts", "src/b.ts"]),
    );
  });

  it("asks before discarding a folder, and does nothing when the answer is no", async () => {
    confirmAction.mockResolvedValueOnce(false);
    render(<ChangesPanel />);
    const discard = screen.getByRole("button", { name: t("changes.discardFolder", { n: 3 }) });

    fireEvent.click(discard);
    await waitFor(() => expect(confirmAction).toHaveBeenCalledTimes(1));
    expect(api.discardPaths).not.toHaveBeenCalled();

    fireEvent.click(discard);
    await waitFor(() => expect(api.discardPaths).toHaveBeenCalledWith(REPO, ["src/lib/c.ts", "src/a.ts", "src/b.ts"]));
  });

  it("adds files to the selection with the toggle modifier and stages them together", async () => {
    render(<ChangesPanel />);

    fireEvent.click(screen.getByText("a.ts"));
    fireEvent.click(screen.getByText("README.md"), toggleClick);
    expect(screen.getByRole("status").textContent).toBe(t("changes.selectedCount", { n: 2 }));

    fireEvent.click(screen.getByRole("button", { name: t("changes.stageSelected", { n: 2 }) }));

    await waitFor(() => expect(api.stagePaths).toHaveBeenCalledWith(REPO, ["src/a.ts", "README.md"]));
  });

  it("selects a range with Shift in the order the tree shows, skipping a closed folder", async () => {
    render(<ChangesPanel />);
    fireEvent.click(screen.getByRole("button", { name: "lib" }));

    fireEvent.click(screen.getByText("a.ts"));
    fireEvent.click(screen.getByText("README.md"), { shiftKey: true });

    expect(screen.getByRole("status").textContent).toBe(t("changes.selectedCount", { n: 3 }));
    fireEvent.click(screen.getByRole("button", { name: t("changes.stageSelected", { n: 3 }) }));
    await waitFor(() =>
      expect(api.stagePaths).toHaveBeenCalledWith(REPO, ["src/a.ts", "src/b.ts", "README.md"]),
    );
  });

  it("shows no selection bar for a single file, and clears one on request", () => {
    render(<ChangesPanel />);

    fireEvent.click(screen.getByText("a.ts"));
    expect(screen.queryByRole("status")).toBeNull();

    fireEvent.click(screen.getByText("b.ts"), toggleClick);
    fireEvent.click(screen.getByRole("button", { name: t("changes.clearSelection") }));
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("unstages a staged rename by both of its paths, not by its display string", async () => {
    const renamed = {
      ...status,
      staged: [{ path: "src/old.ts → src/new.ts", status: "renamed" }],
    } as unknown as RepoStatusInfo; // only the lists the panel reads
    api.getStatus.mockResolvedValue(renamed);
    usePreferencesStore.setState({ changesViewMode: "list" });
    useRepoStore.setState({ status: renamed });
    render(<ChangesPanel />);

    fireEvent.click(screen.getByRole("button", { name: t("changes.unstage") }));

    await waitFor(() => expect(api.unstagePaths).toHaveBeenCalledWith(REPO, ["src/old.ts", "src/new.ts"]));
    expect(api.unstageFile).not.toHaveBeenCalled();
  });

  it("discards an unstaged rename by both of its paths after asking", async () => {
    const moved = {
      ...status,
      staged: [],
      unstaged: [{ path: "src/a.ts → lib/a.ts", status: "renamed" }],
      untracked: [],
    } as unknown as RepoStatusInfo; // only the lists the panel reads
    api.getStatus.mockResolvedValue(moved);
    usePreferencesStore.setState({ changesViewMode: "list" });
    useRepoStore.setState({ status: moved });
    render(<ChangesPanel />);

    fireEvent.click(screen.getByRole("button", { name: t("changes.discardChanges") }));

    await waitFor(() => expect(api.discardPaths).toHaveBeenCalledWith(REPO, ["src/a.ts", "lib/a.ts"]));
    expect(confirmAction).toHaveBeenCalledTimes(1);
  });

  it("unstages an ordinary staged file through the single-file command", async () => {
    render(<ChangesPanel />);

    fireEvent.click(screen.getByRole("button", { name: t("changes.unstage") }));

    await waitFor(() => expect(api.unstageFile).toHaveBeenCalledWith(REPO, "x.ts"));
    expect(api.unstagePaths).not.toHaveBeenCalled();
  });
});
