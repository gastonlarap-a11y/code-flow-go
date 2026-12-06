import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AgentTask } from "../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../lib/bridge/host", () => ({
  invoke: vi.fn(),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../lib/bridge/host";
import { draftTask } from "../lib/agents/tasks";
import { useAgentTasksStore } from "./agentTasksStore";

const contender = (id: string): AgentTask => ({ ...draftTask("w1", "p1"), id, title: id, status: "review", group_id: "g1", updated_at: "2026-12-06T12:00:00Z" });

beforeEach(() => {
  vi.mocked(invoke).mockReset();
  useAgentTasksStore.setState({ workspaceId: "w1", tasks: [contender("a"), contender("b"), { ...contender("other"), group_id: "" }] });
});

describe("keeping a race's contender", () => {
  it("drops the others from the board", async () => {
    vi.mocked(invoke).mockResolvedValue({ ...contender("a"), group_id: "" });
    await useAgentTasksStore.getState().keepContender("a");
    expect(useAgentTasksStore.getState().tasks.map((task) => task.id)).toEqual(["a", "other"]);
    expect(useAgentTasksStore.getState().tasks[0]?.group_id).toBe("");
  });

  // TASK-020: the one kept goes on to its pipeline's closing, and its event arrives first.
  it("drops them too when the one kept has already said it left the race", async () => {
    const closing: AgentTask = { ...contender("a"), group_id: "", status: "active", updated_at: "2026-12-06T12:00:05Z" };
    vi.mocked(invoke).mockImplementation(() => {
      // What the task's own event does while the command is still answering.
      useAgentTasksStore.setState((s) => ({ tasks: s.tasks.map((task) => (task.id === "a" ? closing : task)) }));
      return Promise.resolve({ ...contender("a"), group_id: "", updated_at: "2026-12-06T12:00:01Z" });
    });

    await useAgentTasksStore.getState().keepContender("a");

    expect(useAgentTasksStore.getState().tasks.map((task) => task.id)).toEqual(["a", "other"]);
  });
});
