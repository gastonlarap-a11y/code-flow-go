import { describe, expect, it } from "vitest";
import { addPart, changePart, dependencyChoices, planComplete, planOf, removePart, samePlan, toggleDependency } from "./teamPlan";
import type { AgentTeamPlan } from "../../types/domain";

// TASK-018: a lead's plan changed before its parts start.

const plan: AgentTeamPlan = {
  summary: "Model first.",
  items: [
    { id: "a", role: "backend", title: "Model", goal: "Add the model.", depends_on: [] },
    { id: "b", role: "frontend", title: "Button", goal: "Add the button.", depends_on: ["a"] },
    { id: "c", role: "qa", title: "Tests", goal: "Test it.", depends_on: ["b"] },
  ],
};

describe("a plan being reviewed", () => {
  it("is read from the team without what belongs to its run, and without sharing its lists", () => {
    const items = [{ ...plan.items[0]!, task_id: "t1", state: "waiting" as const, note: "" }];
    const draft = planOf({ summary: "S", items });
    expect(draft).toEqual({ summary: "S", items: [plan.items[0]] });
    expect(draft.items[0]?.depends_on).not.toBe(items[0]?.depends_on);
  });

  it("gains a part with an id of its own that depends on nothing", () => {
    const more = addPart(plan);
    expect(more.items[3]).toEqual({ id: "d", role: "developer", title: "", goal: "", depends_on: [] });
    expect(addPart({ summary: "", items: [] }).items[0]?.id).toBe("a");
  });

  it("changes a part's words and role", () => {
    const changed = changePart(plan, 1, { title: "Export button", role: "developer" });
    expect(changed.items[1]).toMatchObject({ id: "b", title: "Export button", role: "developer", depends_on: ["a"] });
    expect(changePart(plan, 9, { title: "x" })).toBe(plan);
  });

  it("loses a part, and nothing depends on it any more", () => {
    const without = removePart(plan, 1);
    expect(without.items.map((item) => item.id)).toEqual(["a", "c"]);
    expect(without.items[1]?.depends_on).toEqual([]);
    expect(removePart(plan, 9)).toBe(plan);
  });

  it("offers as dependencies only the parts that would not make a circle", () => {
    expect(dependencyChoices(plan, 0).map((item) => item.id)).toEqual([]);
    expect(dependencyChoices(plan, 1).map((item) => item.id)).toEqual(["a"]);
    expect(dependencyChoices(plan, 2).map((item) => item.id)).toEqual(["a", "b"]);
  });

  it("adds and takes away a dependency, never on itself", () => {
    expect(toggleDependency(plan, 2, "a").items[2]?.depends_on).toEqual(["b", "a"]);
    expect(toggleDependency(plan, 2, "b").items[2]?.depends_on).toEqual([]);
    expect(toggleDependency(plan, 2, "c")).toBe(plan);
  });

  it("is complete once every part says what to do, and equal to itself", () => {
    expect(planComplete(plan)).toBe(true);
    expect(planComplete(addPart(plan))).toBe(false);
    expect(planComplete({ summary: "", items: [] })).toBe(false);
    expect(samePlan(plan, planOf({ summary: plan.summary, items: plan.items.map((i) => ({ ...i, task_id: "", state: "waiting", note: "" })) }))).toBe(true);
    expect(samePlan(plan, changePart(plan, 0, { goal: "Other." }))).toBe(false);
  });
});
