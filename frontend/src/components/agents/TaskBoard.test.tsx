// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { AgentTask } from "../../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(() => Promise.resolve([])),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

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
