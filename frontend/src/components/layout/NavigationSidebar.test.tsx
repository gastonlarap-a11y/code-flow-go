// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import type { Project, TerminalStatus } from "../../types/domain";
import { NavigationSidebar } from "./NavigationSidebar";

// The stores reach Go through this module — picking a project records it as the last one opened —
// and nothing here should, so every call it would make is a stub.
vi.mock("../../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  pickFolder: vi.fn(() => Promise.resolve(null)),
  revealInFileManager: vi.fn(() => Promise.resolve()),
  openInVsCode: vi.fn(() => Promise.resolve()),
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

const apiCore = project("p1", "api-core");
const webPortal = project("p2", "web-portal");

function openWorkspace(activeProjectId: string | null) {
  useWorkspaceStore.setState({
    workspaces: [],
    activeWorkspaceId: "w1",
    activeProjectId,
    projectsByWorkspace: { w1: [apiCore, webPortal], w2: [project("p9", "elsewhere")] },
  });
}

/** A console of `projectId` whose agent finished its turn and is waiting for the person. */
function waitingConsole(key: string, projectId: string | null) {
  // Only what the count reads; a console carries a dozen fields that say nothing here.
  const session = { key, sessionId: `go-${key}`, projectId } as AgentSession;
  const status = { id: `go-${key}`, state: "waiting_input" } as TerminalStatus;
  useAgentsStore.setState((s) => ({
    sessions: [...s.sessions, session],
    statuses: { ...s.statuses, [status.id]: status },
  }));
}

beforeEach(() => {
  useUiStore.setState({ activeView: "home" });
  useAgentsStore.setState({ sessions: [], statuses: {} });
  // jsdom has no Popover API; the tooltips and the row menus call it.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("NavigationSidebar", () => {
  it("lists the active workspace's repositories between Home and the tools", () => {
    openWorkspace("p1");
    render(<NavigationSidebar />);

    const projects = screen.getByRole("group", { name: t("sidebar.projects") });
    expect(within(projects).getByRole("button", { name: "api-core" })).toBeTruthy();
    expect(within(projects).getByRole("button", { name: "web-portal" })).toBeTruthy();
    // Another workspace's repository is not this list's.
    expect(screen.queryByRole("button", { name: "elsewhere" })).toBeNull();

    const tools = screen.getByRole("group", { name: t("nav.groupTools") });
    for (const key of ["nav.module.agents", "nav.module.api", "nav.module.dbconnections"] as const) {
      expect(within(tools).getByRole("button", { name: t(key) })).toBeTruthy();
    }
    expect(screen.getByRole("button", { name: t("home.title") })).toBeTruthy();
  });

  it("leaves the repository's own sections to the row above the view", () => {
    openWorkspace("p1");
    render(<NavigationSidebar />);

    for (const key of ["nav.module.graph", "nav.module.changes", "nav.module.editor", "nav.module.dbml"] as const) {
      expect(screen.queryByRole("button", { name: t(key) })).toBeNull();
    }
  });

  it("switches repository without leaving the view it was picked from", async () => {
    openWorkspace("p1");
    useUiStore.setState({ activeView: "agents" });
    render(<NavigationSidebar />);

    await userEvent.click(screen.getByRole("button", { name: "web-portal" }));

    expect(useWorkspaceStore.getState().activeProjectId).toBe("p2");
    expect(useUiStore.getState().activeView).toBe("agents");
    expect(screen.getByRole("button", { name: "web-portal" }).getAttribute("aria-current")).toBe("true");
    expect(screen.getByRole("button", { name: "api-core" }).getAttribute("aria-current")).toBeNull();
    // The view on screen keeps its own mark, apart from the repository's.
    expect(screen.getByRole("button", { name: t("nav.module.agents") }).getAttribute("aria-current")).toBe("page");
  });

  it("opens the repository picked on Home, which is the screen for choosing one", async () => {
    openWorkspace(null);
    render(<NavigationSidebar />);

    await userEvent.click(screen.getByRole("button", { name: "api-core" }));

    expect(useWorkspaceStore.getState().activeProjectId).toBe("p1");
    expect(useUiStore.getState().activeView).toBe("graph");
  });

  it("says which repository has consoles waiting, in its name and beside it", () => {
    openWorkspace("p1");
    waitingConsole("a", "p2");
    waitingConsole("b", "p2");
    // In a context folder: it belongs to no repository, and still counts on Agents.
    waitingConsole("c", null);
    render(<NavigationSidebar />);

    const waiting = screen.getByRole("button", {
      name: t("nav.projectWaiting", { project: "web-portal", count: 2 }),
    });
    expect(within(waiting).getByText("2")).toBeTruthy();
    expect(screen.getByRole("button", { name: "api-core" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: t("nav.moduleWithBadge", { module: t("nav.module.agents"), count: 3 }) }),
    ).toBeTruthy();
  });

  it("keeps the tools usable with no repository open", async () => {
    openWorkspace(null);
    render(<NavigationSidebar />);

    const dbConnections = screen.getByRole("button", { name: t("nav.module.dbconnections") }) as HTMLButtonElement;
    expect(dbConnections.disabled).toBe(false);
    await userEvent.click(dbConnections);
    expect(useUiStore.getState().activeView).toBe("dbconnections");
  });

  it("offers adding and cloning only once there is a workspace to put the repository in", () => {
    useWorkspaceStore.setState({ workspaces: [], activeWorkspaceId: null, activeProjectId: null, projectsByWorkspace: {} });
    render(<NavigationSidebar />);

    const button = (key: Parameters<typeof t>[0]) => screen.getByRole("button", { name: t(key) }) as HTMLButtonElement;
    expect(button("sidebar.addProject").disabled).toBe(true);
    expect(button("sidebar.cloneRepo").disabled).toBe(true);
    expect(screen.getByText(t("sidebar.noProjects"))).toBeTruthy();
  });
});
