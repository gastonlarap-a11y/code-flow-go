import type { TranslationKey } from "../i18n/translations";
import type { AgentPipeline, AgentRaceStanding, AgentTask, AgentTaskRun, AgentTeamItem, TerminalStatus } from "../../types/domain";
import { refusedCount } from "./refusals";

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
  /** When this run of the app opened that session, in Unix milliseconds; absent when it did not. */
  openedAt?: number | undefined;
}

/**
 * Whether the console a task names is one the agents view still holds (TASK-008). A key alone is
 * not a console: the one it names may have been removed since, and a task whose turns ran in the
 * background is then answered, approved and merged from its detail, as if it never had one.
 */
export const hasConsole = (task: Pick<AgentTask, "console_key">, sessions: readonly { key: string }[]): boolean =>
  task.console_key !== "" && sessions.some((session) => session.key === task.console_key);

/**
 * How long a console that has reported nothing still counts as starting (TASK-031). A shell with
 * heavy rc files prints its first prompt well inside it; past it, silence is not work.
 */
export const CONSOLE_STARTING_MS = 10_000;

/** Whether a console is still inside the time it is given to report its first state (TASK-031). */
export function isStarting(console: TaskConsole | undefined, now: number): boolean {
  if (!console?.sessionId || console.status || console.openedAt === undefined) return false;
  return now - console.openedAt < CONSOLE_STARTING_MS;
}

/**
 * The column a task belongs in, from what is stored and what its console says right now.
 *
 * `console` is undefined when the task has none, or when the one it had was removed.
 */
export function columnOf(task: AgentTask, console: TaskConsole | undefined, now: number = Date.now()): TaskColumn {
  if (task.status === "pending" || task.status === "done" || task.status === "review") {
    // Stored and final until someone moves it — except a task under review whose agent was sent
    // back to work, which the reconciliation below turns `active` again.
    return task.status;
  }
  // Active. Work going on without a console is running, whatever else is true (TASK-005): a turn,
  // a pipeline between two steps, a team's parts.
  if (isWorking(task)) return "running";
  // Otherwise running only while its console says so; everything else is the person's move: a turn
  // that ended, a question, a console that stopped or is gone.
  const state = console?.sessionId ? console.status?.state : undefined;
  if (state === "running") return "running";
  // A console that has not reported yet is starting, which reads as running (AGT-004) — for as
  // long as starting takes. One that stays silent is not working: read as running, a console
  // that failed to open looked exactly like an agent at work, for good (TASK-031).
  if (isStarting(console, now)) return "running";
  // Its last unattended turn ended well and a console was opened on the work since (TASK-008): a
  // console sitting idle is not a question. The work is there to read, which is Review — unless
  // the console is actually asking, or a pipeline stopped short.
  const asking = !!console?.status?.asking || console?.status?.state === "attention";
  if (console && !asking && task.run?.state === "done" && !isHalted(task)) return "review";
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

/**
 * Whether a console has said nothing since it opened (TASK-031): no state at all, or the one Go
 * holds for every session from its first instant — no output yet, and not the agent's own word.
 * That second form is what `list_terminals` answers for a console that never printed anything, so
 * a state alone does not mean it spoke.
 */
function neverSpoke(status: TerminalStatus | undefined): boolean {
  return !status || (status.last_output_at === 0 && !status.exact && status.state !== "exited");
}

/** Why an active task waits on the person, in the board's words. */
export function waitingReason(console: TaskConsole | undefined, run: AgentTaskRun | null = null, halted = false): TranslationKey {
  // With no console, what there is to say is how its last unattended turn ended.
  if (!console && run?.state === "failed") return "tasks.reason.runFailed";
  if (!console && run?.state === "stopped") return "tasks.reason.runStopped";
  // Its turns ended well and the pipeline still stopped: a check or a review that would not pass.
  if (!console && halted) return "tasks.reason.pipelineHalted";
  if (!console && run) return "tasks.reason.turnOver";
  if (!console) return "tasks.reason.noConsole";
  if (!console.sessionId) return "tasks.reason.stopped";
  const status = console.status;
  // Open, and it never said anything (TASK-031).
  if (neverSpoke(status)) return "tasks.reason.consoleSilent";
  if (status?.asking === "permission") return "tasks.reason.permission";
  if (status?.asking === "input" || status?.state === "attention") return "tasks.reason.question";
  return "tasks.reason.turnOver";
}

/**
 * What a console's agent is told after its task (TASK-038). Unlike a background turn it has a
 * person to ask, so it is told when to — and that "done" means it saw the checks pass, because
 * `task_done` moves the card to Review on the agent's word.
 */
const OPENING_RULES = [
  "Before you write, read the repository's own instructions and the code you will change, with what calls it.",
  "Do the task and nothing beside it, then run the project's own checks on what you changed.",
  "When the task is complete and you have seen its checks pass, call the task_done tool with a short summary: what you changed, what you ran, and what is left.",
  "If you need a decision from me, call ask_user and stop.",
].join(" ");

/**
 * The goal as an agent's opening prompt (AGT-020): what to do, and how to say it is finished, so
 * the board hears it from the agent instead of guessing from a quiet console.
 */
export function openingPrompt(task: Pick<AgentTask, "title" | "goal">): string {
  // As it was written, lines and lists included: the prompt reaches the agent through a file
  // (AGT-034), not typed into a shell, so nothing has to be flattened into one line.
  const goal = task.goal.trim() || task.title.trim();
  return `${goal}\n\n${OPENING_RULES}`;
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
    run: null,
    spent_tokens: 0,
    spent_usd: 0,
    pipeline: "",
    progress: null,
    group_id: "",
    // Nothing chosen yet: its dialog offers what the workspace started last (TASK-033).
    launch: { mode: "", preset: "", worktree: true, pipeline: "", approve_plan: false, who: "one", contenders: [], review_plan: false, agent: "", model: "", effort: "" },
  };
}

/** The built-in pipelines' names in the user's language; one not listed shows its own name. */
export const PIPELINE_LABEL: Record<string, TranslationKey> = {
  "plan-implement-review": "tasks.pipeline.planImplementReview",
  "implement-verify-repair": "tasks.pipeline.implementVerifyRepair",
  "plan-implement": "tasks.pipeline.planImplement",
  investigate: "tasks.pipeline.investigate",
  "fix-bug": "tasks.pipeline.fixBug",
  "implement-test-review": "tasks.pipeline.implementTestReview",
  "plan-implement-double-review": "tasks.pipeline.planImplementDoubleReview",
};

/** The built-in launch templates' names in the user's language, by id (TASK-036); one not listed shows its own name. */
export const TEMPLATE_LABEL: Record<string, TranslationKey> = {
  "builtin:console-worktree": "tasks.template.builtin.consoleWorktree",
  "builtin:quick-change": "tasks.template.builtin.quickChange",
  "builtin:feature-approved-plan": "tasks.template.builtin.featureApprovedPlan",
  "builtin:bug-fix": "tasks.template.builtin.bugFix",
  "builtin:investigate": "tasks.template.builtin.investigate",
  "builtin:delicate-change": "tasks.template.builtin.delicateChange",
  "builtin:race-two-efforts": "tasks.template.builtin.raceTwoEfforts",
  "builtin:team-reviewed-plan": "tasks.template.builtin.teamReviewedPlan",
};

/** The built-in pipeline one turn becomes when its plan is to be approved first (TASK-028). */
export const PLAN_THEN_IMPLEMENT = "plan-implement";

/** Whether a pipeline writes a plan that something is then built on: what there is to approve. */
export const plansAhead = (pipeline: Pick<AgentPipeline, "steps">): boolean =>
  pipeline.steps.some((step, at) => step.kind === "plan" && at + 1 < pipeline.steps.length);

/**
 * The pipeline a background start runs when the person wants to approve its plan (TASK-028): the
 * one chosen, or — for a single turn, which has no plan — the plan and the work that follows it.
 */
export const pipelineToApprove = (pipelineId: string, approvePlan: boolean): string =>
  approvePlan && pipelineId === "" ? PLAN_THEN_IMPLEMENT : pipelineId;

/** Whether a halted task waits for its plan to be approved (TASK-028). */
export const awaitsPlan = (task: Pick<AgentTask, "progress">): boolean =>
  task.progress?.state === "halted" && task.progress.awaiting === "plan";

/**
 * Whether a halted task waits for the person to decide on what its step was refused (TASK-044):
 * allow it and have the step repeated, or go on without it.
 */
export const awaitsRefused = (task: Pick<AgentTask, "progress">): boolean =>
  task.progress?.state === "halted" && task.progress.awaiting === "refused";

/**
 * What a halted pipeline waits for when it is not stuck but asking (TASK-041): its plan to be
 * approved, its step's questions to be answered, or what its step was refused decided on (TASK-044). The card says that, in the person's language —
 * not that "the pipeline stopped", under a note written for the step. null for any other halt.
 */
export function waitsFor(task: Pick<AgentTask, "pipeline" | "progress" | "run">): { key: TranslationKey; params: Record<string, number> } | null {
  if (!isHalted(task)) return null;
  if (awaitsPlan(task)) return { key: "tasks.reason.planAwaits", params: {} };
  if (awaitsRefused(task)) return { key: "tasks.reason.refused", params: { n: refusedCount(task) } };
  const asked = task.progress?.questions.length ?? 0;
  return asked > 0 ? { key: "tasks.reason.asked", params: { n: asked } } : null;
}

/** How each state of a team's part reads, and the token it is marked with (TASK-015). */
export const TEAM_ITEM_LABEL: Record<AgentTeamItem["state"], TranslationKey> = {
  waiting: "tasks.team.item.waiting",
  running: "tasks.team.item.running",
  merged: "tasks.team.item.merged",
  failed: "tasks.team.item.failed",
  conflict: "tasks.team.item.conflict",
};

export const TEAM_ITEM_COLOR: Record<AgentTeamItem["state"], string> = {
  waiting: "var(--cf-text-muted)",
  running: "var(--cf-success)",
  merged: "var(--cf-info)",
  failed: "var(--cf-danger)",
  conflict: "var(--cf-warning)",
};

/** What a team's card carries where a pipeline's id goes (TASK-014). */
export const TEAM = "team";

/** Whether the task is a team's card: a lead's plan and its parts, not a turn of its own. */
export const isTeam = (task: Pick<AgentTask, "pipeline">): boolean => task.pipeline === TEAM;

/**
 * Whether work is going on for the task with no console: its own turn is queued or running, or it
 * is between a pipeline's steps, or it is a team whose parts are being worked on.
 */
export const isWorking = (task: Pick<AgentTask, "run" | "pipeline" | "progress">): boolean =>
  (!!task.run && isLive(task.run)) ||
  (task.pipeline !== "" && (task.progress?.state === "running" || task.progress?.state === "paused"));

/**
 * Whether the task's pipeline is waiting for its engine's quota (TASK-016). It counts as working:
 * nobody is needed, it goes on by itself, and stopping it is what the person can do.
 */
export const isPaused = (task: Pick<AgentTask, "pipeline" | "progress">): boolean =>
  task.pipeline !== "" && task.progress?.state === "paused";

/** The wall-clock time a paused pipeline goes on at, as the person's locale writes it; "" when unknown. */
export function resumeTime(task: Pick<AgentTask, "pipeline" | "progress">, locale?: string): string {
  const at = isPaused(task) ? task.progress?.resume_at : null;
  if (!at) return "";
  const when = new Date(at);
  return Number.isNaN(when.getTime()) ? "" : when.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
}

/** Whether the task is a team whose plan waits to be read before its parts start (TASK-018). */
export const isPlanned = (task: Pick<AgentTask, "pipeline" | "progress">): boolean =>
  task.pipeline === TEAM && task.progress?.state === "planned";

/** Whether the task's pipeline stopped short and can be gone on with (TASK-009). */
export const isHalted = (task: Pick<AgentTask, "pipeline" | "progress">): boolean =>
  task.pipeline !== "" && task.progress?.state === "halted";

/**
 * Why a halted pipeline halted, to show under the card's reason; "" when there is nothing to add —
 * it was stopped by the person, or its turn failed and the turn's own error is already shown.
 */
export function haltNote(task: Pick<AgentTask, "pipeline" | "progress" | "run">): string {
  if (!isHalted(task)) return "";
  const note = task.progress?.note ?? "";
  return note === "stopped" || note === task.run?.error ? "" : note;
}

/** A race's standings as they are read: ranked first, best first; then the unranked, as they came. */
export function orderStandings(standings: readonly AgentRaceStanding[]): AgentRaceStanding[] {
  const ranked = standings.filter((s) => s.rank > 0).sort((a, b) => a.rank - b.rank);
  return [...ranked, ...standings.filter((s) => s.rank <= 0)];
}

const RUN_ORDER: Record<AgentTaskRun["state"], number> = { queued: 0, running: 1, done: 2, failed: 2, stopped: 2 };

/**
 * Whether a command's answer about a task is older than what the board already holds for it.
 *
 * Starting a turn answers the task as it stood when the turn was queued, and the turn's own
 * `agent-task:changed` can overtake that answer on the way: the answer must not put the card back
 * to "queued" when the event already said "running" — or to a step the pipeline has left.
 */
export function isStaleAnswer(held: AgentTask | undefined, answered: AgentTask): boolean {
  if (!held?.run || !answered.run) return false;
  if (held.run.id !== answered.run.id) return held.run.started_at > answered.run.started_at;
  return RUN_ORDER[held.run.state] > RUN_ORDER[answered.run.state];
}

/** Whether an unattended turn has not ended yet: waiting for a slot, or working. */
export const isLive = (run: AgentTaskRun): boolean => run.state === "queued" || run.state === "running";

/**
 * The command that continues an unattended turn's conversation in a console, or null when the
 * engine's own "continue the last one" is all there is (TASK-008).
 *
 * Only Claude Code is resumed by id here: it is the one whose flag was measured. The id goes into
 * a shell command, so anything that is not plainly an id is refused rather than quoted.
 */
export function resumeInConsole(run: AgentTaskRun): string | null {
  if (run.provider !== "claude" || !/^[A-Za-z0-9-]{8,64}$/.test(run.session_id)) return null;
  return `claude --resume ${run.session_id}`;
}

/** What a task's turns spent, in the card's words; "" when no engine said. */
export function spentLabel(task: Pick<AgentTask, "spent_tokens" | "spent_usd">, locale?: string): string {
  if (task.spent_tokens <= 0) return "";
  const tokens = new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 1 }).format(task.spent_tokens);
  // List price, not an invoice: a subscription is not charged per token.
  return task.spent_usd > 0 ? `${tokens} tokens · ≈ USD ${task.spent_usd.toFixed(2)} API` : `${tokens} tokens`;
}
