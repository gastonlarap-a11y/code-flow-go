import type { TranslationKey } from "../i18n/translations";
import type { AgentContender, AgentLaunchTemplate, AgentPipeline, AgentTaskLaunch, WorkspaceAgent } from "../../types/domain";
import { contextCliOf } from "./context";
import { EFFORT_LABEL, effortFor, modelAndEffort } from "./effort";
import { castOf, folderName } from "./taskDetail";
import { PIPELINE_LABEL, PLAN_THEN_IMPLEMENT, TEMPLATE_LABEL, pipelineToApprove, plansAhead } from "./tasks";

// How a task is to be started (TASK-033): what the dialog's choices amount to, which of them go
// together, and what they will do — in one place, so the dialog draws it and never decides it.

/** A sentence for the person: a key and what goes in it. */
export interface LaunchLine {
  key: TranslationKey;
  params: Record<string, string | number>;
}

/** What a launch is read against: the workspace's lists, and whether each has arrived. */
export interface LaunchContext {
  /** The presets a goal can be handed to, by id and label — and the command each types, where known. */
  presets: readonly { id: string; label: string; command?: string }[];
  /** Built-in and the workspace's own; `null` until they are loaded. */
  pipelines: readonly AgentPipeline[] | null;
  /** The workspace's enabled agents; `null` until they are loaded. */
  agents: readonly WorkspaceAgent[] | null;
  /** The engine agents' work is routed to: a background turn's, when nothing names another. */
  routedEngine?: string;
}

const line = (key: TranslationKey, params: Record<string, string | number> = {}): LaunchLine => ({ key, params });

/** What a new task's dialog starts on when nothing was chosen before. */
export function defaultLaunch(presetId: string): AgentTaskLaunch {
  return {
    mode: "console",
    preset: presetId,
    worktree: true,
    pipeline: "",
    approve_plan: false,
    who: "one",
    contenders: [],
    review_plan: false,
    agent: "",
    model: "",
    effort: "",
  };
}

/** A contender nothing was chosen for: as routed, on the engine's own model and effort. */
const NO_CONTENDER: AgentContender = { provider: "", model: "", effort: "" };

/** The contenders of a race of `count`, keeping what was chosen for those that stay. */
export function contendersFor(count: number, current: readonly AgentContender[]): AgentContender[] {
  return Array.from({ length: count }, (_, i) => current[i] ?? { ...NO_CONTENDER });
}

/** Whether two launches choose the same things: how a template is recognised in what a task keeps. */
export function sameLaunch(a: AgentTaskLaunch, b: AgentTaskLaunch): boolean {
  return (
    a.mode === b.mode &&
    a.preset === b.preset &&
    a.worktree === b.worktree &&
    a.pipeline === b.pipeline &&
    a.approve_plan === b.approve_plan &&
    a.who === b.who &&
    a.review_plan === b.review_plan &&
    a.agent === b.agent &&
    a.model === b.model &&
    a.effort === b.effort &&
    a.contenders.length === b.contenders.length &&
    a.contenders.every((contender, i) => {
      const other = b.contenders[i];
      return contender.provider === other?.provider && contender.model === other.model && contender.effort === other.effort;
    })
  );
}

/** The index of the first of the context steps a pipeline ends with — its closing (TASK-020) — or its length. */
export function closingAt(pipeline: Pick<AgentPipeline, "steps">): number {
  let at = pipeline.steps.length;
  while (at > 0 && pipeline.steps[at - 1]?.kind === "context") at--;
  return at;
}

/** The folders a pipeline's closing updates, by name, each once. */
export const closingFolders = (pipeline: Pick<AgentPipeline, "steps">): string[] => [
  ...new Set(pipeline.steps.slice(closingAt(pipeline)).map((step) => folderName(step.folder))),
];

/** A pipeline's name in the person's language: a built-in one has words, one of theirs its own name. */
export function pipelineName(pipeline: Pick<AgentPipeline, "id" | "name">, t: (key: TranslationKey) => string): string {
  const key = PIPELINE_LABEL[pipeline.id];
  return key ? t(key) : pipeline.name;
}

/** A launch template's name in the person's language: a built-in one has words, one of theirs its own name (TASK-036). */
export function templateLabel(template: Pick<AgentLaunchTemplate, "id" | "name">, t: (key: TranslationKey) => string): string {
  const key = TEMPLATE_LABEL[template.id];
  return key ? t(key) : template.name;
}

/**
 * Why a pipeline cannot be run by a race or a team, or null when it can. A group runs a pipeline's
 * closing once (TASK-020); a context step anywhere before it would be run by every task of the
 * group, all writing to the same folder at once — and a pipeline that is only its closing leaves
 * them nothing to do. One that only reads (TASK-035) leaves a race nothing to compare and a team
 * nothing to merge.
 */
export function groupBlock(pipeline: Pick<AgentPipeline, "steps"> | undefined): TranslationKey | null {
  if (!pipeline) return null;
  const closing = closingAt(pipeline);
  if (closing === 0 || pipeline.steps.slice(0, closing).some((step) => step.kind === "context")) return "tasks.launch.blocked.closing";
  return onlyReads(pipeline) ? "tasks.launch.blocked.readOnly" : null;
}

/**
 * Whether a pipeline has no step that works (TASK-035): `investigate` ends in a report, not in a
 * change. What it leaves under review is something to read, with no diff beside it.
 */
export function onlyReads(pipeline: Pick<AgentPipeline, "steps"> | undefined): boolean {
  return !!pipeline && !pipeline.steps.some((step) => step.kind === "work");
}

/** A launch as it will run: what it names found, what cannot go together taken apart. */
export interface ResolvedLaunch {
  launch: AgentTaskLaunch;
  /** The pipeline chosen, when it exists. */
  pipeline: AgentPipeline | undefined;
  /** The pipeline that runs: the one chosen, or — a single turn whose plan is approved — plan and work. */
  runs: AgentPipeline | undefined;
  agent: WorkspaceAgent | undefined;
  racing: boolean;
  teaming: boolean;
  /** Whether the plan can be the person's to approve (TASK-028): one agent's own run only. */
  canApprovePlan: boolean;
  approving: boolean;
  /** What the launch named that is no longer there, or that it cannot have: said, never silent. */
  notes: LaunchLine[];
}

/**
 * Reads a launch against the workspace as it is now. A launch kept with a task or a template may
 * name a pipeline, an agent or a preset that has been removed since; each falls back to its
 * default and is said. A list not loaded yet (`null`) drops nothing.
 */
export function resolveLaunch(stored: AgentTaskLaunch, context: LaunchContext): ResolvedLaunch {
  const notes: LaunchLine[] = [];
  const launch: AgentTaskLaunch = { ...stored, contenders: [...stored.contenders] };
  if (launch.mode === "") launch.mode = "console";

  if (!context.presets.some((preset) => preset.id === launch.preset)) {
    if (launch.preset !== "" && launch.mode === "console") notes.push(line("tasks.launch.missing.preset"));
    launch.preset = context.presets[0]?.id ?? "";
  }

  const background = launch.mode === "background";
  let pipeline = context.pipelines?.find((p) => p.id === launch.pipeline);
  if (launch.pipeline !== "" && context.pipelines && !pipeline) {
    if (background) notes.push(line("tasks.launch.missing.pipeline"));
    launch.pipeline = "";
  }
  if (!background) pipeline = undefined;

  let agent = context.agents?.find((a) => a.id === launch.agent);
  if (launch.agent !== "" && context.agents && !agent) {
    notes.push(line("tasks.launch.missing.agent"));
    launch.agent = "";
    launch.model = "";
    agent = undefined;
  }

  // A console is one agent's; a race and a team are background work.
  if (!background) launch.who = "one";
  const blocked = launch.who === "one" ? null : groupBlock(pipeline);
  if (blocked) {
    notes.push(line(blocked));
    launch.who = "one";
  }
  if (launch.who === "race" && launch.contenders.length < 2) launch.contenders = contendersFor(2, launch.contenders);
  if (launch.who !== "race") launch.contenders = [];

  const racing = background && launch.who === "race";
  const teaming = background && launch.who === "team";
  const canApprovePlan = background && !racing && !teaming && (launch.pipeline === "" || (!!pipeline && plansAhead(pipeline)));
  const approving = canApprovePlan && launch.approve_plan;
  const runsId = approving ? pipelineToApprove(launch.pipeline, true) : launch.pipeline;
  const runs = background ? context.pipelines?.find((p) => p.id === runsId) : undefined;

  return { launch, pipeline, runs, agent, racing, teaming, canApprovePlan, approving, notes };
}

/**
 * The template the dialog's choices are the same as, or undefined (TASK-033): the one picked while
 * what it set still stands, and failing that any other. Each is compared as it would run here — a
 * built-in one names no console preset, and one of the person's may name a pipeline that is gone —
 * so a template is recognised by what choosing it does, not by what it stores.
 */
export function templateOf(
  templates: readonly AgentLaunchTemplate[],
  pickedId: string,
  launch: AgentTaskLaunch,
  context: LaunchContext,
): AgentLaunchTemplate | undefined {
  const same = (template: AgentLaunchTemplate) => sameLaunch(resolveLaunch(template.launch, context).launch, launch);
  const picked = templates.find((template) => template.id === pickedId);
  return picked && same(picked) ? picked : templates.find(same);
}

/** Whether the agent and the model of a single turn are the person's to choose: a pipeline casts its own. */
export const choosesAgent = (resolved: ResolvedLaunch): boolean =>
  resolved.launch.mode === "background" && resolved.launch.pipeline === "" && !resolved.approving && !resolved.racing && !resolved.teaming;

/** Whether the worktree is a choice: a pipeline, a race and a team always work in their own. */
export const choosesWorktree = (resolved: ResolvedLaunch): boolean =>
  resolved.launch.mode === "console" || (resolved.launch.pipeline === "" && !resolved.approving && !resolved.racing && !resolved.teaming);

/**
 * The engine a launch's model and effort are chosen from (TASK-034): a console's by the program its
 * preset types, a single turn's by its agent, and otherwise the one agents' work is routed to. ""
 * when it cannot be told: a console that is neither Claude Code nor Codex, or nothing routed.
 */
export function launchEngine(resolved: ResolvedLaunch, context: LaunchContext): string {
  const { launch } = resolved;
  if (launch.mode === "console") {
    return contextCliOf(context.presets.find((preset) => preset.id === launch.preset)?.command ?? "") ?? "";
  }
  // A pipeline's steps and a team's parts each have an agent of their own; the choice is for those that name nothing.
  return (choosesAgent(resolved) ? resolved.agent?.provider : "") || context.routedEngine || "";
}

/**
 * Whether the launch has a model and an effort of its own (TASK-034). A race names them for each
 * contender; a console takes them only when its program is one that does (AGT-036).
 */
export const choosesEngine = (resolved: ResolvedLaunch, context: LaunchContext): boolean =>
  !resolved.racing && (resolved.launch.mode === "background" || launchEngine(resolved, context) !== "");

/**
 * The engine a model is sent with (TASK-034), "" with no model: as routed. A model is an engine's
 * — chosen from that engine's list — and the runner hands it only to the steps that run on it; a
 * step whose agent is on another engine works on its own default.
 */
export const engineOf = (model: string, engine: string): string => (model === "" ? "" : engine);

/** Whether the launch's model and effort are for every step that names none, rather than for one turn. */
export const sharesEngine = (resolved: ResolvedLaunch): boolean => resolved.launch.mode === "background" && !choosesAgent(resolved);

/**
 * The sentence for a launch's model and effort, or null when it names neither. An effort its engine
 * does not take is never asked of it (AI-064), so it is not promised here.
 */
function engineLine(resolved: ResolvedLaunch, context: LaunchContext, t: (key: TranslationKey) => string): LaunchLine | null {
  const { launch } = resolved;
  const engine = launchEngine(resolved, context);
  const level = engine === "" ? launch.effort : effortFor(engine, launch.effort);
  const labelKey = EFFORT_LABEL[level];
  const effort = labelKey ? t(labelKey).toLowerCase() : level;
  if (launch.model === "" && effort === "") return null;
  if (sharesEngine(resolved)) return line("tasks.summary.shared", { what: modelAndEffort(launch.model, effort) });
  if (effort === "") return line("tasks.summary.model", { model: launch.model });
  return launch.model === "" ? line("tasks.summary.effort", { effort }) : line("tasks.summary.modelEffort", { model: launch.model, effort });
}

/**
 * What the launch will do, in sentences (TASK-033): the dialog's answer to "what happens if I
 * press Start", before pressing it.
 */
export function describeLaunch(resolved: ResolvedLaunch, context: LaunchContext, t: (key: TranslationKey) => string): LaunchLine[] {
  const { launch, runs, agent } = resolved;
  const lines: LaunchLine[] = [];
  const place = () => lines.push(line(launch.worktree || !choosesWorktree(resolved) ? "tasks.summary.worktree" : "tasks.summary.inPlace"));
  const engine = () => {
    const said = choosesEngine(resolved, context) ? engineLine(resolved, context, t) : null;
    if (said) lines.push(said);
  };

  if (launch.mode === "console") {
    const preset = context.presets.find((p) => p.id === launch.preset);
    lines.push(line("tasks.summary.console", { preset: preset?.label ?? "" }));
    if (agent) lines.push(line("tasks.summary.asAgent", { agent: agent.name }));
    engine();
    place();
    return lines;
  }

  const each = (pipelineKey: TranslationKey, singleKey: TranslationKey) =>
    lines.push(resolved.pipeline ? line(pipelineKey, { pipeline: pipelineName(resolved.pipeline, t) }) : line(singleKey));
  // A group runs the pipeline's closing once: said, with the folders, when it has one.
  const closes = (key: TranslationKey) => {
    const folders = resolved.pipeline ? closingFolders(resolved.pipeline) : [];
    if (folders.length > 0) lines.push(line(key, { folders: folders.join(", ") }));
  };

  if (resolved.racing) {
    lines.push(line("tasks.summary.race", { count: launch.contenders.length }));
    each("tasks.summary.each.pipeline", "tasks.summary.each.single");
    closes("tasks.summary.race.closing");
    return lines;
  }
  if (resolved.teaming) {
    lines.push(line("tasks.summary.team"));
    if (launch.review_plan) lines.push(line("tasks.summary.teamPlanFirst"));
    each("tasks.summary.part.pipeline", "tasks.summary.part.single");
    engine();
    closes("tasks.summary.team.closing");
    return lines;
  }

  if (runs && runs.id !== PLAN_THEN_IMPLEMENT) {
    const cast = new Map(castOf(runs, context.agents ?? []).map((member) => [member.step, member.agent?.name]));
    const steps = runs.steps.map((step) => (cast.get(step.id) ? `${step.id} (${cast.get(step.id)})` : step.id)).join(" → ");
    // A pipeline of one step — `investigate`, `implement-verify-repair` — is not "1 steps".
    lines.push(
      runs.steps.length === 1
        ? line("tasks.summary.pipelineOne", { steps })
        : line("tasks.summary.pipeline", { count: runs.steps.length, steps }),
    );
    if (resolved.approving) lines.push(line("tasks.summary.stopsAtPlan"));
    engine();
    const folders = [...new Set(runs.steps.filter((step) => step.kind === "context").map((step) => folderName(step.folder)))];
    if (folders.length > 0) lines.push(line("tasks.summary.closing", { folders: folders.join(", ") }));
  } else {
    lines.push(line(resolved.approving ? "tasks.summary.planFirst" : "tasks.summary.single"));
    // The agent is one turn's (TASK-026): a plan to approve is two steps, cast by role.
    if (agent && choosesAgent(resolved)) lines.push(line("tasks.summary.asAgent", { agent: agent.name }));
    engine();
  }
  place();
  return lines;
}

/** What the engine refuses a start with, where it has words in the person's language. */
const ENGINE_ERRORS: readonly [fragment: string, key: TranslationKey][] = [
  ["runs one task at a time", "tasks.launch.blocked.closing"],
  ["only reads leaves nothing to compare", "tasks.launch.blocked.readOnly"],
  ["built-in launch template cannot be changed", "tasks.template.builtinError"],
  ["has no project to work in", "tasks.needsProject"],
  ["is already running", "tasks.error.busy"],
  ["unknown pipeline", "tasks.launch.missing.pipeline"],
  ["unattended runs are not available", "tasks.error.noEngine"],
];

/** The key of an engine's refusal, or null when it is to be shown as it came. */
export function launchErrorKey(message: string): TranslationKey | null {
  return ENGINE_ERRORS.find(([fragment]) => message.includes(fragment))?.[1] ?? null;
}

/** The setting that remembers what a workspace's last task was started with (TASK-033). */
export const lastLaunchKey = (workspaceId: string): string => `agent_tasks_last_launch:${workspaceId}`;

/** What was started last in a workspace: the launch, and the template it came from when it did. */
export interface LastLaunch {
  template: string;
  launch: AgentTaskLaunch;
}

/** Reads a stored last launch; anything that is not one is null, and the dialog starts on its defaults. */
export function parseLastLaunch(stored: string | null | undefined): LastLaunch | null {
  if (!stored) return null;
  try {
    const parsed: unknown = JSON.parse(stored);
    if (typeof parsed !== "object" || parsed === null) return null;
    // The cast: narrowed to an object just above; each field read is checked before it is used.
    const { template, launch } = parsed as { template?: unknown; launch?: Partial<AgentTaskLaunch> };
    if (typeof launch !== "object" || launch === null || (launch.mode !== "console" && launch.mode !== "background")) return null;
    return {
      template: typeof template === "string" ? template : "",
      launch: {
        ...defaultLaunch(typeof launch.preset === "string" ? launch.preset : ""),
        ...launch,
        // One kept before a contender had an effort has none: "", as a new one starts.
        contenders: Array.isArray(launch.contenders) ? launch.contenders.map((contender) => ({ ...NO_CONTENDER, ...contender })) : [],
      },
    };
  } catch {
    return null; // not JSON: written by nothing this version knows
  }
}
