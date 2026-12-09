// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { Project, PullRequestSummary, ReviewRunSummary } from "../../types/domain";

// The modules that reach Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  listReviewRuns: vi.fn(),
  getReviewRun: vi.fn(),
  deleteReviewRun: vi.fn(),
  deleteReviewRunsForPr: vi.fn(),
  exportReviewRuns: vi.fn(),
  markReviewFinding: vi.fn(),
  purgeWorkspaceReviewRuns: vi.fn(),
  listPullRequests: vi.fn(),
}));
vi.mock("../../lib/bridge/dialog", () => ({ open: vi.fn() }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { useUiStore } = await import("../../state/uiStore");
const { useAiPanelStore } = await import("../../state/aiPanelStore");
const { usePrStore } = await import("../../state/prStore");
const { ReviewsView } = await import("./ReviewsView");
const { ReviewMemoriesSettings } = await import("../settings/ReviewMemoriesSettings");

const t = translate;

function project(id: string, name: string): Project {
  return {
    id,
    workspace_id: "w1",
    name,
    local_path: `/repos/${name}`,
    remote_url: null,
    color: "#000",
    icon: "",
    ado_org: null,
    ado_project: null,
    ado_repo_id: null,
    github_owner: null,
    github_repo: null,
    github_host: null,
    sort_order: 0,
    created_at: "",
    fetch_on_open: null,
  };
}

function pr(id: number, status: PullRequestSummary["status"]): PullRequestSummary {
  return {
    id,
    title: `PR title ${id}`,
    description: "",
    status,
    source_branch: "feature",
    target_branch: "main",
    author: "a",
    created_at: "",
    url: `https://example.com/pr/${id}`,
    provider: "github",
  };
}

function run(id: string, projectId: string, projectName: string, prId: number): ReviewRunSummary {
  return {
    id,
    project_id: projectId,
    project_name: projectName,
    pr_id: prId,
    pr_title: `PR ${prId}`,
    iter: 1,
    level: "standard",
    findings_count: 2,
    created_at: "2026-12-01T10:00:00",
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  useWorkspaceStore.setState({
    activeWorkspaceId: "w1",
    activeProjectId: "p1",
    projectsByWorkspace: { w1: [project("p1", "api-core"), project("p2", "web")] },
  });
  useUiStore.setState({ aiPanelOpen: false, prLinkModalOpen: false });
  useAiPanelStore.setState({ tab: "chat", runRequested: false });
  usePrStore.setState({ selectedPr: null, prsByProject: {}, loadingProjectId: null, loadErrorByProject: {} });
  api.listReviewRuns.mockResolvedValue([run("r1", "p1", "api-core", 7), run("r2", "p2", "web", 9)]);
});

afterEach(() => {
  cleanup();
});

describe("ReviewsView", () => {
  it("lists only the open repository's reviews, without the workspace-wide actions", async () => {
    render(<ReviewsView />);

    expect(await screen.findByText("PR 7")).toBeTruthy();
    expect(screen.queryByText("PR 9")).toBeNull();
    expect(screen.getByText(t("review.historyHint", { n: 1 }))).toBeTruthy();
    expect(screen.queryByRole("button", { name: t("settings.memoryPurge") })).toBeNull();
    expect(screen.queryByRole("button", { name: t("settings.memoryExportAll") })).toBeNull();
  });

  it("with no PR picked, the PR button asks for a link instead of opening a disabled tab", async () => {
    render(<ReviewsView />);

    expect(screen.queryByRole("button", { name: t("review.reviewPr") })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: t("prLink.menuItem") }));
    expect(useUiStore.getState().prLinkModalOpen).toBe(true);
    expect(useAiPanelStore.getState().tab).toBe("chat");
  });

  it("with a PR picked, opens its review; Analyze asks for a run", async () => {
    usePrStore.setState({ selectedPr: pr(12, "open") });
    render(<ReviewsView />);

    await userEvent.click(screen.getByRole("button", { name: t("review.reviewPr") }));
    expect(useUiStore.getState().aiPanelOpen).toBe(true);
    expect(useAiPanelStore.getState().tab).toBe("pr");

    await userEvent.click(screen.getByRole("button", { name: t("review.analyze") }));
    expect(useAiPanelStore.getState().tab).toBe("analyze");
    expect(useAiPanelStore.getState().runRequested).toBe(true);
  });

  it("lists the open and draft PRs of a linked repository, and picking one opens its review", async () => {
    useWorkspaceStore.setState({
      projectsByWorkspace: { w1: [{ ...project("p1", "api-core"), github_owner: "o", github_repo: "api-core" }] },
    });
    api.listPullRequests.mockResolvedValue([pr(3, "open"), pr(4, "merged"), pr(5, "draft")]);
    render(<ReviewsView />);

    await userEvent.click(await screen.findByRole("button", { name: /PR title 3/ }));
    expect(screen.getByRole("button", { name: /PR title 5/ })).toBeTruthy();
    expect(screen.queryByText("PR title 4")).toBeNull();
    expect(usePrStore.getState().selectedPr?.id).toBe(3);
    expect(useAiPanelStore.getState().tab).toBe("pr");
    expect(useUiStore.getState().aiPanelOpen).toBe(true);
    expect(api.listPullRequests).toHaveBeenCalledTimes(1);
  });

  it("says why there is no list for a repository not linked to a host", () => {
    render(<ReviewsView />);

    expect(screen.getByText(t("review.notLinked"))).toBeTruthy();
    expect(api.listPullRequests).not.toHaveBeenCalled();
  });
});

describe("ReviewMemoriesSettings without a project", () => {
  it("still lists the whole workspace, with export and purge", async () => {
    render(<ReviewMemoriesSettings />);

    expect(await screen.findByText("PR 7")).toBeTruthy();
    expect(screen.getByText("PR 9")).toBeTruthy();
    expect(screen.getByRole("button", { name: t("settings.memoryPurge") })).toBeTruthy();
  });
});
