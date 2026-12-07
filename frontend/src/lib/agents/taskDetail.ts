import { changedPath } from "../changedFiles";
import type { TranslationKey } from "../i18n/translations";
import { awaitsPlan, awaitsRefused, isHalted, isTeam, isWorking, type TaskColumn, type TaskConsole } from "./tasks";
import type {
  AgentPipeline,
  AgentReviewTally,
  AgentTask,
  AgentTaskReadGroup,
  AgentTaskRun,
  FileDiffInfo,
  RepoStatusInfo,
  WorkspaceAgent,
} from "../../types/domain";

/**
 * Reading a task's detail (TASK-024): what each turn answered, what the work changed, and what the
 * card should offer first. Logic only — the dialog and the board render it.
 */

/** One thing a reviewer said, about one place. */
export interface ReviewRemark {
  file: string;
  line: number;
  text: string;
}

/** A review step's answer, as the pipeline reads it (`Verdict` in `backend/agenttasks/pipeline.go`). */
export interface ReviewVerdict {
  verdict: string;
  must: ReviewRemark[];
  should: ReviewRemark[];
  nit: ReviewRemark[];
}

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);

function remarksOf(value: unknown): ReviewRemark[] {
  if (!Array.isArray(value)) return [];
  const remarks: ReviewRemark[] = [];
  for (const item of value) {
    if (!isRecord(item) || typeof item.text !== "string" || item.text.trim() === "") continue;
    remarks.push({
      file: typeof item.file === "string" ? item.file : "",
      line: typeof item.line === "number" && Number.isFinite(item.line) ? item.line : 0,
      text: item.text.trim(),
    });
  }
  return remarks;
}

/**
 * A turn's answer as a reviewer's verdict, or null when it is not one — every other turn's answer
 * is prose, and is shown as it came.
 */
export function parseVerdict(text: string): ReviewVerdict | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith("{")) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return null;
  }
  if (!isRecord(parsed) || typeof parsed.verdict !== "string") return null;
  return { verdict: parsed.verdict, must: remarksOf(parsed.must), should: remarksOf(parsed.should), nit: remarksOf(parsed.nit) };
}

/** A remark as a request to the agent: where, then what. */
export function remarkRequest(remark: ReviewRemark): string {
  const where = remark.file ? (remark.line > 0 ? `${remark.file}:${remark.line}` : remark.file) : "";
  return where ? `${where} — ${remark.text}` : remark.text;
}

/** The request box with one more remark in it, each on a line of its own. */
export function withRequest(message: string, remark: ReviewRemark): string {
  const line = `- ${remarkRequest(remark)}`;
  if (message.split("\n").includes(line)) return message;
  return message.trim() === "" ? line : `${message.trimEnd()}\n${line}`;
}

/** How a review reads on a card: the verdict, then what it asks for. */
export function reviewLine(tally: AgentReviewTally): { key: TranslationKey; params: Record<string, number> } {
  if (tally.verdict !== "ok") return { key: "tasks.detail.reviewFix", params: { n: tally.must } };
  const notes = tally.should + tally.nit;
  return notes > 0 ? { key: "tasks.detail.reviewOkNotes", params: { n: notes } } : { key: "tasks.detail.reviewOk", params: {} };
}

/** The worktree a task's turns worked in, from its latest turn that had one; null when none did. */
export function worktreeOf(runs: readonly AgentTaskRun[]): AgentTaskRun | null {
  for (let i = runs.length - 1; i >= 0; i--) {
    const run = runs[i];
    if (run && run.branch !== "" && run.base !== "" && run.work_path !== "") return run;
  }
  return null;
}

/** A diffed file's path: its new side, or the old one for a deletion. */
export const diffPath = changedPath;

/**
 * The turns the journey shows open before the person opens or folds any (TASK-045): the one in
 * course, and the last one when the task waits for the person — it holds what they have to read to
 * go on. Every other turn is its one line: a long task read as a list, not as a scroll.
 */
export function openTurns(runs: readonly Pick<AgentTaskRun, "id" | "state">[], waits: boolean): string[] {
  const open = runs.filter((run) => run.state === "queued" || run.state === "running").map((run) => run.id);
  const last = runs[runs.length - 1];
  if (waits && last && !open.includes(last.id)) open.push(last.id);
  return open;
}

/** How long the gist of a folded turn may be. */
const GIST_LENGTH = 140;

/**
 * What a folded turn says of its answer in one line (TASK-045): its first line that says
 * something, without the Markdown that would only be noise there. "" when it answered nothing.
 */
export function turnGist(text: string): string {
  for (const raw of text.split("\n")) {
    // A fence names a language, which is not what the turn said.
    if (/^\s*(```|~~~)/.test(raw)) continue;
    const line = raw
      .replace(/^[\s>#*\-+]+/, "")
      .replace(/[*_`]/g, "")
      .trim();
    // A rule says nothing; neither does the opening brace of a structured answer.
    if (line === "" || /^[{}[\]|=-]+$/.test(line)) continue;
    return line.length > GIST_LENGTH ? `${line.slice(0, GIST_LENGTH - 1)}…` : line;
  }
  return "";
}

/**
 * Every path a hand-over can take: the files the diff holds, then what git does not diff — the
 * worktree's untracked files. In that order, each once.
 */
export function deliverablePaths(files: readonly FileDiffInfo[], status: RepoStatusInfo | null): string[] {
  const paths: string[] = [];
  const add = (path: string) => {
    if (path !== "" && !paths.includes(path)) paths.push(path);
  };
  for (const file of files) add(diffPath(file));
  for (const entry of status?.untracked ?? []) add(entry.path);
  return paths;
}

/** How many files a worktree holds that are not committed; 0 when its status could not be read. */
export const uncommittedCount = (status: RepoStatusInfo | null): number =>
  status ? status.staged.length + status.unstaged.length + status.untracked.length + status.conflicted.length : 0;

/** What a card's one named button does. */
/** The plan a halted run waits to have approved (TASK-028): what its plan step last answered, "" when it has not. */
export function planToApprove(runs: readonly Pick<AgentTaskRun, "step" | "state" | "text">[], step: string): string {
  for (let at = runs.length - 1; at >= 0; at--) {
    const run = runs[at];
    if (run && run.step === step && run.state === "done") return run.text;
  }
  return "";
}

export type CardAction = "reply" | "console" | "why" | "review" | "report" | "plan" | "decide" | "restart";

export const CARD_ACTION_LABEL: Record<CardAction, TranslationKey> = {
  restart: "tasks.action.restart",
  plan: "tasks.action.plan",
  decide: "tasks.action.decide",
  reply: "tasks.action.reply",
  console: "tasks.action.console",
  why: "tasks.action.why",
  review: "tasks.action.review",
  report: "tasks.action.report",
};

/**
 * The one thing a card asks of the person, or null when it asks nothing (it has not started, it is
 * working, it is done).
 *
 * With a console, what is needed is in the console. Without one it is in the detail: a question to
 * answer, a pipeline that stopped, or work to read. With neither a console nor a turn — the task
 * was started in a console that was removed since — nothing of it is left to go on from, and the
 * one thing to do is start it again.
 *
 * `reads` says the task's pipeline only reads (TASK-035): under review it left a report and no
 * change, so the card offers the report — "Review changes" led to an empty diff.
 */
export function cardAction(
  column: TaskColumn,
  task: Pick<AgentTask, "pipeline" | "progress" | "run">,
  console: TaskConsole | undefined,
  reads = false,
): CardAction | null {
  if (column === "review" && isTeam(task)) return null;
  if (column === "review") return reads ? "report" : "review";
  if (column !== "needs_you" || isTeam(task)) return null;
  if (console) return "console";
  if (awaitsPlan(task)) return "plan";
  if (awaitsRefused(task)) return "decide";
  if (isHalted(task)) return (task.progress?.asks ?? 0) > 0 && task.run?.state === "done" ? "reply" : "why";
  return task.run ? "why" : "restart";
}

/**
 * Whether the task can be told something with no console (TASK-005): its background turn is over,
 * no console took it over, and it is not finished. A team's card is gone on with as a team, from
 * its own dialog.
 *
 * `inConsole` is whether a console the agents view still holds has the task (`hasConsole`), not
 * whether the task names one: a console that was removed has taken nothing over.
 */
export const canReply = (task: Pick<AgentTask, "status" | "run" | "pipeline" | "progress">, inConsole: boolean): boolean =>
  task.status !== "pending" && task.status !== "done" && !!task.run && !isWorking(task) && !inConsole && !isTeam(task);

/** Who does one step of a pipeline: the workspace's agent of its role, or nobody of its own. */
export interface CastMember {
  step: string;
  role: string;
  /** null when no enabled agent of the workspace has the role with a prompt: the built-in one does. */
  agent: Pick<WorkspaceAgent, "name" | "provider" | "model" | "effort"> | null;
}

/**
 * A pipeline's steps with the agent each would be done by (TASK-011), as `taskWorkplace.Role`
 * chooses: the first enabled agent of that role that has a prompt. A step with no role — one that
 * updates a context folder — is left out: nobody is cast for it.
 */
export function castOf(pipeline: Pick<AgentPipeline, "steps">, agents: readonly WorkspaceAgent[]): CastMember[] {
  const cast: CastMember[] = [];
  for (const step of pipeline.steps) {
    const role = step.role.trim();
    if (role === "") continue;
    const agent = agents.find((a) => a.enabled && a.role.trim().toLowerCase() === role.toLowerCase() && a.prompt.trim() !== "");
    cast.push({ step: step.id, role, agent: agent ? { name: agent.name, provider: agent.provider, model: agent.model, effort: agent.effort } : null });
  }
  return cast;
}

/** A folder as a person names it: its last segment, whichever way its separators lean. */
export function folderName(path: string): string {
  const parts = path.split(/[\\/]+/).filter(Boolean);
  return parts[parts.length - 1] ?? path;
}

/** The label of one place a turn read (TASK-029): the worktree and "elsewhere" have words, a context folder its name. */
export function readPlace(group: AgentTaskReadGroup): { key: TranslationKey; params: Record<string, string | number> } {
  switch (group.kind) {
    case "work":
      return { key: "tasks.detail.read.work", params: { files: group.files } };
    case "elsewhere":
      return { key: "tasks.detail.read.elsewhere", params: { files: group.files } };
    case "context":
      return { key: "tasks.detail.read.context", params: { folder: folderName(group.root), files: group.files } };
  }
}
