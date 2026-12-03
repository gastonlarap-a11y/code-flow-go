import type { TranslationKey } from "../i18n/translations";
import type { TerminalState, TerminalStatus } from "../../types/domain";

/** A console's state as the view shows it: Go's five, plus `stopped` for one with no session. */
export type AgentDisplayState = TerminalState | "stopped";

export interface StateLook {
  labelKey: TranslationKey;
  /** The dot's colour, a token. */
  color: string;
  /** Pulses: the states that want the eye. */
  pulse: boolean;
}

export const STATE_LOOK: Record<AgentDisplayState, StateLook> = {
  attention: { labelKey: "agents.state.attention", color: "var(--cf-warning)", pulse: true },
  waiting_input: { labelKey: "agents.state.waiting", color: "var(--cf-info)", pulse: true },
  running: { labelKey: "agents.state.running", color: "var(--cf-success)", pulse: false },
  idle: { labelKey: "agents.state.idle", color: "var(--cf-text-muted)", pulse: false },
  exited: { labelKey: "agents.state.exited", color: "var(--cf-danger)", pulse: false },
  stopped: { labelKey: "agents.state.stopped", color: "var(--cf-text-muted)", pulse: false },
};

export function displayState(sessionId: string | null, status: TerminalStatus | undefined): AgentDisplayState {
  if (!sessionId) return "stopped";
  // A session that has printed nothing yet has no status: it is starting, which reads as running.
  return status?.state ?? "running";
}

/** Sorting rank: the consoles that want the user first (AGT-012). */
export const STATE_RANK: Record<AgentDisplayState, number> = {
  attention: 0,
  waiting_input: 1,
  running: 2,
  idle: 3,
  exited: 4,
  stopped: 5,
};

/**
 * "12 s", "4 min", "2 h" — how long ago a console last printed. Compact on purpose: it sits in a
 * list row beside a title, and unit symbols read the same in both languages.
 */
export function sinceLabel(lastOutputAt: number, now: number): string {
  if (lastOutputAt <= 0) return "";
  const seconds = Math.max(0, Math.round((now - lastOutputAt) / 1000));
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  return `${Math.round(minutes / 60)} h`;
}

/** A worktree name from a preset and the time: short, unique enough, and valid for GIT-050. */
export function worktreeNameFor(presetId: string, now: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  const stamp = `${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
  return `${presetId}-${stamp}`.replace(/[^A-Za-z0-9._-]/g, "-").slice(0, 63);
}

/** Whether a worktree name passes GIT-050's rule, checked before the round trip. */
export const isValidWorktreeName = (name: string) => /^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$/.test(name);
