import { describe, expect, it } from "vitest";
import {
  choosesAgent,
  choosesWorktree,
  closingFolders,
  contendersFor,
  defaultLaunch,
  describeLaunch,
  groupBlock,
  launchErrorKey,
  parseLastLaunch,
  resolveLaunch,
  sameLaunch,
  type LaunchContext,
} from "./taskLaunch";
import type { AgentPipeline, AgentPipelineStep, AgentTaskLaunch, WorkspaceAgent } from "../../types/domain";

const step = (id: string, kind: AgentPipelineStep["kind"], role = ""): AgentPipelineStep => ({
  id,
  kind,
  role,
  check: false,
  on_fail: "",
  retries: 0,
  folder: kind === "context" ? "/ctx/AI.Harness" : "",
  prompt: "",
  ask: false,
  object_to: "",
});
const pipeline = (id: string, steps: AgentPipelineStep[]): AgentPipeline => ({ id, name: id, steps, max_minutes: 0, max_usd: 0, builtin: false });

const planImplement = pipeline("plan-implement", [step("plan", "plan", "architect"), step("implement", "work", "developer")]);
const full = pipeline("full", [step("plan", "plan", "architect"), step("build", "work", "developer"), step("close", "context")]);
const midway = pipeline("midway", [step("note", "context"), step("build", "work", "developer")]);
const plain = pipeline("plain", [step("build", "work", "developer"), step("check", "review", "reviewer")]);

const architect: WorkspaceAgent = {
  id: "a1", workspace_id: "w1", name: "Architect", role: "architect", provider: "claude", model: "opus", prompt: "You plan.",
  enabled: true, sort_order: 0, created_at: "",
};

const context: LaunchContext = {
  presets: [{ id: "claude", label: "Claude Code" }],
  pipelines: [planImplement, full, plain, midway],
  agents: [architect],
};
const launch = (fields: Partial<AgentTaskLaunch>): AgentTaskLaunch => ({ ...defaultLaunch("claude"), ...fields });
const keys = (stored: AgentTaskLaunch) =>
  describeLaunch(resolveLaunch(stored, context), context, (key) => key).map((sentence) => sentence.key);

describe("resolveLaunch", () => {
  it("reads a task whose dialog was never filled in as a console on the first preset", () => {
    const resolved = resolveLaunch(launch({ mode: "", preset: "" }), context);
    expect(resolved.launch).toMatchObject({ mode: "console", preset: "claude", who: "one" });
    expect(resolved.notes).toEqual([]);
  });

  it("says what the launch named that is gone, and falls back to the default of each", () => {
    const resolved = resolveLaunch(launch({ mode: "background", pipeline: "removed", agent: "nobody", model: "opus" }), context);
    expect(resolved.launch).toMatchObject({ pipeline: "", agent: "", model: "" });
    expect(resolved.notes.map((note) => note.key)).toEqual(["tasks.launch.missing.pipeline", "tasks.launch.missing.agent"]);

    const console = resolveLaunch(launch({ preset: "gone" }), context);
    expect(console.launch.preset).toBe("claude");
    expect(console.notes.map((note) => note.key)).toEqual(["tasks.launch.missing.preset"]);
  });

  it("drops nothing while a list has not arrived", () => {
    const loading: LaunchContext = { ...context, pipelines: null, agents: null };
    const resolved = resolveLaunch(launch({ mode: "background", pipeline: "full", agent: "a1" }), loading);
    expect(resolved.launch).toMatchObject({ pipeline: "full", agent: "a1" });
    expect(resolved.notes).toEqual([]);
  });

  it("keeps a race and a team for the background, and a race at two contenders or more", () => {
    expect(resolveLaunch(launch({ mode: "console", who: "team" }), context)).toMatchObject({ teaming: false, launch: { who: "one" } });
    const race = resolveLaunch(launch({ mode: "background", who: "race", contenders: [{ provider: "codex", model: "" }] }), context);
    expect(race.racing).toBe(true);
    expect(race.launch.contenders).toEqual([
      { provider: "codex", model: "" },
      { provider: "", model: "" },
    ]);
    expect(resolveLaunch(launch({ mode: "background", who: "one", contenders: [{ provider: "x", model: "" }] }), context).launch.contenders).toEqual([]);
  });

  // TASK-020: several tasks would all write to the same folder at once.
  it("takes a race or a team off a pipeline that updates a context folder before its end, and says so", () => {
    const resolved = resolveLaunch(launch({ mode: "background", who: "team", pipeline: "midway" }), context);
    expect(resolved.teaming).toBe(false);
    expect(resolved.launch.who).toBe("one");
    expect(resolved.notes.map((note) => note.key)).toEqual(["tasks.launch.blocked.closing"]);
    expect(groupBlock(midway)).toBe("tasks.launch.blocked.closing");
    expect(groupBlock(pipeline("only", [step("note", "context")]))).toBe("tasks.launch.blocked.closing");
    expect(groupBlock(plain)).toBeNull();
    expect(groupBlock(undefined)).toBeNull();
  });

  // The closing is the group's to run, once: the contender kept, or the team on all it merged.
  it("lets a race or a team run a pipeline that only ends in a context folder, and says who updates it", () => {
    expect(groupBlock(full)).toBeNull();
    expect(closingFolders(full)).toEqual(["AI.Harness"]);
    expect(closingFolders(plain)).toEqual([]);

    const team = resolveLaunch(launch({ mode: "background", who: "team", pipeline: "full" }), context);
    expect(team.teaming).toBe(true);
    expect(team.notes).toEqual([]);
    expect(describeLaunch(team, context, (key) => key).at(-1)).toEqual({ key: "tasks.summary.team.closing", params: { folders: "AI.Harness" } });

    const race = resolveLaunch(launch({ mode: "background", who: "race", pipeline: "full", contenders: contendersFor(2, []) }), context);
    expect(race.racing).toBe(true);
    expect(describeLaunch(race, context, (key) => key).at(-1)).toEqual({ key: "tasks.summary.race.closing", params: { folders: "AI.Harness" } });
  });

  // TASK-028: one agent's own run only, and only where there is a plan to approve.
  it("lets the plan be approved for a single turn and for a pipeline that plans ahead", () => {
    const single = resolveLaunch(launch({ mode: "background", approve_plan: true }), context);
    expect(single).toMatchObject({ canApprovePlan: true, approving: true });
    expect(single.runs?.id).toBe("plan-implement");

    expect(resolveLaunch(launch({ mode: "background", pipeline: "full", approve_plan: true }), context).approving).toBe(true);
    expect(resolveLaunch(launch({ mode: "background", pipeline: "plain", approve_plan: true }), context).canApprovePlan).toBe(false);
    expect(resolveLaunch(launch({ mode: "background", who: "team", approve_plan: true }), context).approving).toBe(false);
    expect(resolveLaunch(launch({ mode: "console", approve_plan: true }), context).approving).toBe(false);
  });

  it("offers the agent and the worktree only where they are a choice", () => {
    const single = resolveLaunch(launch({ mode: "background" }), context);
    expect([choosesAgent(single), choosesWorktree(single)]).toEqual([true, true]);
    const piped = resolveLaunch(launch({ mode: "background", pipeline: "plain" }), context);
    expect([choosesAgent(piped), choosesWorktree(piped)]).toEqual([false, false]);
    const approved = resolveLaunch(launch({ mode: "background", approve_plan: true }), context);
    expect([choosesAgent(approved), choosesWorktree(approved)]).toEqual([false, false]);
    const console = resolveLaunch(launch({}), context);
    expect([choosesAgent(console), choosesWorktree(console)]).toEqual([false, true]);
  });
});

describe("describeLaunch", () => {
  it("says a console, who works in it and where", () => {
    expect(keys(launch({ agent: "a1" }))).toEqual(["tasks.summary.console", "tasks.summary.asAgent", "tasks.summary.worktree"]);
    expect(keys(launch({ worktree: false }))).toEqual(["tasks.summary.console", "tasks.summary.inPlace"]);
  });

  it("says a single turn, and the plan it stops at when that is to be approved", () => {
    expect(keys(launch({ mode: "background", agent: "a1", model: "sonnet", worktree: false }))).toEqual([
      "tasks.summary.single",
      "tasks.summary.asAgent",
      "tasks.summary.model",
      "tasks.summary.inPlace",
    ]);
    expect(keys(launch({ mode: "background", approve_plan: true, worktree: false }))).toEqual(["tasks.summary.planFirst", "tasks.summary.worktree"]);
  });

  it("names a pipeline's steps with who does each, its stop and the folder it closes in", () => {
    const resolved = resolveLaunch(launch({ mode: "background", pipeline: "full", approve_plan: true }), context);
    const lines = describeLaunch(resolved, context, (key) => key);
    expect(lines.map((sentence) => sentence.key)).toEqual([
      "tasks.summary.pipeline",
      "tasks.summary.stopsAtPlan",
      "tasks.summary.closing",
      "tasks.summary.worktree",
    ]);
    expect(lines[0]?.params).toEqual({ count: 3, steps: "plan (Architect) → build → close" });
    expect(lines[2]?.params).toEqual({ folders: "AI.Harness" });
  });

  it("says a race and a team, and what each of theirs runs", () => {
    expect(keys(launch({ mode: "background", who: "race", contenders: contendersFor(3, []) }))).toEqual(["tasks.summary.race", "tasks.summary.each.single"]);
    expect(keys(launch({ mode: "background", who: "team", pipeline: "plain", review_plan: true }))).toEqual([
      "tasks.summary.team",
      "tasks.summary.teamPlanFirst",
      "tasks.summary.part.pipeline",
    ]);
  });
});

describe("launchErrorKey", () => {
  it("has words for what the engine refuses a start with, and none for anything else", () => {
    expect(launchErrorKey("Error: a pipeline that updates a context folder before its last steps runs one task at a time: it cannot be used for a race or a team")).toBe(
      "tasks.launch.blocked.closing",
    );
    expect(launchErrorKey("this task has no project to work in")).toBe("tasks.needsProject");
    expect(launchErrorKey("git: not a repository")).toBeNull();
  });
});

describe("sameLaunch", () => {
  it("tells a template's choices from ones changed since", () => {
    const kept = launch({ mode: "background", who: "race", contenders: [{ provider: "claude", model: "" }, { provider: "codex", model: "" }] });
    expect(sameLaunch(kept, { ...kept, contenders: [...kept.contenders] })).toBe(true);
    expect(sameLaunch(kept, { ...kept, approve_plan: true })).toBe(false);
    expect(sameLaunch(kept, { ...kept, contenders: [kept.contenders[0] ?? { provider: "", model: "" }, { provider: "codex", model: "o" }] })).toBe(false);
    expect(sameLaunch(kept, { ...kept, contenders: [] })).toBe(false);
  });
});

describe("parseLastLaunch", () => {
  it("reads what was kept, and nothing from what is not one", () => {
    const kept = JSON.stringify({ template: "t1", launch: launch({ mode: "background", pipeline: "full" }) });
    expect(parseLastLaunch(kept)).toEqual({ template: "t1", launch: launch({ mode: "background", pipeline: "full" }) });
    // Written by an earlier version: what it lacks takes its default.
    expect(parseLastLaunch(JSON.stringify({ launch: { mode: "console", preset: "claude" } }))).toEqual({ template: "", launch: launch({}) });
    for (const stored of [null, "", "{not json", "true", JSON.stringify({ launch: { mode: "" } }), JSON.stringify({ template: "t1" })]) {
      expect(parseLastLaunch(stored)).toBeNull();
    }
  });
});
