import { describe, expect, it } from "vitest";
import {
  addStep,
  boundedInt,
  changeStep,
  checkablePlan,
  checksPlan,
  draftPipeline,
  duplicatePipeline,
  failTargets,
  maySignal,
  moveStep,
  objectTargets,
  removeStep,
} from "./pipelines";
import type { AgentPipeline } from "../../types/domain";

// TASK-017: editing a pipeline.

const NO_SIGNALS = { ask: false, object_to: "" };

const builtin: AgentPipeline = {
  id: "plan-implement-review",
  name: "Plan → implement → review",
  steps: [
    { id: "plan", kind: "plan", role: "architect", check: false, on_fail: "", retries: 0, folder: "", prompt: "", ...NO_SIGNALS },
    { id: "implement", kind: "work", role: "developer", check: true, on_fail: "", retries: 2, folder: "", prompt: "", ...NO_SIGNALS },
    { id: "review", kind: "review", role: "reviewer", check: false, on_fail: "implement", retries: 3, folder: "", prompt: "", ...NO_SIGNALS },
  ],
  max_minutes: 180,
  max_usd: 0,
  builtin: true,
};

describe("a pipeline being edited", () => {
  it("starts as one step that writes and is checked", () => {
    const draft = draftPipeline("Mine");
    expect(draft).toMatchObject({ id: "", name: "Mine", builtin: false });
    expect(draft.steps).toEqual([
      { id: "implement", kind: "work", role: "developer", check: true, on_fail: "", retries: 2, folder: "", prompt: "", ...NO_SIGNALS },
    ]);
  });

  it("is copied as the person's own, without sharing its steps", () => {
    const copy = duplicatePipeline(builtin, "Copy");
    expect(copy).toMatchObject({ id: "", name: "Copy", builtin: false });
    expect(copy.steps).toEqual(builtin.steps);
    expect(copy.steps[0]).not.toBe(builtin.steps[0]);
  });

  it("gains a step with an id of its own, a review sent back to the last step that writes", () => {
    const more = addStep(addStep(builtin, "review"), "work");
    expect(more.steps.map((s) => s.id)).toEqual(["plan", "implement", "review", "review-2", "work"]);
    expect(more.steps[3]).toMatchObject({ kind: "review", role: "reviewer", on_fail: "implement", check: false });
    expect(more.steps[4]).toMatchObject({ kind: "work", role: "developer", on_fail: "", check: true });
    expect(addStep(draftPipeline("x"), "plan").steps[1]).toMatchObject({ id: "plan", role: "architect", retries: 0 });
  });

  it("follows a renamed step where others send work back to it", () => {
    const renamed = changeStep(builtin, 1, { id: "build" });
    expect(renamed.steps[1]?.id).toBe("build");
    expect(renamed.steps[2]?.on_fail).toBe("build");
  });

  it("keeps a step's fields true to its kind", () => {
    const asReview = changeStep(builtin, 1, { kind: "review" });
    expect(asReview.steps[1]).toMatchObject({ kind: "review", check: false });
    const asPlan = changeStep(builtin, 2, { kind: "plan" });
    expect(asPlan.steps[2]).toMatchObject({ kind: "plan", check: false, on_fail: "" });
    expect(changeStep(builtin, 9, { id: "x" })).toBe(builtin);
  });

  // TASK-020: a step that updates a context folder has a folder and a request, and nothing to fail at.
  it("gains a context step on the folder it is given, with nobody in particular doing it", () => {
    const closing = addStep(builtin, "context", "/work/docs");
    expect(closing.steps[3]).toEqual({
      id: "context",
      kind: "context",
      role: "",
      check: false,
      on_fail: "",
      ...NO_SIGNALS,
      retries: 0,
      folder: "/work/docs",
      prompt: "",
    });
    expect(addStep(builtin, "work", "/work/docs").steps[3]?.folder).toBe("");
    expect(failTargets(closing, 2).map((s) => s.id)).toEqual(["implement"]);
  });

  it("gives a step that becomes a context step, or stops being one, the fields of its kind", () => {
    const asContext = changeStep(builtin, 2, { kind: "context" });
    expect(asContext.steps[2]).toMatchObject({ kind: "context", role: "", check: false, on_fail: "", retries: 0 });

    const filled = changeStep(changeStep(asContext, 2, { folder: "/work/docs" }), 2, { prompt: "Record it." });
    expect(filled.steps[2]).toMatchObject({ folder: "/work/docs", prompt: "Record it.", role: "" });
    expect(changeStep(filled, 2, { retries: 3 }).steps[2]?.retries).toBe(0);

    const back = changeStep(filled, 2, { kind: "review" });
    expect(back.steps[2]).toMatchObject({ kind: "review", role: "reviewer", folder: "", prompt: "" });
  });

  // TASK-035: a plan or a work step keeps what it is told while it stays a step about the task.
  it("keeps a step's own instruction where it still means the same, and drops it where it does not", () => {
    const told = changeStep(builtin, 0, { prompt: "Answer with the root cause, not a plan." });
    expect(told.steps[0]?.prompt).toBe("Answer with the root cause, not a plan.");
    // Changing something else about the step leaves it; so does planning becoming writing.
    expect(changeStep(told, 0, { role: "qa" }).steps[0]?.prompt).toBe("Answer with the root cause, not a plan.");
    expect(changeStep(told, 0, { kind: "work" }).steps[0]?.prompt).toBe("Answer with the root cause, not a plan.");
    // A review takes none, and a folder's request is not the task's.
    expect(changeStep(told, 0, { kind: "review" }).steps[0]?.prompt).toBe("");
    expect(changeStep(told, 0, { kind: "context" }).steps[0]?.prompt).toBe("");
    expect(changeStep(builtin, 2, { prompt: "Be strict." }).steps[2]?.prompt).toBe("");
  });

  it("loses a step, and what was sent back to it goes back to its own step", () => {
    const without = removeStep(builtin, 1);
    expect(without.steps.map((s) => s.id)).toEqual(["plan", "review"]);
    expect(without.steps[1]?.on_fail).toBe("");
    expect(removeStep(builtin, 9)).toBe(builtin);
  });

  // TASK-022, TASK-023: a step that may ask the person, or object to an earlier step.
  describe("its signals", () => {
    const talking = changeStep(changeStep(builtin, 0, { ask: true }), 1, { object_to: "plan" });

    it("are a plan's or a work step's, and an objection is to an earlier one of those", () => {
      expect(talking.steps[0]).toMatchObject({ ask: true });
      expect(talking.steps[1]).toMatchObject({ object_to: "plan" });
      expect(objectTargets(talking, 0)).toEqual([]);
      expect(objectTargets(talking, 2).map((s) => s.id)).toEqual(["plan", "implement"]);
      expect(maySignal("review")).toBe(false);

      expect(changeStep(builtin, 2, { ask: true, object_to: "plan" }).steps[2]).toMatchObject(NO_SIGNALS);
      expect(changeStep(builtin, 0, { object_to: "implement" }).steps[0]?.object_to).toBe("");
    });

    it("follow a rename, and go when what they pointed at does", () => {
      expect(changeStep(talking, 0, { id: "design" }).steps[1]?.object_to).toBe("design");
      expect(removeStep(talking, 0).steps[0]?.object_to).toBe("");
      expect(moveStep(talking, 1, -1).steps[0]).toMatchObject({ id: "implement", object_to: "" });
      expect(changeStep(talking, 0, { kind: "review" }).steps.map((s) => [s.ask, s.object_to])).toEqual([
        [false, ""],
        [false, ""],
        [false, ""],
      ]);
    });
  });

  it("moves a step one place, and not past either end", () => {
    expect(moveStep(builtin, 2, -1).steps.map((s) => s.id)).toEqual(["plan", "review", "implement"]);
    expect(moveStep(builtin, 0, 1).steps.map((s) => s.id)).toEqual(["implement", "plan", "review"]);
    expect(moveStep(builtin, 0, -1)).toBe(builtin);
    expect(moveStep(builtin, 2, 1)).toBe(builtin);
  });

  it("offers only the other steps that write to send work back to", () => {
    expect(failTargets(builtin, 2).map((s) => s.id)).toEqual(["implement"]);
    expect(failTargets(builtin, 1)).toEqual([]);
  });

  describe("a review that checks a plan (TASK-042)", () => {
    const planOnly: AgentPipeline = { ...builtin, id: "", builtin: false, steps: builtin.steps.slice(0, 1) };

    it("is what a review added right after a plan becomes", () => {
      const checked = addStep(planOnly, "review");
      expect(checked.steps[1]).toMatchObject({ id: "review", kind: "review", on_fail: "plan" });
      expect(checksPlan(checked, checked.steps[1]!)).toBe(true);
      // A second one checks the same plan; a review after the work reviews the change.
      expect(addStep(checked, "review").steps[2]).toMatchObject({ on_fail: "plan" });
      const built = addStep(addStep(checked, "work"), "review");
      expect(built.steps[3]).toMatchObject({ kind: "review", on_fail: "work" });
      expect(checksPlan(built, built.steps[3]!)).toBe(false);
    });

    it("is offered its plan only from right after it", () => {
      const moved = moveStep(builtin, 2, -1); // plan, review, implement
      expect(failTargets(moved, 1).map((s) => s.id)).toEqual(["plan", "implement"]);
      expect(checkablePlan(moved.steps, 1)?.id).toBe("plan");
      // With the work between them, the plan is no longer its to check.
      expect(failTargets(builtin, 2).map((s) => s.id)).toEqual(["implement"]);
      expect(checkablePlan(builtin.steps, 2)).toBeUndefined();
      expect(checkablePlan(builtin.steps, 0)).toBeUndefined();
    });

    it("is not offered a plan another review between them does not check", () => {
      const steps = [
        builtin.steps[0]!,
        { ...builtin.steps[2]!, id: "other", on_fail: "implement" },
        { ...builtin.steps[2]!, id: "check" },
        builtin.steps[1]!,
      ];
      expect(checkablePlan(steps, 2)).toBeUndefined();
      expect(checkablePlan([steps[0]!, { ...steps[1]!, on_fail: "plan" }, steps[2]!, steps[3]!], 2)?.id).toBe("plan");
    });
  });

  it("reads a typed number within its bounds", () => {
    expect(boundedInt("3", 0, 8)).toBe(3);
    expect(boundedInt("99", 0, 8)).toBe(8);
    expect(boundedInt("-4", 0, 8)).toBe(0);
    expect(boundedInt("", 0, 8)).toBe(0);
    expect(boundedInt("abc", 1, 8)).toBe(1);
  });
});
