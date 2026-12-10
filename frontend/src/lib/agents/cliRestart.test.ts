import { describe, expect, it } from "vitest";
import { cliOfCommand } from "./cliRestart";

describe("cliOfCommand", () => {
  it.each([
    ["claude --continue", "claude"],
    ["codex resume --last", "codex"],
    ["/opt/homebrew/bin/codex", "codex"],
    ["gemini", "agy"],
    ["agy --conversation x", "agy"],
    ["opencode", "opencode"],
    ["", null],
    ["npm run dev", null],
  ])("%s → %s", (command, cli) => {
    expect(cliOfCommand(command)).toBe(cli);
  });
});
