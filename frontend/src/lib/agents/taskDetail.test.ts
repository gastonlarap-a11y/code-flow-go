import { describe, expect, it } from "vitest";
import {
  canReply,
  cardAction,
  castOf,
  deliverablePaths,
  folderName,
  openTurns,
  parseVerdict,
  planToApprove,
  readPlace,
  remarkRequest,
  reviewLine,
  turnGist,
  withRequest,
  worktreeOf,
} from "./taskDetail";
import { awaitsPlan, draftTask, hasConsole, pipelineToApprove, plansAhead, type TaskConsole } from "./tasks";
import type { AgentPipelineStep, AgentTask, AgentTaskRun, FileDiffInfo, RepoStatusInfo, WorkspaceAgent } from "../../types/domain";

const run = (fields: Partial<AgentTaskRun>): AgentTaskRun => ({
  id: "r1",
  task_id: "t1",
  state: "done",
  step: "",
  provider: "claude",
  model: "opus",
  effort: "",
  session_id: "",
  repo_path: "/repo",
  work_path: "/repo",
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
  ...fields,
});

const task = (fields: Partial<AgentTask>): AgentTask => ({ ...draftTask("w1", "p1"), id: "t1", title: "Export CSV", ...fields });

describe("parseVerdict", () => {
  it("reads a reviewer's answer", () => {
    const verdict = parseVerdict(
      ' {"verdict":"ok","must":[],"should":[{"file":"a.ts","line":38,"text":" Narrow it. "}],"nit":[{"file":"","line":0,"text":"Say why."}]} ',
    );
    expect(verdict).toEqual({
      verdict: "ok",
      must: [],
      should: [{ file: "a.ts", line: 38, text: "Narrow it." }],
      nit: [{ file: "", line: 0, text: "Say why." }],
    });
  });

  it("leaves out what is not a remark, and answers a missing list as none", () => {
    expect(parseVerdict('{"verdict":"fix","must":[{"text":""},{"file":3,"text":"Fix it."},"x"]}')).toEqual({
      verdict: "fix",
      must: [{ file: "", line: 0, text: "Fix it." }],
      should: [],
      nit: [],
    });
  });

  it.each(["Done. I changed the test.", "{not json", '{"must":[]}', "[]", ""])("is null for an answer that is no verdict: %s", (text) => {
    expect(parseVerdict(text)).toBeNull();
  });
});

describe("a remark as a request", () => {
  it("says where, then what", () => {
    expect(remarkRequest({ file: "a.ts", line: 38, text: "Narrow it." })).toBe("a.ts:38 — Narrow it.");
    expect(remarkRequest({ file: "a.ts", line: 0, text: "Narrow it." })).toBe("a.ts — Narrow it.");
    expect(remarkRequest({ file: "", line: 0, text: "Narrow it." })).toBe("Narrow it.");
  });

  it("adds each to the box once, on a line of its own", () => {
    const first = withRequest("", { file: "a.ts", line: 1, text: "One." });
    expect(first).toBe("- a.ts:1 — One.");
    const second = withRequest(first, { file: "", line: 0, text: "Two." });
    expect(second).toBe("- a.ts:1 — One.\n- Two.");
    expect(withRequest(second, { file: "a.ts", line: 1, text: "One." })).toBe(second);
    expect(withRequest("Please:\n", { file: "", line: 0, text: "Two." })).toBe("Please:\n- Two.");
  });
});

describe("reviewLine", () => {
  it("says the verdict and what it asks for", () => {
    expect(reviewLine({ verdict: "ok", must: 0, should: 0, nit: 0 })).toEqual({ key: "tasks.detail.reviewOk", params: {} });
    expect(reviewLine({ verdict: "ok", must: 0, should: 1, nit: 2 })).toEqual({ key: "tasks.detail.reviewOkNotes", params: { n: 3 } });
    expect(reviewLine({ verdict: "fix", must: 2, should: 1, nit: 0 })).toEqual({ key: "tasks.detail.reviewFix", params: { n: 2 } });
  });
});

describe("worktreeOf", () => {
  it("is the latest turn that worked in a worktree of its own", () => {
    const first = run({ id: "r1", branch: "agent/x", base: "abc", work_path: "/wt" });
    const last = run({ id: "r2", branch: "agent/x", base: "abc", work_path: "/wt" });
    expect(worktreeOf([first, last])?.id).toBe("r2");
    expect(worktreeOf([first, run({ id: "r3" })])?.id).toBe("r1");
    expect(worktreeOf([run({})])).toBeNull();
    expect(worktreeOf([])).toBeNull();
  });
});

describe("the journey folded (TASK-045)", () => {
  const turn = (id: string, state: AgentTaskRun["state"]) => ({ id, state });

  it.each([
    { name: "a finished task shows every turn as its line", runs: [turn("a", "done"), turn("b", "done")], waits: false, open: [] },
    { name: "the turn in course is open", runs: [turn("a", "done"), turn("b", "running")], waits: false, open: ["b"] },
    { name: "a queued turn counts as in course", runs: [turn("a", "done"), turn("b", "queued")], waits: false, open: ["b"] },
    { name: "the last turn is open when the task waits for the person", runs: [turn("a", "done"), turn("b", "failed")], waits: true, open: ["b"] },
    { name: "a turn in course is not listed twice", runs: [turn("a", "running")], waits: true, open: ["a"] },
    { name: "no turns, nothing open", runs: [], waits: true, open: [] },
  ])("$name", ({ runs, waits, open }) => {
    expect(openTurns(runs, waits)).toEqual(open);
  });

  it.each([
    { name: "the first line that says something", text: "\n\n## Plan\n\n- do this", gist: "Plan" },
    { name: "without Markdown marks", text: "**Done**: the `reader` now reads it", gist: "Done: the reader now reads it" },
    { name: "past a fence and the brace of a structured answer", text: "```json\n{\n  \"verdict\": \"ok\"\n}\n```", gist: '"verdict": "ok"' },
    { name: "nothing for an empty answer", text: "  \n", gist: "" },
  ])("the gist is $name", ({ text, gist }) => {
    expect(turnGist(text)).toBe(gist);
  });

  it("cuts a long first line", () => {
    const gist = turnGist("x".repeat(400));
    expect(gist).toHaveLength(140);
    expect(gist.endsWith("…")).toBe(true);
  });
});

describe("deliverablePaths", () => {
  const file = (fields: Partial<FileDiffInfo>): FileDiffInfo =>
    // Only the paths are read here; the rest of a diff is the view's.
    ({ old_path: null, new_path: null, hunks: [], ...fields }) as FileDiffInfo;
  const status = (untracked: string[]): RepoStatusInfo => ({
    staged: [],
    unstaged: [],
    untracked: untracked.map((path) => ({ path, status: "untracked" })),
    conflicted: [],
    current_branch: "agent/x",
    is_detached: false,
  });

  it("is the diff's files, then the untracked ones, each once", () => {
    const files = [file({ new_path: "a.ts", old_path: "a.ts" }), file({ old_path: "gone.ts" })];
    expect(deliverablePaths(files, status(["new.ts", "a.ts"]))).toEqual(["a.ts", "gone.ts", "new.ts"]);
    expect(deliverablePaths(files, null)).toEqual(["a.ts", "gone.ts"]);
    expect(deliverablePaths([], null)).toEqual([]);
  });
});

describe("a plan to approve (TASK-028)", () => {
  const steps = (...kinds: AgentPipelineStep["kind"][]) => ({
    steps: kinds.map((kind, at): AgentPipelineStep => ({ id: `s${at}`, kind, role: "", check: false, on_fail: "", retries: 0, folder: "", prompt: "", ask: false, object_to: "" })),
  });

  it("is there to approve only when something is built on the plan", () => {
    expect(plansAhead(steps("plan", "work"))).toBe(true);
    expect(plansAhead(steps("work", "review"))).toBe(false);
    expect(plansAhead(steps("work", "plan"))).toBe(false);
  });

  it("turns one turn into a plan and the work, and leaves a chosen pipeline alone", () => {
    expect(pipelineToApprove("", true)).toBe("plan-implement");
    expect(pipelineToApprove("", false)).toBe("");
    expect(pipelineToApprove("mine", true)).toBe("mine");
  });

  it("is the last thing the plan step answered", () => {
    const runs = [
      run({ step: "plan", state: "done", text: "first" }),
      run({ step: "plan", state: "done", text: "second" }),
      run({ step: "plan", state: "failed", text: "" }),
      run({ step: "implement", state: "done", text: "work" }),
    ];
    expect(planToApprove(runs, "plan")).toBe("second");
    expect(planToApprove([], "plan")).toBe("");
  });

  it("waits only while the pipeline is halted for it", () => {
    const progress = { step: "plan", step_index: 1, steps: 2, attempt: 1, dispatches: 1, note: "", resume_at: null, updated: [], asks: 0, questions: [], review: null, approve_plan: true, provider: "", model: "", effort: "" };
    expect(awaitsPlan(task({ progress: { ...progress, state: "halted", awaiting: "plan" } }))).toBe(true);
    expect(awaitsPlan(task({ progress: { ...progress, state: "halted", awaiting: "" } }))).toBe(false);
    expect(awaitsPlan(task({ progress: { ...progress, state: "running", awaiting: "plan" } }))).toBe(false);
    expect(awaitsPlan(task({ progress: null }))).toBe(false);
  });
});

describe("cardAction", () => {
  const idle: TaskConsole = { sessionId: "s1", status: undefined };
  const halted = (asks: number): AgentTask["progress"] => ({
    step: "plan",
    step_index: 1,
    steps: 3,
    attempt: 1,
    dispatches: 1,
    state: "halted",
    note: "",
    resume_at: null,
    updated: [],
    asks,
    questions: [],
    review: null,
    awaiting: "",
    approve_plan: false,
    provider: "",
    model: "",
    effort: "",
  });

  it("offers the work to read once it is under review", () => {
    expect(cardAction("review", task({}), undefined)).toBe("review");
    expect(cardAction("review", task({}), idle)).toBe("review");
  });

  // TASK-035: a pipeline that only reads leaves a report, and "Review changes" led to an empty diff.
  it("offers the report, not changes, when the task's pipeline only reads", () => {
    expect(cardAction("review", task({}), undefined, true)).toBe("report");
    expect(cardAction("review", task({}), idle, true)).toBe("report");
    // Only under review: what it needs while it waits is unchanged.
    expect(cardAction("needs_you", task({ console_key: "k" }), idle, true)).toBe("console");
  });

  it("sends the person to the console when the task has one", () => {
    expect(cardAction("needs_you", task({ console_key: "k" }), idle)).toBe("console");
  });

  it("asks for the plan to be approved when that is what the pipeline waits for (TASK-028)", () => {
    const waiting = task({ pipeline: "p", progress: { ...halted(0)!, awaiting: "plan", approve_plan: true }, run: run({ state: "done" }) });
    expect(cardAction("needs_you", waiting, undefined)).toBe("plan");
    // With a console on it, what is needed is in the console, as for anything else.
    expect(cardAction("needs_you", waiting, idle)).toBe("console");
  });

  it("asks for a decision when the step was refused something (TASK-044)", () => {
    const waiting = task({ pipeline: "p", progress: { ...halted(0)!, awaiting: "refused" }, run: run({ state: "done" }) });
    expect(cardAction("needs_you", waiting, undefined)).toBe("decide");
    expect(cardAction("needs_you", waiting, idle)).toBe("console");
  });

  it("tells a step's question from a pipeline that stopped", () => {
    const asked = task({ pipeline: "p", progress: halted(1), run: run({ state: "done" }) });
    expect(cardAction("needs_you", asked, undefined)).toBe("reply");
    expect(cardAction("needs_you", task({ pipeline: "p", progress: halted(0), run: run({ state: "done" }) }), undefined)).toBe("why");
    expect(cardAction("needs_you", task({ pipeline: "p", progress: halted(1), run: run({ state: "failed" }) }), undefined)).toBe("why");
    expect(cardAction("needs_you", task({ run: run({ state: "failed" }) }), undefined)).toBe("why");
  });

  it("offers nothing where nothing is asked", () => {
    expect(cardAction("pending", task({}), undefined)).toBeNull();
    expect(cardAction("running", task({}), idle)).toBeNull();
    expect(cardAction("done", task({}), undefined)).toBeNull();
    expect(cardAction("review", task({ pipeline: "team" }), undefined)).toBeNull();
  });

  // Started in a console that was removed since: no console to go to and no turn to read.
  it("offers to start the task again when neither its console nor a turn is left", () => {
    expect(cardAction("needs_you", task({ console_key: "gone" }), undefined)).toBe("restart");
    expect(cardAction("needs_you", task({}), undefined)).toBe("restart");
    // A console that is still listed, even stopped, is where to go.
    expect(cardAction("needs_you", task({ console_key: "k" }), { sessionId: null, status: undefined })).toBe("console");
    // A team's card keeps having no button of its own.
    expect(cardAction("needs_you", task({ pipeline: "team" }), undefined)).toBeNull();
  });
});

describe("castOf", () => {
  const step = (id: string, role: string): AgentPipelineStep => ({
    id,
    kind: role ? "work" : "context",
    role,
    check: false,
    on_fail: "",
    retries: 0,
    folder: "",
    prompt: "",
    ask: false,
    object_to: "",
  });
  const agent = (fields: Partial<WorkspaceAgent>): WorkspaceAgent => ({
    id: "a1",
    workspace_id: "w1",
    name: "Architect",
    role: "architect",
    provider: "claude",
    model: "opus",
    effort: "",
    prompt: "Plan.",
    enabled: true,
    sort_order: 0,
    created_at: "",
    ...fields,
  });

  it("casts each step with the first enabled agent of its role that has a prompt", () => {
    const agents = [
      agent({ id: "off", name: "Off", enabled: false }),
      agent({ id: "mute", name: "Mute", prompt: " " }),
      agent({ id: "a1", name: "Architect", role: " Architect " }),
      agent({ id: "a2", name: "Second" }),
    ];
    expect(castOf({ steps: [step("plan", "architect"), step("write", "developer"), step("close", "")] }, agents)).toEqual([
      { step: "plan", role: "architect", agent: { name: "Architect", provider: "claude", model: "opus", effort: "" } },
      { step: "write", role: "developer", agent: null },
    ]);
  });
});

describe("where a turn read (TASK-029)", () => {
  it("names a folder by its last segment, whichever way its separators lean", () => {
    expect(folderName("/Users/me/Git/AI.Harness.Arquitectura")).toBe("AI.Harness.Arquitectura");
    expect(folderName("/Users/me/docs/")).toBe("docs");
    expect(folderName("C:\\work\\notes")).toBe("notes");
    expect(folderName("")).toBe("");
  });

  it("has words for the worktree and for elsewhere, and a context folder's own name", () => {
    expect(readPlace({ root: "/wt/task-1", kind: "work", files: 14 })).toEqual({ key: "tasks.detail.read.work", params: { files: 14 } });
    expect(readPlace({ root: "/ctx/harness", kind: "context", files: 0 })).toEqual({
      key: "tasks.detail.read.context",
      params: { folder: "harness", files: 0 },
    });
    expect(readPlace({ root: "", kind: "elsewhere", files: 2 })).toEqual({ key: "tasks.detail.read.elsewhere", params: { files: 2 } });
  });
});

describe("canReply", () => {
  const over = task({ status: "active", run: run({ state: "done" }) });

  it("is for a task whose background turn is over and that no console has", () => {
    expect(canReply(over, false)).toBe(true);
    expect(canReply(over, true)).toBe(false);
  });

  // TASK-008: what it names is not what has it — the console may have been removed since.
  it("does not ask what console the task names, only whether one has it", () => {
    const named = task({ ...over, console_key: "k1" });
    expect(canReply(named, hasConsole(named, []))).toBe(true);
    expect(canReply(named, hasConsole(named, [{ key: "k1" }]))).toBe(false);
  });

  it("is not for a task that waits, is finished, is working or is a team's card", () => {
    expect(canReply(task({ status: "pending", run: run({}) }), false)).toBe(false);
    expect(canReply(task({ status: "done", run: run({}) }), false)).toBe(false);
    expect(canReply(task({ status: "active", run: run({ state: "running" }) }), false)).toBe(false);
    expect(canReply(task({ status: "active", run: null }), false)).toBe(false);
    expect(canReply(task({ status: "active", run: run({}), pipeline: "team" }), false)).toBe(false);
  });
});

describe("hasConsole", () => {
  it("is a console the agents view holds, not a name the task kept", () => {
    expect(hasConsole({ console_key: "" }, [{ key: "" }])).toBe(false);
    expect(hasConsole({ console_key: "k1" }, [])).toBe(false);
    expect(hasConsole({ console_key: "k1" }, [{ key: "k2" }, { key: "k1" }])).toBe(true);
  });
});
