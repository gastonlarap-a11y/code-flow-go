import { useEffect, useState } from "react";
import { ArrowDown, ArrowUp, Copy, Pencil, Plus, Trash2, Workflow } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { IconButton } from "../common/IconButton";
import { Select } from "../common/Select";
import { listContextFolders } from "../../lib/ipc/commands";
import { confirmAction } from "../../state/confirmStore";
import {
  addStep,
  boundedInt,
  changeStep,
  checksPlan,
  draftPipeline,
  duplicatePipeline,
  failTargets,
  moveStep,
  removeStep,
  STEP_KINDS,
  STEP_PROMPT_LIMIT,
  STEP_ROLES,
  maySignal,
  objectTargets,
} from "../../lib/agents/pipelines";
import { PIPELINE_LABEL } from "../../lib/agents/tasks";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import type { AgentPipeline } from "../../types/domain";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

const KIND_LABEL = {
  plan: "tasks.pipelines.kind.plan",
  work: "tasks.pipelines.kind.work",
  review: "tasks.pipelines.kind.review",
  context: "tasks.pipelines.kind.context",
} as const;

/**
 * A workspace's own pipelines (TASK-017): the built-in ones are listed to be duplicated, its own to
 * be edited or deleted. One is edited at a time, as a draft; whether a draft can run is the
 * backend's to say on saving, and what it says is shown as it says it.
 */
export function PipelinesDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const pipelines = useAgentTasksStore((s) => s.pipelines);
  const [draft, setDraft] = useState<AgentPipeline | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    void useAgentTasksStore.getState().loadPipelines(); // answers nothing; a failure leaves the list as it is
  }, []);

  // The folders a context step may update (TASK-020): the workspace's context folders that are on
  // and that an agent may change. The backend decides again when the step runs.
  const workspaceId = useAgentTasksStore((s) => s.workspaceId);
  const [loadedFolders, setLoadedFolders] = useState<{ workspaceId: string; paths: string[] } | null>(null);
  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    listContextFolders(workspaceId)
      .then((list) => alive && setLoadedFolders({ workspaceId, paths: list.filter((f) => f.enabled && f.writable).map((f) => f.path) }))
      // Without the list a pipeline can still be edited; only a context step has nothing to pick.
      .catch(() => alive && setLoadedFolders({ workspaceId, paths: [] }));
    return () => {
      alive = false;
    };
  }, [workspaceId]);
  const folders = loadedFolders?.workspaceId === workspaceId ? loadedFolders.paths : [];

  const nameOf = (pipeline: AgentPipeline) => {
    const key = PIPELINE_LABEL[pipeline.id];
    return key ? t(key) : pipeline.name;
  };
  const edit = (next: AgentPipeline | null) => {
    setDraft(next);
    setProblem(null);
  };
  const change = (next: AgentPipeline) => {
    setDraft(next);
    setProblem(null);
  };

  const save = async () => {
    if (!draft) return;
    setSaving(true);
    try {
      await useAgentTasksStore.getState().savePipeline(draft);
      edit(null);
    } catch (e) {
      setProblem(String(e));
    } finally {
      setSaving(false);
    }
  };

  const remove = async (pipeline: AgentPipeline) => {
    if (!(await confirmAction(t("tasks.pipelines.confirmDelete", { name: pipeline.name })))) return;
    try {
      await useAgentTasksStore.getState().deletePipeline(pipeline.id);
      if (draft?.id === pipeline.id) edit(null);
    } catch (e) {
      pushErrorToast(String(e));
    }
  };

  return (
    <Modal
      title="tasks.pipelines.title"
      icon={Workflow}
      size="lg"
      scroll
      onClose={onClose}
      footer={<Button onClick={onClose}>{t("common.close")}</Button>}
    >
      <div className="flex flex-col gap-4 text-ui">
        <ul className="flex flex-col gap-1">
          {pipelines.map((pipeline) => (
            <li
              key={pipeline.id}
              className={`flex items-center gap-2 rounded px-1 ${draft?.id === pipeline.id && draft.id !== "" ? "bg-overlay-hover" : ""}`}
            >
              <span className="min-w-0 flex-1 truncate">{nameOf(pipeline)}</span>
              <span className="shrink-0 text-badge tabular-nums text-[var(--cf-text-muted)]">
                {pipeline.builtin ? t("tasks.pipelines.builtin") : t("tasks.pipelines.steps", { count: pipeline.steps.length })}
              </span>
              <IconButton
                label="tasks.pipelines.duplicate"
                icon={Copy}
                onClick={() => edit(duplicatePipeline(pipeline, t("tasks.pipelines.copyOf", { name: nameOf(pipeline) })))}
              />
              {!pipeline.builtin && <IconButton label="tasks.pipelines.edit" icon={Pencil} onClick={() => edit(duplicatePipelineKeepingId(pipeline))} />}
              {!pipeline.builtin && <IconButton label="tasks.pipelines.delete" icon={Trash2} onClick={() => void remove(pipeline)} />}
            </li>
          ))}
        </ul>

        {!draft && (
          <div>
            <Button size="sm" icon={Plus} onClick={() => edit(draftPipeline(t("tasks.pipelines.newName")))}>
              {t("tasks.pipelines.new")}
            </Button>
          </div>
        )}

        {draft && (
          <fieldset className="flex flex-col gap-3 rounded-md border border-[var(--cf-border)] p-3">
            <legend className="px-1 text-[var(--cf-text-muted)]">{t(draft.id ? "tasks.pipelines.edit" : "tasks.pipelines.new")}</legend>
            <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
              {t("tasks.pipelines.name")}
              <input
                value={draft.name}
                onChange={(e) => change({ ...draft, name: e.target.value })}
                aria-label={t("tasks.pipelines.name")}
                className={FIELD}
                maxLength={80}
              />
            </label>

            <ol className="flex flex-col gap-2">
              {draft.steps.map((step, index) => {
                const targets = failTargets(draft, index);
                return (
                  <li key={index} className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-2">
                    <div className="flex items-center gap-2">
                      <span className="w-5 shrink-0 text-badge tabular-nums text-[var(--cf-text-muted)]">{index + 1}</span>
                      <input
                        value={step.id}
                        onChange={(e) => change(changeStep(draft, index, { id: e.target.value }))}
                        aria-label={t("tasks.pipelines.stepId")}
                        placeholder={t("tasks.pipelines.stepId")}
                        className={FIELD}
                        maxLength={40}
                      />
                      <IconButton label="tasks.pipelines.moveUp" icon={ArrowUp} disabled={index === 0} onClick={() => change(moveStep(draft, index, -1))} />
                      <IconButton
                        label="tasks.pipelines.moveDown"
                        icon={ArrowDown}
                        disabled={index === draft.steps.length - 1}
                        onClick={() => change(moveStep(draft, index, 1))}
                      />
                      <IconButton
                        label="tasks.pipelines.removeStep"
                        icon={Trash2}
                        disabled={draft.steps.length === 1}
                        onClick={() => change(removeStep(draft, index))}
                      />
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                      <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                        {t("tasks.pipelines.kind")}
                        <Select
                          size="sm"
                          value={step.kind}
                          ariaLabel={t("tasks.pipelines.kind")}
                          onChange={(kind) => {
                            const picked = STEP_KINDS.find((k) => k === kind);
                            if (picked) change(changeStep(draft, index, { kind: picked }));
                          }}
                          options={STEP_KINDS.map((kind) => ({ value: kind, label: t(KIND_LABEL[kind]) }))}
                        />
                      </label>
                      {step.kind !== "context" && (
                        <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                          {t("tasks.pipelines.role")}
                          <Select
                            size="sm"
                            value={step.role}
                            ariaLabel={t("tasks.pipelines.role")}
                            onChange={(role) => change(changeStep(draft, index, { role }))}
                            options={[...new Set([...STEP_ROLES, step.role])].filter(Boolean).map((role) => ({ value: role, label: role }))}
                          />
                        </label>
                      )}
                      {step.kind === "context" && (
                        <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                          {t("tasks.pipelines.folder")}
                          <Select
                            size="sm"
                            value={step.folder}
                            ariaLabel={t("tasks.pipelines.folder")}
                            placeholder={t("tasks.pipelines.folderNone")}
                            onChange={(folder) => change(changeStep(draft, index, { folder }))}
                            // A folder the step already names is offered even if it can no longer be picked.
                            options={[...new Set([...folders, step.folder])].filter(Boolean).map((path) => ({ value: path, label: path }))}
                          />
                        </label>
                      )}
                      {step.kind !== "plan" && step.kind !== "context" && (
                        <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                          {t("tasks.pipelines.onFail")}
                          <Select
                            size="sm"
                            value={step.on_fail}
                            ariaLabel={t("tasks.pipelines.onFail")}
                            onChange={(on_fail) => change(changeStep(draft, index, { on_fail }))}
                            options={[
                              ...(step.kind === "work" ? [{ value: "", label: t("tasks.pipelines.onFailSelf") }] : []),
                              ...targets.map((target) => ({
                                value: target.id,
                                // A plan among them is not work sent back: choosing it makes this step the plan's check.
                                label: target.kind === "plan" ? t("tasks.pipelines.onFailPlan", { id: target.id }) : target.id,
                              })),
                            ]}
                          />
                        </label>
                      )}
                      {step.kind !== "plan" && step.kind !== "context" && (
                        <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                          {t("tasks.pipelines.retries")}
                          <input
                            type="number"
                            min={0}
                            max={8}
                            value={step.retries}
                            onChange={(e) => change(changeStep(draft, index, { retries: boundedInt(e.target.value, 0, 8) }))}
                            aria-label={t("tasks.pipelines.retries")}
                            className={FIELD}
                          />
                        </label>
                      )}
                    </div>
                    {checksPlan(draft, step) && <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.pipelines.checksPlanHint")}</p>}
                    {step.kind === "work" && (
                      <label className="flex items-center gap-2">
                        <Checkbox checked={step.check} onChange={(check) => change(changeStep(draft, index, { check }))} />
                        {t("tasks.pipelines.check")}
                      </label>
                    )}
                    {maySignal(step.kind) && (
                      <label className="flex items-center gap-2">
                        <Checkbox checked={step.ask} onChange={(ask) => change(changeStep(draft, index, { ask }))} />
                        {t("tasks.pipelines.ask")}
                      </label>
                    )}
                    {maySignal(step.kind) && objectTargets(draft, index).length > 0 && (
                      <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                        {t("tasks.pipelines.objectTo")}
                        <Select
                          size="sm"
                          value={step.object_to}
                          ariaLabel={t("tasks.pipelines.objectTo")}
                          onChange={(object_to) => change(changeStep(draft, index, { object_to }))}
                          options={[
                            { value: "", label: t("tasks.pipelines.objectToNone") },
                            ...objectTargets(draft, index).map((target) => ({ value: target.id, label: target.id })),
                          ]}
                        />
                        <span className="text-badge">{t("tasks.pipelines.objectToHint")}</span>
                      </label>
                    )}
                    {step.kind === "context" && (
                      <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                        {t("tasks.pipelines.folderPrompt")}
                        <textarea
                          value={step.prompt}
                          onChange={(e) => change(changeStep(draft, index, { prompt: e.target.value }))}
                          rows={3}
                          placeholder={t("tasks.pipelines.folderPromptPlaceholder")}
                          className={`${FIELD} resize-y`}
                        />
                        <span className="text-badge">{t("tasks.pipelines.folderHint")}</span>
                      </label>
                    )}
                    {/* What this step is told of its own (TASK-035); blank is the step as it always was. */}
                    {maySignal(step.kind) && (
                      <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                        {t("tasks.pipelines.stepPrompt")}
                        <textarea
                          value={step.prompt}
                          onChange={(e) => change(changeStep(draft, index, { prompt: e.target.value }))}
                          rows={3}
                          // Characters, where the limit is bytes: the backend says so for text that is over in bytes alone.
                          maxLength={STEP_PROMPT_LIMIT}
                          placeholder={t(step.kind === "plan" ? "tasks.pipelines.stepPrompt.planPlaceholder" : "tasks.pipelines.stepPrompt.workPlaceholder")}
                          className={`${FIELD} resize-y`}
                        />
                        <span className="text-badge">{t(step.kind === "plan" ? "tasks.pipelines.stepPrompt.planHint" : "tasks.pipelines.stepPrompt.workHint")}</span>
                      </label>
                    )}
                  </li>
                );
              })}
            </ol>

            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[var(--cf-text-muted)]">{t("tasks.pipelines.addStep")}</span>
              {STEP_KINDS.map((kind) => (
                <Button
                  key={kind}
                  size="sm"
                  icon={Plus}
                  disabled={draft.steps.length >= 16}
                  onClick={() => change(addStep(draft, kind, folders[0] ?? ""))}
                >
                  {t(KIND_LABEL[kind])}
                </Button>
              ))}
            </div>

            <div className="grid grid-cols-2 gap-2">
              <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                {t("tasks.pipelines.maxMinutes")}
                <input
                  type="number"
                  min={0}
                  max={1440}
                  value={draft.max_minutes}
                  onChange={(e) => change({ ...draft, max_minutes: boundedInt(e.target.value, 0, 1440) })}
                  aria-label={t("tasks.pipelines.maxMinutes")}
                  className={FIELD}
                />
              </label>
              <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
                {t("tasks.pipelines.maxUsd")}
                <input
                  type="number"
                  min={0}
                  max={1000}
                  value={draft.max_usd}
                  onChange={(e) => change({ ...draft, max_usd: boundedInt(e.target.value, 0, 1000) })}
                  aria-label={t("tasks.pipelines.maxUsd")}
                  className={FIELD}
                />
              </label>
            </div>
            <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.pipelines.boundsHint")}</p>

            {problem && (
              <p role="alert" className="break-words text-[var(--cf-danger)]">
                {problem}
              </p>
            )}
            <div className="flex justify-end gap-2">
              <Button size="sm" onClick={() => edit(null)}>
                {t("common.cancel")}
              </Button>
              <Button size="sm" variant="primary" pending={saving} disabled={draft.name.trim() === ""} onClick={() => void save()}>
                {t("common.save")}
              </Button>
            </div>
          </fieldset>
        )}
      </div>
    </Modal>
  );
}

/** A pipeline's own copy to edit in place: the draft must not share its steps with the stored one. */
function duplicatePipelineKeepingId(pipeline: AgentPipeline): AgentPipeline {
  return { ...pipeline, steps: pipeline.steps.map((step) => ({ ...step })) };
}
