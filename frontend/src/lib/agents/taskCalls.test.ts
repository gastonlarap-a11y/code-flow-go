import { describe, expect, it } from "vitest";
import type { AgentTask, AgentTaskProgress, AgentTaskRun } from "../../types/domain";
import { callCount, callOf } from "./taskCalls";
import { draftTask, TEAM } from "./tasks";

const progress = (change: Partial<AgentTaskProgress>): AgentTaskProgress => ({
  step: "plan",
  step_index: 1,
  steps: 3,
  attempt: 1,
  dispatches: 1,
  state: "halted",
  note: "",
  resume_at: null,
  updated: [],
  asks: 0,
  questions: [],
  review: null,
  awaiting: "",
  approve_plan: false,
  provider: "",
  model: "",
  effort: "",
  ...change,
});

const run = (state: AgentTaskRun["state"]): AgentTaskRun => ({
  id: "r1",
  task_id: "t1",
  state,
  step: "",
  provider: "",
  model: "",
  effort: "",
  session_id: "",
  repo_path: "/repo",
  work_path: "/wt",
  branch: "",
  base: "",
  prompt: "",
  message: "",
  text: "",
  error: "",
  billed_tokens: null,
  cached_tokens: null,
  cost_usd: null,
  activity: null,
  started_at: "",
  ended_at: "",
});

const task = (change: Partial<AgentTask>): AgentTask => ({ ...draftTask("w1", "p1"), id: "t1", title: "Export", status: "active", ...change });
const piped = (change: Partial<AgentTaskProgress>, more: Partial<AgentTask> = {}): AgentTask =>
  task({ pipeline: "plan-implement", progress: progress(change), run: run("done"), ...more });

describe("what a background task calls the person for (TASK-043)", () => {
  it.each([
    ["a plan that waits to be approved", piped({ awaiting: "plan", approve_plan: true }), "plan"],
    ["a step that stopped to ask", piped({ questions: [{ question: "CSV or JSON?", options: [], recommended: "" }] }), "questions"],
    ["a step that was refused something, to be decided on (TASK-044)", piped({ awaiting: "refused", note: 'Step "write" finished, but…' }), "refused"],
    ["a pipeline that stopped short", piped({ note: 'step "review" did not pass after 3 attempts' }), "halted"],
    ["a team's plan to be read before its parts start", task({ pipeline: TEAM, group_id: "g1", progress: progress({ state: "planned" }) }), "plan"],
    ["a single turn that failed", task({ run: run("failed") }), "failed"],
    ["work that is ready to be read", task({ status: "review", run: run("done") }), "review"],
  ] as const)("%s", (_, standing, call) => {
    expect(callOf(standing, [])).toBe(call);
  });

  it.each([
    ["one that is working", task({ run: run("running") })],
    ["a pipeline between two steps", piped({ state: "running" })],
    ["one that waits for its engine's quota, which goes on by itself", piped({ state: "paused" })],
    ["one the person stopped themselves", piped({ note: "stopped" }, { run: run("stopped") })],
    ["a single turn the person stopped", task({ run: run("stopped") })],
    ["one that has a console, which announces itself", piped({ awaiting: "plan" }, { console_key: "agent-1" })],
    ["one that has not been started", task({ status: "pending" })],
    ["one that is done", task({ status: "done" })],
  ] as const)("is nothing for %s", (_, standing) => {
    expect(callOf(standing, [])).toBeNull();
  });

  it("names how many questions were asked, and how many things were refused", () => {
    const question = { question: "CSV or JSON?", options: [], recommended: "" };
    expect(callCount(piped({ questions: [question, question] }), "questions")).toBe(2);
    const refused = {
      ...run("done"),
      activity: {
        tools: [],
        reads: [],
        refused: [
          { tool: "Bash", what: "docker ps | head", outside: true },
          { tool: "Bash", what: "git commit -m x", outside: false },
          { tool: "WebFetch", what: "https://go.dev", outside: false },
        ],
        undone: 0,
      },
    };
    // A commit is refused to every turn: it is not among what the person decides on.
    expect(callCount(piped({ awaiting: "refused" }, { run: refused }), "refused")).toBe(2);
  });

  describe("one of a group", () => {
    const part = (id: string, change: Partial<AgentTask> = {}): AgentTask => task({ id, group_id: "g1", status: "review", run: run("done"), ...change });

    it("leaves a team's parts to the team's card, which is the one read", () => {
      const lead = task({ id: "lead", pipeline: TEAM, group_id: "g1", progress: progress({ state: "running" }) });
      expect(callOf(part("a"), [lead, part("b")])).toBeNull();
      expect(callOf({ ...lead, status: "review", progress: progress({ state: "done" }) }, [part("a"), part("b")])).toBe("review");
    });

    it("says a race is ready when its last contender is", () => {
      const working = part("b", { status: "active", run: run("running") });
      expect(callOf(part("a"), [working])).toBeNull();
      expect(callOf(part("b"), [part("a")])).toBe("review");
    });

    it("still says that one of them needs the person", () => {
      const asking = part("a", { status: "active", pipeline: "plan-implement", progress: progress({ awaiting: "plan" }) });
      expect(callOf(asking, [part("b", { status: "active", run: run("running") })])).toBe("plan");
    });

    it("is not judged from a board that does not hold its group", () => {
      expect(callOf(part("a"), null)).toBeNull();
      expect(callOf(task({ status: "review" }), null)).toBe("review");
    });
  });
});
