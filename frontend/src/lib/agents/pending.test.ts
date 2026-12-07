import { describe, expect, it } from "vitest";

import type { AgentTask, AgentTaskProgress, AgentTaskRefusal, AgentTaskRun } from "../../types/domain";
import { pendingOf } from "./pending";
import { draftTask, TEAM } from "./tasks";

const progress = (change: Partial<AgentTaskProgress>): AgentTaskProgress => ({
  step: "write",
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

const run = (state: AgentTaskRun["state"], refused: AgentTaskRefusal[] = []): AgentTaskRun => ({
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
  activity: refused.length > 0 ? { tools: [], reads: [], refused, undone: 0 } : null,
  started_at: "",
  ended_at: "",
});

const docker: AgentTaskRefusal = { tool: "Bash", what: "docker ps | head", outside: true };
const commit: AgentTaskRefusal = { tool: "Bash", what: "git commit -m x", outside: false };

const task = (change: Partial<AgentTask>): AgentTask => ({ ...draftTask("w1", "p1"), id: "t1", title: "Export", status: "active", run: run("done"), ...change });
const piped = (change: Partial<AgentTaskProgress>, more: Partial<AgentTask> = {}): AgentTask => task({ pipeline: "plan-implement", progress: progress(change), ...more });

describe("what a task still needs from the person (TASK-044)", () => {
  it.each([
    ["a plan to approve", piped({ awaiting: "plan" }), [{ kind: "plan" }]],
    ["questions to answer", piped({ questions: [{ question: "CSV or JSON?", options: [], recommended: "" }] }), [{ kind: "questions", n: 1 }]],
    [
      "what its step was refused, said once: as the decision it waits for",
      piped({ awaiting: "refused" }, { run: run("done", [docker, commit]) }),
      [{ kind: "refused", n: 1 }],
    ],
    ["a pipeline that stopped short", piped({ note: "did not pass after 3 attempts" }), [{ kind: "halted" }]],
    ["a turn that failed", task({ run: run("failed") }), [{ kind: "failed" }]],
    ["work that is ready, with files to hand over", task({ status: "review" }), [{ kind: "deliver", n: 3 }]],
    [
      "work that is ready from a turn that was refused something",
      task({ status: "review", run: run("done", [docker]) }),
      [{ kind: "unverified", n: 1 }, { kind: "deliver", n: 3 }],
    ],
    [
      "a folder a step left files in, and not one it left as it was",
      piped(
        {
          state: "done",
          updated: [
            { step: "record", folder: "/git/docs", files: [{ path: "adr.md", added: 3, removed: 0 }], summary: "" },
            { step: "notes", folder: "/git/notes", files: [], summary: "" },
          ],
        },
        { status: "review" },
      ),
      [{ kind: "deliver", n: 3 }, { kind: "folder", folder: "/git/docs", n: 1 }],
    ],
  ] as const)("%s", (_name, standing, items) => {
    expect(pendingOf(standing, false, 3)).toEqual(items);
  });

  it.each([
    ["one that is working", task({ run: run("running") })],
    ["a pipeline between two steps", piped({ state: "running" })],
    ["one the person stopped", piped({ note: "stopped" }, { run: run("stopped") })],
    ["one that has not been started", task({ status: "pending" })],
    ["one that is done", task({ status: "done", run: run("done", [docker]) })],
    ["a team's card, gone on with from its own dialog", task({ pipeline: TEAM, progress: progress({}) })],
    ["one that was only refused a commit", task({ status: "active", run: run("done", [commit]) })],
  ] as const)("is nothing for %s", (_name, standing) => {
    expect(pendingOf(standing, false, 3)).toEqual([]);
  });

  it("is nothing for work that is ready with nothing changed, or whose worktree could not be read", () => {
    expect(pendingOf(task({ status: "review" }), false, 0)).toEqual([]);
  });

  it("is the console's to say for a task a console has", () => {
    expect(pendingOf(piped({ awaiting: "plan" }), true, 3)).toEqual([]);
  });
});
