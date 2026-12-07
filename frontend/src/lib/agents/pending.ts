import type { AgentTask } from "../../types/domain";
import type { TranslationKey } from "../i18n/translations";
import { refusedCount } from "./refusals";
import { awaitsPlan, awaitsRefused, isHalted, isTeam, isWorking } from "./tasks";

/**
 * What a task still needs from the person, as one list at the top of its detail (TASK-044): the
 * answer it waits for, the work to hand over, the folders its steps left uncommitted, and what its
 * last turn could not do. Each was already somewhere — under the turns, in another tab, on the
 * card — and that was the trouble.
 */
export type PendingItem =
  | { kind: "plan" }
  | { kind: "questions"; n: number }
  | { kind: "refused"; n: number }
  | { kind: "halted" }
  | { kind: "failed" }
  /** Work that is ready, with files nobody has handed over yet. */
  | { kind: "deliver"; n: number }
  /** A context folder a step left files in, uncommitted. */
  | { kind: "folder"; folder: string; n: number }
  /** The last turn was refused something and the run did not stop for it: its answer may rest on less than it says. */
  | { kind: "unverified"; n: number };

/** Where an item takes the person. */
export type PendingTarget = "answer" | "changes" | "folder" | "refused";

export const PENDING_TARGET: Record<PendingItem["kind"], PendingTarget> = {
  plan: "answer",
  questions: "answer",
  refused: "answer",
  halted: "answer",
  failed: "answer",
  deliver: "changes",
  folder: "folder",
  unverified: "refused",
};

export const PENDING_TEXT: Record<PendingItem["kind"], TranslationKey> = {
  plan: "tasks.pending.plan",
  questions: "tasks.pending.questions",
  refused: "tasks.pending.refused",
  halted: "tasks.pending.halted",
  failed: "tasks.pending.failed",
  deliver: "tasks.pending.deliver",
  folder: "tasks.pending.folder",
  unverified: "tasks.pending.unverified",
};

export const PENDING_ACTION: Record<PendingTarget, TranslationKey> = {
  answer: "tasks.pending.goAnswer",
  changes: "tasks.pending.goChanges",
  folder: "tasks.pending.goFolder",
  refused: "tasks.pending.goRefused",
};

/**
 * What the task needs, in the order it is needed. Nothing while it works, once it is done, for a
 * team's card — which is gone on with from its own dialog — and for a task a console has: what it
 * needs is in the console.
 *
 * `deliverable` is how many files its worktree holds to hand over, 0 when it could not be read.
 */
export function pendingOf(task: AgentTask, inConsole: boolean, deliverable: number): PendingItem[] {
  if (inConsole || isTeam(task) || task.status === "pending" || task.status === "done" || !task.run || isWorking(task)) return [];
  const items: PendingItem[] = [];
  const asked = task.progress?.questions.length ?? 0;
  const refused = refusedCount(task);

  if (awaitsPlan(task)) items.push({ kind: "plan" });
  else if (isHalted(task) && asked > 0) items.push({ kind: "questions", n: asked });
  else if (awaitsRefused(task)) items.push({ kind: "refused", n: refused });
  else if (isHalted(task) && task.progress?.note !== "stopped") items.push({ kind: "halted" });
  else if (task.status === "active" && task.run.state === "failed") items.push({ kind: "failed" });

  if (!awaitsRefused(task) && refused > 0 && task.run.state === "done") items.push({ kind: "unverified", n: refused });
  if (task.status === "review" && deliverable > 0) items.push({ kind: "deliver", n: deliverable });
  for (const update of task.progress?.updated ?? []) {
    if (update.files.length > 0) items.push({ kind: "folder", folder: update.folder, n: update.files.length });
  }
  return items;
}
