// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import { getAgentTeam } from "../../lib/ipc/commands";
import type * as commands from "../../lib/ipc/commands";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { translate } from "../../state/languageStore";
import { draftTask } from "../../lib/agents/tasks";
import { TeamDialog } from "./TeamDialog";
import type { AgentTask, AgentTeam } from "../../types/domain";

// The dialog reaches Go through this module; the one call it makes is a stub.
vi.mock("../../lib/ipc/commands", async (original) => ({
  ...(await original<typeof commands>()),
  getAgentTeam: vi.fn(),
}));

const read = vi.mocked(getAgentTeam);

const card = (mergedParts: number): AgentTask => ({
  ...draftTask("w1", "p1"),
  id: "lead",
  title: "Export CSV",
  status: "active",
  group_id: "g1",
  pipeline: "team",
  progress: { step: "parts", step_index: mergedParts, steps: 2, attempt: 1, dispatches: 0, state: "running", note: "", resume_at: null },
});

const team = (fields: Partial<AgentTeam>): AgentTeam => ({
  group_id: "g1",
  task_id: "lead",
  repo: "/repo",
  branch: "agent/team-export-csv-x1",
  pipeline: "",
  state: "running",
  note: "",
  summary: "Model first, then the button.",
  items: [
    { id: "a", role: "backend", title: "Export model", goal: "Add the model.", depends_on: [], task_id: "t1", state: "merged", note: "" },
    { id: "b", role: "frontend", title: "Export button", goal: "Add the button.", depends_on: ["a"], task_id: "", state: "waiting", note: "" },
  ],
  ...fields,
});

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  read.mockReset();
  useAgentTasksStore.setState({ workspaceId: "w1", tasks: [card(1)] });
});
afterEach(cleanup);

describe("TeamDialog", () => {
  it("shows the plan: each part, who does it, what it waits on and where it stands", async () => {
    read.mockResolvedValue(team({}));
    render(<TeamDialog groupId="g1" onClose={vi.fn()} />);

    await screen.findByText("Model first, then the button.");
    expect(screen.getByText("Export model")).toBeTruthy();
    expect(screen.getByText(translate("tasks.team.item.merged"))).toBeTruthy();
    expect(screen.getByText(translate("tasks.team.item.waiting"))).toBeTruthy();
    // A dependency reads by the part's title, not its id.
    expect(screen.getByText(translate("tasks.team.after", { parts: "Export model" }))).toBeTruthy();
    expect(screen.getByText(translate("tasks.team.branch", { branch: "agent/team-export-csv-x1" }))).toBeTruthy();
  });

  it("reads the team again when its card changes", async () => {
    read.mockResolvedValue(team({}));
    render(<TeamDialog groupId="g1" onClose={vi.fn()} />);
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));

    read.mockResolvedValue(team({ state: "halted", note: "1 of 2 parts are in; \"Export button\": conflicts" }));
    act(() => useAgentTasksStore.setState({ tasks: [card(2)] }));

    await screen.findByText(/1 of 2 parts are in/);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("says so when the group is not a team", async () => {
    read.mockResolvedValue(null);
    render(<TeamDialog groupId="g1" onClose={vi.fn()} />);
    await screen.findByText(translate("tasks.team.none"));
  });
});
