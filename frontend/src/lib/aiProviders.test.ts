import { describe, expect, it } from "vitest";
import { COMMIT_MESSAGE_MODELS, PROVIDER_MODELS, modelDisplayLabel, modelIdOf, resolveTaskModel } from "./aiProviders";
import { parseModel } from "../components/settings/modelOptions";

const id = (key: string) => key;

describe("resolveTaskModel (XLANG-005)", () => {
  it("drafts commits on Claude's fast model when the row names none", () => {
    expect(resolveTaskModel({ task: "commit", provider: "claude", override: null, base: "claude-opus-5-5" })).toBe(
      "claude-haiku-5-5",
    );
  });

  it("lets the commit row's own model win over the fast one", () => {
    expect(
      resolveTaskModel({ task: "commit", provider: "claude", override: "claude-sonnet-5-5", base: "claude-opus-5-5" }),
    ).toBe("claude-sonnet-5-5");
  });

  it("treats a blank override as unset, as the backend does", () => {
    expect(resolveTaskModel({ task: "commit", provider: "claude", override: "  ", base: null })).toBe("claude-haiku-5-5");
  });

  it("uses the base model for every other task, and for providers without a fast model", () => {
    expect(resolveTaskModel({ task: "chat", provider: "claude", override: null, base: "claude-opus-5-5" })).toBe(
      "claude-opus-5-5",
    );
    expect(resolveTaskModel({ task: "commit", provider: "codex", override: null, base: "gpt-5.5" })).toBe("gpt-5.5");
    expect(resolveTaskModel({ task: "commit", provider: "codex", override: null, base: null })).toBe("");
  });

  // What an install that picked a Gemini model before 3.43 has stored: the listing's whole line.
  it("reads a model stored as a line of `agy models` as its id", () => {
    const line = "gemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)";
    expect(resolveTaskModel({ task: "commit", provider: "gemini", override: line, base: null })).toBe("gemini-4-hydrogen-medium");
    expect(resolveTaskModel({ task: "chat", provider: "gemini", override: null, base: line })).toBe("gemini-4-hydrogen-medium");
  });
});

describe("modelIdOf", () => {
  it.each([
    ["gemini-4-neon-high\tGemini 4 Neon (High)", "gemini-4-neon-high"],
    ["  claude-opus-5-5  ", "claude-opus-5-5"],
    ["Gemini 4 Neon (High)", "Gemini 4 Neon (High)"],
    [" \t ", ""],
    ["", ""],
    [null, ""],
    [undefined, ""],
  ])("%j is %j", (stored, want) => {
    expect(modelIdOf(stored)).toBe(want);
  });

  it("is what a picker selects, so the stored line is offered as the model it names", () => {
    const ids = ["gemini-4-neon-high", "gemini-4-neon-low"];
    expect(parseModel("gemini-4-neon-high\tGemini 4 Neon (High)", ids)).toEqual({ choice: "gemini-4-neon-high", custom: "" });
  });

  it("the fallback Gemini models are ones an effort can be chosen beside", () => {
    const fallback = PROVIDER_MODELS.gemini ?? [];
    expect(fallback.length).toBeGreaterThan(0);
    for (const { id } of fallback) expect(id).not.toMatch(/-(low|medium|high|xhigh|max)$/);
  });
});

describe("the Claude model list", () => {
  it("names the commit default, so its row reads as a model rather than a raw id", () => {
    const fast = COMMIT_MESSAGE_MODELS.claude ?? "";
    expect(modelDisplayLabel("claude", fast, id)).toBe("Haiku 5.5");
  });

  it("does not let an older id swallow a newer one's label", () => {
    expect(modelDisplayLabel("claude", "claude-opus-5-5", id)).toBe("Opus 5.5");
    expect(modelDisplayLabel("claude", "claude-opus-5", id)).toBe("Opus 5");
  });

  it("declares each id once", () => {
    const ids = (PROVIDER_MODELS.claude ?? []).map((m) => m.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});
