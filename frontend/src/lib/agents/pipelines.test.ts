import { describe, expect, it } from "vitest";
import { addStep, boundedInt, changeStep, draftPipeline, duplicatePipeline, failTargets, moveStep, removeStep } from "./pipelines";
import type { AgentPipeline } from "../../types/domain";

// TASK-017: editing a pipeline.

const builtin: AgentPipeline = {
  id: "plan-implement-review",
  name: "Plan → implement → review",
  steps: [
    { id: "plan", kind: "plan", role: "architect", check: false, on_fail: "", retries: 0, folder: "", prompt: "" },
    { id: "implement", kind: "work", role: "developer", check: true, on_fail: "", retries: 2, folder: "", prompt: "" },
    { id: "review", kind: "review", role: "reviewer", check: false, on_fail: "implement", retries: 3, folder: "", prompt: "" },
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
      { id: "implement", kind: "work", role: "developer", check: true, on_fail: "", retries: 2, folder: "", prompt: "" },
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

  it("loses a step, and what was sent back to it goes back to its own step", () => {
    const without = removeStep(builtin, 1);
    expect(without.steps.map((s) => s.id)).toEqual(["plan", "review"]);
    expect(without.steps[1]?.on_fail).toBe("");
    expect(removeStep(builtin, 9)).toBe(builtin);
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

  it("reads a typed number within its bounds", () => {
    expect(boundedInt("3", 0, 8)).toBe(3);
    expect(boundedInt("99", 0, 8)).toBe(8);
    expect(boundedInt("-4", 0, 8)).toBe(0);
    expect(boundedInt("", 0, 8)).toBe(0);
    expect(boundedInt("abc", 1, 8)).toBe(1);
  });
});
