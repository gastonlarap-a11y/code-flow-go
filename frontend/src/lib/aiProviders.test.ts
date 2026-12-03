import { describe, expect, it } from "vitest";
import { COMMIT_MESSAGE_MODELS, PROVIDER_MODELS, modelDisplayLabel, resolveTaskModel } from "./aiProviders";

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
