// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { getAgentTeam, saveAgentTeamPlan } from "../../lib/ipc/commands";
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
  saveAgentTeamPlan: vi.fn(),
}));

const read = vi.mocked(getAgentTeam);
const save = vi.mocked(saveAgentTeamPlan);

const card = (mergedParts: number): AgentTask => ({
  ...draftTask("w1", "p1"),
  id: "lead",
  title: "Export CSV",
  status: "active",
  group_id: "g1",
  pipeline: "team",
  progress: { step: "parts", step_index: mergedParts, steps: 2, attempt: 1, dispatches: 0, state: "running", note: "", resume_at: null, updated: [], asks: 0, questions: [], review: null, awaiting: "", approve_plan: false, provider: "", model: "", effort: "" },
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
  review_plan: false,
  provider: "",
  model: "",
  effort: "",
  closing_steps: 0,
  closing: [],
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
  save.mockReset();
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

  // TASK-020: the pipeline's closing is the team's, run once.
  it("says a pipeline's closing waits for every part, and that it ran once it has", async () => {
    read.mockResolvedValue(team({ closing_steps: 1 }));
    const view = render(<TeamDialog groupId="g1" onClose={vi.fn()} />);
    expect(await screen.findByText(translate("tasks.team.closingPending"))).toBeTruthy();
    view.unmount();

    read.mockResolvedValue(team({ closing_steps: 1, closing: [{ step: "record", folder: "/ctx/AI.Harness", files: [], summary: "" }] }));
    render(<TeamDialog groupId="g1" onClose={vi.fn()} />);
    expect(await screen.findByText(translate("tasks.team.closingDone"))).toBeTruthy();
  });

  it("says nothing of a closing for a team whose pipeline has none", async () => {
    read.mockResolvedValue(team({}));
    render(<TeamDialog groupId="g1" onClose={vi.fn()} />);
    await screen.findByText("Model first, then the button.");
    expect(screen.queryByText(translate("tasks.team.closingPending"))).toBeNull();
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

  // TASK-018: a plan that waits is changed, written back and only then run.
  it("lets a waiting plan be changed, saves it and runs it", async () => {
    const waiting = team({
      state: "planned",
      review_plan: true,
      items: team({}).items.map((item) => ({ ...item, task_id: "", state: "waiting" as const })),
    });
    read.mockResolvedValue(waiting);
    save.mockImplementation((_group, plan) =>
      Promise.resolve({ ...waiting, summary: plan.summary, items: plan.items.map((item) => ({ ...item, task_id: "", state: "waiting" as const, note: "" })) }),
    );
    const startTeam = vi.fn().mockResolvedValue(undefined);
    useAgentTasksStore.setState({ startTeam });
    const onClose = vi.fn();
    render(<TeamDialog groupId="g1" onClose={onClose} />);

    const titles = await screen.findAllByLabelText(translate("tasks.team.partTitle"));
    expect(titles).toHaveLength(2);
    const run = screen.getByRole("button", { name: translate("tasks.team.runPlan") });
    expect(screen.getByRole<HTMLButtonElement>("button", { name: translate("tasks.team.savePlan") }).disabled).toBe(true);

    fireEvent.change(titles[1]!, { target: { value: "CSV button" } });
    fireEvent.click(run);

    await waitFor(() => expect(startTeam).toHaveBeenCalledWith("lead", ""));
    expect(save).toHaveBeenCalledTimes(1);
    expect(save.mock.calls[0]?.[0]).toBe("g1");
    expect(save.mock.calls[0]?.[1].items.map((item) => item.title)).toEqual(["Export model", "CSV button"]);
    expect(save.mock.calls[0]?.[1].items[1]?.depends_on).toEqual(["a"]);
    expect(onClose).toHaveBeenCalled();
  });

  it("runs an unchanged plan without writing it back, and shows why a plan was refused", async () => {
    const waiting = team({ state: "planned", review_plan: true });
    read.mockResolvedValue(waiting);
    const startTeam = vi.fn().mockRejectedValue(new Error("the plan's dependencies go round in a circle"));
    useAgentTasksStore.setState({ startTeam });
    const onClose = vi.fn();
    render(<TeamDialog groupId="g1" onClose={onClose} />);

    fireEvent.click(await screen.findByRole("button", { name: translate("tasks.team.runPlan") }));

    expect((await screen.findByRole("alert")).textContent).toContain("go round in a circle");
    expect(save).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("says so when the group is not a team", async () => {
    read.mockResolvedValue(null);
    render(<TeamDialog groupId="g1" onClose={vi.fn()} />);
    await screen.findByText(translate("tasks.team.none"));
  });
});
