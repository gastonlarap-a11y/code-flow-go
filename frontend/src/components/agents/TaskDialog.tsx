import { useState } from "react";
import { ListTodo, Play, Save } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { Select } from "../common/Select";
import { allPresets, useAgentsStore } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { acceptsInitialTask } from "../../lib/agents/context";
import { isValidWorktreeName, worktreeNameFor } from "../../lib/agents/status";
import type { AgentTask } from "../../types/domain";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/**
 * A task's title, goal and project — and, for one not started yet, who works on it (TASK-004).
 *
 * Saving and starting are two buttons because they are two decisions: a board is also where work
 * is written down before anyone is asked to do it, and starting spends the user's quota.
 */
export function TaskDialog({ task, onClose }: { task: AgentTask; onClose: () => void }) {
  const t = useT();
  const projects = useWorkspaceStore((s) => s.projectsByWorkspace[task.workspace_id] ?? []);
  const userPresets = useAgentsStore((s) => s.userPresets);
  // Only an agent that takes an opening prompt can be handed a goal (AGT-020).
  const presets = allPresets(userPresets).filter((p) => acceptsInitialTask(p.command));

  const [title, setTitle] = useState(task.title);
  const [goal, setGoal] = useState(task.goal);
  const [projectId, setProjectId] = useState(task.project_id ?? projects[0]?.id ?? "");
  const [presetId, setPresetId] = useState(presets[0]?.id ?? "");
  const preset = presets.find((p) => p.id === presetId);
  const [useWorktree, setUseWorktree] = useState(true);
  const [name, setName] = useState(() => worktreeNameFor(presets[0]?.id ?? "agent", new Date()));
  const [pending, setPending] = useState<"save" | "start" | null>(null);
  const [error, setError] = useState<string | null>(null);

  const project = projects.find((p) => p.id === projectId);
  const startable = task.status === "pending";
  const nameValid = !useWorktree || isValidWorktreeName(name);
  const canSave = title.trim() !== "" && pending === null;
  const canStart = canSave && startable && !!preset && !!project && nameValid;

  const run = async (kind: "save" | "start") => {
    setPending(kind);
    setError(null);
    try {
      const saved = await useAgentTasksStore.getState().save({ ...task, title, goal, project_id: projectId || null });
      if (kind === "start" && preset && project) {
        await useAgentTasksStore.getState().start(saved.id, {
          preset,
          cwd: project.local_path,
          worktree: useWorktree ? { name } : undefined,
        });
      }
      onClose();
    } catch (e) {
      setError(String(e));
    } finally {
      setPending(null);
    }
  };

  return (
    <Modal
      title={task.id ? "tasks.editTitle" : "tasks.newTitle"}
      icon={ListTodo}
      scroll
      onClose={onClose}
      dismissible={pending === null}
      footer={
        <>
          <Button onClick={onClose} disabled={pending !== null}>
            {t("common.cancel")}
          </Button>
          <Button icon={Save} pending={pending === "save"} disabled={!canSave} onClick={() => void run("save")}>
            {t("tasks.save")}
          </Button>
          {startable && (
            <Button variant="primary" icon={Play} pending={pending === "start"} disabled={!canStart} onClick={() => void run("start")}>
              {t("tasks.saveAndStart")}
            </Button>
          )}
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("tasks.title")}
          <input autoFocus value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} className={FIELD} />
        </label>
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("tasks.goal")}
          <textarea
            value={goal}
            onChange={(e) => setGoal(e.target.value)}
            rows={5}
            maxLength={8000}
            placeholder={t("tasks.goalPlaceholder")}
            className={`${FIELD} resize-y`}
          />
          <span className="text-badge">{t("tasks.goalHint")}</span>
        </label>
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("agents.project")}
          <Select
            value={projectId}
            onChange={setProjectId}
            ariaLabel={t("agents.project")}
            placeholder={t("agents.noProject")}
            options={projects.map((p) => ({ value: p.id, label: p.name }))}
          />
        </label>

        {startable && (
          <fieldset className="flex flex-col gap-3 rounded-md border border-[var(--cf-border)] p-3">
            <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.startWith")}</legend>
            <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
              {t("agents.preset")}
              <Select
                value={presetId}
                onChange={(id) => {
                  setPresetId(id);
                  setName(worktreeNameFor(id, new Date()));
                }}
                ariaLabel={t("agents.preset")}
                placeholder={t("tasks.noAgent")}
                options={presets.map((p) => ({ value: p.id, label: `${p.label} — ${p.command}` }))}
              />
            </label>
            <label className="flex items-center gap-2 text-ui text-[var(--cf-text)]">
              <Checkbox checked={useWorktree} onChange={setUseWorktree} />
              {t("agents.useWorktree")}
            </label>
            {useWorktree && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("agents.worktreeName")}
                <input value={name} onChange={(e) => setName(e.target.value)} className={FIELD} aria-invalid={!nameValid} />
                <span className={nameValid ? "text-badge" : "text-badge text-[var(--cf-danger)]"}>
                  {nameValid ? t("agents.worktreeHint", { branch: `agent/${name}` }) : t("agents.worktreeNameInvalid")}
                </span>
              </label>
            )}
            {!project && <span className="text-badge text-[var(--cf-text-muted)]">{t("tasks.needsProject")}</span>}
          </fieldset>
        )}

        {error && (
          <p role="alert" className="text-ui text-[var(--cf-danger)]">
            {error}
          </p>
        )}
      </div>
    </Modal>
  );
}
