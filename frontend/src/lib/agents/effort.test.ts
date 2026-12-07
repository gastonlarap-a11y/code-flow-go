import { describe, expect, it } from "vitest";
import { EFFORT_LABEL, EFFORT_LEVELS, effortFor, effortLevels, modelAndEffort, takesEffort } from "./effort";

describe("a model's effort", () => {
  it("is offered for the engines that take one, lowest first", () => {
    expect(effortLevels("claude")).toEqual(["low", "medium", "high", "xhigh", "max"]);
    expect(effortLevels(" Codex ")).toEqual(["low", "medium", "high", "xhigh", "max"]);
    expect(effortLevels("opencode")).toEqual([]);
    expect(effortLevels("gemini")).toEqual([]);
    expect(effortLevels("")).toEqual([]);
  });

  it("is dropped, not refused, for an engine that does not take it", () => {
    expect(effortFor("claude", "xhigh")).toBe("xhigh");
    expect(effortFor("opencode", "xhigh")).toBe("");
    expect(effortFor("claude", "ultra")).toBe("");
    expect(effortFor("opencode", "")).toBe("");
    expect(takesEffort("opencode", "")).toBe(true);
    expect(takesEffort("opencode", "high")).toBe(false);
  });

  it("has a name for every level it offers", () => {
    for (const level of Object.values(EFFORT_LEVELS).flat()) expect(EFFORT_LABEL[level], level).toBeDefined();
  });

  it("is read beside its model", () => {
    expect(modelAndEffort("opus", "high")).toBe("opus · high");
    expect(modelAndEffort("opus", "")).toBe("opus");
    expect(modelAndEffort("", "high")).toBe("high");
    expect(modelAndEffort("", "")).toBe("");
  });
});
