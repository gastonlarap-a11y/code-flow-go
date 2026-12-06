import { useEffect, useState } from "react";
import { ListTodo, Play, Save } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { Select } from "../common/Select";
import { allPresets, useAgentsStore } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useAiModelsStore } from "../../state/aiModelsStore";
import { modelOptionsFor } from "../settings/modelOptions";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { acceptsInitialTask, takesRepoContext } from "../../lib/agents/context";
import { isValidWorktreeName, worktreeNameFor } from "../../lib/agents/status";
import { isHalted, isTeam, isWorking, PIPELINE_LABEL, pipelineToApprove, plansAhead, TEAM } from "../../lib/agents/tasks";
import { AI_PROVIDERS, isAgenticProvider, providerDisplayLabel } from "../../lib/aiProviders";
import { castOf } from "../../lib/agents/taskDetail";
import { getSetting, listWorkspaceAgents, setSetting } from "../../lib/ipc/commands";
import type { AgentContender, AgentTask, WorkspaceAgent } from "../../types/domain";

/** The setting that remembers whether the last background task had its plan approved (TASK-028). */
const APPROVE_PLAN_KEY = "agent_tasks_approve_plan";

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
  // In a console the person watches and steers; in the background the agent works to the end of
  // its turn with nobody there, and the card says what it answered and spent (TASK-005).
  const [mode, setMode] = useState<"console" | "background">("console");
  // In the background a task is one turn, or a pipeline's steps one after another (TASK-009).
  const pipelines = useAgentTasksStore((s) => s.pipelines);
  const [pipelineId, setPipelineId] = useState("");
  useEffect(() => {
    void useAgentTasksStore.getState().loadPipelines(); // answers nothing; a failure leaves one turn
  }, []);
  // The workspace's agents: one can be given a single turn, and a pipeline's steps are cast from
  // them by role (TASK-026). A failure leaves the list empty, which is "no agent of its own".
  const [agents, setAgents] = useState<WorkspaceAgent[]>([]);
  const [agentId, setAgentId] = useState("");
  useEffect(() => {
    let current = true;
    listWorkspaceAgents(task.workspace_id)
      .then((found) => current && setAgents(found.filter((agent) => agent.enabled)))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [task.workspace_id]);
  // The model of a single background turn (TASK-030): the agent's own unless another is chosen.
  // Offered as a list when the agent names its engine; typed otherwise, as a race's is.
  const [model, setModel] = useState("");
  const chosenAgent = agents.find((agent) => agent.id === agentId);
  const modelEngine = chosenAgent?.provider ?? "";
  const engineModels = useAiModelsStore((s) => s.byProvider[modelEngine]);
  useEffect(() => {
    if (modelEngine) void useAiModelsStore.getState().ensure([modelEngine]); // never rejects: a failed listing is an empty one
  }, [modelEngine]);
  const modelChoices = modelEngine ? modelOptionsFor(modelEngine, engineModels) : [];
  // The plan is the person's to approve before anything is built on it (TASK-028). What was
  // chosen last is what the next task starts with; a failure to read it leaves it off.
  const [approvePlan, setApprovePlan] = useState(false);
  useEffect(() => {
    let current = true;
    getSetting(APPROVE_PLAN_KEY)
      .then((stored) => current && setApprovePlan(stored === "true"))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, []);
  // One turn has no plan to approve: with the box ticked it is a plan and then the work.
  const runPipelineId = pipelineToApprove(pipelineId, approvePlan);
  const pipeline = pipelines.find((p) => p.id === runPipelineId);
  const cast = pipeline ? castOf(pipeline, agents) : [];
  // More than one is a race: the same goal to each, in a worktree of its own (TASK-012).
  const [contenders, setContenders] = useState<AgentContender[]>([]);
  const racing = mode === "background" && contenders.length > 1;
  // A team: a lead breaks the task into parts and each is worked on by an agent (TASK-014).
  const [team, setTeam] = useState(false);
  const teaming = mode === "background" && team;
  // One agent's own run only: a race and a team have their own ways of being read first.
  const canApprovePlan = mode === "background" && !racing && !teaming && (pipelineId === "" || (!!pipeline && plansAhead(pipeline)));
  const approving = canApprovePlan && approvePlan;
  // The lead's plan waits to be read, and changed, before any part starts (TASK-018).
  const [reviewPlan, setReviewPlan] = useState(false);
  const engines = AI_PROVIDERS.filter((p) => p.available && isAgenticProvider(p.id));
  const halted = isHalted(task);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState<"save" | "start" | "continue" | null>(null);
  const [error, setError] = useState<string | null>(null);

  const project = projects.find((p) => p.id === projectId);
  const startable = task.status === "pending";
  // A task whose background turn is over, and that no console took over, can be sent back to it.
  // A team's card is only ever gone on with as a team, and only once it has halted.
  const resumable =
    !startable && !!task.run && !isWorking(task) && !task.console_key && task.status !== "done" && (!isTeam(task) || halted);
  const nameValid = mode === "background" || !useWorktree || isValidWorktreeName(name);
  const canSave = title.trim() !== "" && pending === null;
  const canStart = canSave && startable && !!project && nameValid && (mode === "background" || !!preset);

  const run = async (kind: "save" | "start" | "continue") => {
    setPending(kind);
    setError(null);
    try {
      const tasks = useAgentTasksStore.getState();
      const saved = await tasks.save({ ...task, title, goal, project_id: projectId || null });
      if (kind === "continue" && isTeam(task)) {
        await tasks.startTeam(saved.id, "");
      } else if (kind === "continue") {
        await tasks.startUnattended(saved.id, { worktree: false, message });
      } else if (kind === "start" && teaming) {
        await tasks.startTeam(saved.id, pipelineId, reviewPlan);
      } else if (kind === "start" && mode === "background" && contenders.length > 1) {
        await tasks.startRace(saved.id, contenders, pipelineId);
      } else if (kind === "start" && mode === "background") {
        const startPipeline = approving ? runPipelineId : pipelineId;
        // Remembered for the next task; failing to is not a reason to hold this one.
        if (canApprovePlan) void setSetting(APPROVE_PLAN_KEY, String(approvePlan)).catch(() => undefined);
        await tasks.startUnattended(saved.id, {
          worktree: useWorktree || startPipeline !== "",
          pipeline: startPipeline,
          // A pipeline casts its own steps; the choice is for a single turn.
          agent: startPipeline === "" ? agentId : "",
          // As the agent: each step of a pipeline has its own, with its own model.
          model: startPipeline === "" ? model : "",
          approvePlan: approving,
        });
      } else if (kind === "start" && preset && project) {
        await tasks.start(saved.id, {
          preset,
          cwd: project.local_path,
          worktree: useWorktree ? { name } : undefined,
          agentId,
          agentName: agents.find((agent) => agent.id === agentId)?.name,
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
              {t("tasks.mode")}
              <Select
                value={mode}
                onChange={(next) => setMode(next === "background" ? "background" : "console")}
                ariaLabel={t("tasks.mode")}
                options={[
                  { value: "console", label: t("tasks.mode.console") },
                  { value: "background", label: t("tasks.mode.background") },
                ]}
              />
              <span className="text-badge">{t(mode === "background" ? "tasks.mode.backgroundHint" : "tasks.mode.consoleHint")}</span>
            </label>
            {mode === "console" && (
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
            )}
            {mode === "background" && pipelines.length > 0 && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("tasks.pipeline")}
                <Select
                  value={pipelineId}
                  onChange={setPipelineId}
                  ariaLabel={t("tasks.pipeline")}
                  options={[
                    { value: "", label: t("tasks.pipeline.single") },
                    ...pipelines.map((p) => {
                      const key = PIPELINE_LABEL[p.id];
                      return { value: p.id, label: key ? t(key) : p.name };
                    }),
                  ]}
                />
                {pipelineId !== "" && <span className="text-badge">{t("tasks.pipeline.hint")}</span>}
              </label>
            )}
            {canApprovePlan && (
              <label className="flex flex-col gap-1 text-ui">
                <span className="flex items-center gap-2">
                  <Checkbox checked={approvePlan} onChange={setApprovePlan} />
                  {t("tasks.approvePlan")}
                </span>
                <span className="text-badge text-[var(--cf-text-muted)]">
                  {t(pipelineId === "" ? "tasks.approvePlan.singleHint" : "tasks.approvePlan.hint")}
                </span>
              </label>
            )}
            {mode === "background" && (approving || pipelineId !== "") && cast.length > 0 && (
              <div className="flex flex-col gap-1 text-badge text-[var(--cf-text-muted)]">
                <span>{t("tasks.cast.title")}</span>
                <ul className="flex flex-col gap-0.5">
                  {cast.map((member) => (
                    <li key={member.step} className={member.agent ? "" : "text-[var(--cf-warning)]"}>
                      {member.agent
                        ? t("tasks.cast.member", { step: member.step, agent: member.agent.name, model: member.agent.model || t("tasks.race.routed") })
                        : t("tasks.cast.nobody", { step: member.step, role: member.role })}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {(mode === "console" ? !!preset && takesRepoContext(preset.command) : pipelineId === "" && !approving && !racing && !teaming) && agents.length > 0 && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("tasks.agent")}
                <Select
                  value={agentId}
                  onChange={(id) => {
                    setAgentId(id);
                    setModel(""); // another agent's engine may not have the model chosen for this one
                  }}
                  ariaLabel={t("tasks.agent")}
                  options={[
                    { value: "", label: t("tasks.agent.none") },
                    ...agents.map((agent) => ({ value: agent.id, label: agent.model ? `${agent.name} — ${agent.model}` : agent.name })),
                  ]}
                />
                <span className="text-badge">{t(mode === "console" ? "tasks.agent.consoleHint" : "tasks.agent.hint")}</span>
              </label>
            )}
            {mode === "background" && pipelineId === "" && !approving && !racing && !teaming && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("tasks.model")}
                {modelChoices.length > 0 ? (
                  <Select
                    value={model}
                    onChange={setModel}
                    ariaLabel={t("tasks.model")}
                    options={[
                      { value: "", label: chosenAgent?.model ? t("tasks.model.agents", { model: chosenAgent.model }) : t("tasks.race.routed") },
                      ...modelChoices.map((option) => ({ value: option.id, label: option.labelKey ? t(option.labelKey) : (option.label ?? option.id) })),
                    ]}
                  />
                ) : (
                  <input
                    value={model}
                    onChange={(e) => setModel(e.target.value.trim())}
                    aria-label={t("tasks.model")}
                    placeholder={chosenAgent?.model || t("tasks.race.modelPlaceholder")}
                    maxLength={80}
                    className={FIELD}
                  />
                )}
                <span className="text-badge">{t("tasks.model.hint")}</span>
              </label>
            )}
            {mode === "background" && (
              <div className="flex flex-col gap-2">
                <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                  {t("tasks.race")}
                  <Select
                    value={team ? TEAM : String(Math.max(contenders.length, 1))}
                    onChange={(count) => {
                      setTeam(count === TEAM);
                      const n = count === TEAM ? 1 : Number(count);
                      // Keeps what was already chosen for the contenders that stay.
                      setContenders(n < 2 ? [] : Array.from({ length: n }, (_, i) => contenders[i] ?? { provider: "", model: "" }));
                    }}
                    ariaLabel={t("tasks.race")}
                    options={[
                      { value: "1", label: t("tasks.race.one") },
                      ...[2, 3, 4].map((n) => ({ value: String(n), label: t("tasks.race.many", { count: n }) })),
                      { value: TEAM, label: t("tasks.team.option") },
                    ]}
                  />
                  {racing && <span className="text-badge">{t("tasks.race.hint")}</span>}
                  {teaming && <span className="text-badge">{t("tasks.team.hint")}</span>}
                </label>
                {teaming && (
                  <label className="flex items-center gap-2 text-ui">
                    <Checkbox checked={reviewPlan} onChange={setReviewPlan} />
                    {t("tasks.team.reviewPlan")}
                  </label>
                )}
                {racing &&
                  contenders.map((contender, i) => (
                    // The position is the identity: contenders are a list of slots, never reordered.
                    <div key={i} className="flex items-center gap-2">
                      <span className="w-4 shrink-0 text-badge tabular-nums text-[var(--cf-text-muted)]">{i + 1}</span>
                      <div className="min-w-0 flex-1">
                        <Select
                          value={contender.provider}
                          onChange={(provider) => setContenders(contenders.map((c, at) => (at === i ? { ...c, provider } : c)))}
                          ariaLabel={t("tasks.race.engine", { n: i + 1 })}
                          options={[
                            { value: "", label: t("tasks.race.routed") },
                            ...engines.map((p) => ({ value: p.id, label: providerDisplayLabel(p.id, t) })),
                          ]}
                        />
                      </div>
                      <input
                        value={contender.model}
                        onChange={(e) => setContenders(contenders.map((c, at) => (at === i ? { ...c, model: e.target.value.trim() } : c)))}
                        aria-label={t("tasks.race.model", { n: i + 1 })}
                        placeholder={t("tasks.race.modelPlaceholder")}
                        maxLength={80}
                        className={`${FIELD} min-w-0 flex-1`}
                      />
                    </div>
                  ))}
              </div>
            )}
            {/* A pipeline and a race always work in worktrees of their own: nothing to choose. */}
            {!(mode === "background" && (pipelineId !== "" || racing || teaming)) && (
              <label className="flex items-center gap-2 text-ui text-[var(--cf-text)]">
                <Checkbox checked={useWorktree} onChange={setUseWorktree} />
                {t("agents.useWorktree")}
              </label>
            )}
            {useWorktree && mode === "console" && (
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

        {resumable && (
          <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
            <legend className="px-1 text-badge text-[var(--cf-text-muted)]">
              {t(isTeam(task) ? "tasks.team.resume" : halted ? "tasks.pipeline.resume" : "tasks.continue")}
            </legend>
            {/* Whole, not the card's four lines: it may be a step's questions, to be answered below (TASK-022). */}
            {halted && !isTeam(task) && task.progress?.note && (
              <p className="max-h-56 overflow-y-auto rounded-md border border-[var(--cf-border)] p-2 text-body break-words whitespace-pre-line">
                {task.progress.note}
              </p>
            )}
            {/* A team goes on with the parts that did not get in: there is nobody to tell anything. */}
            <textarea
              hidden={isTeam(task)}
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              rows={3}
              aria-label={t(halted ? "tasks.pipeline.resume" : "tasks.continue")}
              placeholder={t("tasks.continuePlaceholder")}
              className={`${FIELD} resize-y`}
            />
            <div className="flex items-center gap-2">
              <span className="min-w-0 flex-1 text-badge text-[var(--cf-text-muted)]">
                {isTeam(task)
                  ? t("tasks.team.resumeHint")
                  : halted
                    ? t("tasks.pipeline.resumeHint", { step: task.progress?.step ?? "" })
                    : t("tasks.continueHint")}
              </span>
              <Button
                size="sm"
                icon={Play}
                pending={pending === "continue"}
                // A halted pipeline goes on with nothing said; a single turn needs to be told what.
                disabled={!canSave || (!halted && message.trim() === "")}
                onClick={() => void run("continue")}
              >
                {t(halted ? "tasks.pipeline.resumeSend" : "tasks.continueSend")}
              </Button>
            </div>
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
