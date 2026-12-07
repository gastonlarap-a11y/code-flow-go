import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDownToLine,
  ChevronDown,
  ChevronRight,
  ChevronsDownUp,
  ChevronsUpDown,
  CircleAlert,
  CircleCheck,
  CornerDownLeft,
  FileDiff,
  GitCommitHorizontal,
  GitMerge,
  ListChecks,
  ListTodo,
  Play,
  Route,
  Sparkles,
  SquareTerminal,
  X,
} from "lucide-react";
import { PendingStrip } from "./PendingStrip";
import { RefusedList } from "./RefusedList";
import { RefusedPanel } from "./RefusedPanel";
import { StateDot } from "./StateDot";
import { useAgentsStore } from "../../state/agentsStore";
import { displayState, stateLabel } from "../../lib/agents/status";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { Tabs, type TabOption } from "../common/Tabs";
import { tabPanelProps } from "../common/tabIds";
import { ChangedFilesBrowser } from "../git/ChangedFilesBrowser";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useT } from "../../state/languageStore";
import {
  checkAgentWork,
  deliverAgentTask,
  generateCommitMessage,
  getStatus,
  listAgentTaskRuns,
  listBranches,
  worktreeChangesSince,
  worktreeLand,
  worktreeList,
  worktreeMerge,
  worktreeRemove,
} from "../../lib/ipc/commands";
import { Select } from "../common/Select";
import { confirmAction } from "../../state/confirmStore";
import { useToastStore } from "../../state/toastStore";
import { branchChoices, checkoutOf, cleanupAfterMerge, mergeChoices, type BranchChoices } from "../../lib/agents/branches";
import { reportLanding } from "../../lib/agents/worktreeEnd";
import { diffToText } from "../../lib/diffText";
import { outcomeOf } from "../../lib/agents/workCheck";
import { awaitsPlan, awaitsRefused, hasConsole, isHalted, isLive } from "../../lib/agents/tasks";
import { pendingOf, PENDING_TARGET, type PendingItem } from "../../lib/agents/pending";
import { refusalRows } from "../../lib/agents/refusals";
import { useWorkspaceRules, type WorkspaceRules } from "../../lib/agents/useWorkspaceRules";
import { parseAsk, questionsOf } from "../../lib/agents/taskQuestions";
import { TaskQuestions } from "./TaskQuestions";
import { renderMarkdown } from "../../lib/markdown";
import { useAiRunStore, type AiRunLine } from "../../state/aiRunStore";
import { AiRunLog } from "../ai/AiRunLog";
import { CopyAnswer } from "../common/CopyAnswer";
import { Tooltip } from "../common/Tooltip";
import {
  canReply,
  uncommittedCount,
  deliverablePaths,
  diffPath,
  openTurns,
  parseVerdict,
  planToApprove,
  readPlace,
  remarkRequest,
  turnGist,
  withRequest,
  worktreeOf,
  type ReviewRemark,
  type ReviewVerdict,
} from "../../lib/agents/taskDetail";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { AgentTask, AgentTaskActivity, AgentTaskQuestion, AgentTaskRun, AgentWorkReport, FileDiffInfo, RepoStatusInfo } from "../../types/domain";

/** One array for "no line yet", so the log does not see a new one on every render. */
const NO_LINES: AiRunLine[] = [];

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

type DetailTab = "journey" | "changes";

const RUN_STATE: Record<AgentTaskRun["state"], { label: TranslationKey; color: string }> = {
  queued: { label: "tasks.detail.state.queued", color: "var(--cf-text-muted)" },
  running: { label: "tasks.detail.state.running", color: "var(--cf-success)" },
  done: { label: "tasks.detail.state.done", color: "var(--cf-info)" },
  failed: { label: "tasks.detail.state.failed", color: "var(--cf-danger)" },
  stopped: { label: "tasks.detail.state.stopped", color: "var(--cf-warning)" },
};

const REMARK_GROUPS: readonly { field: "must" | "should" | "nit"; label: TranslationKey; color: string }[] = [
  { field: "must", label: "tasks.detail.must", color: "var(--cf-danger)" },
  { field: "should", label: "tasks.detail.should", color: "var(--cf-warning)" },
  { field: "nit", label: "tasks.detail.nit", color: "var(--cf-text-muted)" },
];

/** What the worktree holds: its diff against the commit it started from, and git's status of it. */
interface Work {
  files: FileDiffInfo[];
  status: RepoStatusInfo | null;
}

/**
 * A task read whole (TASK-024): what each of its turns answered, what the work changed, and — in
 * the same place — telling the agent what to change and handing the work over as one commit
 * (TASK-025). None of it needs a console.
 */
export function TaskDetailDialog({
  task: opened,
  initialTab = "journey",
  onClose,
  onOpenConsole,
}: {
  task: AgentTask;
  initialTab?: DetailTab;
  onClose: () => void;
  /** Shows the console a task works in (TASK-032); absent where there is no agents view to show it in. */
  onOpenConsole?: ((key: string) => void) | undefined;
}) {
  const t = useT();
  // The board's own copy, so the dialog follows the task while it is open.
  const task = useAgentTasksStore((s) => s.tasks.find((held) => held.id === opened.id)) ?? opened;
  const [tab, setTab] = useState<DetailTab>(initialTab);
  const [runs, setRuns] = useState<AgentTaskRun[] | null>(null);
  const [work, setWork] = useState<Work | null>(null);
  // Why the worktree could not be read; null while it can. A task's worktree outlives nothing:
  // merging it or discarding it removes it, and the task's turns are still worth reading.
  const [unreadable, setUnreadable] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [message, setMessage] = useState("");
  const [sending, setSending] = useState<"send" | "approve" | "reject" | null>(null);

  const site = useMemo(() => (runs ? worktreeOf(runs) : null), [runs]);
  // Read again whenever the task's latest turn changes: a turn that ended has an answer to show.
  const runMark = `${task.run?.id ?? ""}:${task.run?.state ?? ""}`;

  useEffect(() => {
    let current = true;
    listAgentTaskRuns(task.id)
      .then((found) => current && setRuns(found))
      .catch((e: unknown) => current && setError(String(e)));
    return () => {
      current = false;
    };
  }, [task.id, runMark]);

  const workPath = site?.work_path ?? "";
  const base = site?.base ?? "";
  const loadWork = useCallback(async () => {
    if (!workPath || !base) return;
    const [files, status] = await Promise.all([
      worktreeChangesSince(workPath, base),
      // Without it the untracked files are not offered; the diff is still worth showing.
      getStatus(workPath).catch(() => null),
    ]);
    setWork({ files, status });
    setUnreadable(null);
  }, [workPath, base]);

  useEffect(() => {
    let current = true;
    loadWork().catch((e: unknown) => {
      if (!current) return;
      setWork(null);
      setUnreadable(String(e));
    });
    return () => {
      current = false;
    };
  }, [loadWork, runMark]);

  // The console the task works in, while the agents view holds it: one removed since has taken
  // nothing over, and the task is answered and merged from here (TASK-008).
  const inConsole = useAgentsStore((s) => hasConsole(task, s.sessions));
  const replying = canReply(task, inConsole);
  const halted = isHalted(task);
  // A plan that waits to be approved (TASK-028): the same box, with three answers instead of one.
  const planWaits = replying && awaitsPlan(task);
  const plan = planWaits ? planToApprove(runs ?? [], task.progress?.step ?? "") : "";
  // What its step asked, to be answered by choosing (TASK-041); none when it waits for something else.
  const questions = replying && !planWaits ? questionsOf(task) : [];
  // What its turns were refused, as one list read against the workspace's own (TASK-044); and
  // whether the run stopped for the person to decide on it.
  const lists = useWorkspaceRules(task.workspace_id);
  const refused = useMemo(() => refusalRows(runs ?? [], lists.rules, lists.patterns), [runs, lists.rules, lists.patterns]);
  const refusedWaits = replying && !planWaits && questions.length === 0 && awaitsRefused(task);
  // Refusals nothing waits on — a single turn's, a finished run's — are allowed for the turns to
  // come from a list of their own, closed until the person opens it or is led to it.
  const [asideOpen, setAsideOpen] = useState(false);
  const aside = useRef<HTMLDetailsElement>(null);
  const unanswered = refused.filter((row) => row.standing === "open").length;
  const pending = pendingOf(task, inConsole, work ? deliverablePaths(work.files, work.status).length : 0);
  // What the task waits for is answered under its turns. It is brought into view when it appears,
  // and again once the turn above it has its answer to show, so nobody goes looking for it (TASK-041).
  const awaited = useRef<HTMLDivElement>(null);
  const waitingFor = planWaits ? "plan" : questions.length > 0 ? "questions" : refusedWaits ? "refused" : "";
  useEffect(() => {
    if (waitingFor !== "" && tab === "journey") awaited.current?.scrollIntoView({ block: "nearest" });
  }, [waitingFor, runs, tab]);
  const answer = async (kind: "send" | "approve" | "reject", said = message) => {
    setSending(kind);
    setError(null);
    try {
      const tasks = useAgentTasksStore.getState();
      if (kind === "reject") {
        // Back among the pending ones, as written down and not started: nothing was built.
        await tasks.save({ ...task, status: "pending" });
        setMessage("");
        onClose();
        return;
      }
      // What is written is only sent when the plan is to change: an approval is the plan as it stands.
      await tasks.startUnattended(task.id, { worktree: false, message: kind === "approve" ? "" : said, approve: kind === "approve" });
      // The task is followed from here, like a session (TASK-041): the turn this started is read
      // below as it happens, and what it asks or plans next is answered in the same place.
      setMessage("");
      setTab("journey");
    } catch (e) {
      setError(String(e));
    } finally {
      setSending(null);
    }
  };
  const ask = replying ? (remark: ReviewRemark) => setMessage((held) => withRequest(held, remark)) : undefined;
  const go = (item: PendingItem) => {
    switch (PENDING_TARGET[item.kind]) {
      case "answer":
        setTab("journey");
        awaited.current?.scrollIntoView({ block: "nearest" });
        return;
      case "changes":
        setTab("changes");
        return;
      case "refused":
        // The list where they are allowed, when a rule could allow any; otherwise the turns, where
        // each one says why none can.
        setTab("journey");
        setAsideOpen(true);
        (aside.current ?? awaited.current)?.scrollIntoView({ block: "nearest" });
        return;
      case "folder":
        // A console in that folder, where the person reads what was left and decides on it: the
        // detail gives way to it, as the card's own button does.
        if (item.kind === "folder") useAgentsStore.getState().openInFolder(item.folder, t("tasks.folderUpdate.reviewTask", { title: task.title }));
        onClose();
    }
  };

  const tabs: TabOption<DetailTab>[] = [
    { id: "journey", labelKey: "tasks.detail.tab.journey", icon: Route, ...(runs ? { badge: runs.length } : {}) },
    { id: "changes", labelKey: "tasks.detail.tab.changes", icon: FileDiff, ...(work ? { badge: work.files.length } : {}) },
  ];

  return (
    <Modal titleText={task.title} icon={ListTodo} size="3xl" scroll fill onClose={onClose} dismissible={sending === null}>
      <div className="flex flex-col gap-3">
        <PendingStrip items={pending} onGo={go} />
        <Tabs options={tabs} activeId={tab} onSelect={setTab} layoutId="task-detail" label={t("tasks.detail.tabs")} />

        {error && (
          <p role="alert" className="text-ui text-[var(--cf-danger)]">
            {error}
          </p>
        )}

        {/* A console that is gone is worth saying only where it was all the task had: with turns
            of its own, the task is read and answered below. */}
        {(inConsole || (task.console_key !== "" && !task.run)) && <ConsoleLine consoleKey={task.console_key} onOpen={onOpenConsole} />}

        <div {...tabPanelProps("task-detail", tab)} className="flex flex-col gap-3">
          {tab === "journey" && <Journey runs={runs} waits={replying} lists={lists} onAsk={ask} />}
          {tab === "changes" && (
            <Changes
              task={task}
              inConsole={inConsole}
              site={site}
              loaded={runs !== null}
              work={work}
              unreadable={unreadable}
              onDelivered={loadWork}
              onError={setError}
              onMerged={onClose}
            />
          )}
        </div>

        {planWaits && (
          <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-accent)] p-3">
            <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.plan.title")}</legend>
            <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.plan.hint")}</p>
            {/* Under the journey the plan is the turn right above: said once (TASK-041). */}
            {plan && tab !== "journey" && <Answer text={plan} />}
            <textarea
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              rows={3}
              aria-label={t("tasks.plan.changes")}
              placeholder={t("tasks.plan.changesPlaceholder")}
              className={`${FIELD} resize-y`}
            />
            <div className="flex flex-wrap items-center justify-end gap-2">
              <Button size="sm" icon={X} pending={sending === "reject"} disabled={sending !== null} onClick={() => void answer("reject")}>
                {t("tasks.plan.reject")}
              </Button>
              <Button
                size="sm"
                icon={CornerDownLeft}
                pending={sending === "send"}
                disabled={sending !== null || message.trim() === ""}
                onClick={() => void answer("send")}
              >
                {t("tasks.plan.askChanges")}
              </Button>
              <Button size="sm" variant="primary" icon={CircleCheck} pending={sending === "approve"} disabled={sending !== null} onClick={() => void answer("approve")}>
                {t("tasks.plan.approve")}
              </Button>
            </div>
          </fieldset>
        )}

        {questions.length > 0 && (
          // Keyed by the turn that asked: another round of questions starts from nothing chosen.
          <TaskQuestions key={task.run?.id ?? ""} questions={questions} pending={sending === "send"} onAnswer={(said) => void answer("send", said)} />
        )}
        {refusedWaits && (
          <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-accent)] p-3">
            <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.refused.title")}</legend>
            <RefusedPanel
              // Keyed by the turn that was refused: a step refused again starts from nothing chosen.
              key={task.run?.id ?? ""}
              rows={refused}
              busy={sending !== null}
              onAllow={lists.allow}
              waits={{
                step: task.progress?.step ?? "",
                // What was allowed is said to the step as the person's own words, and kept with the
                // turn it begins (TASK-041): the journey then shows what was decided, and where.
                onRepeat: (allowed, note) =>
                  answer("send", [allowed.length > 0 ? t("tasks.refused.saidAllowed", { rules: allowed.join(", ") }) : "", note].filter(Boolean).join("\n\n")),
                onGoOn: () => answer("approve"),
              }}
            />
          </fieldset>
        )}
        {/* The end of what waits for an answer: what is scrolled to. It takes no room of its own. */}
        <div ref={awaited} aria-hidden className="-mt-3" />

        {!refusedWaits && unanswered > 0 && (
          <details
            ref={aside}
            open={asideOpen}
            onToggle={(event) => setAsideOpen(event.currentTarget.open)}
            className="rounded-md border border-[var(--cf-border)] p-3"
          >
            <summary className="cursor-pointer text-ui font-medium">{t("tasks.refused.aside", { n: unanswered })}</summary>
            <div className="mt-2">
              <RefusedPanel rows={refused.filter((row) => row.standing === "open")} busy={sending !== null} onAllow={lists.allow} />
            </div>
          </details>
        )}

        {replying && !planWaits && questions.length === 0 && !refusedWaits && (
          <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
            <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t(halted ? "tasks.pipeline.resume" : "tasks.continue")}</legend>
            {/* Whole: it may be a step's questions, to be answered below (TASK-022). */}
            {halted && task.progress?.note && (
              <p className="max-h-56 overflow-y-auto rounded-md border border-[var(--cf-border)] p-2 text-body break-words whitespace-pre-line">
                {task.progress.note}
              </p>
            )}
            <textarea
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              rows={3}
              aria-label={t(halted ? "tasks.pipeline.resume" : "tasks.continue")}
              placeholder={t("tasks.continuePlaceholder")}
              className={`${FIELD} resize-y`}
            />
            <div className="flex items-center gap-2">
              <span className="min-w-0 flex-1 text-badge text-[var(--cf-text-muted)]">
                {halted ? t("tasks.pipeline.resumeHint", { step: task.progress?.step ?? "" }) : t("tasks.continueHint")}
              </span>
              <Button
                size="sm"
                variant="primary"
                icon={Play}
                pending={sending === "send"}
                // A halted pipeline goes on with nothing said; a single turn needs to be told what.
                disabled={!halted && message.trim() === ""}
                onClick={() => void answer("send")}
              >
                {t(halted ? "tasks.pipeline.resumeSend" : "tasks.continueSend")}
              </Button>
            </div>
          </fieldset>
        )}
      </div>
    </Modal>
  );
}

/**
 * Where a task that works in a console is to be watched (TASK-032): a console's turns are not
 * stored, so the detail has nothing of them to show — it says so, how the console is right now,
 * and takes the person there.
 */
function ConsoleLine({ consoleKey, onOpen }: { consoleKey: string; onOpen: ((key: string) => void) | undefined }) {
  const t = useT();
  const session = useAgentsStore((s) => s.sessions.find((held) => held.key === consoleKey));
  const status = useAgentsStore((s) => (session?.sessionId ? s.statuses[session.sessionId] : undefined));
  if (!session) {
    return <p className="rounded-md border border-[var(--cf-border)] p-2 text-ui text-[var(--cf-text-muted)]">{t("tasks.reason.noConsole")}</p>;
  }
  const state = displayState(session.sessionId, status);
  const named = stateLabel(state, status);
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-md border border-[var(--cf-border)] p-2 text-ui">
      <StateDot state={state} label={t(named.key, named.params)} />
      <span className="font-medium">{t(named.key, named.params)}</span>
      <span className="min-w-0 flex-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.detail.inConsole")}</span>
      {onOpen && (
        <Button size="sm" icon={SquareTerminal} onClick={() => onOpen(consoleKey)}>
          {t("tasks.openConsole")}
        </Button>
      )}
    </div>
  );
}

/** Every turn, oldest first: who did what step, how it ended, what it spent and what it answered. */
function Journey({
  runs,
  waits,
  lists,
  onAsk,
}: {
  runs: AgentTaskRun[] | null;
  /** Whether the task stopped for the person: its last turn is then what they came to read. */
  waits: boolean;
  /** The workspace's lists, for what a turn was refused to say where it stands now (TASK-044). */
  lists: WorkspaceRules;
  onAsk: ((remark: ReviewRemark) => void) | undefined;
}) {
  const t = useT();
  // Folded to one line each, but for the turn in course and the one that waits (TASK-045). What the
  // person opened or folded themselves wins over that, for as long as the dialog is open.
  const [chosen, setChosen] = useState<Readonly<Record<string, boolean>>>({});
  const openByDefault = useMemo(() => openTurns(runs ?? [], waits), [runs, waits]);
  const isOpen = (id: string) => chosen[id] ?? openByDefault.includes(id);
  const setAll = (open: boolean) => setChosen(Object.fromEntries((runs ?? []).map((run) => [run.id, open])));
  // A turn that has just begun is the one being followed (TASK-041): it is brought into view, once
  // per turn — after that the person scrolls where they like.
  const latest = runs?.[runs.length - 1];
  const following = latest && isLive(latest) ? latest.id : "";
  const followed = useRef<HTMLLIElement>(null);
  useEffect(() => {
    if (following) followed.current?.scrollIntoView({ block: "nearest" });
  }, [following]);
  if (!runs) return <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.loading")}</p>;
  if (runs.length === 0) return <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.noRuns")}</p>;
  return (
    <div className="flex flex-col gap-2">
      {runs.length > 1 && (
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" icon={ChevronsUpDown} onClick={() => setAll(true)}>
            {t("tasks.detail.openAll")}
          </Button>
          <Button size="sm" icon={ChevronsDownUp} onClick={() => setAll(false)}>
            {t("tasks.detail.foldAll")}
          </Button>
        </div>
      )}
      <ol className="flex flex-col gap-2">
        {runs.map((run, index) => {
          const state = RUN_STATE[run.state];
          const verdict = parseVerdict(run.text);
          const asked = verdict ? null : parseAsk(run.text);
          const tokens = run.billed_tokens ?? 0;
          const open = isOpen(run.id);
          // What a folded turn says of how it ended, in its one line.
          const gist = verdict
            ? t(verdict.verdict === "ok" ? "tasks.detail.verdictOk" : "tasks.detail.verdictFix")
            : asked
              ? t("tasks.detail.gistAsks", { n: asked.length })
              : run.error
                ? turnGist(run.error)
                : turnGist(run.text);
          const Chevron = open ? ChevronDown : ChevronRight;
          return (
            <li key={run.id} ref={run.id === following ? followed : undefined} className="rounded-md border border-[var(--cf-border)]">
              {/* The whole line opens and folds the turn; nothing in it is a control of its own. */}
              <button
                type="button"
                aria-expanded={open}
                onClick={() => setChosen((held) => ({ ...held, [run.id]: !open }))}
                className="flex w-full cursor-pointer flex-col gap-1 rounded-md p-3 text-left hover:bg-overlay-hover"
              >
                <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-badge text-[var(--cf-text-muted)]">
                  <span className="flex items-center gap-1 text-ui font-semibold text-[var(--cf-text)]">
                    <Chevron size={14} aria-hidden className="shrink-0 text-[var(--cf-text-muted)]" />
                    {index + 1}. {run.step || t("tasks.detail.singleTurn")}
                  </span>
                  <span className="flex items-center gap-1">
                    <span aria-hidden className="h-2 w-2 rounded-full" style={{ background: state.color }} />
                    {t(state.label)}
                  </span>
                  {/* What the turn thought with: its engine, its model, and the effort it was handed (TASK-034). */}
                  {(run.provider || run.model || run.effort) && <span>{[run.provider, run.model, run.effort].filter(Boolean).join(" · ")}</span>}
                  {tokens > 0 && (
                    <span className="tabular-nums">
                      {t("tasks.detail.spent", { tokens: new Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 1 }).format(tokens) })}
                    </span>
                  )}
                </span>
                {!open && gist !== "" && (
                  <span className={`truncate pl-5 text-ui ${run.error && !verdict && !asked ? "text-[var(--cf-danger)]" : "text-[var(--cf-text-muted)]"}`}>{gist}</span>
                )}
              </button>
              {open && (
                <div className="px-3 pb-3">
                  {run.message !== "" && <Said text={run.message} />}
                  {isLive(run) && <LiveActivity runId={run.id} />}
                  {run.activity && <ActivityLine activity={run.activity} lists={lists} />}
                  {run.error && <p className="mt-2 text-ui break-words whitespace-pre-line text-[var(--cf-danger)]">{run.error}</p>}
                  {verdict ? <VerdictView verdict={verdict} onAsk={onAsk} /> : asked ? <AskedView questions={asked} /> : run.text && <Answer text={run.text} />}
                </div>
              )}
            </li>
          );
        })}
      </ol>
    </div>
  );
}

/**
 * What the person said that began a turn (TASK-041) — their answers, the changes they asked of a
 * plan — shown where it was said: above what the turn answered to it. As they wrote it; a long one
 * scrolls in its own box rather than pushing the answer out of sight.
 */
function Said({ text }: { text: string }) {
  const t = useT();
  return (
    <section className="mt-2 rounded-md border-l-2 border-[var(--cf-accent)] bg-[var(--cf-surface-raised)] px-3 py-2" aria-label={t("tasks.detail.said")}>
      <h3 className="text-badge text-[var(--cf-text-muted)]">{t("tasks.detail.said")}</h3>
      <p className="mt-1 max-h-48 overflow-y-auto text-body break-words whitespace-pre-line select-text">{text}</p>
    </section>
  );
}

/**
 * A turn that stopped to ask (TASK-041), read as its questions and not as the JSON it wrote them
 * in. They are answered below the turns while the task waits; here they are what was asked.
 */
function AskedView({ questions }: { questions: readonly AgentTaskQuestion[] }) {
  const t = useT();
  return (
    <div className="mt-2 flex flex-col gap-1.5 text-ui">
      <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.questions.asked")}</p>
      <ol className="flex flex-col gap-1.5">
        {questions.map((question, at) => (
          // The step's own list: a question has no id but its place in it.
          <li key={`${at}:${question.question}`} className="break-words">
            <span className="font-medium">
              {at + 1}. {question.question}
            </span>
            {question.options.length > 0 && <span className="block text-[var(--cf-text-muted)]">{question.options.join(" · ")}</span>}
          </li>
        ))}
      </ol>
    </div>
  );
}

/**
 * What a turn answered, read as the markdown it is written in — a table is a table — with the
 * button that copies it as the agent wrote it (TASK-029).
 */
function Answer({ text }: { text: string }) {
  const html = useMemo(() => renderMarkdown(text), [text]);
  return (
    <div className="mt-2 flex flex-col gap-1">
      <div
        className="cf-markdown-preview max-h-96 overflow-y-auto rounded-md border border-[var(--cf-border)] px-3 py-2 text-body break-words select-text"
        // Sanitized by renderMarkdown: an agent's answer is no more trusted than a repo's file.
        dangerouslySetInnerHTML={{ __html: html }}
      />
      <CopyAnswer text={text} className="self-end" />
    </div>
  );
}

/**
 * The turn as it happens (TASK-029): what the agent writes, that it is thinking, each tool it
 * calls and on what. Read from the app-wide log, which has listened since the board loaded — so a
 * detail opened mid-turn shows what came before it, up to the log's tail.
 */
function LiveActivity({ runId }: { runId: string }) {
  const lines = useAiRunStore((s) => s.linesByRun[runId]);
  const [expanded, setExpanded] = useState(true);
  // By its lines and not its id: the stop that ends a task's turn is the card's, which also
  // settles the task — the log's own would only kill the process under it.
  return (
    <div className="mt-2">
      <AiRunLog lines={lines ?? NO_LINES} running expanded={expanded} onToggle={() => setExpanded((open) => !open)} tall />
    </div>
  );
}

/**
 * Where a finished turn read and which tools it called — the answer to "did it look there?" — then
 * what it was refused (TASK-040) and what a reading turn left behind that was removed (TASK-039).
 */
function ActivityLine({ activity, lists }: { activity: AgentTaskActivity; lists: WorkspaceRules }) {
  const t = useT();
  return (
    <div className="mt-2 flex flex-col gap-1 text-badge text-[var(--cf-text-muted)]">
      <ul className="flex flex-wrap gap-x-3 gap-y-1" aria-label={t("tasks.detail.read.title")}>
        {activity.reads.map((group) => {
          const place = readPlace(group);
          return (
            // A context folder the turn never opened is the line worth noticing.
            <li key={`${group.kind}:${group.root}`} className={group.kind === "context" && group.files === 0 ? "text-[var(--cf-warning)]" : ""}>
              <Tooltip label={group.root} disabled={group.root === ""}>
                <span>{t(place.key, place.params)}</span>
              </Tooltip>
            </li>
          );
        })}
      </ul>
      <span className="tabular-nums">{activity.tools.map((tool) => `${tool.name} ${tool.count}`).join(" · ")}</span>
      {activity.undone > 0 && <span className="text-[var(--cf-warning)]">{t("tasks.detail.undone", { count: activity.undone })}</span>}
      <RefusedList refused={activity.refused} rules={lists.rules} patterns={lists.patterns} />
    </div>
  );
}

/** A reviewer's verdict as it is read: approved or not, then what it asks for, by weight. */
function VerdictView({ verdict, onAsk }: { verdict: ReviewVerdict; onAsk: ((remark: ReviewRemark) => void) | undefined }) {
  const t = useT();
  const ok = verdict.verdict === "ok";
  const Icon = ok ? CircleCheck : CircleAlert;
  return (
    <div className="mt-2 flex flex-col gap-2">
      <p className="flex items-center gap-1.5 text-ui font-medium" style={{ color: ok ? "var(--cf-success)" : "var(--cf-danger)" }}>
        <Icon size={14} aria-hidden />
        {t(ok ? "tasks.detail.verdictOk" : "tasks.detail.verdictFix")}
      </p>
      {REMARK_GROUPS.map(({ field, label, color }) => {
        const remarks = verdict[field];
        if (remarks.length === 0) return null;
        return (
          <section key={field} aria-label={t(label)}>
            <h3 className="text-badge font-semibold" style={{ color }}>
              {t(label)} · {remarks.length}
            </h3>
            <ul className="mt-1 flex flex-col gap-1">
              {remarks.map((remark) => (
                <li key={remarkRequest(remark)} className="flex items-start gap-2">
                  <p className="min-w-0 flex-1 text-body break-words">
                    {remark.file && (
                      <code className="mr-1.5 text-badge text-[var(--cf-text-muted)]">
                        {remark.line > 0 ? `${remark.file}:${remark.line}` : remark.file}
                      </code>
                    )}
                    {remark.text}
                  </p>
                  {onAsk && (
                    <Button size="sm" icon={CornerDownLeft} onClick={() => onAsk(remark)}>
                      {t("tasks.detail.askChange")}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

/** What the task's worktree holds since it was made, the project's check of it, and the hand-over. */
function Changes({
  task,
  inConsole,
  site,
  loaded,
  work,
  unreadable,
  onDelivered,
  onError,
  onMerged,
}: {
  task: AgentTask;
  /** Whether a console the agents view still holds has the task: its merge is that console's. */
  inConsole: boolean;
  site: AgentTaskRun | null;
  /** Whether the turns were read: until then "no worktree" cannot be said. */
  loaded: boolean;
  work: Work | null;
  /** Why the worktree could not be read, or null. */
  unreadable: string | null;
  onDelivered: () => Promise<void>;
  onError: (error: string | null) => void;
  /** Called once the work is in a branch of the person's. */
  onMerged: () => void;
}) {
  const t = useT();
  const [report, setReport] = useState<AgentWorkReport | null>(null);
  const [checking, setChecking] = useState(false);
  const paths = useMemo(() => (work ? deliverablePaths(work.files, work.status) : []), [work]);
  // What is left out, rather than what is taken: a file that appears later is taken by default.
  const [excluded, setExcluded] = useState<readonly string[]>([]);
  const chosen = paths.filter((path) => !excluded.includes(path));
  const [commitMessage, setCommitMessage] = useState("");
  const [busy, setBusy] = useState<"generate" | "deliver" | null>(null);
  const [delivered, setDelivered] = useState(false);

  if (!loaded) return <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.loading")}</p>;
  if (!site) return <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.noWorktree")}</p>;
  if (unreadable !== null) {
    return (
      <div className="flex flex-col gap-1">
        <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.worktreeGone")}</p>
        <p className="line-clamp-3 text-badge break-words text-[var(--cf-text-muted)]">{unreadable}</p>
      </div>
    );
  }
  if (!work) return <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.loading")}</p>;

  const guard = async (kind: "generate" | "deliver", action: () => Promise<void>) => {
    setBusy(kind);
    onError(null);
    try {
      await action();
    } catch (e) {
      onError(String(e));
    } finally {
      setBusy(null);
    }
  };
  const generate = () =>
    guard("generate", async () => {
      const files = work.files.filter((file) => chosen.includes(diffPath(file)));
      setCommitMessage(await generateCommitMessage(diffToText(files)));
    });
  const deliver = () =>
    guard("deliver", async () => {
      await deliverAgentTask(task.id, commitMessage, chosen);
      setDelivered(true);
      setCommitMessage("");
      await onDelivered();
    });
  const check = async () => {
    setChecking(true);
    onError(null);
    try {
      // Against the commit the worktree was made from, which a task knows; a console's dialog
      // compares with the branch it would merge into (AGT-023).
      setReport(await checkAgentWork(site.repo_path, site.branch, site.base, task.project_id));
    } catch (e) {
      onError(String(e));
    } finally {
      setChecking(false);
    }
  };
  const outcome = report ? outcomeOf(report) : null;
  const working = !!task.run && (task.run.state === "queued" || task.run.state === "running");

  return (
    <>
      <p className="text-badge text-[var(--cf-text-muted)]">
        {t("tasks.detail.branch", { branch: site.branch })} · <code>{site.work_path}</code>
      </p>

      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" icon={ListChecks} pending={checking} onClick={() => void check()}>
          {t(report ? "agents.check.again" : "agents.check.run")}
        </Button>
        {outcome && (
          <span
            className="text-ui"
            style={{ color: outcome === "failed" ? "var(--cf-danger)" : outcome === "flagged" ? "var(--cf-warning)" : "var(--cf-success)" }}
          >
            {t(`agents.check.${outcome}`, { n: report?.flags.length ?? 0 })}
          </span>
        )}
        {!report && <span className="min-w-0 flex-1 text-badge text-[var(--cf-text-muted)]">{t("agents.check.hint")}</span>}
      </div>
      {report?.verification && !report.verification.passed && (
        <pre className="max-h-48 overflow-auto rounded-md border border-[var(--cf-border)] p-2 text-badge whitespace-pre-wrap">
          {report.verification.output}
        </pre>
      )}

      {paths.length === 0 ? (
        <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.detail.noChanges")}</p>
      ) : (
        <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3" disabled={working}>
          <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.deliver.title")}</legend>
          <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.deliver.hint")}</p>
          <ul className="flex max-h-48 flex-col gap-1 overflow-y-auto">
            {paths.map((path) => (
              <li key={path}>
                <label className="flex items-center gap-2 text-ui">
                  <Checkbox
                    checked={!excluded.includes(path)}
                    onChange={(take) => setExcluded(take ? excluded.filter((p) => p !== path) : [...excluded, path])}
                  />
                  <code className="min-w-0 break-all">{path}</code>
                </label>
              </li>
            ))}
          </ul>
          <textarea
            value={commitMessage}
            onChange={(e) => {
              setCommitMessage(e.target.value);
              setDelivered(false);
            }}
            rows={4}
            aria-label={t("tasks.deliver.message")}
            placeholder={t("tasks.deliver.messagePlaceholder")}
            className={`${FIELD} resize-y font-mono`}
          />
          <div className="flex items-center gap-2">
            <span role="status" className="min-w-0 flex-1 text-badge text-[var(--cf-success)]">
              {delivered ? t("tasks.deliver.done") : ""}
            </span>
            <Button size="sm" icon={Sparkles} pending={busy === "generate"} disabled={busy !== null || chosen.length === 0} onClick={() => void generate()}>
              {t("changes.generateWithAi")}
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={GitCommitHorizontal}
              pending={busy === "deliver"}
              disabled={busy !== null || chosen.length === 0 || commitMessage.trim() === ""}
              onClick={() => void deliver()}
            >
              {t("tasks.deliver.commit", { n: chosen.length })}
            </Button>
          </div>
        </fieldset>
      )}

      {/* With a console the merge is the console's own dialog, which also stops it (AGT-017). */}
      {!inConsole && !working && task.status !== "done" && (
        <MergeWork task={task} site={site} uncommitted={uncommittedCount(work.status)} onError={onError} onMerged={onMerged} />
      )}

      {/* A height of its own: the tree and the diff each scroll inside it, the dialog around it. */}
      {work.files.length > 0 && (
        <div className="h-[60vh] min-h-72 shrink-0 overflow-hidden rounded-md border border-[var(--cf-border)]">
          <ChangedFilesBrowser files={work.files} />
        </div>
      )}
    </>
  );
}

/**
 * Taking a task's work into a branch of the person's, from the detail (TASK-027): no console is
 * needed for what a background turn did. Brought in as uncommitted changes first (GIT-057); a merge
 * commit stays beside it, and is the only way into a branch nothing has checked out.
 */
function MergeWork({
  task,
  site,
  uncommitted,
  onError,
  onMerged,
}: {
  task: AgentTask;
  site: AgentTaskRun;
  uncommitted: number;
  onError: (error: string | null) => void;
  onMerged: () => void;
}) {
  const t = useT();
  const [choices, setChoices] = useState<BranchChoices | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  // How many commits the task's branch has that the target does not, and where the target is
  // checked out — where bringing the work in leaves it; null until read, and when nowhere.
  const [ahead, setAhead] = useState<number | null>(null);
  const [checkout, setCheckout] = useState<string | null>(null);
  const [cleanup, setCleanup] = useState(true);
  const [busy, setBusy] = useState<"land" | "merge" | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const target = picked ?? choices?.current ?? choices?.local[0] ?? null;
  const { repo_path: repoPath, branch } = site;

  useEffect(() => {
    let current = true;
    listBranches(repoPath)
      .then((found) => current && setChoices(mergeChoices(branchChoices(found), branch)))
      .catch((e: unknown) => current && onError(String(e)));
    return () => {
      current = false;
    };
  }, [repoPath, branch, onError]);

  useEffect(() => {
    if (!target) return;
    let current = true;
    worktreeList(repoPath, target)
      .then((all) => {
        if (!current) return;
        setAhead(all.find((w) => w.branch === branch)?.ahead ?? null);
        setCheckout(checkoutOf(all, target)?.path ?? null);
      })
      .catch(() => {
        if (!current) return;
        setAhead(null);
        setCheckout(null);
      });
    return () => {
      current = false;
    };
    // Read again after a hand-over, which changes how many commits there are.
  }, [repoPath, branch, target, site.id, uncommitted]);

  if (!choices || !target) return null;

  const land = async () => {
    if (!(await confirmAction(t("agents.landConfirm", { branch, target }), false, t("agents.land")))) return;
    setBusy("land");
    onError(null);
    setNote(null);
    try {
      const outcome = await worktreeLand(repoPath, site.work_path, target);
      reportLanding(outcome, branch);
      await useAgentTasksStore.getState().save({ ...task, status: "done" });
      onMerged();
    } catch (e) {
      onError(String(e));
    } finally {
      setBusy(null);
    }
  };

  const merge = async () => {
    if (!(await confirmAction(t("agents.mergeConfirm", { branch, target }), false, t("agents.merge")))) return;
    setBusy("merge");
    onError(null);
    setNote(null);
    try {
      const outcome = await worktreeMerge(repoPath, branch, target);
      if (outcome.status === "conflicts") {
        setNote(
          target === choices.current
            ? t("agents.mergeConflicts", { n: outcome.conflicts.length })
            : t("agents.mergeConflictsElsewhere", { n: outcome.conflicts.length, target }),
        );
        return;
      }
      const after = cleanupAfterMerge(cleanup, outcome.status, uncommitted);
      if (after === "remove") await worktreeRemove(repoPath, site.work_path, { force: false, deleteBranch: true });
      await useAgentTasksStore.getState().save({ ...task, status: "done" });
      useToastStore
        .getState()
        .pushToast(
          after === "keep_uncommitted" ? t("agents.mergeKeptUncommitted", { n: uncommitted }) : t("agents.merged", { branch, target }),
          after === "keep_uncommitted" ? "info" : "success",
        );
      onMerged();
    } catch (e) {
      onError(String(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
      <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.merge.title")}</legend>
      <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
        {t("agents.mergeTarget")}
        <Select
          value={target}
          onChange={setPicked}
          ariaLabel={t("agents.mergeTarget")}
          disabled={busy !== null}
          options={choices.local.map((b) => ({ value: b, label: b === choices.current ? t("agents.branchCurrent", { branch: b }) : b }))}
        />
        {/* Where bringing it in leaves the work, or why it cannot. */}
        {checkout ? (
          <span className="text-badge">
            {t("agents.landHint", { target })}
            {target !== choices.current && ` ${t("agents.landElsewhere", { target, path: checkout })}`}
          </span>
        ) : (
          <span className="text-badge text-[var(--cf-warning)]">{t("agents.landNoCheckout", { target })}</span>
        )}
      </label>
      {/* Only a merge commit carries the branch's commits as they are; brought in, they are one set of changes. */}
      {!checkout && ahead !== null && ahead > 1 && <p className="text-badge text-[var(--cf-warning)]">{t("tasks.merge.manyCommits", { n: ahead })}</p>}
      {ahead === 0 && <p className="text-badge text-[var(--cf-text-muted)]">{t("agents.nothingToMerge", { target })}</p>}
      {note && (
        <p role="alert" className="text-ui text-[var(--cf-warning)]">
          {note}
        </p>
      )}
      <div className="flex items-center gap-2">
        <label className="flex min-w-0 flex-1 items-center gap-2 text-ui">
          <Checkbox checked={cleanup} onChange={setCleanup} disabled={busy !== null} />
          {t("agents.mergeCleanup")}
        </label>
        <Button size="sm" icon={GitMerge} pending={busy === "merge"} disabled={busy !== null || ahead === 0} onClick={() => void merge()}>
          {t("agents.mergeCommit")}
        </Button>
        <Button
          size="sm"
          variant="primary"
          icon={ArrowDownToLine}
          pending={busy === "land"}
          // Nothing to bring when the target has every commit and nothing is left uncommitted.
          disabled={busy !== null || !checkout || (ahead === 0 && uncommitted === 0)}
          onClick={() => void land()}
        >
          {t("agents.land")}
        </Button>
      </div>
    </fieldset>
  );
}
