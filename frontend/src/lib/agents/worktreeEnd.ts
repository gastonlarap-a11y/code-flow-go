import { listAgentTaskRuns, listBranches, worktreeList, worktreeRemove } from "../ipc/commands";
import type { TranslationKey } from "../i18n/translations";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { translate } from "../../state/languageStore";
import { useRepoStore } from "../../state/repoStore";
import { useToastStore } from "../../state/toastStore";
import { useUiStore } from "../../state/uiStore";
import type { LandOutcome, Worktree } from "../../types/domain";
import { branchChoices, defaultMergeTarget, fateOnClose, mergeChoices } from "./branches";
import { worktreeOf } from "./taskDetail";

/**
 * How an agent's worktree ends: brought into a branch of the person's (GIT-057), or gone with the
 * console that made it (AGT-038). The two places that bring work in — a console's dialog and a
 * task's detail — say the outcome the same way, from here.
 */

/** One thing to tell the person about a landing. */
export interface LandingNotice {
  key: TranslationKey;
  params: Record<string, string | number>;
  tone: "success" | "info" | "error";
}

/** What a landing is told as: how it went, and — apart — a worktree git would not remove. */
export function landingNotices(outcome: LandOutcome, branch: string): LandingNotice[] {
  const { target } = outcome;
  const notices: LandingNotice[] = [];
  if (outcome.status === "conflicts") {
    notices.push({ key: "agents.landConflicts", params: { n: outcome.conflicts.length, target }, tone: "info" });
  } else if (outcome.status === "nothing") {
    notices.push({ key: "agents.landedNothing", params: { branch, target }, tone: "info" });
  } else {
    notices.push({ key: "agents.landed", params: { n: outcome.files.length, target }, tone: "success" });
  }
  if (!outcome.removed) {
    notices.push({ key: "agents.landNotRemoved", params: { target, reason: outcome.remove_error ?? "" }, tone: "error" });
  }
  return notices;
}

/**
 * Says how a landing went and shows where it left the work: the repository on screen is read again
 * when it is the one that received it, and its conflicts, if any, are opened in Changes.
 */
export function reportLanding(outcome: LandOutcome, branch: string): void {
  const toasts = useToastStore.getState();
  for (const notice of landingNotices(outcome, branch)) toasts.pushToast(translate(notice.key, notice.params), notice.tone);
  const repo = useRepoStore.getState();
  if (repo.repoPath !== outcome.checkout) return;
  // Not awaited: the landing is done, and a status that fails to refresh says so in its own panel.
  void repo.refreshAll();
  if (outcome.status === "conflicts") useUiStore.getState().setActiveView("changes");
}

/** A worktree as git has it now, measured against the branch its work would go into. */
async function readWorktree(repoPath: string, branch: string, base: string | null): Promise<Worktree | null> {
  const choices = mergeChoices(branchChoices(await listBranches(repoPath)), branch);
  // A branch that exists, always: against one that does not, git counts no commits at all and a
  // worktree full of work would read as empty.
  const against = defaultMergeTarget(base, choices);
  if (!against) return null;
  const all = await worktreeList(repoPath, against);
  return all.find((worktree) => worktree.branch === branch) ?? null;
}

/** The worktree a task's background turns worked in, where it is and what it holds now. */
export interface TaskWorktree {
  repoPath: string;
  worktree: Worktree;
}

/**
 * The worktree of a task that is about to be deleted (AGT-038), or null when it has none that git
 * still lists. Read before the task goes: its turns are what say where the worktree is.
 */
export async function taskWorktree(taskId: string): Promise<TaskWorktree | null> {
  const site = worktreeOf(await listAgentTaskRuns(taskId));
  if (!site) return null;
  const worktree = await readWorktree(site.repo_path, site.branch, null);
  return worktree ? { repoPath: site.repo_path, worktree } : null;
}

/** How closing a console ended: it is gone, or its worktree holds work the person has to decide on. */
export type ClosedConsole = "closed" | "holds_work";

/**
 * Closes a console without leaving a branch nobody remembers (AGT-038). Its own worktree goes with
 * it when it holds no work; with work, nothing is closed and the caller opens the worktree's dialog.
 *
 * A worktree that is a task's stays: the console was opened on it, and the task's turns go on there.
 */
export async function closeConsole(session: AgentSession): Promise<ClosedConsole> {
  const agents = useAgentsStore.getState();
  const ref = session.worktree;
  // `ofTask` since 3.41; a console opened on a task's worktree before that is known by its task.
  const ofTask = !!ref?.ofTask || useAgentTasksStore.getState().tasks.some((task) => task.console_key === session.key && !!task.run);
  if (!ref || ofTask) {
    await agents.remove(session.key);
    return "closed";
  }
  // A worktree that cannot be read is left: the console still closes, as it always did.
  const fate = fateOnClose(await readWorktree(ref.repoPath, ref.branch, ref.base).catch(() => null));
  if (fate === "ask") return "holds_work";
  await agents.remove(session.key);
  if (fate === "remove") {
    // Without force: had a file appeared since it was read, git refuses and the worktree stays.
    await worktreeRemove(ref.repoPath, ref.path, { force: false, deleteBranch: true });
    useToastStore.getState().pushToast(translate("agents.closedEmptyWorktree", { branch: ref.branch }), "info");
  }
  return "closed";
}
