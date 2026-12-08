import type { AgentSession } from "../../state/agentsStore";
import { needsUser } from "../../state/agentsStore";
import { STATE_RANK, displayState, type AgentDisplayState } from "../../lib/agents/status";
import type { TerminalStatus } from "../../types/domain";

/** A console with a session behind it, as Home lists it. */
export interface LiveConsole {
  session: AgentSession;
  state: AgentDisplayState;
  status: TerminalStatus | undefined;
}

/**
 * The consoles that are running, the ones that want the person first (AGT-012), each group in the
 * view's own order. A stopped console is left out: Home answers "what is going on", and a stopped
 * one is not going on.
 */
export function liveConsoles(
  sessions: readonly AgentSession[],
  statuses: Readonly<Record<string, TerminalStatus>>,
): LiveConsole[] {
  return sessions
    .flatMap((session) => {
      if (!session.sessionId) return [];
      const status = statuses[session.sessionId];
      return [{ session, state: displayState(session.sessionId, status), status }];
    })
    .filter((c) => c.state !== "exited")
    .map((c, order) => ({ c, order }))
    .sort((a, b) => STATE_RANK[a.c.state] - STATE_RANK[b.c.state] || a.order - b.order)
    .map(({ c }) => c);
}

/** For a repository's row: how many consoles run in it and how many of those want the person. */
export interface ProjectConsoles {
  live: number;
  waiting: number;
}

export function consolesByProject(consoles: readonly LiveConsole[]): Map<string, ProjectConsoles> {
  const counts = new Map<string, ProjectConsoles>();
  for (const { session, status } of consoles) {
    if (!session.projectId) continue;
    const entry = counts.get(session.projectId) ?? { live: 0, waiting: 0 };
    entry.live += 1;
    if (needsUser(status)) entry.waiting += 1;
    counts.set(session.projectId, entry);
  }
  return counts;
}
