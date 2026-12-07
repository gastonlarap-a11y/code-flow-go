import type { TranslationKey } from "../i18n/translations";
import type { AgentTask } from "../../types/domain";
import { refusedCount } from "./refusals";
import { awaitsPlan, awaitsRefused, isHalted, isPlanned, isTeam, isWorking } from "./tasks";

/**
 * What a task that works with no console has come to need the person for (TASK-043): its plan to
 * be approved, its questions answered, what its step was refused decided on (TASK-044), a pipeline
 * that stopped short gone on with, a turn that failed looked at — or its work, which is ready to
 * be read.
 */
export type TaskCall = "plan" | "questions" | "refused" | "halted" | "failed" | "review";

/**
 * What the task, as Go has just said it stands, calls the person for; null while it works, when it
 * waits for nobody, and when someone else speaks for it:
 *
 * - a task with a console is the console's to announce (AGT-012);
 * - one the person stopped themselves is no news to them;
 * - one of a group that is ready to be read is announced once, by the group: a team's card speaks
 *   for its parts, and a race is ready when its last contender is.
 *
 * `peers` are the other tasks of its group as the board holds them, or null when the board does
 * not hold them — a task of another workspace — and the group cannot be judged.
 */
export function callOf(task: AgentTask, peers: readonly AgentTask[] | null): TaskCall | null {
  if (task.console_key !== "") return null;
  if (task.status === "review") {
    if (task.group_id === "" || isTeam(task)) return "review";
    if (!peers || peers.some(isTeam)) return null;
    return peers.some((peer) => peer.status === "active" && isWorking(peer)) ? null : "review";
  }
  if (task.status !== "active" || isWorking(task)) return null;
  if (isPlanned(task) || awaitsPlan(task)) return "plan";
  if (isHalted(task)) {
    if ((task.progress?.questions.length ?? 0) > 0) return "questions";
    if (awaitsRefused(task)) return "refused";
    return task.progress?.note === "stopped" ? null : "halted";
  }
  return task.run?.state === "failed" ? "failed" : null;
}

/** The number a call's text names: how many questions were asked, how many things were refused. */
export const callCount = (task: AgentTask, call: TaskCall): number =>
  call === "refused" ? refusedCount(task) : (task.progress?.questions.length ?? 0);

/** What each call says, under the task's title: the body of the notification and of the toast. */
export const CALL_TEXT: Record<TaskCall, TranslationKey> = {
  plan: "tasks.notify.plan",
  questions: "tasks.notify.questions",
  refused: "tasks.notify.refused",
  halted: "tasks.notify.halted",
  failed: "tasks.notify.failed",
  review: "tasks.notify.review",
};
