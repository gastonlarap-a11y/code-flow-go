import { describe, expect, it } from "vitest";
import { cliOfCommand, QUIET_MS, restartDecision } from "./cliRestart";
import type { TerminalStatus } from "../../types/domain";

function status(over: Partial<TerminalStatus>): TerminalStatus {
  return {
    id: "s1",
    state: "waiting_input",
    title: "",
    cwd: "/r",
    command: "codex",
    exit_code: null,
    shell_integration: true,
    started_at: 1_000,
    last_output_at: 2_000,
    exact: false,
    asking: "",
    asking_tool: "",
    agent_session: "",
    ...over,
  } as TerminalStatus; // Only the fields the decision reads; the rest of a status is not part of it.
}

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

describe("restartDecision", () => {
  const updatedAt = 10_000;
  const now = 20_000;

  it("leaves a console started after the update, or gone", () => {
    expect(restartDecision(status({ started_at: 11_000 }), updatedAt, now)).toBe("none");
    expect(restartDecision(status({ state: "exited" }), updatedAt, now)).toBe("none");
    expect(restartDecision(undefined, updatedAt, now)).toBe("none");
  });

  it("never cuts a turn, nor a question to the person", () => {
    expect(restartDecision(status({ state: "running", exact: true }), updatedAt, now)).toBe("later");
    expect(restartDecision(status({ state: "attention", exact: true }), updatedAt, now)).toBe("later");
  });

  it("restarts an agent that reports itself between turns at once", () => {
    expect(restartDecision(status({ state: "waiting_input", exact: true, last_output_at: 19_999 }), updatedAt, now)).toBe(
      "restart",
    );
  });

  it("restarts a guessed console only after two quiet minutes", () => {
    const quiet = status({ last_output_at: 2_000 });
    expect(restartDecision(quiet, updatedAt, 2_000 + QUIET_MS - 1)).toBe("later");
    expect(restartDecision(quiet, updatedAt, 2_000 + QUIET_MS)).toBe("restart");
  });

  it("restarts a console back at its shell prompt", () => {
    expect(restartDecision(status({ state: "idle", last_output_at: 19_999 }), updatedAt, now)).toBe("restart");
  });
});
