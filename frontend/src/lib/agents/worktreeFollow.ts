import type { TerminalStatus, WorktreeSync } from "../../types/domain";

/**
 * Whether the renderer may fast-forward a console's worktree now, or only look (AGT-041).
 *
 * Only between turns of an agent whose turns are not followed by its own hook: a stopped console is
 * kept up by Go when it starts, which leaves the agent a note; a Claude console reporting its state
 * (`exact`) is kept up by its hook at the next prompt, which tells it; and an agent mid-turn would
 * have files change under it.
 */
export function mayAdvance(status: TerminalStatus | undefined): boolean {
  return !!status && status.state !== "exited" && status.state !== "running" && !status.exact;
}

/** What the pane shows of it: nothing while the worktree holds everything its base does. */
export function followBadge(sync: WorktreeSync | undefined): "behind" | "diverged" | "blocked" | null {
  if (!sync || sync.behind === 0) return null;
  if (sync.status === "diverged" || sync.status === "blocked" || sync.status === "behind") return sync.status;
  return null;
}

/** A start moved the worktree: it lacked commits before and none after. */
export function startAdvanced(before: WorktreeSync | null, after: WorktreeSync | null): boolean {
  return !!before && !!after && before.behind > 0 && after.behind === 0;
}
