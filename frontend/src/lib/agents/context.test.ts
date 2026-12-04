import { describe, expect, it } from "vitest";
import { attentionKind, notifyEnabled } from "./attention";
import { acceptsInitialTask, contextCliOf, takesRepoContext, withInitialTask } from "./context";

describe("withInitialTask", () => {
  it.each([
    ["claude", true],
    ["claude --model opus --continue", true],
    ["codex -m gpt", true],
    ["codex resume --last", false],
    ["claude mcp list", false],
    ["claude -p", false],
    ["opencode", false],
  ])("%j accepts a task: %s", (command, want) => {
    expect(acceptsInitialTask(command)).toBe(want);
  });

  // After `--`: the context flags go in before the preset's own, and Claude's `--add-dir` would
  // swallow a bare prompt as one more directory.
  it("appends the task after -- as one single-quoted argument", () => {
    expect(withInitialTask("claude --continue ", "  fix it's $HOME `x`  ")).toBe(
      "claude --continue -- 'fix it'\\''s $HOME `x`'",
    );
  });

  it("leaves the command alone when there is no task or no place for one", () => {
    expect(withInitialTask("claude", "   ")).toBe("claude");
    expect(withInitialTask("codex resume --last", "do it")).toBe("codex resume --last");
  });
});

describe("contextCliOf", () => {
  it.each([
    ["claude", "claude"],
    ["claude --continue", "claude"],
    ["  /usr/local/bin/codex resume --last", "codex"],
    ["C:\\tools\\codex.exe", "codex"],
    ["opencode", null],
    ["agy --continue", null],
    ["", null],
    ["claudette", null],
  ])("%j starts %s", (command, want) => {
    expect(contextCliOf(command)).toBe(want);
    expect(takesRepoContext(command)).toBe(want !== null);
  });
});

describe("attentionKind", () => {
  it.each([
    ["running", "attention", "attention"],
    [undefined, "attention", "attention"],
    ["attention", "attention", null],
    ["running", "waiting_input", "done"],
    ["idle", "waiting_input", null],
    ["waiting_input", "waiting_input", null],
    ["running", "idle", null],
    ["running", "exited", null],
  ] as const)("%s → %s notifies %s", (before, after, want) => {
    expect(attentionKind(before, after)).toBe(want);
  });

  it("is on unless turned off", () => {
    expect(notifyEnabled(null)).toBe(true);
    expect(notifyEnabled("true")).toBe(true);
    expect(notifyEnabled("false")).toBe(false);
  });
});
