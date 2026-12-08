// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useRepoStore } from "../../state/repoStore";
import type { AgentTask, BranchInfo, Project, TerminalStatus } from "../../types/domain";
import { HomeView } from "./HomeView";

// The stores reach Go through this module; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  pickFolder: vi.fn(() => Promise.resolve(null)),
  listChatConversations: vi.fn(() => Promise.resolve([])),
}));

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

// Only what Home reads; a console, a task and a branch carry fields that say nothing here.
const session = (key: string, projectId: string) =>
  ({ key, sessionId: `s-${key}`, projectId, title: `console ${key}` }) as AgentSession;
const task = (status: AgentTask["status"]) => ({ status }) as AgentTask;

beforeEach(() => {
  // jsdom has no Popover API; the tooltips call it.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  useUiStore.setState({ activeView: "home" });
  useWorkspaceStore.setState({
    workspaces: [],
    activeWorkspaceId: "w1",
    activeProjectId: "p1",
    recentProjectIds: [],
    projectsByWorkspace: { w1: [project("p1", "api-core"), project("p2", "web-portal")] },
  });
  useRepoStore.setState({ branches: [{ name: "feat/login", is_head: true } as BranchInfo] });
  useAgentsStore.setState({
    mode: "consoles",
    focusedKey: null,
    sessions: [session("a", "p1"), session("b", "p2")],
    statuses: {
      "s-a": { id: "s-a", state: "running" } as TerminalStatus,
      "s-b": { id: "s-b", state: "waiting_input" } as TerminalStatus,
    },
  });
  useAgentTasksStore.setState({ tasks: [task("active"), task("review"), task("done")] });
});

afterEach(cleanup);

describe("HomeView", () => {
  it("offers adding and cloning a repository once, on the recent repositories", () => {
    render(<HomeView />);
    expect(screen.getAllByRole("button", { name: t("home.addRepo") })).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: t("sidebar.cloneRepo") })).toHaveLength(1);
    expect(screen.getByRole("button", { name: t("api.newRequest") })).toBeTruthy();
  });

  it("lists the running consoles, the one waiting first, and opens the agents view on one", async () => {
    render(<HomeView />);
    const rows = screen.getAllByRole("button", { name: /console [ab]/ });
    expect(rows.map((row) => row.textContent)).toEqual([
      expect.stringContaining("console b"),
      expect.stringContaining("console a"),
    ]);

    await userEvent.click(rows[1]!);
    expect(useUiStore.getState().activeView).toBe("agents");
    expect(useAgentsStore.getState().focusedKey).toBe("a");
  });

  it("opens the board from the tasks in progress and to review", async () => {
    render(<HomeView />);
    await userEvent.click(screen.getByRole("button", { name: t("home.tasksSummary", { active: 1, review: 1 }) }));
    expect(useAgentsStore.getState().mode).toBe("board");
    expect(useUiStore.getState().activeView).toBe("agents");
  });

  it("shows the open repository's branch on its row", () => {
    render(<HomeView />);
    const row = screen.getByRole("button", { name: /^api-core/ });
    expect(row.textContent).toContain("feat/login");
    expect(screen.getByRole("button", { name: /^web-portal/ }).textContent).not.toContain("feat/login");
  });
});
