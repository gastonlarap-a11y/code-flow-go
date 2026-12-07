import type { BranchInfo, MergeOutcome, Worktree } from "../../types/domain";

/** The branches an agent's worktree can start from or be merged into (GIT-050, GIT-053). */
export interface BranchChoices {
  /** Local branches, the checked-out one first. Merge targets are always among these. */
  local: string[];
  /** Remote-tracking branches (`origin/x`), offered as a starting point only. */
  remote: string[];
  /** The checked-out branch, or null on a detached HEAD. */
  current: string | null;
}

export function branchChoices(branches: readonly BranchInfo[]): BranchChoices {
  const current = branches.find((b) => b.is_head && !b.is_remote)?.name ?? null;
  const local = branches
    .filter((b) => !b.is_remote)
    .map((b) => b.name)
    .sort((a, b) => (a === current ? -1 : b === current ? 1 : a.localeCompare(b)));
  // `origin/HEAD` is an alias, not a branch to start from.
  const remote = branches
    .filter((b) => b.is_remote && !b.name.endsWith("/HEAD"))
    .map((b) => b.name)
    .sort((a, b) => a.localeCompare(b));
  return { local, remote, current };
}

/** The branches a worktree's branch can be merged into: every local one but itself. */
export function mergeChoices(choices: BranchChoices, own: string): BranchChoices {
  return { ...choices, local: choices.local.filter((b) => b !== own) };
}

/**
 * The working tree a branch is checked out in, or null when none has it. Bringing an agent's work
 * in leaves it there as uncommitted changes (GIT-057), so a branch nothing has checked out can only
 * be merged into.
 */
export function checkoutOf<T extends Pick<Worktree, "branch" | "prunable">>(worktrees: readonly T[], branch: string | null): T | null {
  if (!branch) return null;
  return worktrees.find((worktree) => worktree.branch === branch && !worktree.prunable) ?? null;
}

/**
 * Whether a worktree holds work nobody has yet: commits its base lacks, or paths not committed.
 * One that holds none is removed without asking when its console is closed (AGT-038).
 */
export const holdsWork = (worktree: Pick<Worktree, "ahead" | "changed">): boolean => worktree.ahead > 0 || worktree.changed > 0;

/** What becomes of a console's own worktree when the console is closed (AGT-038). */
export type WorktreeFate = "remove" | "ask" | "leave";

/**
 * A worktree with no work goes with its console, and its branch with it: nothing is left behind to
 * be found weeks later. One that holds work is the person's to decide on. One that could not be
 * read — git no longer lists it, or its directory is gone and so its commits were not counted — is
 * left as it is: removing what was not looked at is how work gets lost.
 */
export function fateOnClose(worktree: Pick<Worktree, "ahead" | "changed" | "prunable"> | null): WorktreeFate {
  if (!worktree || worktree.prunable) return "leave";
  return holdsWork(worktree) ? "ask" : "remove";
}

/** What becomes of a worktree once its branch was merged (AGT-032). */
export type MergeCleanup = "remove" | "keep" | "keep_uncommitted";

/**
 * Whether a merged worktree and its branch are removed. Only when the person asked for it, the
 * merge left nothing to settle, and the worktree holds nothing that is not committed — work the
 * merge did not take must not be deleted with it.
 */
export function cleanupAfterMerge(wanted: boolean, status: MergeOutcome["status"], uncommitted: number): MergeCleanup {
  if (!wanted || status === "conflicts") return "keep";
  return uncommitted > 0 ? "keep_uncommitted" : "remove";
}

/**
 * The merge target to offer first: the branch the worktree started from when it is still a local
 * branch — for a remote base, its local namesake — else the checked-out one.
 */
export function defaultMergeTarget(base: string | null, choices: BranchChoices): string | null {
  if (base) {
    if (choices.local.includes(base)) return base;
    const slash = base.indexOf("/");
    const local = slash > 0 ? base.slice(slash + 1) : null;
    if (local && choices.remote.includes(base) && choices.local.includes(local)) return local;
  }
  return choices.current ?? choices.local[0] ?? null;
}
