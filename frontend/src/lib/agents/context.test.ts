import { describe, expect, it } from "vitest";
import { attentionKind, notifyEnabled } from "./attention";
import { contextCliOf, takesRepoContext } from "./context";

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
