import type { AgentTeam, AgentTeamPlan } from "../../types/domain";

/**
 * Changing a lead's plan while it waits to be reviewed (TASK-018). Pure: the dialog holds a draft,
 * these change it, and the backend alone decides whether the result can be run (`Plan.validate`).
 */

export type PlanPart = AgentTeamPlan["items"][number];

/** The roles a part may be given: the built-in ones but the lead's (TASK-011). */
export const PART_ROLES = ["developer", "backend", "frontend", "qa", "architect", "reviewer", "security"] as const;

/** A plan may have this many parts (the backend's `maxTeamItems`). */
export const MAX_PARTS = 8;

/** The plan a team holds, as a draft to change. */
export function planOf(team: Pick<AgentTeam, "items" | "summary">): AgentTeamPlan {
  return {
    summary: team.summary,
    items: team.items.map(({ id, role, title, goal, depends_on }) => ({ id, role, title, goal, depends_on: [...depends_on] })),
  };
}

/** An id no part has: the first free letter, then `part-N`. */
function freePartId(items: readonly PlanPart[]): string {
  const taken = new Set(items.map((item) => item.id));
  for (const letter of "abcdefghijklmnopqrstuvwxyz") {
    if (!taken.has(letter)) return letter;
  }
  for (let n = 1; ; n++) {
    if (!taken.has(`part-${n}`)) return `part-${n}`;
  }
}

/** The plan with one more part at its end, depending on nothing. */
export function addPart(plan: AgentTeamPlan): AgentTeamPlan {
  return { ...plan, items: [...plan.items, { id: freePartId(plan.items), role: "developer", title: "", goal: "", depends_on: [] }] };
}

/** The plan with part `index` changed. A part's id is not among what can be changed: others name it. */
export function changePart(plan: AgentTeamPlan, index: number, change: Partial<Omit<PlanPart, "id" | "depends_on">>): AgentTeamPlan {
  if (!plan.items[index]) return plan;
  return { ...plan, items: plan.items.map((item, i) => (i === index ? { ...item, ...change } : item)) };
}

/** The plan without part `index`; nothing depends on it any more. */
export function removePart(plan: AgentTeamPlan, index: number): AgentTeamPlan {
  const gone = plan.items[index];
  if (!gone) return plan;
  return {
    ...plan,
    items: plan.items
      .filter((_, i) => i !== index)
      .map((item) => (item.depends_on.includes(gone.id) ? { ...item, depends_on: item.depends_on.filter((id) => id !== gone.id) } : item)),
  };
}

/** Whether `id` is reached from part `from` by following what each part depends on. */
function reaches(plan: AgentTeamPlan, from: string, id: string, seen = new Set<string>()): boolean {
  if (from === id) return true;
  if (seen.has(from)) return false;
  seen.add(from);
  const part = plan.items.find((item) => item.id === from);
  return !!part && part.depends_on.some((next) => reaches(plan, next, id, seen));
}

/** The parts part `index` could wait on: every other one that does not already wait on it. */
export function dependencyChoices(plan: AgentTeamPlan, index: number): PlanPart[] {
  const part = plan.items[index];
  if (!part) return [];
  return plan.items.filter((other) => other.id !== part.id && !reaches(plan, other.id, part.id));
}

/** The plan with part `index` waiting on `id`, or no longer waiting on it. */
export function toggleDependency(plan: AgentTeamPlan, index: number, id: string): AgentTeamPlan {
  const part = plan.items[index];
  if (!part || part.id === id) return plan;
  const depends_on = part.depends_on.includes(id) ? part.depends_on.filter((other) => other !== id) : [...part.depends_on, id];
  return { ...plan, items: plan.items.map((item, i) => (i === index ? { ...item, depends_on } : item)) };
}

/** Whether every part says what to do: the one thing worth refusing before asking the backend. */
export function planComplete(plan: AgentTeamPlan): boolean {
  return plan.items.length > 0 && plan.items.every((item) => item.title.trim() !== "" && item.goal.trim() !== "");
}

/** Whether two plans say the same, so that an unchanged one is not written back. */
export function samePlan(a: AgentTeamPlan, b: AgentTeamPlan): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}
