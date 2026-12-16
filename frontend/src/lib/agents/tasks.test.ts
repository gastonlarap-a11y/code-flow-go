import { describe, expect, it } from "vitest";
import { columnOf, CONSOLE_STARTING_MS, isStarting, draftTask, haltNote, isHalted, isPaused, isStaleAnswer, resumeTime, isTeam, isWorking, openingPrompt, orderStandings, reconcile, resumeInConsole, spentLabel, waitingReason, waitsFor, type TaskConsole } from "./tasks";
import type { AgentTask, AgentTaskRun, TerminalStatus } from "../../types/domain";

const task = (fields: Partial<AgentTask>): AgentTask => ({ ...draftTask("w1", "p1"), id: "t1", title: "Export CSV", ...fields });

const status = (fields: Partial<TerminalStatus>): TerminalStatus => ({
  id: "s1",
  state: "running",
  title: "",
  cwd: "/w",
  command: "claude",
  exit_code: null,
  shell_integration: true,
  started_at: 1,
  last_output_at: 2,
  exact: true,
  asking: "",
  asking_tool: "",
  agent_session: "",
  declared: "",
  note: "",
  permission_mode: "",
  context: null,
  dialog: false,
  ...fields,
});

const live = (fields: Partial<TerminalStatus>): TaskConsole => ({ sessionId: "s1", status: status(fields) });

describe("columnOf", () => {
  it("keeps what is stored for a task that is not active", () => {
    expect(columnOf(task({ status: "pending" }), undefined)).toBe("pending");
    expect(columnOf(task({ status: "done" }), live({ state: "running" }))).toBe("done");
    expect(columnOf(task({ status: "review" }), live({ state: "waiting_input" }))).toBe("review");
  });

  it("reads an active task's column from its console", () => {
    const active = task({ status: "active", console_key: "k" });
    expect(columnOf(active, live({ state: "running" }))).toBe("running");
    expect(columnOf(active, live({ state: "waiting_input" }))).toBe("needs_you");
    expect(columnOf(active, live({ state: "attention", asking: "permission" }))).toBe("needs_you");
    expect(columnOf(active, live({ state: "idle" }))).toBe("needs_you");
  });

  it("gives an active task with no live console to the person", () => {
    const active = task({ status: "active", console_key: "k" });
    expect(columnOf(active, undefined)).toBe("needs_you");
    expect(columnOf(active, { sessionId: null, status: undefined })).toBe("needs_you");
  });

  // TASK-024: a console opened on finished work and left idle is not a question.
  it("leaves finished work under review when a console sits idle on it", () => {
    const finished = task({ status: "active", console_key: "k", run: turn({ state: "done" }) });
    expect(columnOf(finished, live({ state: "waiting_input" }))).toBe("review");
    expect(columnOf(finished, live({ state: "idle" }))).toBe("review");
    expect(columnOf(finished, { sessionId: null, status: undefined })).toBe("review");
    // The console asking, or still working, is the console's word and wins.
    expect(columnOf(finished, live({ state: "attention", asking: "permission" }))).toBe("needs_you");
    expect(columnOf(finished, live({ state: "waiting_input", asking: "input" }))).toBe("needs_you");
    expect(columnOf(finished, live({ state: "running" }))).toBe("running");
    // A turn that did not end well, or no turn at all, still waits on the person.
    expect(columnOf(task({ status: "active", console_key: "k", run: turn({ state: "failed" }) }), live({ state: "idle" }))).toBe("needs_you");
    expect(columnOf(finished, undefined)).toBe("needs_you");
  });

  // TASK-031: starting has an end. A console that failed to open looked like an agent at work.
  it("reads a console that has not reported yet as starting, for as long as starting takes", () => {
    const active = task({ status: "active" });
    const silent = { sessionId: "s1", status: undefined, openedAt: 1_000 };
    expect(columnOf(active, silent, 1_000)).toBe("running");
    expect(columnOf(active, silent, 1_000 + CONSOLE_STARTING_MS - 1)).toBe("running");
    expect(columnOf(active, silent, 1_000 + CONSOLE_STARTING_MS)).toBe("needs_you");
    // Opened by an earlier run of the app and never heard from: there is no start to count from.
    expect(columnOf(active, { sessionId: "s1", status: undefined }, 1_000)).toBe("needs_you");
    // Once it has spoken, its state decides, however early.
    expect(columnOf(active, { ...silent, status: status({ state: "idle" }) }, 1_000)).toBe("needs_you");
    expect(isStarting(silent, 1_000)).toBe(true);
    expect(isStarting(undefined, 1_000)).toBe(false);
    expect(waitingReason(silent)).toBe("tasks.reason.consoleSilent");
    // What Go lists for a session that never printed anything is a state too, and the same silence.
    expect(waitingReason(live({ state: "idle", last_output_at: 0, exact: false }))).toBe("tasks.reason.consoleSilent");
    // One that printed, or whose agent reported its own state, has spoken.
    expect(waitingReason(live({ state: "idle", last_output_at: 5, exact: false }))).toBe("tasks.reason.turnOver");
    expect(waitingReason(live({ state: "idle", last_output_at: 0, exact: true }))).toBe("tasks.reason.turnOver");
  });
});

describe("reconcile", () => {
  it("sends an active task to review when its agent calls it done, keeping what it said", () => {
    const active = task({ status: "active" });
    expect(reconcile(active, status({ state: "waiting_input", declared: "done", note: "Exported." }))).toEqual({
      ...active,
      status: "review",
      result: "Exported.",
    });
  });

  it("sends a task under review back to active when its agent works again", () => {
    const review = task({ status: "review", result: "Exported." });
    expect(reconcile(review, status({ state: "running" }))).toEqual({ ...review, status: "active" });
    // Still finishing the turn in which it called the task done: nothing new was asked of it.
    expect(reconcile(review, status({ state: "running", declared: "done" }))).toBeNull();
    expect(reconcile(review, status({ state: "waiting_input", declared: "done" }))).toBeNull();
  });

  it("stores nothing for what the console alone can say", () => {
    expect(reconcile(task({ status: "active" }), status({ state: "waiting_input" }))).toBeNull();
    expect(reconcile(task({ status: "active" }), undefined)).toBeNull();
    expect(reconcile(task({ status: "done" }), status({ state: "running", declared: "done" }))).toBeNull();
    expect(reconcile(task({ status: "pending" }), status({ declared: "done" }))).toBeNull();
  });
});

describe("waitingReason", () => {
  it("says why the person is needed", () => {
    expect(waitingReason(undefined)).toBe("tasks.reason.noConsole");
    expect(waitingReason({ sessionId: null, status: undefined })).toBe("tasks.reason.stopped");
    expect(waitingReason(live({ state: "attention", asking: "permission" }))).toBe("tasks.reason.permission");
    expect(waitingReason(live({ state: "attention", asking: "input" }))).toBe("tasks.reason.question");
    expect(waitingReason(live({ state: "attention" }))).toBe("tasks.reason.question");
    expect(waitingReason(live({ state: "waiting_input" }))).toBe("tasks.reason.turnOver");
  });
});

describe("openingPrompt", () => {
  // AGT-034: it reaches the agent through a file, so its lines are kept.
  it("is the goal as it was written, with how to say it is finished", () => {
    const prompt = openingPrompt({ title: "Export", goal: "  Add the export.\n\n1. Keep the old route.\n" });
    expect(prompt.startsWith("Add the export.\n\n1. Keep the old route.\n\nBefore you write, read")).toBe(true);
    expect(prompt).toContain("task_done");
    expect(prompt).toContain("ask_user");
  });

  it("falls back to the title when there is no goal", () => {
    expect(openingPrompt({ title: "Export CSV", goal: "  " }).startsWith("Export CSV\n\nBefore you write")).toBe(true);
  });

  // TASK-038: task_done moves the card on the agent's word, so the word is asked to mean something.
  it("asks for the checks to have been seen passing before the task is called done", () => {
    const rules = openingPrompt({ title: "Export", goal: "Add the export." }).slice("Add the export.\n\n".length);
    expect(rules).toContain("you have seen its checks pass, call the task_done tool");
    expect(rules).toContain("what you changed, what you ran, and what is left");
    expect(rules.indexOf("read the repository's own instructions")).toBeLessThan(rules.indexOf("task_done"));
    expect(rules).not.toContain("\n");
  });
});

const turn = (fields: Partial<AgentTaskRun>): AgentTaskRun => ({
  id: "r1",
  task_id: "t1",
  state: "running",
  step: "",
  provider: "claude",
  model: "opus",
  effort: "",
  session_id: "0f8fad5b-d9cb-469f-a165-70867728950e",
  repo_path: "/repo",
  work_path: "/wt",
  branch: "agent/task-x",
  base: "abc123",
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
  ...fields,
});

// TASK-009: a task done in steps.
describe("a task run through a pipeline", () => {
  const progress = (fields: Partial<NonNullable<AgentTask["progress"]>>): AgentTask["progress"] => ({
    step: "review",
    step_index: 3,
    steps: 3,
    attempt: 1,
    dispatches: 3,
    state: "halted",
    note: "",
    resume_at: null,
    updated: [],
    asks: 0, questions: [], review: null, awaiting: "", approve_plan: false, provider: "", model: "", effort: "",
    ...fields,
  });
  const piped = (fields: Partial<AgentTask>) => task({ status: "active", pipeline: "plan-implement-review", ...fields });

  it("is halted only while its pipeline says so", () => {
    expect(isHalted(piped({ progress: progress({}) }))).toBe(true);
    expect(isHalted(piped({ progress: progress({ state: "running" }) }))).toBe(false);
    expect(isHalted(piped({ progress: null }))).toBe(false);
    expect(isHalted(task({ progress: progress({}) }))).toBe(false);
  });

  // TASK-041: halted to ask is not stuck, and the card says which.
  it("says what it waits for when it halted to ask, and nothing when it is stuck", () => {
    const question = { question: "CSV or XLSX?", options: [], recommended: "" };
    expect(waitsFor(piped({ progress: progress({ awaiting: "plan" }) }))).toEqual({ key: "tasks.reason.planAwaits", params: {} });
    expect(waitsFor(piped({ progress: progress({ questions: [question, question] }) }))).toEqual({ key: "tasks.reason.asked", params: { n: 2 } });
    // TASK-044: refused something, with how many things are the person's to decide on.
    const refused = turn({
      state: "done",
      activity: { tools: [], reads: [], refused: [{ tool: "Bash", what: "docker ps | head", outside: true }], undone: 0 },
    });
    expect(waitsFor(piped({ run: refused, progress: progress({ awaiting: "refused" }) }))).toEqual({ key: "tasks.reason.refused", params: { n: 1 } });
    expect(waitsFor(piped({ progress: progress({}) }))).toBeNull();
    expect(waitsFor(piped({ progress: progress({ state: "running", awaiting: "plan", questions: [question] }) }))).toBeNull();
    expect(waitsFor(piped({ progress: null }))).toBeNull();
  });

  it("says why it halted when its turns ended well", () => {
    const stuck = piped({ run: turn({ state: "done" }), progress: progress({ note: "the reviewer required the same fixes twice" }) });
    expect(waitingReason(undefined, stuck.run, isHalted(stuck))).toBe("tasks.reason.pipelineHalted");
    expect(haltNote(stuck)).toBe("the reviewer required the same fixes twice");
  });

  it("adds nothing when the person stopped it or the turn's own error already says it", () => {
    expect(haltNote(piped({ run: turn({ state: "stopped" }), progress: progress({ note: "stopped" }) }))).toBe("");
    const failed = piped({ run: turn({ state: "failed", error: "usage limit" }), progress: progress({ note: "usage limit" }) });
    expect(haltNote(failed)).toBe("");
    expect(waitingReason(undefined, failed.run, true)).toBe("tasks.reason.runFailed");
    expect(haltNote(task({}))).toBe("");
  });

  // TASK-016: waiting for the engine's quota is neither halted nor the person's move.
  it("is working, not waiting on the person, while it waits for quota", () => {
    const waiting = piped({
      run: turn({ state: "failed", error: "QUOTA_EXCEEDED::…" }),
      progress: progress({ state: "paused", resume_at: "2026-12-05T18:30:00Z" }),
    });
    expect(isPaused(waiting)).toBe(true);
    expect(isHalted(waiting)).toBe(false);
    expect(isWorking(waiting)).toBe(true);
    expect(columnOf(waiting, undefined)).toBe("running");
    expect(resumeTime(waiting, "en-GB")).toMatch(/^\d{2}:\d{2}$/);
  });

  it("has no time to show when it is not paused or the time cannot be read", () => {
    expect(resumeTime(piped({ progress: progress({ resume_at: "2026-12-05T18:30:00Z" }) }))).toBe("");
    expect(resumeTime(piped({ progress: progress({ state: "paused" }) }))).toBe("");
    expect(resumeTime(piped({ progress: progress({ state: "paused", resume_at: "not a time" }) }))).toBe("");
    expect(isPaused(task({ progress: progress({ state: "paused" }) }))).toBe(false);
  });
});

// TASK-014: a team's card has no turn of its own while its parts work.
describe("a team's card", () => {
  const working: AgentTask["progress"] = { step: "parts", step_index: 1, steps: 3, attempt: 1, dispatches: 0, state: "running", note: "", resume_at: null, updated: [], asks: 0, questions: [], review: null, awaiting: "", approve_plan: false, provider: "", model: "", effort: "" };

  it("is in progress while its parts are worked on, though its own last turn is over", () => {
    const card = task({ status: "active", pipeline: "team", run: turn({ state: "done" }), progress: working });
    expect(isTeam(card)).toBe(true);
    expect(isWorking(card)).toBe(true);
    expect(columnOf(card, undefined)).toBe("running");
  });

  it("needs the person once the team has halted", () => {
    const card = task({ status: "active", pipeline: "team", run: turn({ state: "done" }), progress: { ...working, state: "halted", note: "1 of 3 parts" } });
    expect(isWorking(card)).toBe(false);
    expect(columnOf(card, undefined)).toBe("needs_you");
    expect(isHalted(card)).toBe(true);
  });

  it("is not what a task with no pipeline is, whatever progress it was left with", () => {
    expect(isWorking(task({ status: "active", progress: working }))).toBe(false);
    expect(isTeam(task({}))).toBe(false);
  });
});

describe("orderStandings", () => {
  it("reads the ranked first, best first, then the unranked as they came", () => {
    const standing = (task_id: string, rank: number) => ({
      task_id,
      title: task_id,
      finished: rank > 0,
      check_ran: false,
      check_passed: false,
      size: { files: 0, added: 0, removed: 0 },
      spent_usd: 0,
      rank,
      reason: "",
      label: "",
    });
    const ordered = orderStandings([standing("x", 0), standing("b", 2), standing("y", 0), standing("a", 1)]);
    expect(ordered.map((s) => s.task_id)).toEqual(["a", "b", "x", "y"]);
  });
});

describe("isStaleAnswer", () => {
  it("keeps what an event already said over the answer that started the turn", () => {
    const answered = task({ run: turn({ state: "queued" }) });
    expect(isStaleAnswer(task({ run: turn({ state: "running" }) }), answered)).toBe(true);
    expect(isStaleAnswer(task({ run: turn({ state: "done" }) }), answered)).toBe(true);
    // A pipeline already on its next step.
    const next = task({ run: turn({ id: "r2", started_at: "2026-12-04T10:00:05Z" }) });
    expect(isStaleAnswer(next, task({ run: turn({ state: "queued", started_at: "2026-12-04T10:00:00Z" }) }))).toBe(true);
  });

  it("takes the answer when the board holds nothing newer", () => {
    const answered = task({ run: turn({ id: "r2", state: "queued", started_at: "2026-12-04T10:00:05Z" }) });
    expect(isStaleAnswer(undefined, answered)).toBe(false);
    expect(isStaleAnswer(task({ run: null }), answered)).toBe(false);
    expect(isStaleAnswer(task({ run: turn({ state: "done", started_at: "2026-12-04T10:00:00Z" }) }), answered)).toBe(false);
    expect(isStaleAnswer(task({ run: turn({ id: "r2", state: "queued" }) }), answered)).toBe(false);
  });
});

// TASK-005: a task can work with no console at all.
describe("a task running in the background", () => {
  it("is in progress while its turn is queued or working, with no console", () => {
    expect(columnOf(task({ status: "active", run: turn({ state: "running" }) }), undefined)).toBe("running");
    expect(columnOf(task({ status: "active", run: turn({ state: "queued" }) }), undefined)).toBe("running");
  });

  it("needs the person once the turn ended without landing in review, and says how", () => {
    const failed = task({ status: "active", run: turn({ state: "failed" }) });
    expect(columnOf(failed, undefined)).toBe("needs_you");
    expect(waitingReason(undefined, failed.run)).toBe("tasks.reason.runFailed");
    expect(waitingReason(undefined, turn({ state: "stopped" }))).toBe("tasks.reason.runStopped");
    expect(waitingReason(undefined, turn({ state: "done" }))).toBe("tasks.reason.turnOver");
    // A console that took the task over speaks for it from then on.
    expect(waitingReason({ sessionId: null, status: undefined }, failed.run)).toBe("tasks.reason.stopped");
  });

  it("is continued in a console by its conversation's id, for Claude only", () => {
    expect(resumeInConsole(turn({}))).toBe("claude --resume 0f8fad5b-d9cb-469f-a165-70867728950e");
    expect(resumeInConsole(turn({ provider: "codex" }))).toBeNull();
    expect(resumeInConsole(turn({ session_id: "" }))).toBeNull();
    // It is typed into a shell: what is not plainly an id is never put there.
    expect(resumeInConsole(turn({ session_id: "abc; rm -rf ~ #-----" }))).toBeNull();
  });

  it("says what its turns spent, and nothing when no engine said", () => {
    expect(spentLabel({ spent_tokens: 0, spent_usd: 0 })).toBe("");
    expect(spentLabel({ spent_tokens: 15_300, spent_usd: 0 }, "en")).toBe("15.3K tokens");
    expect(spentLabel({ spent_tokens: 15_300, spent_usd: 0.4249 }, "en")).toBe("15.3K tokens · ≈ USD 0.42 API");
  });
});
