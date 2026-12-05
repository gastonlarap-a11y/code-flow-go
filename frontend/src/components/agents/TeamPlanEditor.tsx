import { useState } from "react";
import { Play, Plus, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { IconButton } from "../common/IconButton";
import { Select } from "../common/Select";
import { saveAgentTeamPlan } from "../../lib/ipc/commands";
import {
  addPart,
  changePart,
  dependencyChoices,
  MAX_PARTS,
  PART_ROLES,
  planComplete,
  planOf,
  removePart,
  samePlan,
  toggleDependency,
} from "../../lib/agents/teamPlan";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useT } from "../../state/languageStore";
import type { AgentTeam } from "../../types/domain";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/**
 * A lead's plan while it waits to be reviewed (TASK-018): every part can be reworded, given to
 * another role, made to wait on others, removed, and parts added. Nothing has run yet.
 *
 * The draft starts from the team as it was when this was mounted; the dialog gives it a `key` that
 * changes when a stored plan does, so what is shown is never an older plan than the one that runs.
 */
export function TeamPlanEditor({ team, onSaved, onRun }: { team: AgentTeam; onSaved: (team: AgentTeam) => void; onRun: () => void }) {
  const t = useT();
  const [stored, setStored] = useState(() => planOf(team));
  const [draft, setDraft] = useState(stored);
  const [pending, setPending] = useState<"save" | "run" | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  const changed = !samePlan(stored, draft);
  const ready = planComplete(draft) && pending === null;
  const change = (next: typeof draft) => {
    setDraft(next);
    setProblem(null);
  };

  const act = async (kind: "save" | "run") => {
    setPending(kind);
    setProblem(null);
    try {
      if (changed) {
        const saved = await saveAgentTeamPlan(team.group_id, draft);
        const next = planOf(saved);
        setStored(next);
        setDraft(next);
        onSaved(saved);
      }
      if (kind === "run") {
        await useAgentTasksStore.getState().startTeam(team.task_id, "");
        onRun();
      }
    } catch (e) {
      setProblem(String(e));
    } finally {
      setPending(null);
    }
  };

  return (
    <div className="flex flex-col gap-3 text-ui">
      <p className="text-[var(--cf-text-muted)]">{t("tasks.team.plannedHint")}</p>
      <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
        {t("tasks.team.summary")}
        <textarea
          value={draft.summary}
          onChange={(e) => change({ ...draft, summary: e.target.value })}
          rows={2}
          aria-label={t("tasks.team.summary")}
          className={`${FIELD} resize-y`}
        />
      </label>

      <ol className="flex flex-col gap-2">
        {draft.items.map((item, index) => {
          const choices = dependencyChoices(draft, index);
          return (
            <li key={item.id} className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] p-3">
              <div className="flex items-center gap-2">
                <span className="w-5 shrink-0 text-badge tabular-nums text-[var(--cf-text-muted)]">{index + 1}</span>
                <input
                  value={item.title}
                  onChange={(e) => change(changePart(draft, index, { title: e.target.value }))}
                  aria-label={t("tasks.team.partTitle")}
                  placeholder={t("tasks.team.partTitle")}
                  className={FIELD}
                  maxLength={200}
                />
                <Select
                  size="sm"
                  className="w-32 shrink-0"
                  value={item.role}
                  ariaLabel={t("tasks.team.partRole")}
                  onChange={(role) => change(changePart(draft, index, { role }))}
                  options={[...new Set([...PART_ROLES, item.role])].filter(Boolean).map((role) => ({ value: role, label: role }))}
                />
                <IconButton
                  label="tasks.team.removePart"
                  icon={Trash2}
                  disabled={draft.items.length === 1}
                  onClick={() => change(removePart(draft, index))}
                />
              </div>
              <textarea
                value={item.goal}
                onChange={(e) => change(changePart(draft, index, { goal: e.target.value }))}
                rows={3}
                aria-label={t("tasks.team.partGoal")}
                placeholder={t("tasks.team.partGoal")}
                className={`${FIELD} resize-y`}
              />
              {choices.length > 0 && (
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-badge text-[var(--cf-text-muted)]">
                  <span>{t("tasks.team.waitsOn")}</span>
                  {choices.map((other) => (
                    <label key={other.id} className="flex items-center gap-1">
                      <Checkbox checked={item.depends_on.includes(other.id)} onChange={() => change(toggleDependency(draft, index, other.id))} />
                      {other.title.trim() || other.id}
                    </label>
                  ))}
                </div>
              )}
            </li>
          );
        })}
      </ol>

      <div>
        <Button size="sm" icon={Plus} disabled={draft.items.length >= MAX_PARTS} onClick={() => change(addPart(draft))}>
          {t("tasks.team.addPart")}
        </Button>
      </div>

      {problem && (
        <p role="alert" className="break-words text-[var(--cf-danger)]">
          {problem}
        </p>
      )}
      <div className="flex items-center justify-end gap-2">
        <Button size="sm" pending={pending === "save"} disabled={!ready || !changed} onClick={() => void act("save")}>
          {t("tasks.team.savePlan")}
        </Button>
        <Button size="sm" variant="primary" icon={Play} pending={pending === "run"} disabled={!ready} onClick={() => void act("run")}>
          {t("tasks.team.runPlan")}
        </Button>
      </div>
    </div>
  );
}
