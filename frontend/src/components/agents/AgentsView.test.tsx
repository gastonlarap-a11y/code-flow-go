// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { TerminalStatus } from "../../types/domain";

// The one module that reaches Go; nothing here should. No console here has a live session, so
// xterm never loads.
vi.mock("../../lib/ipc/commands", () => ({
  closeTerminal: vi.fn(() => Promise.resolve()),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  listTerminals: vi.fn(() => Promise.resolve([])),
  listProjects: vi.fn(() => Promise.resolve([])),
  openAgentTerminal: vi.fn(() => Promise.resolve("go-new")),
  worktreeAdd: vi.fn(),
  writeTerminal: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { useAgentsStore } = await import("../../state/agentsStore");
const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { AgentsView } = await import("./AgentsView");

const t = translate;

const session = (key: string, title: string, sessionId: string | null) => ({
  key,
  title,
  presetId: "shell",
  command: "",
  cwd: `/w/${key}`,
  projectId: null,
  workspaceId: null,
  agentId: null,
  worktree: null,
  repoContext: false,
  sessionId,
});
const status = (id: string, state: TerminalStatus["state"]) =>
  ({ id, state, title: "", cwd: "/w", command: "", exit_code: null, shell_integration: false, started_at: 1, last_output_at: 0 }) as TerminalStatus;

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({ activeWorkspaceId: null });
  useAgentsStore.setState({
    sessions: [session("a", "Builder", null), session("b", "Reviewer", null)],
    statuses: {},
    layout: "auto",
    focusedKey: "a",
    maximizedKey: null,
    syncKeys: [],
  });
});

afterEach(() => {
  cleanup();
});

describe("AgentsView", () => {
  it("says what to do when there is nothing", () => {
    useAgentsStore.setState({ sessions: [] });
    render(<AgentsView />);
    expect(screen.getByText(t("agents.empty"))).toBeTruthy();
  });

  it("shows every console in the grid and offers to start the stopped ones", () => {
    render(<AgentsView />);

    expect(screen.getByRole("region", { name: "Builder" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "Reviewer" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: t("agents.startAll", { n: 2 }) }));
    expect(api.openAgentTerminal).toHaveBeenCalledWith({
      cwd: "/w/a",
      command: "",
      shellIntegration: true,
      repoContext: false,
      workspaceId: null,
      agentId: null,
    });
  });

  it("shows the consoles of the workspace in view, and goes to another's from its notification", () => {
    useWorkspaceStore.setState({ activeWorkspaceId: "flow" });
    useAgentsStore.setState({
      sessions: [
        { ...session("a", "Builder", null), workspaceId: "flow" },
        { ...session("b", "Reviewer", null), workspaceId: "other" },
        session("c", "Shell", null),
      ],
    });
    render(<AgentsView />);

    expect(screen.getByRole("region", { name: "Builder" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "Shell" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Reviewer" })).toBeNull();
    // The other workspace's stopped console is not started from here.
    expect(screen.getByRole("button", { name: t("agents.startAll", { n: 2 }) })).toBeTruthy();

    act(() => useAgentsStore.getState().focus("b"));
    expect(useWorkspaceStore.getState().activeWorkspaceId).toBe("other");
    expect(screen.getByRole("region", { name: "Reviewer" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Builder" })).toBeNull();
  });

  it("shows one console at a time in the single layout, and switches from the list", () => {
    render(<AgentsView />);
    fireEvent.click(screen.getByRole("radio", { name: t("agents.layout.single") }));

    expect(screen.queryByRole("region", { name: "Reviewer" })).toBeNull();

    const list = screen.getByRole("navigation", { name: t("agents.list") });
    fireEvent.click(within(list).getByText("Reviewer"));
    expect(screen.getByRole("region", { name: "Reviewer" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Builder" })).toBeNull();
  });

  it("lists the consoles that want the user first, and filters to them", () => {
    useAgentsStore.setState({
      sessions: [session("a", "Builder", null), session("b", "Reviewer", "go-b")],
      statuses: { "go-b": status("go-b", "attention") },
      // Single, on the stopped one, keeps the live console's terminal (and xterm) off screen.
      layout: "single",
      focusedKey: "a",
    });
    render(<AgentsView />);
    const list = screen.getByRole("navigation", { name: t("agents.list") });
    const rows = within(list).getAllByRole("button").map((b) => b.textContent);
    expect(rows[0]).toContain("Reviewer");

    expect(screen.getByRole("button", { name: t("agents.nextWaiting", { n: 1 }) })).toBeTruthy();
  });

  it("says so when the filter leaves nothing, rather than an empty list", () => {
    render(<AgentsView />);
    const list = screen.getByRole("navigation", { name: t("agents.list") });
    expect(within(list).queryByText(t("agents.noneWaiting"))).toBeNull();

    fireEvent.click(within(list).getByRole("checkbox"));
    expect(within(list).getByText(t("agents.noneWaiting"))).toBeTruthy();
  });
});
