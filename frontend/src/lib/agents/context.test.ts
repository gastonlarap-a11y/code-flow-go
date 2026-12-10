import { describe, expect, it } from "vitest";
import { attentionKind, notifyEnabled } from "./attention";
import { acceptsInitialTask, contextCliOf, initialTaskFor, shownWithTask, takesPlanMode, takesRepoContext } from "./context";

describe("a console started in plan mode (AGT-046)", () => {
  it.each([
    ["claude", true],
    ["claude --continue", true],
    ["/opt/homebrew/bin/claude --model opus", true],
    ["agy", true],
    ["agy --continue", true],
    ["claude -p", false],
    ["claude mcp list", false],
    ["agy models", false],
    ["agy -p hello", false],
    // Codex has a plan mode but no way to start in it; opencode documents none.
    ["codex", false],
    ["opencode", false],
    ["", false],
  ])("%j can start in it: %s", (command, want) => {
    expect(takesPlanMode(command)).toBe(want);
  });
});

describe("a console's opening task", () => {
  it.each([
    ["claude", true],
    ["claude --model opus --continue", true],
    ["codex -m gpt", true],
    ["codex resume --last", false],
    ["claude mcp list", false],
    ["claude -p", false],
    ["opencode", false],
    // Antigravity: a new session takes one; one that picks a conversation up, or brings a prompt
    // of its own, does not (`agyTakesOpening` in Go).
    ["agy", true],
    ["agy --model gemini-4-hydrogen --sandbox", true],
    ["agy --continue", false],
    ["agy -c", false],
    ["agy --conversation abc12345", false],
    ["agy --resume=abc12345", false],
    ["agy -p hello", false],
    ["agy -i hello", false],
    ["agy models", false],
  ])("%j accepts a task: %s", (command, want) => {
    expect(acceptsInitialTask(command)).toBe(want);
  });

  // AGT-034: the task travels beside the command, as it was written — Go puts it in a file.
  it("answers the task, trimmed and otherwise untouched, for a command that takes one", () => {
    expect(initialTaskFor("claude --continue ", "  fix it's $HOME `x`\nand more  ")).toBe("fix it's $HOME `x`\nand more");
  });

  it("answers no task when there is none or no place for one", () => {
    expect(initialTaskFor("claude", "   ")).toBe("");
    expect(initialTaskFor("codex resume --last", "do it")).toBe("");
  });

  it("shows the line with the task named by its file, never quoted", () => {
    expect(shownWithTask("claude --continue ", "a very long goal")).toBe('claude --continue -- "$(cat task.md)"');
    expect(shownWithTask("codex resume --last", "do it")).toBe("codex resume --last");
  });

  it("shows Antigravity's with the flag it takes it by", () => {
    expect(shownWithTask("agy --model x", "a goal")).toBe('agy --model x --prompt-interactive "$(cat task.md)"');
    expect(shownWithTask("agy --continue", "a goal")).toBe("agy --continue");
  });
});

describe("contextCliOf", () => {
  it.each([
    ["claude", "claude"],
    ["claude --continue", "claude"],
    ["  /usr/local/bin/codex resume --last", "codex"],
    ["C:\\tools\\codex.exe", "codex"],
    ["opencode", null],
    // The engine, not the program: Antigravity's models and efforts are listed under `gemini`.
    ["agy --continue", "gemini"],
    ["/Users/me/.local/bin/agy", "gemini"],
    ["agyx", null],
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
