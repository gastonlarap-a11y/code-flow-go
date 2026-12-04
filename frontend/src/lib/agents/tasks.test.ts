import { describe, expect, it } from "vitest";
import { columnOf, draftTask, openingPrompt, reconcile, waitingReason, type TaskConsole } from "./tasks";
import type { AgentTask, TerminalStatus } from "../../types/domain";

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

  it("reads a console that has not reported yet as starting", () => {
    expect(columnOf(task({ status: "active" }), { sessionId: "s1", status: undefined })).toBe("running");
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
  it("is the goal on one line, with how to say it is finished", () => {
    const prompt = openingPrompt({ title: "Export", goal: "Add the export.\n\nKeep the old route." });
    expect(prompt).not.toContain("\n");
    expect(prompt.startsWith("Add the export. Keep the old route. — ")).toBe(true);
    expect(prompt).toContain("task_done");
    expect(prompt).toContain("ask_user");
  });

  it("falls back to the title when there is no goal", () => {
    expect(openingPrompt({ title: "Export CSV", goal: "  " }).startsWith("Export CSV — ")).toBe(true);
  });
});
