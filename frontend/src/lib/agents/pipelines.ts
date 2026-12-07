import type { AgentPipeline, AgentPipelineStep } from "../../types/domain";

/**
 * Editing a pipeline (TASK-017). Everything here is pure: the dialog holds a draft, these change
 * it, and the backend alone decides whether the result can run — `Pipeline.validate` is the rule,
 * and re-stating it here would be a second one to keep in step.
 */

/** The roles the built-in set knows, in the order a step's picker lists them (TASK-011). */
export const STEP_ROLES = ["developer", "backend", "frontend", "qa", "architect", "reviewer", "security", "lead"] as const;

export const STEP_KINDS: readonly AgentPipelineStep["kind"][] = ["plan", "work", "review", "context"];

/** A pipeline that has not been saved: one step that writes and is checked. */
export function draftPipeline(name: string): AgentPipeline {
  return {
    id: "",
    name,
    steps: [
      { id: "implement", kind: "work", role: "developer", check: true, on_fail: "", retries: 2, folder: "", prompt: "", ask: false, object_to: "" },
    ],
    max_minutes: 120,
    max_usd: 0,
    builtin: false,
  };
}

/** A copy to edit: unsaved, the person's own, under a name of its own. */
export function duplicatePipeline(pipeline: AgentPipeline, name: string): AgentPipeline {
  return { ...pipeline, id: "", name, builtin: false, steps: pipeline.steps.map((step) => ({ ...step })) };
}

/** An id no step of the list has: the kind, then the kind with a number. */
function freeStepId(steps: readonly AgentPipelineStep[], kind: AgentPipelineStep["kind"]): string {
  const taken = new Set(steps.map((step) => step.id));
  if (!taken.has(kind)) return kind;
  for (let n = 2; ; n++) {
    if (!taken.has(`${kind}-${n}`)) return `${kind}-${n}`;
  }
}

const DEFAULT_ROLE: Record<AgentPipelineStep["kind"], string> = {
  plan: "architect",
  work: "developer",
  review: "reviewer",
  // Nobody in particular: the folder's own instructions say how to work in it (TASK-020).
  context: "",
};

/**
 * The pipeline with one more step at its end. A review is sent back to the last step that writes
 * — or, added right after a plan, to that plan, which it then checks (TASK-042); a context step
 * starts on `folder`, when the workspace has one an agent may change.
 */
export function addStep(pipeline: AgentPipeline, kind: AgentPipelineStep["kind"], folder = ""): AgentPipeline {
  const sentBackTo = checkablePlan(pipeline.steps, pipeline.steps.length) ?? [...pipeline.steps].reverse().find((step) => step.kind === "work");
  const step: AgentPipelineStep = {
    id: freeStepId(pipeline.steps, kind),
    kind,
    role: DEFAULT_ROLE[kind],
    check: kind === "work",
    on_fail: kind === "review" ? (sentBackTo?.id ?? "") : "",
    retries: kind === "plan" || kind === "context" ? 0 : 2,
    folder: kind === "context" ? folder : "",
    prompt: "",
    ask: false,
    object_to: "",
  };
  return { ...pipeline, steps: [...pipeline.steps, step] };
}

/** The pipeline with step `index` changed. Renaming a step renames it where others send work back to it. */
export function changeStep(pipeline: AgentPipeline, index: number, change: Partial<AgentPipelineStep>): AgentPipeline {
  const before = pipeline.steps[index];
  if (!before) return pipeline;
  const after = { ...before, ...change };
  // Only a step that writes is checked, and only a step that does not write names where work goes back to.
  if (after.kind !== "work") after.check = false;
  if (after.kind === "plan" || after.kind === "context") after.on_fail = "";
  // A context step has no verdict and no check, so nothing to retry; only it has a folder.
  if (after.kind === "context") {
    after.retries = 0;
    if (before.kind !== "context") after.role = DEFAULT_ROLE.context;
  } else {
    after.folder = "";
    if (before.kind === "context" && !after.role) after.role = DEFAULT_ROLE[after.kind];
  }
  // What a step is told is its own while it stays the same sort of step (TASK-035): a context
  // step's is about its folder, a plan's or a work step's about the task, and a review takes none.
  if (after.kind === "review" || (after.kind === "context") !== (before.kind === "context")) after.prompt = "";
  const renamed = change.id !== undefined && change.id !== before.id;
  return {
    ...pipeline,
    steps: settleSignals(
      pipeline.steps.map((step, i) => {
        if (i === index) return after;
        if (!renamed) return step;
        return {
          ...step,
          on_fail: step.on_fail === before.id ? after.id : step.on_fail,
          object_to: step.object_to === before.id ? after.id : step.object_to,
        };
      }),
    ),
  };
}

/** The most a plan or a work step may be told of its own, in bytes (TASK-035): `maxStepPrompt` in Go. */
export const STEP_PROMPT_LIMIT = 4000;

/** Whether a step of this kind may ask the person or object to an earlier step (TASK-022, TASK-023). */
export const maySignal = (kind: AgentPipelineStep["kind"]) => kind === "plan" || kind === "work";

/** The steps step `index` may object to: the earlier ones that plan or write (TASK-023). */
export function objectTargets(pipeline: AgentPipeline, index: number): AgentPipelineStep[] {
  return pipeline.steps.filter((step, i) => i < index && maySignal(step.kind));
}

/**
 * The steps with no signal left that could not be heeded: a step that neither plans nor writes
 * does not ask or object, and an objection is to an earlier step that does.
 */
function settleSignals(steps: AgentPipelineStep[]): AgentPipelineStep[] {
  return steps.map((step, index) => {
    const ask = step.ask && maySignal(step.kind);
    const stands = maySignal(step.kind) && steps.some((other, i) => i < index && other.id === step.object_to && maySignal(other.kind));
    const object_to = stands ? step.object_to : "";
    return ask === step.ask && object_to === step.object_to ? step : { ...step, ask, object_to };
  });
}

/** The pipeline without step `index`; what was sent back to it is sent back to its own step instead. */
export function removeStep(pipeline: AgentPipeline, index: number): AgentPipeline {
  const gone = pipeline.steps[index];
  if (!gone) return pipeline;
  return {
    ...pipeline,
    steps: settleSignals(
      pipeline.steps.filter((_, i) => i !== index).map((step) => (step.on_fail === gone.id ? { ...step, on_fail: "" } : step)),
    ),
  };
}

/** The pipeline with step `index` moved one place up (-1) or down (+1); unchanged at either end. */
export function moveStep(pipeline: AgentPipeline, index: number, by: -1 | 1): AgentPipeline {
  const to = index + by;
  if (index < 0 || index >= pipeline.steps.length || to < 0 || to >= pipeline.steps.length) return pipeline;
  const steps = [...pipeline.steps];
  const [step] = steps.splice(index, 1);
  if (!step) return pipeline;
  steps.splice(to, 0, step);
  // A step moved above the one it objected to has nothing before it to object to.
  return { ...pipeline, steps: settleSignals(steps) };
}

/**
 * The plan a review standing at `index` would check (TASK-042): the plan right before it, with
 * nothing between them but other checks of that plan. Go's `validate` holds the same line.
 */
export function checkablePlan(steps: readonly AgentPipelineStep[], index: number): AgentPipelineStep | undefined {
  let at = index - 1;
  while (at >= 0 && steps[at]?.kind === "review") at--;
  const plan = steps[at];
  if (!plan || plan.kind !== "plan") return undefined;
  return steps.slice(at + 1, index).every((between) => between.on_fail === plan.id) ? plan : undefined;
}

/** Whether the step is a review that checks a plan and not a change (TASK-042). */
export const checksPlan = (pipeline: AgentPipeline, step: AgentPipelineStep): boolean =>
  step.kind === "review" && pipeline.steps.some((other) => other.kind === "plan" && other.id === step.on_fail);

/**
 * The steps a step may send work back to: the ones that write, itself included when it does —
 * and, for a review, the plan it stands right after, which it then checks (TASK-042).
 */
export function failTargets(pipeline: AgentPipeline, index: number): AgentPipelineStep[] {
  const plan = pipeline.steps[index]?.kind === "review" ? checkablePlan(pipeline.steps, index) : undefined;
  return pipeline.steps.filter((step, i) => (step.kind === "work" && i !== index) || step === plan);
}

/** A whole number within bounds from what was typed; the lower bound for anything that is not one. */
export function boundedInt(typed: string, min: number, max: number): number {
  const n = Number.parseInt(typed, 10);
  return Number.isNaN(n) ? min : Math.min(Math.max(n, min), max);
}
