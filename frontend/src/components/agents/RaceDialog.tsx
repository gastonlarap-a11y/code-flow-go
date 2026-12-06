import { useEffect, useState } from "react";
import { Check, Scale, Trophy, X } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { compareAgentRace, getAgentRace } from "../../lib/ipc/commands";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { confirmAction } from "../../state/confirmStore";
import { useT } from "../../state/languageStore";
import { isLive, orderStandings } from "../../lib/agents/tasks";
import { closingFolders } from "../../lib/agents/taskLaunch";
import type { AgentRace } from "../../types/domain";

/**
 * A race's contenders side by side (TASK-013): what the project's check says of each, how much
 * each changed, what each spent and where a judge ranks it — and the one decision a race ends in.
 *
 * Comparing is a button, not something that happens on opening: it runs the project's check once
 * per contender and spends a judge's turn.
 */
export function RaceDialog({ groupId, onClose }: { groupId: string; onClose: () => void }) {
  const t = useT();
  // Filtered here, not in the selector: a selector answering a new array each time never settles.
  const tasks = useAgentTasksStore((s) => s.tasks);
  const contenders = tasks.filter((task) => task.group_id === groupId);
  const running = contenders.some((task) => task.run && isLive(task.run));
  // The folders the contenders' pipeline ends by updating, which the one kept goes on to do (TASK-020).
  const pipelines = useAgentTasksStore((s) => s.pipelines);
  const raced = pipelines.find((pipeline) => pipeline.id === contenders[0]?.pipeline);
  const closes = raced ? closingFolders(raced) : [];
  const [race, setRace] = useState<AgentRace | null>(null);
  const [pending, setPending] = useState<"load" | "compare" | "keep" | null>("load");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let current = true;
    getAgentRace(groupId)
      .then((stored) => {
        if (current) setRace(stored);
      })
      .catch((e: unknown) => {
        if (current) setError(String(e));
      })
      .finally(() => {
        if (current) setPending(null);
      });
    return () => {
      current = false;
    };
  }, [groupId]);

  const compare = async () => {
    setPending("compare");
    setError(null);
    try {
      setRace(await compareAgentRace(groupId));
    } catch (e) {
      setError(String(e));
    } finally {
      setPending(null);
    }
  };

  const keep = async (taskId: string, title: string) => {
    if (!(await confirmAction(t("tasks.race.confirmKeep", { title, count: contenders.length - 1 })))) return;
    setPending("keep");
    setError(null);
    try {
      await useAgentTasksStore.getState().keepContender(taskId);
      onClose();
    } catch (e) {
      setError(String(e));
      setPending(null);
    }
  };

  const standings = race ? orderStandings(race.standings) : [];

  return (
    <Modal
      title="tasks.race.title"
      icon={Trophy}
      size="lg"
      scroll
      onClose={onClose}
      dismissible={pending !== "compare" && pending !== "keep"}
      footer={
        <>
          <Button onClick={onClose} disabled={pending === "compare" || pending === "keep"}>
            {t("common.close")}
          </Button>
          <Button variant="primary" icon={Scale} pending={pending === "compare"} disabled={running || pending !== null} onClick={() => void compare()}>
            {t(race ? "tasks.race.compareAgain" : "tasks.race.compare")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {running && <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.race.running")}</p>}
        {!running && !race && pending === null && <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.race.compareHint")}</p>}
        {pending === "compare" && <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.race.comparing")}</p>}

        {race && (
          <>
            {race.summary && <p className="text-ui break-words whitespace-pre-line">{race.summary}</p>}
            {race.judge_note && <p className="text-ui break-words text-[var(--cf-warning)]">{t("tasks.race.unranked", { note: race.judge_note })}</p>}
            <ul className="flex flex-col gap-2">
              {standings.map((standing) => (
                <li
                  key={standing.task_id}
                  className={`rounded-md border p-3 ${
                    standing.task_id === race.winner ? "border-[var(--cf-accent)]" : "border-[var(--cf-border)]"
                  } bg-[var(--cf-surface)]`}
                >
                  <div className="flex items-center gap-2">
                    <span className="w-6 shrink-0 text-ui font-semibold tabular-nums">{standing.rank > 0 ? `${standing.rank}.` : "—"}</span>
                    {standing.label && (
                      <span className="shrink-0 rounded border border-[var(--cf-border)] px-1 text-badge font-semibold text-[var(--cf-text-muted)]">
                        {standing.label}
                      </span>
                    )}
                    <span className="min-w-0 flex-1 truncate text-ui font-medium">{standing.title}</span>
                    {standing.finished && (
                      <Button size="sm" icon={Check} disabled={pending !== null || running} onClick={() => void keep(standing.task_id, standing.title)}>
                        {t("tasks.race.keep")}
                      </Button>
                    )}
                  </div>
                  <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 pl-8 text-badge tabular-nums text-[var(--cf-text-muted)]">
                    {!standing.finished && <span className="text-[var(--cf-warning)]">{t("tasks.race.unfinished")}</span>}
                    {standing.check_ran && (
                      <span className={`inline-flex items-center gap-1 ${standing.check_passed ? "text-[var(--cf-success)]" : "text-[var(--cf-danger)]"}`}>
                        {standing.check_passed ? <Check size={12} aria-hidden /> : <X size={12} aria-hidden />}
                        {t(standing.check_passed ? "tasks.race.checkPassed" : "tasks.race.checkFailed")}
                      </span>
                    )}
                    {standing.finished && (
                      <span>{t("tasks.race.size", { files: standing.size.files, added: standing.size.added, removed: standing.size.removed })}</span>
                    )}
                    {standing.spent_usd > 0 && <span>≈ USD {standing.spent_usd.toFixed(2)}</span>}
                  </p>
                  {standing.reason && <p className="mt-1 pl-8 text-badge break-words">{standing.reason}</p>}
                </li>
              ))}
            </ul>
            <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.race.keepHint")}</p>
            {closes.length > 0 && <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.race.keepCloses", { folders: closes.join(", ") })}</p>}
          </>
        )}

        {error && (
          <p role="alert" className="text-ui break-words text-[var(--cf-danger)]">
            {error}
          </p>
        )}
      </div>
    </Modal>
  );
}
