import { useMemo, useState } from "react";
import { Check, GitMerge, ListTodo, Pencil, Play, Plus, RotateCcw, Square, SquareTerminal, Trash2, Trophy, Users, Workflow } from "lucide-react";
import { RaceDialog } from "./RaceDialog";
import { TeamDialog } from "./TeamDialog";
import { PipelinesDialog } from "./PipelinesDialog";
import { Button } from "../common/Button";
import { EmptyState } from "../common/EmptyState";
import { IconButton } from "../common/IconButton";
import { TaskDialog } from "./TaskDialog";
import { useAgentsStore } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { confirmAction } from "../../state/confirmStore";
import { pushErrorToast } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import {
  COLUMN_LABEL,
  columnOf,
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
  const loading = useAgentTasksStore((s) => s.loading);
  const error = useAgentTasksStore((s) => s.error);
  const sessions = useAgentsStore((s) => s.sessions);
  const statuses = useAgentsStore((s) => s.statuses);
  const [editing, setEditing] = useState<AgentTask | null>(null);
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
    return { sessionId: session.sessionId, status: session.sessionId ? statuses[session.sessionId] : undefined };
  };

  const hasWorktree = (task: AgentTask) => !!task.console_key && !!sessions.find((s) => s.key === task.console_key)?.worktree;

  const columns = useMemo(() => {
    const byColumn: Record<TaskColumn, AgentTask[]> = { pending: [], running: [], needs_you: [], review: [], done: [] };
    for (const task of tasks) byColumn[columnOf(task, consoleOf(task))].push(task);
    return byColumn;
    // consoleOf reads `sessions` and `statuses`, which are dependencies.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tasks, sessions, statuses]);

  const act = async (action: () => Promise<unknown>) => {
    try {
      await action();
    } catch (e) {
      pushErrorToast(String(e));
    }
  };
  const { save, remove, stopUnattended, openInConsole } = useAgentTasksStore.getState();
  const moveTo = (task: AgentTask, status: AgentTask["status"]) => act(() => save({ ...task, status }));
  const removeTask = async (task: AgentTask) => {
    if (!(await confirmAction(t("tasks.confirmDelete", { title: task.title })))) return;
    await act(() => remove(task.id));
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
                  return (
                    <li key={task.id} className="rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] p-2">
                      <p className="text-ui font-medium break-words">{task.title}</p>
                      <p className="truncate text-badge text-[var(--cf-text-muted)]">{project?.name ?? t("tasks.noProjectLeft")}</p>
                      {column === "needs_you" && (
                        <p className="mt-1 text-badge text-[var(--cf-warning)]">
                          {t(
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
                      {!linked && column === "needs_you" && halt && (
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
                      {said && column !== "pending" && <p className="mt-1 line-clamp-3 text-badge break-words">{said}</p>}
                      {column !== "pending" && !teamCard && <FolderUpdates task={task} />}
                      {spent && <p className="mt-1 text-badge tabular-nums text-[var(--cf-text-muted)]">{spent}</p>}
                      <div className="mt-2 flex items-center gap-0.5">
                        {column === "pending" && <IconButton label="tasks.start" icon={Play} onClick={() => setEditing(task)} />}
                        {(background || teamWorking) && (
                          <IconButton label="tasks.run.stop" icon={Square} onClick={() => void act(() => stopUnattended(task.id))} />
                        )}
                        {linked && (
                          <IconButton label="tasks.openConsole" icon={SquareTerminal} onClick={() => onOpenConsole(task.console_key)} />
                        )}
                        {!linked && task.run && !background && !teamCard && (
                          <IconButton
                            label="tasks.openInConsole"
                            icon={SquareTerminal}
                            onClick={() =>
                              void act(async () => {
                                const key = await openInConsole(task.id);
                                if (key) onOpenConsole(key);
                              })
                            }
                          />
                        )}
                        {hasWorktree(task) && column !== "pending" && (
                          <IconButton label="agents.reviewWorktree" icon={GitMerge} onClick={() => onReviewWork(task.console_key)} />
                        )}
                        {inTeam && <IconButton label="tasks.team.open" icon={Users} onClick={() => setTeaming(task.group_id)} />}
                        {task.group_id && !inTeam && column !== "pending" && (
                          <IconButton label="tasks.race.open" icon={Trophy} onClick={() => setRacing(task.group_id)} />
                        )}
                        {(column === "needs_you" || column === "review" || column === "running") && (
                          <IconButton label="tasks.markDone" icon={Check} onClick={() => void moveTo(task, "done")} />
                        )}
                        {(column === "done" || column === "review") && (
                          <IconButton
                            label="tasks.reopen"
                            icon={RotateCcw}
                            // With a console it goes back to work; without one it waits to be started again.
                            onClick={() => void moveTo(task, linked ? "active" : "pending")}
                          />
                        )}
                        <div className="flex-1" />
                        <IconButton label="tasks.edit" icon={Pencil} onClick={() => setEditing(task)} />
                        <IconButton label="tasks.delete" icon={Trash2} onClick={() => void removeTask(task)} />
                      </div>
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
        </div>
      )}

      {editing && <TaskDialog task={editing} onClose={() => setEditing(null)} />}
      {racing && <RaceDialog groupId={racing} onClose={() => setRacing(null)} />}
      {teaming && <TeamDialog groupId={teaming} onClose={() => setTeaming(null)} />}
      {pipelining && <PipelinesDialog onClose={() => setPipelining(false)} />}
    </div>
  );
}
