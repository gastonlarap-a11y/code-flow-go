import { useEffect, useState } from "react";
import { GitBranch, Users } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { getAgentTeam } from "../../lib/ipc/commands";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useT } from "../../state/languageStore";
import { useCopy } from "../../lib/ui/useCopy";
import { isTeam, TEAM_ITEM_COLOR, TEAM_ITEM_LABEL } from "../../lib/agents/tasks";
import { FolderUpdates } from "./FolderUpdates";
import { TeamPlanEditor } from "./TeamPlanEditor";
import type { AgentTeam } from "../../types/domain";

/**
 * A team's plan and where each part stands (TASK-014, TASK-015): what the lead decided, who does
 * what, what waits on what, and the branch it all ends up in.
 *
 * Read again whenever the team's card changes — the runner announces the card each time a part
 * starts, is merged or fails — so the dialog follows the team without a channel of its own.
 */
export function TeamDialog({ groupId, onClose }: { groupId: string; onClose: () => void }) {
  const t = useT();
  const [copied, copy] = useCopy();
  // The card's progress is what changes when the team does; it is the signal to read again.
  const tasks = useAgentTasksStore((s) => s.tasks);
  const card = tasks.find((task) => task.group_id === groupId && isTeam(task));
  const stamp = card ? `${card.progress?.state}:${card.progress?.step}:${card.progress?.step_index}:${card.updated_at}` : "";
  const [team, setTeam] = useState<AgentTeam | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let current = true;
    getAgentTeam(groupId)
      .then((answer) => {
        if (!current) return;
        setTeam(answer);
        setError(null);
      })
      .catch((e: unknown) => {
        if (current) setError(String(e));
      })
      .finally(() => {
        if (current) setLoaded(true);
      });
    return () => {
      current = false;
    };
  }, [groupId, stamp]);

  const titleOf = (id: string) => team?.items.find((item) => item.id === id)?.title ?? id;

  return (
    <Modal
      title="tasks.team.title"
      icon={Users}
      size="lg"
      scroll
      onClose={onClose}
      footer={<Button onClick={onClose}>{t("common.close")}</Button>}
    >
      <div className="flex flex-col gap-3">
        {loaded && !team && !error && <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.team.none")}</p>}

        {team && (
          <>
            {team.state === "planning" && <p className="text-ui text-[var(--cf-text-muted)]">{t("tasks.team.planning")}</p>}
            {team.state === "planned" && <TeamPlanEditor key={team.group_id} team={team} onSaved={setTeam} onRun={onClose} />}
            {team.state !== "planned" && team.summary && <p className="text-ui break-words">{team.summary}</p>}
            {team.state === "halted" && team.note && <p className="text-ui break-words text-[var(--cf-warning)]">{team.note}</p>}

            <ul className="flex flex-col gap-2" hidden={team.state === "planned"}>
              {team.items.map((item) => (
                <li key={item.id} className="rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] p-3">
                  <div className="flex items-center gap-2">
                    <span aria-hidden className="h-2 w-2 shrink-0 rounded-full" style={{ background: TEAM_ITEM_COLOR[item.state] }} />
                    <span className="min-w-0 flex-1 truncate text-ui font-medium">{item.title}</span>
                    <span className="shrink-0 text-badge text-[var(--cf-text-muted)]">{item.role}</span>
                    <span className="shrink-0 text-badge" style={{ color: TEAM_ITEM_COLOR[item.state] }}>
                      {t(TEAM_ITEM_LABEL[item.state])}
                    </span>
                  </div>
                  <p className="mt-1 line-clamp-3 pl-4 text-badge break-words text-[var(--cf-text-muted)]">{item.goal}</p>
                  {item.depends_on.length > 0 && (
                    <p className="mt-1 pl-4 text-badge text-[var(--cf-text-muted)]">
                      {t("tasks.team.after", { parts: item.depends_on.map(titleOf).join(", ") })}
                    </p>
                  )}
                  {item.note && <p className="mt-1 pl-4 text-badge break-words text-[var(--cf-danger)]">{item.note}</p>}
                </li>
              ))}
            </ul>

            {/* The pipeline's closing, run once for the whole team (TASK-020). */}
            {team.closing_steps > 0 && team.state !== "planned" && (
              <div className="text-badge text-[var(--cf-text-muted)]">
                <p>{t(team.closing.length >= team.closing_steps ? "tasks.team.closingDone" : "tasks.team.closingPending")}</p>
                {card && <FolderUpdates task={card} />}
              </div>
            )}

            {team.branch && (
              <div className="flex items-center gap-2 text-badge text-[var(--cf-text-muted)]">
                <GitBranch size={12} aria-hidden className="shrink-0" />
                <span className="min-w-0 flex-1 break-words">{t("tasks.team.branch", { branch: team.branch })}</span>
                <Button size="sm" onClick={() => copy(team.branch)}>
                  {t(copied ? "common.copied" : "common.copy")}
                </Button>
              </div>
            )}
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
