// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { AgentPipeline, AgentTask } from "../../types/domain";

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

  // The same, through the step that asks Go (TASK-031, 1): Go holds a state for every session from
  // the moment it opens — `idle`, with no output yet — so what it lists for a console that never
  // printed anything is a state and is still silence. Read as "it stopped", the card said the
  // agent had ended its turn when no agent had ever started.
  it("says its console never responded when what Go lists for it is a session with no output", async () => {
    vi.useFakeTimers();
    try {
      vi.mocked(invoke).mockImplementation((method) =>
        Promise.resolve(
          method === "list_terminals"
            ? [{
                id: "go-1", state: "idle", title: "", cwd: "/w", command: "claude", exit_code: null, shell_integration: false,
                started_at: 1, last_output_at: 0, exact: false, asking: "", asking_tool: "", agent_session: "", declared: "", note: "",
              }]
            : [],
        ),
      );
      useAgentsStore.setState({ sessions: [session], statuses: {}, openedAt: { "go-1": Date.now() } });
      render(<TaskBoard onOpenConsole={() => undefined} onReviewWork={() => undefined} />);
      expect(column("In progress").getByText("Validate the iteration")).toBeTruthy();

      await act(() => vi.advanceTimersByTimeAsync(CONSOLE_STARTING_MS + 1));

      expect(useAgentsStore.getState().statuses["go-1"]?.state).toBe("idle");
      const waiting = column("Needs you");
      expect(waiting.getByText("Validate the iteration")).toBeTruthy();
      expect(waiting.getByText("Its console did not respond when it opened. Open it, or start the task again.")).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });
});

// TASK-041: a pipeline halted to ask is not one that is stuck, and its card says which.
describe("a card whose pipeline waits for the person", () => {
  const turn: NonNullable<AgentTask["run"]> = {
    id: "r1", task_id: "t3", state: "done", step: "plan", provider: "claude", model: "opus", effort: "", session_id: "", repo_path: "/repo",
    work_path: "/repo", branch: "", base: "", prompt: "", message: "", text: "", error: "", billed_tokens: null, cached_tokens: null, cost_usd: null,
    activity: null, started_at: "", ended_at: "",
  };
  const halted = (fields: Partial<NonNullable<AgentTask["progress"]>>): AgentTask => ({
    ...draftTask("w1", null), id: "t3", title: "Export the list", status: "active", pipeline: "plan-implement", run: turn,
    progress: {
      step: "plan", step_index: 1, steps: 2, attempt: 1, dispatches: 1, state: "halted", note: "A note written for the step.", resume_at: null,
      updated: [], asks: 0, questions: [], review: null, awaiting: "", approve_plan: true, provider: "", model: "", effort: "", ...fields,
    },
  });
  const show = (task: AgentTask) => {
    useAgentsStore.setState({ sessions: [], statuses: {}, openedAt: {} });
    useAgentTasksStore.setState({ tasks: [task] });
    render(<TaskBoard onOpenConsole={() => undefined} onReviewWork={() => undefined} />);
    return column("Needs you");
  };

  it("says its plan is ready, and leaves the step's note to the detail", () => {
    const waiting = show(halted({ awaiting: "plan" }));
    expect(waiting.getByText("The plan is ready: read it and decide")).toBeTruthy();
    expect(waiting.getByRole("button", { name: "Approve the plan" })).toBeTruthy();
    expect(waiting.queryByText("A note written for the step.")).toBeNull();
  });

  it("says how many questions it has", () => {
    const question = { question: "CSV or XLSX?", options: ["CSV", "XLSX"], recommended: "" };
    const waiting = show(halted({ asks: 1, questions: [question, question] }));
    expect(waiting.getByText("It has questions for you (2)")).toBeTruthy();
    expect(waiting.getByRole("button", { name: "Answer" })).toBeTruthy();
    expect(waiting.queryByText("A note written for the step.")).toBeNull();
  });

  it("still says why a pipeline that is stuck stopped", () => {
    const waiting = show(halted({ note: "step \"write\" did not pass after 3 attempts" }));
    expect(waiting.getByText("The pipeline stopped and waits for your decision")).toBeTruthy();
    expect(waiting.getByText("step \"write\" did not pass after 3 attempts")).toBeTruthy();
  });
});

describe("a card under review", () => {
  const reporting: AgentPipeline = {
    id: "investigate", name: "Investigate", max_minutes: 0, max_usd: 0, builtin: true,
    steps: [{ id: "report", kind: "plan", role: "architect", check: false, on_fail: "", retries: 0, folder: "", prompt: "", ask: false, object_to: "" }],
  };
  const underReview = (pipeline: string): AgentTask => ({ ...draftTask("w1", null), id: "t2", title: "Why is checkout slow", status: "review", pipeline });

  // TASK-035: a pipeline that only reads leaves a report and no change to review.
  it("offers the report when its pipeline only reads, and the changes otherwise", () => {
    useAgentsStore.setState({ sessions: [], statuses: {}, openedAt: {} });
    useAgentTasksStore.setState({ tasks: [underReview("investigate")], pipelines: [reporting], pipelinesOf: "w1" });
    render(<TaskBoard onOpenConsole={() => undefined} onReviewWork={() => undefined} />);
    expect(column("Review").getByRole("button", { name: "Read the report" })).toBeTruthy();
    expect(column("Review").queryByRole("button", { name: "Review changes" })).toBeNull();
    cleanup();

    useAgentTasksStore.setState({ tasks: [underReview("")] });
    render(<TaskBoard onOpenConsole={() => undefined} onReviewWork={() => undefined} />);
    expect(column("Review").getByRole("button", { name: "Review changes" })).toBeTruthy();
  });
});
