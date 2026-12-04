import type { TranslationKey } from "../i18n/translations";
import type { AgentTask, TerminalStatus } from "../../types/domain";

/**
 * Where a task sits on the board (TASK-003). Five columns over four stored statuses: `running`
 * and `needs_you` are the two halves of an `active` task, told apart by its console while it lives
 * and never stored — a column that went stale when the app closed would lie on the next launch.
 */
export type TaskColumn = "pending" | "running" | "needs_you" | "review" | "done";

export const TASK_COLUMNS: readonly TaskColumn[] = ["pending", "running", "needs_you", "review", "done"];

export const COLUMN_LABEL: Record<TaskColumn, TranslationKey> = {
  pending: "tasks.column.pending",
  running: "tasks.column.running",
  needs_you: "tasks.column.needsYou",
  review: "tasks.column.review",
  done: "tasks.column.done",
};

/** The console a task is linked to, as far as the board needs it. */
export interface TaskConsole {
  /** The Go session behind it; null while the console is stopped. */
  sessionId: string | null;
  status: TerminalStatus | undefined;
}

/**
 * The column a task belongs in, from what is stored and what its console says right now.
 *
 * `console` is undefined when the task has none, or when the one it had was removed.
 */
export function columnOf(task: AgentTask, console: TaskConsole | undefined): TaskColumn {
  if (task.status === "pending" || task.status === "done" || task.status === "review") {
    // Stored and final until someone moves it — except a task under review whose agent was sent
    // back to work, which the reconciliation below turns `active` again.
    return task.status;
  }
  // Active. Running only while its console says so; everything else is the person's move: a turn
  // that ended, a question, a console that stopped or is gone.
  const state = console?.sessionId ? console.status?.state : undefined;
  if (state === "running") return "running";
  // A console that has not reported yet is starting, which reads as running (AGT-004).
  if (console?.sessionId && !console.status) return "running";
  return "needs_you";
}

/**
 * What a console's report changes in what is stored for its task, or null when nothing.
 *
 * Two transitions are worth storing, because they are the agent's own word and must survive the
 * console: it called the task done (AGT-022) → `review`, with what it said; and a task under
 * review whose agent is working again → back to `active`.
 */
export function reconcile(task: AgentTask, status: TerminalStatus | undefined): AgentTask | null {
  if (!status) return null;
  if (task.status === "active" && status.declared === "done") {
    return { ...task, status: "review", result: status.note || task.result };
  }
  if (task.status === "review" && status.state === "running" && status.declared !== "done") {
    return { ...task, status: "active" };
  }
  return null;
}

/** Why an active task waits on the person, in the board's words. */
export function waitingReason(console: TaskConsole | undefined): TranslationKey {
  if (!console) return "tasks.reason.noConsole";
  if (!console.sessionId) return "tasks.reason.stopped";
  const status = console.status;
  if (status?.asking === "permission") return "tasks.reason.permission";
  if (status?.asking === "input" || status?.state === "attention") return "tasks.reason.question";
  return "tasks.reason.turnOver";
}

/**
 * The goal as an agent's opening prompt (AGT-020): what to do, and how to say it is finished, so
 * the board hears it from the agent instead of guessing from a quiet console.
 */
export function openingPrompt(task: Pick<AgentTask, "title" | "goal">): string {
  // One line: the prompt is typed into a shell as part of a command (AGT-006), and a line break
  // inside its quotes would leave the shell waiting for the rest.
  const goal = (task.goal.trim() || task.title.trim()).replace(/\s*\n+\s*/g, " ");
  return `${goal} — When the task is complete and verified, call the task_done tool with a short summary. If you need a decision from me, call ask_user and stop.`;
}

/** A new, unsaved task for a workspace. */
export function draftTask(workspaceId: string, projectId: string | null): AgentTask {
  return {
    id: "",
    workspace_id: workspaceId,
    project_id: projectId,
    title: "",
    goal: "",
    status: "pending",
    console_key: "",
    result: "",
    created_at: "",
    updated_at: "",
  };
}
