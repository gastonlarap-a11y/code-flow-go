import { describe, expect, it } from "vitest";
import {
  choosesAgent,
  choosesEngine,
  choosesWorktree,
  closingFolders,
  contendersFor,
  defaultLaunch,
  describeLaunch,
  groupBlock,
  launchEngine,
  launchErrorKey,
  onlyReads,
  parseLastLaunch,
  resolveLaunch,
  sameLaunch,
  sharesEngine,
  templateLabel,
  templateOf,
  type LaunchContext,
} from "./taskLaunch";
import type { AgentLaunchTemplate, AgentPipeline, AgentPipelineStep, AgentTaskLaunch, WorkspaceAgent } from "../../types/domain";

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
  id: "a1", workspace_id: "w1", name: "Architect", role: "architect", provider: "claude", model: "opus", effort: "", prompt: "You plan.",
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
    const race = resolveLaunch(launch({ mode: "background", who: "race", contenders: [{ provider: "codex", model: "", effort: "high" }] }), context);
    expect(race.racing).toBe(true);
    expect(race.launch.contenders).toEqual([
      { provider: "codex", model: "", effort: "high" },
      { provider: "", model: "", effort: "" },
    ]);
    expect(
      resolveLaunch(launch({ mode: "background", who: "one", contenders: [{ provider: "x", model: "", effort: "" }] }), context).launch.contenders,
    ).toEqual([]);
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

  // TASK-035: a race compares changes and a team merges them, and there would be none.
  it("takes a race or a team off a pipeline that only reads, and says so", () => {
    const report = pipeline("investigate", [step("report", "plan", "architect")]);
    const reading: LaunchContext = { ...context, pipelines: [report, plain] };
    expect(groupBlock(report)).toBe("tasks.launch.blocked.readOnly");
    expect(groupBlock(pipeline("judged", [step("plan", "plan"), step("check", "review")]))).toBe("tasks.launch.blocked.readOnly");

    const resolved = resolveLaunch(launch({ mode: "background", who: "race", pipeline: "investigate" }), reading);
    expect(resolved.racing).toBe(false);
    expect(resolved.launch).toMatchObject({ who: "one", contenders: [] });
    expect(resolved.notes.map((note) => note.key)).toEqual(["tasks.launch.blocked.readOnly"]);
    // One agent runs it as it is.
    expect(resolveLaunch(launch({ mode: "background", pipeline: "investigate" }), reading).notes).toEqual([]);

    // The same question a card under review asks: is there a change to look at, or a report?
    expect(onlyReads(report)).toBe(true);
    expect(onlyReads(plain)).toBe(false);
    // A task with no pipeline is a single turn that works.
    expect(onlyReads(undefined)).toBe(false);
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

  // Seen in the running app: the pipelines of one step said "1 steps".
  it("says a pipeline of one step as one step", () => {
    const alone = pipeline("alone", [step("report", "plan", "architect")]);
    const withAlone: LaunchContext = { ...context, pipelines: [...(context.pipelines ?? []), alone] };
    const lines = describeLaunch(resolveLaunch(launch({ mode: "background", pipeline: "alone" }), withAlone), withAlone, (key) => key);
    expect(lines[0]?.key).toBe("tasks.summary.pipelineOne");
    expect(lines[0]?.params).toEqual({ steps: "report (Architect)" });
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

// TASK-034: a launch's model and effort — whose they are, and what the summary promises of them.
describe("a launch's model and effort", () => {
  const presets = [
    { id: "claude", label: "Claude Code", command: "claude" },
    { id: "codex", label: "Codex", command: "/opt/bin/codex --search" },
    { id: "opencode", label: "OpenCode", command: "opencode" },
  ];
  const on = (routedEngine: string): LaunchContext => ({ ...context, presets, routedEngine });
  const said = (stored: AgentTaskLaunch, where: LaunchContext) =>
    describeLaunch(resolveLaunch(stored, where), where, (key) => key).filter((sentence) =>
      ["tasks.summary.model", "tasks.summary.effort", "tasks.summary.modelEffort", "tasks.summary.shared"].includes(sentence.key),
    );

  it("are chosen from the console's program, a turn's agent, or where agents' work is routed", () => {
    const engine = (stored: AgentTaskLaunch, where: LaunchContext) => launchEngine(resolveLaunch(stored, where), where);
    expect(engine(launch({ preset: "codex" }), on("claude"))).toBe("codex");
    expect(engine(launch({ preset: "opencode" }), on("claude"))).toBe("");
    expect(engine(launch({ mode: "background" }), on("codex"))).toBe("codex");
    expect(engine(launch({ mode: "background", agent: "a1" }), on("codex"))).toBe("claude");
    // A pipeline casts its own steps: the agent left chosen is not theirs.
    expect(engine(launch({ mode: "background", agent: "a1", pipeline: "plain" }), on("codex"))).toBe("codex");
    expect(engine(launch({ mode: "background" }), context)).toBe("");
  });

  it("are a choice wherever something is started on them, and each contender's in a race", () => {
    const chooses = (stored: AgentTaskLaunch, where: LaunchContext) => choosesEngine(resolveLaunch(stored, where), where);
    expect(chooses(launch({ preset: "claude" }), on("claude"))).toBe(true);
    expect(chooses(launch({ preset: "opencode" }), on("claude"))).toBe(false);
    expect(chooses(launch({ mode: "background", pipeline: "plain" }), on("claude"))).toBe(true);
    expect(chooses(launch({ mode: "background", who: "team" }), on("claude"))).toBe(true);
    expect(chooses(launch({ mode: "background", who: "race", contenders: contendersFor(2, []) }), on("claude"))).toBe(false);
  });

  it("are one turn's, or what a pipeline's steps and a team's parts fall back to", () => {
    const shares = (stored: AgentTaskLaunch) => sharesEngine(resolveLaunch(stored, context));
    expect(shares(launch({ mode: "background" }))).toBe(false);
    expect(shares(launch({}))).toBe(false);
    expect(shares(launch({ mode: "background", pipeline: "plain" }))).toBe(true);
    expect(shares(launch({ mode: "background", approve_plan: true }))).toBe(true);
    expect(shares(launch({ mode: "background", who: "team" }))).toBe(true);
  });

  it("are said as they will be asked for", () => {
    expect(said(launch({ mode: "background", model: "opus" }), on("claude"))).toEqual([{ key: "tasks.summary.model", params: { model: "opus" } }]);
    expect(said(launch({ mode: "background", effort: "high" }), on("claude"))).toEqual([{ key: "tasks.summary.effort", params: { effort: "effort.high" } }]);
    expect(said(launch({ mode: "background", model: "opus", effort: "max" }), on("claude"))).toEqual([
      { key: "tasks.summary.modelEffort", params: { model: "opus", effort: "effort.max" } },
    ]);
    expect(said(launch({ preset: "codex", effort: "low" }), on("claude"))).toEqual([{ key: "tasks.summary.effort", params: { effort: "effort.low" } }]);
    expect(said(launch({ mode: "background", pipeline: "plain", model: "opus", effort: "xhigh" }), on("claude"))).toEqual([
      { key: "tasks.summary.shared", params: { what: "opus · effort.xhigh" } },
    ]);
    expect(said(launch({ mode: "background", who: "team", effort: "high" }), on("claude"))).toEqual([
      { key: "tasks.summary.shared", params: { what: "effort.high" } },
    ]);
    expect(said(launch({ mode: "background" }), on("claude"))).toEqual([]);
  });

  it("promise no effort of an engine that takes none, nor anything of a program that is told nothing", () => {
    expect(said(launch({ mode: "background", effort: "high" }), on("opencode"))).toEqual([]);
    expect(said(launch({ mode: "background", model: "big", effort: "high" }), on("opencode"))).toEqual([{ key: "tasks.summary.model", params: { model: "big" } }]);
    expect(said(launch({ preset: "opencode", model: "opus", effort: "high" }), on("claude"))).toEqual([]);
    // A race names them per contender: what was left on the launch is not started on.
    expect(said(launch({ mode: "background", who: "race", contenders: contendersFor(2, []), model: "opus", effort: "high" }), on("claude"))).toEqual([]);
  });

  it("are not said of an agent that a plan to approve does not work as", () => {
    const lines = describeLaunch(resolveLaunch(launch({ mode: "background", agent: "a1", approve_plan: true }), context), context, (key) => key);
    expect(lines.map((sentence) => sentence.key)).toEqual(["tasks.summary.planFirst", "tasks.summary.worktree"]);
  });

  it("read a contender kept before it had an effort as having none", () => {
    const stored = JSON.stringify({ template: "", launch: { ...launch({ mode: "background", who: "race" }), contenders: [{ provider: "codex", model: "o" }] } });
    expect(parseLastLaunch(stored)?.launch.contenders).toEqual([{ provider: "codex", model: "o", effort: "" }]);
  });
});

describe("launchErrorKey", () => {
  it("has words for what the engine refuses a start with, and none for anything else", () => {
    expect(launchErrorKey("Error: a pipeline that updates a context folder before its last steps runs one task at a time: it cannot be used for a race or a team")).toBe(
      "tasks.launch.blocked.closing",
    );
    expect(launchErrorKey("this task has no project to work in")).toBe("tasks.needsProject");
    expect(launchErrorKey("Error: a pipeline that only reads leaves nothing to compare or merge: it cannot be used for a race or a team")).toBe(
      "tasks.launch.blocked.readOnly",
    );
    expect(launchErrorKey("Error: a built-in launch template cannot be changed: keep it under another name and change the copy")).toBe(
      "tasks.template.builtinError",
    );
    expect(launchErrorKey("git: not a repository")).toBeNull();
  });
});

// TASK-036: the templates that come with the application.
describe("a launch template", () => {
  const builtin: AgentLaunchTemplate = {
    id: "builtin:quick-change",
    name: "Quick change",
    builtin: true,
    // As Go sends it: no console preset, no engine, no model.
    launch: { ...defaultLaunch(""), mode: "background", pipeline: "plain", effort: "medium" },
  };
  const mine: AgentLaunchTemplate = { id: "tpl-1", name: "Mío", builtin: false, launch: launch({ mode: "background", pipeline: "full" }) };
  const t = (key: string) => `«${key}»`;

  it("is called in the person's language when it is built in, and by its own name otherwise", () => {
    expect(templateLabel(builtin, t)).toBe("«tasks.template.builtin.quickChange»");
    expect(templateLabel(mine, t)).toBe("Mío");
    expect(templateLabel({ id: "builtin:from-a-newer-version", name: "Something new" }, t)).toBe("Something new");
  });

  it("is recognised by what choosing it does, not by what it stores", () => {
    const chosen = resolveLaunch(builtin.launch, context).launch;
    expect(chosen.preset).toBe("claude"); // the dialog has a preset; the template names none
    expect(templateOf([builtin, mine], "", chosen, context)).toBe(builtin);
    expect(templateOf([builtin, mine], "", { ...chosen, effort: "high" }, context)).toBeUndefined();
    expect(templateOf([builtin, mine], "", resolveLaunch(mine.launch, context).launch, context)).toBe(mine);
  });

  it("is the one picked while what it set still stands, among several that choose the same", () => {
    const twin: AgentLaunchTemplate = { ...builtin, id: "tpl-2", name: "The same, kept", builtin: false };
    const chosen = resolveLaunch(builtin.launch, context).launch;
    expect(templateOf([builtin, twin], "tpl-2", chosen, context)).toBe(twin);
    expect(templateOf([builtin, twin], "gone", chosen, context)).toBe(builtin);
  });
});

describe("sameLaunch", () => {
  it("tells a template's choices from ones changed since", () => {
    const none = { provider: "", model: "", effort: "" };
    const kept = launch({ mode: "background", who: "race", contenders: [{ ...none, provider: "claude" }, { ...none, provider: "codex" }] });
    expect(sameLaunch(kept, { ...kept, contenders: [...kept.contenders] })).toBe(true);
    expect(sameLaunch(kept, { ...kept, approve_plan: true })).toBe(false);
    expect(sameLaunch(kept, { ...kept, contenders: [kept.contenders[0] ?? none, { ...none, provider: "codex", model: "o" }] })).toBe(false);
    // The same model at another effort is another race (TASK-034).
    expect(sameLaunch(kept, { ...kept, contenders: [kept.contenders[0] ?? none, { ...none, provider: "codex", effort: "max" }] })).toBe(false);
    expect(sameLaunch(kept, { ...kept, effort: "high" })).toBe(false);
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
