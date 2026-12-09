import type { TerminalStatus } from "../../types/domain";

/**
 * Restarting an open console onto a CLI that was just updated (AGT-042).
 *
 * A console types its CLI into a shell, so the process it runs keeps the old binary until it is
 * started again. These decide which console runs which CLI and when one may be restarted without
 * cutting a turn.
 */

/** How long a console whose state is a guess (no hooks) must be quiet before it counts as idle. */
export const QUIET_MS = 2 * 60 * 1000;

/** The agent CLIs `agent_cli_status` reports, by the word that starts their command. */
const CLI_BY_WORD: Record<string, string> = {
  claude: "claude",
  codex: "codex",
  agy: "agy",
  // The Antigravity preset's old name for the same binary (AGT-040).
  gemini: "agy",
  opencode: "opencode",
};

/** The agent CLI a console's command runs, or null for a shell or anything else. */
export function cliOfCommand(command: string): string | null {
  const word = command.trim().split(/\s+/)[0] ?? "";
  const name = word.split(/[\\/]/).pop() ?? "";
  return CLI_BY_WORD[name] ?? null;
}

export type RestartDecision = "restart" | "later" | "none";

/**
 * What to do with a live console after its CLI changed version at `updatedAt`.
 *
 * - started after the update, or gone: nothing.
 * - working, or asking the person: later — a turn is never cut.
 * - an agent that reports its own state (Claude's hooks), between turns: now.
 * - one whose state is a guess: now only after two quiet minutes, since "waiting" there only means
 *   no output lately.
 */
export function restartDecision(status: TerminalStatus | undefined, updatedAt: number, now: number): RestartDecision {
  if (!status || status.state === "exited") return "none";
  if (status.started_at >= updatedAt) return "none";
  if (status.state === "running" || status.state === "attention") return "later";
  if (status.exact) return "restart";
  if (status.state === "idle") return "restart";
  const quietSince = Math.max(status.last_output_at, status.started_at);
  return now - quietSince >= QUIET_MS ? "restart" : "later";
}
