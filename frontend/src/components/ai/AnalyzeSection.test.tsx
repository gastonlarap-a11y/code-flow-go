// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { Project } from "../../types/domain";

// The module that reaches Go. `reviewChanges` never settles: these tests are about whether a run
// starts, not about what it answers.
vi.mock("../../lib/ipc/commands", () => ({
  listBranches: vi.fn(),
  reviewChanges: vi.fn(),
  listWorkspaceAgents: vi.fn(),
}));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { useAiPanelStore } = await import("../../state/aiPanelStore");
const { useRepoStore } = await import("../../state/repoStore");
const { useJobsStore } = await import("../../state/jobsStore");
const { AnalyzeSection } = await import("./AnalyzeSection");

const t = translate;

const project = {
  id: "p1",
  workspace_id: "w1",
  name: "api",
  local_path: "/repos/api",
} as Project; // Only the fields the section reads; the rest of a project is not part of this.

beforeEach(() => {
  vi.clearAllMocks();
  api.listBranches.mockResolvedValue([]);
  api.listWorkspaceAgents.mockResolvedValue([]);
  api.reviewChanges.mockReturnValue(new Promise(() => {}));
  useJobsStore.setState({ byProject: {} });
  useAiPanelStore.setState({ tab: "analyze", selectedJobId: null, scope: "working", storyUrl: "", runRequested: false });
  useRepoStore.setState({
    status: {
      staged: [],
      unstaged: [{ path: "a.ts", status: "modified" }],
      untracked: [],
      conflicted: [],
      current_branch: "main",
      is_detached: false,
    },
  } as Partial<ReturnType<typeof useRepoStore.getState>>); // The section reads only `status`.
});

afterEach(() => {
  cleanup();
});

describe("AnalyzeSection", () => {
  it("opening the tab with uncommitted changes starts nothing; the button does", async () => {
    render(<AnalyzeSection project={project} />);

    const button = await screen.findByRole("button", { name: t("analyze.run") });
    expect(api.reviewChanges).not.toHaveBeenCalled();

    await userEvent.click(button);
    expect(api.reviewChanges).toHaveBeenCalledTimes(1);
  });

  it("a button that asked for a run gets exactly one", async () => {
    useAiPanelStore.getState().showAnalyze({ scope: "working", run: true });

    render(<AnalyzeSection project={project} />);

    await waitFor(() => expect(api.reviewChanges).toHaveBeenCalledTimes(1));
    expect(useAiPanelStore.getState().runRequested).toBe(false);
  });
});
