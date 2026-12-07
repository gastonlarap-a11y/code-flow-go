// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { AgentTask } from "../../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(() => Promise.resolve([])),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../../lib/bridge/host";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { CONSOLE_STARTING_MS, draftTask } from "../../lib/agents/tasks";
import { TaskBoard } from "./TaskBoard";

const inConsole: AgentTask = { ...draftTask("w1", null), id: "t1", title: "Validate the iteration", status: "active", console_key: "k1" };
const session: AgentSession = {
  key: "k1", sessionId: "go-1", title: "Validate", presetId: "claude", command: "claude", cwd: "/w", projectId: null,
  worktree: null, repoContext: true, workspaceId: "w1", agentId: null,
};

/** The column a card sits in, by the column's heading. */
const column = (name: string) => {
  const heading = screen.getByText(name);
  const section = heading.closest("section") ?? heading.parentElement?.parentElement;
  if (!section) throw new Error(`no column named ${name}`);
  // The cast: `closest` answers Element, and Testing Library's `within` takes an HTMLElement.
  return within(section as HTMLElement);
};

beforeEach(() => {
  // jsdom has no Popover API, which the tooltips open through.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", projectsByWorkspace: { w1: [] } });
  useAgentTasksStore.setState({ tasks: [inConsole], workspaceId: "w1", loading: false, error: null });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("a card whose console was removed", () => {
  // TASK-024: nothing of the task is left to go on from, so the card offers to start it again.
  it("goes back to waiting without its console, and opens the dialog that starts it", async () => {
    useAgentsStore.setState({ sessions: [], statuses: {}, openedAt: {} });
    // Go answers a save with what it stored.
    vi.mocked(invoke).mockImplementation((method, params) => {
      // The cast: the mock stands for every command, and this test only saves a task.
      if (method === "save_agent_task") return Promise.resolve((params as { task: AgentTask }).task);
      // A setting that was never written is null, never a list: the dialog reads a few as it opens.
      return Promise.resolve(method === "get_setting" ? null : []);
    });
    render(<TaskBoard onOpenConsole={() => undefined} onReviewWork={() => undefined} />);

    fireEvent.click(column("Needs you").getByRole("button", { name: "Start again" }));

    await waitFor(() => expect(useAgentTasksStore.getState().tasks[0]).toMatchObject({ status: "pending", console_key: "" }));
    expect(await screen.findByRole("dialog")).toBeTruthy();
  });
});

describe("a card whose task works in a console", () => {
  // TASK-032: with no stored turn there is no detail to open; the title leads to the work.
  it("opens its console from its title, in whichever column it sits", () => {
    useAgentsStore.setState({ sessions: [session], statuses: {}, openedAt: { "go-1": Date.now() } });
    const opened: string[] = [];
    render(<TaskBoard onOpenConsole={(key) => opened.push(key)} onReviewWork={() => undefined} />);

    // Just opened and not heard from yet: starting, which reads as in progress.
    fireEvent.click(column("In progress").getByRole("button", { name: "Validate the iteration" }));
    expect(opened).toEqual(["k1"]);
  });

  // TASK-031: starting has an end.
  it("needs the person, and says why, once its console has stayed silent past the time starting takes", () => {
    useAgentsStore.setState({ sessions: [session], statuses: {}, openedAt: { "go-1": Date.now() - CONSOLE_STARTING_MS - 1 } });
    render(<TaskBoard onOpenConsole={() => undefined} onReviewWork={() => undefined} />);

    const waiting = column("Needs you");
    expect(waiting.getByText("Validate the iteration")).toBeTruthy();
    expect(waiting.getByText("Its console did not respond when it opened. Open it, or start the task again.")).toBeTruthy();
  });
});
