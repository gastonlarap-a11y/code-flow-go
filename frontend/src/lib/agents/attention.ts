import type { TerminalState } from "../../types/domain";

/**
 * When a console's change of state is worth a system notification (AGT-012): it started asking
 * for something (`attention`), or it was working and now waits for the user — an agent that
 * finished its turn. Repeats are not news, and neither is a shell settling at its prompt.
 */
export type AttentionKind = "attention" | "done";

export function attentionKind(before: TerminalState | undefined, after: TerminalState): AttentionKind | null {
  if (after === "attention" && before !== "attention") return "attention";
  if (after === "waiting_input" && before === "running") return "done";
  return null;
}

/** The setting that turns the notification off; any value but "false" leaves it on. */
export const NOTIFY_SETTING = "agents_notify";

export const notifyEnabled = (raw: string | null | undefined) => raw !== "false";
