import { useEffect, useMemo, useState } from "react";
import { Check, GitMerge, ListTodo, Pencil, Play, Plus, RotateCcw, Square, SquareTerminal, Trash2, Trophy, Users, Workflow } from "lucide-react";
import { RaceDialog } from "./RaceDialog";
import { TeamDialog } from "./TeamDialog";
import { PipelinesDialog } from "./PipelinesDialog";
import { Button } from "../common/Button";
import { EmptyState } from "../common/EmptyState";
import { RowActions, type RowAction } from "../common/RowActions";
import { Tooltip } from "../common/Tooltip";
import { TaskDialog } from "./TaskDialog";
import { TaskDetailDialog } from "./TaskDetailDialog";
import { CARD_ACTION_LABEL, cardAction, reviewLine } from "../../lib/agents/taskDetail";
import { onlyReads } from "../../lib/agents/taskLaunch";
import { refusedCount } from "../../lib/agents/refusals";
import { useAgentsStore } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { chooseAction, confirmAction } from "../../state/confirmStore";
import { fateOnClose } from "../../lib/agents/branches";
import { taskWorktree } from "../../lib/agents/worktreeEnd";
import { worktreeRemove } from "../../lib/ipc/commands";
import { pushErrorToast } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import {
  COLUMN_LABEL,
  CONSOLE_STARTING_MS,
  columnOf,
  isStarting,
  draftTask,
  haltNote,
  isHalted,
  isPlanned,
  isLive,
  isTeam,
  isPaused,
  isWorking,
  resumeTime,
  spentLabel,
  TASK_COLUMNS,
  waitingReason,
  waitsFor,
  type TaskColumn,
  type TaskConsole,
} from "../../lib/agents/tasks";
import { FolderUpdates } from "./FolderUpdates";
import type { AgentTask } from "../../types/domain";

/** The token each column is marked with: the same ones the consoles' state dots use. */
const COLUMN_COLOR: Record<TaskColumn, string> = {
  pending: "var(--cf-text-muted)",
  running: "var(--cf-success)",
  needs_you: "var(--cf-warning)",
  review: "var(--cf-info)",
  done: "var(--cf-text-muted)",
};

/**
 * The board (23-agent-tasks.md): what agents were asked to do, in five columns — waiting to be
 * started, running, waiting on the person, ready for review, done.
 *
 * A card moves by itself between the middle three: its console says when the agent is working,
 * when it needs the person and when it called the task done. Only the ends are the user's.
 */
export function TaskBoard({
  onOpenConsole,
  onReviewWork,
}: {
  onOpenConsole: (key: string) => void;
  /** Opens the worktree of a task's console: its changes, the check and the merge (AGT-023). */
  onReviewWork: (key: string) => void;
}) {
  const t = useT();
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const projects = useWorkspaceStore((s) => (s.activeWorkspaceId ? (s.projectsByWorkspace[s.activeWorkspaceId] ?? []) : []));
  // A new task starts on the project the user is in, which is rarely the first of the list.
  const activeProjectId = useWorkspaceStore((s) => s.activeProject()?.id);
  const tasks = useAgentTasksStore((s) => s.tasks);
  // What a card under review offers depends on whether its pipeline leaves a change (TASK-035).
  const pipelines = useAgentTasksStore((s) => s.pipelines);
  const tasksOf = useAgentTasksStore((s) => s.workspaceId);
  useEffect(() => {
    void useAgentTasksStore.getState().loadPipelines(); // answers nothing; a failure leaves "Review changes"
  }, [tasksOf]);
  const loading = useAgentTasksStore((s) => s.loading);
  const error = useAgentTasksStore((s) => s.error);
  const sessions = useAgentsStore((s) => s.sessions);
  const statuses = useAgentsStore((s) => s.statuses);
  const openedAt = useAgentsStore((s) => s.openedAt);
  const refreshStatuses = useAgentsStore((s) => s.refreshStatuses);
  const [editing, setEditing] = useState<AgentTask | null>(null);
  // The task being read whole, and the tab it opens on (TASK-024).
  const [detail, setDetail] = useState<{ task: AgentTask; tab: "journey" | "changes" } | null>(null);
  // The race whose comparison is open, by its group.
  const [racing, setRacing] = useState<string | null>(null);
  // The team whose plan is open, by its group; and which groups are teams — the ones with a
  // team's card in them — since a part carries only its group, like a race's contender.
  const [teaming, setTeaming] = useState<string | null>(null);
  // The workspace's own pipelines, being edited (TASK-017).
  const [pipelining, setPipelining] = useState(false);
  const teamGroups = useMemo(() => new Set(tasks.filter(isTeam).map((task) => task.group_id)), [tasks]);

  const consoleOf = (task: AgentTask): TaskConsole | undefined => {
    const session = task.console_key ? sessions.find((s) => s.key === task.console_key) : undefined;
    if (!session) return undefined;
    return {
      sessionId: session.sessionId,
      status: session.sessionId ? statuses[session.sessionId] : undefined,
      openedAt: session.sessionId ? openedAt[session.sessionId] : undefined,
    };
  };

  // A console that says nothing counts as starting only for a while (TASK-031). When the first
  // of those runs out of time, Go is asked what it holds and the board is read again: one timer,
  // and only while some console is inside that time.
  const [now, setNow] = useState(() => Date.now());
  const startingUntil = useMemo(() => {
    const ends = tasks
      .map((task) => consoleOf(task))
      .filter((linked) => isStarting(linked, now))
      .map((linked) => (linked?.openedAt ?? 0) + CONSOLE_STARTING_MS);
    return ends.length > 0 ? Math.min(...ends) : null;
    // consoleOf reads `sessions`, `statuses` and `openedAt`, which are dependencies.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tasks, sessions, statuses, openedAt, now]);
  useEffect(() => {
    if (startingUntil === null) return;
    const timer = window.setTimeout(
      () => void refreshStatuses().finally(() => setNow(Date.now())),
      Math.max(0, startingUntil - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [startingUntil, refreshStatuses]);

  const hasWorktree = (task: AgentTask) => !!task.console_key && !!sessions.find((s) => s.key === task.console_key)?.worktree;

  const columns = useMemo(() => {
    const byColumn: Record<TaskColumn, AgentTask[]> = { pending: [], running: [], needs_you: [], review: [], done: [] };
    for (const task of tasks) byColumn[columnOf(task, consoleOf(task), now)].push(task);
    return byColumn;
    // consoleOf reads `sessions`, `statuses` and `openedAt`, which are dependencies.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tasks, sessions, statuses, openedAt, now]);

  const act = async (action: () => Promise<unknown>) => {
    try {
      await action();
    } catch (e) {
      pushErrorToast(String(e));
    }
  };
  const { save, remove, stopUnattended, openInConsole } = useAgentTasksStore.getState();
  // A task that waits to be started has no console: one sent back there lets go of the one it had,
  // which by then was removed — or it would be started again still naming it.
  const moveTo = (task: AgentTask, status: AgentTask["status"]) =>
    act(() => save(status === "pending" ? { ...task, status, console_key: "" } : { ...task, status }));
  // Started in a console that was removed since, with no turn to go on from (TASK-024): back to
  // waiting, and straight to the dialog that starts it.
  const restart = (task: AgentTask) =>
    act(async () => {
      const pending: AgentTask = { ...task, status: "pending", console_key: "" };
      await save(pending);
      setEditing(pending);
    });
  // A task's own worktree goes with it (AGT-038): without asking when it holds no work, and only
  // after the person chose to discard it when it does. One a console still has is that console's.
  const removeTask = async (task: AgentTask) => {
    const held = consoleOf(task) ? null : await taskWorktree(task.id).catch(() => null);
    const fate = fateOnClose(held?.worktree ?? null);
    if (held && fate === "ask") {
      const { branch, ahead, changed } = held.worktree;
      const choice = await chooseAction(
        t("tasks.deleteHoldsWork", { title: task.title, branch, ahead, changed }),
        [
          { id: "changes", label: t("tasks.deleteSeeChanges"), variant: "primary" },
          { id: "discard", label: t("tasks.deleteDiscard"), variant: "danger" },
        ],
        true,
      );
      // Its changes are where the work is brought in from (TASK-027).
      if (choice === "changes") setDetail({ task, tab: "changes" });
      if (choice !== "discard") return;
    } else if (!(await confirmAction(t("tasks.confirmDelete", { title: task.title })))) {
      return;
    }
    await act(async () => {
      // The task first: deleting it stops a turn that would still be writing in the worktree.
      await remove(task.id);
      if (held && fate !== "leave") {
        await worktreeRemove(held.repoPath, held.worktree.path, { force: fate === "ask", deleteBranch: true });
      }
    });
  };

  if (!workspaceId) {
    return <EmptyState icon={ListTodo} title={t("tasks.noWorkspace")} />;
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b border-[var(--cf-border)] px-3 py-2">
        <Button variant="primary" size="sm" icon={Plus} onClick={() => setEditing(draftTask(workspaceId, activeProjectId ?? projects[0]?.id ?? null))}>
          {t("tasks.new")}
        </Button>
        <Button size="sm" icon={Workflow} onClick={() => setPipelining(true)}>
          {t("tasks.pipelines.title")}
        </Button>
        <span className="text-badge text-[var(--cf-text-muted)]">{t("tasks.hint")}</span>
      </div>

      {error && (
        <p role="alert" className="px-3 py-2 text-ui text-[var(--cf-danger)]">
          {error}
        </p>
      )}

      {tasks.length === 0 && !loading && !error ? (
        <EmptyState icon={ListTodo} title={t("tasks.empty")} subtitle={t("tasks.emptyHint")} />
      ) : (
        <div className="grid min-h-0 flex-1 grid-cols-5 gap-2 overflow-auto p-3">
          {TASK_COLUMNS.map((column) => (
            <section key={column} aria-label={t(COLUMN_LABEL[column])} className="flex min-h-0 min-w-0 flex-col rounded-lg bg-[var(--cf-overlay-hover)]">
              <h2 className="flex shrink-0 items-center gap-2 px-3 py-2 text-ui font-semibold">
                <span aria-hidden className="h-2 w-2 rounded-full" style={{ background: COLUMN_COLOR[column] }} />
                {t(COLUMN_LABEL[column])}
                <span className="text-badge font-normal tabular-nums text-[var(--cf-text-muted)]">{columns[column].length}</span>
              </h2>
              <ul className="flex min-h-0 flex-1 flex-col gap-2 overflow-auto px-2 pb-2">
                {columns[column].map((task) => {
                  const linked = consoleOf(task);
                  const project = projects.find((p) => p.id === task.project_id);
                  const said = linked?.status?.note || task.result;
                  // Working with no console: queued for a slot, or in its turn (TASK-005).
                  const background = !!task.run && isLive(task.run);
                  const spent = spentLabel(task);
                  const halt = haltNote(task);
                  // A team's card stands for its lead's plan and its parts (TASK-014): it works
                  // while they do, with no turn of its own running.
                  const teamCard = isTeam(task);
                  const teamWorking = teamCard && isWorking(task);
                  const inTeam = !!task.group_id && teamGroups.has(task.group_id);
                  const reads = onlyReads(pipelines.find((p) => p.id === task.pipeline));
                  const action = cardAction(column, task, linked, reads);
                  const review = teamCard ? null : (task.progress?.review ?? null);
                  // Halted to ask, not stuck (TASK-041): the card says what it waits for, and the
                  // note written for the step is left to the detail.
                  const waits = linked || teamCard ? null : waitsFor(task);
                  const lastRefused = refusedCount(task);
                  const more: RowAction[] = [];
                  if (task.run && !teamCard) {
                    more.push({ id: "detail", labelKey: "tasks.detail.open", icon: ListTodo, onSelect: () => setDetail({ task, tab: "journey" }) });
                  }
                  if (linked) {
                    more.push({ id: "console", labelKey: "tasks.openConsole", icon: SquareTerminal, onSelect: () => onOpenConsole(task.console_key) });
                  }
                  if (!linked && task.run && !background && !teamCard) {
                    more.push({
                      id: "in-console",
                      labelKey: "tasks.openInConsole",
                      icon: SquareTerminal,
                      onSelect: () =>
                        void act(async () => {
                          const key = await openInConsole(task.id);
                          if (key) onOpenConsole(key);
                        }),
                    });
                  }
                  if (hasWorktree(task) && column !== "pending") {
                    more.push({ id: "merge", labelKey: "agents.reviewWorktree", icon: GitMerge, onSelect: () => onReviewWork(task.console_key) });
                  }
                  if (column === "needs_you" || column === "review" || column === "running") {
                    more.push({ id: "done", labelKey: "tasks.markDone", icon: Check, onSelect: () => void moveTo(task, "done") });
                  }
                  if (column === "done" || column === "review") {
                    // With a console it goes back to work; without one it waits to be started again.
                    more.push({ id: "reopen", labelKey: "tasks.reopen", icon: RotateCcw, onSelect: () => void moveTo(task, linked ? "active" : "pending") });
                  }
                  more.push({ id: "edit", labelKey: "tasks.edit", icon: Pencil, onSelect: () => setEditing(task) });
                  more.push({ id: "delete", labelKey: "tasks.delete", icon: Trash2, danger: true, onSelect: () => void removeTask(task) });
                  return (
                    <li key={task.id} className="rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] p-2">
                      {task.run && !teamCard ? (
                        // The title opens the task: what its turns answered and what they changed.
                        <button
                          type="button"
                          className="text-left text-ui font-medium break-words hover:underline"
                          onClick={() => setDetail({ task, tab: "journey" })}
                        >
                          {task.title}
                        </button>
                      ) : linked ? (
                        // A task that works in a console has no stored turns to read: its title
                        // opens where its work is, in whichever column it sits (TASK-032).
                        <Tooltip label={t("tasks.openConsole")}>
                          <button
                            type="button"
                            className="text-left text-ui font-medium break-words hover:underline"
                            onClick={() => onOpenConsole(task.console_key)}
                          >
                            {task.title}
                          </button>
                        </Tooltip>
                      ) : (
                        <p className="text-ui font-medium break-words">{task.title}</p>
                      )}
                      <p className="truncate text-badge text-[var(--cf-text-muted)]">{project?.name ?? t("tasks.noProjectLeft")}</p>
                      {column === "needs_you" && (
                        <p className="mt-1 text-badge text-[var(--cf-warning)]">
                          {waits
                            ? t(waits.key, waits.params)
                            : t(
                                isPlanned(task)
                                  ? "tasks.reason.planReady"
                                  : teamCard && isHalted(task)
                                    ? "tasks.reason.teamHalted"
                                    : waitingReason(linked, task.run, isHalted(task)),
                              )}
                        </p>
                      )}
                      {teamWorking && task.progress && (
                        <p className="mt-1 text-badge tabular-nums text-[var(--cf-text-muted)]">
                          {task.progress.step === "plan"
                            ? t("tasks.team.planning")
                            : task.progress.step === "closing"
                              ? t("tasks.team.closing")
                              : t("tasks.team.progress", { index: task.progress.step_index, steps: task.progress.steps })}
                        </p>
                      )}
                      {isPaused(task) && (
                        <p className="mt-1 text-badge tabular-nums text-[var(--cf-warning)]">
                          {resumeTime(task)
                            ? t("tasks.pipeline.pausedUntil", { time: resumeTime(task) })
                            : t("tasks.pipeline.paused")}
                        </p>
                      )}
                      {background && !teamCard && task.pipeline && task.progress && (
                        <p className="mt-1 text-badge tabular-nums text-[var(--cf-text-muted)]">
                          {t(task.progress.attempt > 1 ? "tasks.pipeline.progressRetry" : "tasks.pipeline.progress", {
                            index: task.progress.step_index,
                            steps: task.progress.steps,
                            step: task.progress.step,
                            attempt: task.progress.attempt,
                          })}
                        </p>
                      )}
                      {!linked && column === "needs_you" && halt && !waits && (
                        <p className="mt-1 line-clamp-4 text-badge break-words whitespace-pre-line text-[var(--cf-danger)]">{halt}</p>
                      )}
                      {background && (
                        <p className="mt-1 text-badge text-[var(--cf-text-muted)]">
                          {t(task.run?.state === "queued" ? "tasks.run.queued" : "tasks.run.running")}
                        </p>
                      )}
                      {!linked && task.run?.state === "failed" && column === "needs_you" && (
                        <p className="mt-1 line-clamp-3 text-badge break-words text-[var(--cf-danger)]">{task.run.error}</p>
                      )}
                      {review && (column === "review" || column === "needs_you") && (
                        <p className="mt-1 text-badge" style={{ color: review.verdict === "ok" ? "var(--cf-success)" : "var(--cf-danger)" }}>
                          {t(reviewLine(review).key, reviewLine(review).params)}
                        </p>
                      )}
                      {/* Work that reads as done, from a turn that could not run everything it asked
                          to (TASK-044): said on the card, so "approved" is not all it says. */}
                      {column === "review" && !linked && !teamCard && lastRefused > 0 && (
                        <p className="mt-1 text-badge text-[var(--cf-warning)]">{t("tasks.reason.lastRefused", { n: lastRefused })}</p>
                      )}
                      {said && column !== "pending" && <p className="mt-1 line-clamp-3 text-badge break-words">{said}</p>}
                      {column !== "pending" && !teamCard && <FolderUpdates task={task} />}
                      {spent && <p className="mt-1 text-badge tabular-nums text-[var(--cf-text-muted)]">{spent}</p>}
                      {/* One named button for what the card asks of the person; the rest under "More" (TASK-024). */}
                      <div className="mt-2 flex flex-wrap items-center gap-1">
                        {column === "pending" && (
                          <Button size="sm" variant="primary" icon={Play} onClick={() => setEditing(task)}>
                            {t("tasks.start")}
                          </Button>
                        )}
                        {(background || teamWorking) && (
                          <Button size="sm" icon={Square} onClick={() => void act(() => stopUnattended(task.id))}>
                            {t("tasks.run.stop")}
                          </Button>
                        )}
                        {action && (
                          <Button
                            size="sm"
                            variant="primary"
                            onClick={() => {
                              if (action === "restart") void restart(task);
                              else if (action === "console") onOpenConsole(task.console_key);
                              else setDetail({ task, tab: action === "review" ? "changes" : "journey" });
                            }}
                          >
                            {t(CARD_ACTION_LABEL[action])}
                          </Button>
                        )}
                        {inTeam && (
                          <Button size="sm" icon={Users} onClick={() => setTeaming(task.group_id)}>
                            {t("tasks.team.open")}
                          </Button>
                        )}
                        {task.group_id && !inTeam && column !== "pending" && (
                          <Button size="sm" icon={Trophy} onClick={() => setRacing(task.group_id)}>
                            {t("tasks.race.open")}
                          </Button>
                        )}
                        <div className="flex-1" />
                        <RowActions actions={more} />
                      </div>
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
        </div>
      )}

      {editing && (
        <TaskDialog
          task={editing}
          onClose={() => setEditing(null)}
          // Started in the background: its detail opens on the turn, to be followed as a session (TASK-041).
          onFollow={(task) => setDetail({ task, tab: "journey" })}
        />
      )}
      {detail && (
        <TaskDetailDialog
          task={detail.task}
          initialTab={detail.tab}
          onClose={() => setDetail(null)}
          onOpenConsole={(key) => {
            setDetail(null);
            onOpenConsole(key);
          }}
        />
      )}
      {racing && <RaceDialog groupId={racing} onClose={() => setRacing(null)} />}
      {teaming && <TeamDialog groupId={teaming} onClose={() => setTeaming(null)} />}
      {pipelining && <PipelinesDialog onClose={() => setPipelining(false)} />}
    </div>
  );
}
