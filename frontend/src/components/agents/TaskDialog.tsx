import { useEffect, useState, type ReactNode } from "react";
import { ListTodo, Play, Save, Trash2 } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { Select } from "../common/Select";
import { ModelEffortFields } from "../settings/ModelEffortFields";
import { allPresets, useAgentsStore } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useTaskProvider } from "../../state/aiProviderStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { acceptsInitialTask, takesRepoContext } from "../../lib/agents/context";
import { EFFORT_LABEL, effortLevels, modelAndEffort } from "../../lib/agents/effort";
import { isValidWorktreeName, worktreeNameFor } from "../../lib/agents/status";
import { hasConsole, isHalted, isTeam, isWorking, TEAM } from "../../lib/agents/tasks";
import {
  choosesAgent,
  choosesEngine,
  choosesWorktree,
  contendersFor,
  defaultLaunch,
  describeLaunch,
  engineOf,
  groupBlock,
  lastLaunchKey,
  launchEngine,
  launchErrorKey,
  parseLastLaunch,
  pipelineName,
  resolveLaunch,
  sharesEngine,
  templateLabel,
  templateOf,
  type LaunchContext,
} from "../../lib/agents/taskLaunch";
import { AI_PROVIDERS, isAgenticProvider, providerDisplayLabel } from "../../lib/aiProviders";
import { castOf } from "../../lib/agents/taskDetail";
import { agentLabel } from "../../lib/agents/useWorkspaceAgents";
import {
  deleteAgentLaunchTemplate,
  getSetting,
  listAgentLaunchTemplates,
  listWorkspaceAgents,
  saveAgentLaunchTemplate,
  setSetting,
} from "../../lib/ipc/commands";
import type { AgentLaunchTemplate, AgentTask, AgentTaskLaunch, WorkspaceAgent } from "../../types/domain";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/** One of the questions "Start with" answers — where it runs, what flow, with what — and its choices. */
function LaunchGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={title} className="flex flex-col gap-3 border-t border-[var(--cf-border)] pt-3">
      <span className="text-badge font-medium uppercase tracking-wide text-[var(--cf-text-muted)]">{title}</span>
      {children}
    </div>
  );
}

/**
 * A task's title, goal and project — and how it is started (TASK-004, TASK-033).
 *
 * Saving and starting are two buttons because they are two decisions: a board is also where work
 * is written down before anyone is asked to do it, and starting spends the user's quota. What is
 * chosen under "Start with" is kept with the task either way, so the dialog opens again on what
 * was left in it, and a task already started says what it was started with.
 */
export function TaskDialog({
  task,
  onClose,
  onFollow,
}: {
  task: AgentTask;
  onClose: () => void;
  /** A turn of the task's own was started in the background: where it is read as it happens (TASK-041). */
  onFollow?: ((task: AgentTask) => void) | undefined;
}) {
  const t = useT();
  const projects = useWorkspaceStore((s) => s.projectsByWorkspace[task.workspace_id] ?? []);
  const userPresets = useAgentsStore((s) => s.userPresets);
  // Only an agent that takes an opening prompt can be handed a goal (AGT-020).
  const presets = allPresets(userPresets).filter((p) => acceptsInitialTask(p.command));

  const [title, setTitle] = useState(task.title);
  const [goal, setGoal] = useState(task.goal);
  const [projectId, setProjectId] = useState(task.project_id ?? projects[0]?.id ?? "");
  const [name, setName] = useState(() => worktreeNameFor(task.launch.preset || (presets[0]?.id ?? "agent"), new Date()));

  // What the dialog is left on. A task that was never filled in starts on what the workspace
  // started last, once that is read; anything the person changes first is theirs and stays.
  const chosen = task.launch.mode !== "";
  const [stored, setStored] = useState<AgentTaskLaunch>(() => (chosen ? task.launch : defaultLaunch(presets[0]?.id ?? "")));
  const [templateId, setTemplateId] = useState("");
  const [touched, setTouched] = useState(chosen);
  useEffect(() => {
    if (touched) return;
    let current = true;
    getSetting(lastLaunchKey(task.workspace_id))
      .then((raw) => {
        const last = parseLastLaunch(raw);
        if (!current || !last) return;
        setStored(last.launch);
        setTemplateId(last.template);
      })
      .catch(() => undefined); // a failure leaves the defaults
    return () => {
      current = false;
    };
    // Read once, for the dialog as it opened: a change by the person ends it, and is not a reason to read again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [task.workspace_id]);
  const change = (patch: Partial<AgentTaskLaunch>) => {
    setTouched(true);
    setStored((current) => ({ ...current, ...patch }));
  };

  // In the background a task is one turn, or a pipeline's steps one after another (TASK-009).
  const pipelines = useAgentTasksStore((s) => s.pipelines);
  const pipelinesOf = useAgentTasksStore((s) => s.pipelinesOf);
  useEffect(() => {
    void useAgentTasksStore.getState().loadPipelines(); // answers nothing; a failure leaves one turn
  }, []);
  // The workspace's agents: one can be given a single turn, and a pipeline's steps are cast from
  // them by role (TASK-026). A failure leaves the list empty, which is "no agent of its own".
  const [agents, setAgents] = useState<WorkspaceAgent[] | null>(null);
  useEffect(() => {
    let current = true;
    listWorkspaceAgents(task.workspace_id)
      .then((found) => current && setAgents(found.filter((agent) => agent.enabled)))
      .catch(() => current && setAgents([]));
    return () => {
      current = false;
    };
  }, [task.workspace_id]);
  // The launches kept under a name (TASK-033). A failure leaves none, and the dialog works without.
  const [templates, setTemplates] = useState<AgentLaunchTemplate[]>([]);
  useEffect(() => {
    let current = true;
    listAgentLaunchTemplates(task.workspace_id)
      .then((found) => current && setTemplates(found))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [task.workspace_id]);
  const [managing, setManaging] = useState(false);
  const [templateName, setTemplateName] = useState("");

  // The engine a model is listed for when nothing names one: where agents' work is routed.
  const routedEngine = useTaskProvider("fix");
  const context: LaunchContext = {
    presets,
    pipelines: pipelinesOf === task.workspace_id ? pipelines : null,
    agents,
    routedEngine,
  };
  const resolved = resolveLaunch(stored, context);
  const launch = resolved.launch;
  // What the launch's own model and effort are chosen from (TASK-034), and whether they are one
  // turn's or what every step that names none works on.
  const engine = launchEngine(resolved, context);
  const shared = sharesEngine(resolved);
  const effortName = (level: string) => {
    const key = EFFORT_LABEL[level];
    return key ? t(key) : level;
  };
  // The template the choices are the same as: the one picked while what it set still stands, or
  // any other — so a task opened again says which template it was left on, and a choice changed
  // since says none. The one picked last stays the one "Templates…" replaces or deletes.
  const picked = templates.find((item) => item.id === templateId);
  const template = templateOf(templates, templateId, launch, context);
  const managed = picked ?? template;
  const preset = presets.find((p) => p.id === launch.preset);
  const cast = resolved.runs ? castOf(resolved.runs, agents ?? []) : [];
  const summary = describeLaunch(resolved, context, t);
  const engines = AI_PROVIDERS.filter((p) => p.available && isAgenticProvider(p.id));
  const blocked = groupBlock(resolved.pipeline);
  // Whether a race or a team was asked for and the pipeline took it off: resolving says so in a note.
  const tookOff = blocked !== null && resolved.notes.some((note) => note.key === blocked);

  const halted = isHalted(task);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState<"save" | "start" | "continue" | "template" | null>(null);
  const [error, setError] = useState<string | null>(null);

  const project = projects.find((p) => p.id === projectId);
  const startable = task.status === "pending";
  // A task whose background turn is over, and that no console took over, can be sent back to it —
  // a console removed since has taken nothing over (TASK-008).
  // A team's card is only ever gone on with as a team, and only once it has halted.
  const inConsole = useAgentsStore((s) => hasConsole(task, s.sessions));
  const resumable = !startable && !!task.run && !isWorking(task) && !inConsole && task.status !== "done" && (!isTeam(task) || halted);
  const background = launch.mode === "background";
  const nameValid = background || !launch.worktree || isValidWorktreeName(name);
  // What "With what" has to offer: an agent where one can be given, and a model and effort where the launch has its own.
  const showsAgent = (background ? choosesAgent(resolved) : !!preset && takesRepoContext(preset.command)) && (agents ?? []).length > 0;
  const showsEngine = choosesEngine(resolved, context);
  const canSave = title.trim() !== "" && pending === null;
  const canStart = canSave && startable && !!project && nameValid && (background || !!preset);

  const fail = (e: unknown) => {
    const raw = String(e);
    const key = launchErrorKey(raw);
    setError(key ? t(key) : raw);
  };

  const run = async (kind: "save" | "start" | "continue") => {
    setPending(kind);
    setError(null);
    try {
      const tasks = useAgentTasksStore.getState();
      // Over the task as the board holds it now, not as this dialog was opened on it: a save
      // rewrites the whole row, and an agent that finished meanwhile has moved the card, written
      // its result or let go of its console — none of which is the dialog's to put back.
      const held = tasks.tasks.find((candidate) => candidate.id === task.id) ?? task;
      // A task not started yet keeps what the dialog is on; one that was keeps what it was started with.
      const saved = await tasks.save({
        ...held,
        title,
        goal,
        project_id: projectId || null,
        launch: held.status === "pending" ? launch : held.launch,
      });
      if (kind === "start") {
        // What the next task of this workspace starts on; failing to keep it is not a reason to hold this one.
        void setSetting(lastLaunchKey(task.workspace_id), JSON.stringify({ template: template?.id ?? "", launch })).catch(() => undefined);
      }
      if (kind === "continue" && isTeam(task)) {
        await tasks.startTeam(saved.id, ""); // on what it was started with: the team keeps it (TASK-034)
      } else if (kind === "continue") {
        // A single turn is gone on with as it was started: by the same agent, on the same engine,
        // model and effort — its conversation is that engine's, and its agent's prompt is told
        // on every turn. A pipeline keeps its own (TASK-034) and reads none of these.
        const was = held.launch;
        const single = was.mode === "background" && was.who === "one" && was.pipeline === "" && !was.approve_plan;
        await tasks.startUnattended(saved.id, {
          worktree: false,
          message,
          ...(single ? { agent: was.agent, model: was.model, effort: was.effort } : {}),
        });
      } else if (kind === "start" && resolved.teaming) {
        await tasks.startTeam(saved.id, launch.pipeline, {
          reviewPlan: launch.review_plan,
          provider: engineOf(launch.model, engine),
          model: launch.model,
          effort: launch.effort,
        });
      } else if (kind === "start" && resolved.racing) {
        // A contender left as routed whose model was chosen from the routed engine's list names that engine.
        const contenders = launch.contenders.map((c) => ({ ...c, provider: c.provider || engineOf(c.model, routedEngine) }));
        await tasks.startRace(saved.id, contenders, launch.pipeline);
      } else if (kind === "start" && background) {
        const startPipeline = resolved.runs?.id ?? launch.pipeline;
        await tasks.startUnattended(saved.id, {
          worktree: launch.worktree || startPipeline !== "",
          pipeline: startPipeline,
          // A pipeline casts its own steps; the choice is for a single turn.
          agent: startPipeline === "" ? launch.agent : "",
          // One turn's own — or, for a pipeline, what its steps work on where their agent names none
          // (TASK-034), sent with the engine it is a model of. A single turn's engine is its agent's.
          provider: shared ? engineOf(launch.model, engine) : "",
          model: launch.model,
          effort: launch.effort,
          approvePlan: resolved.approving,
        });
        // One agent, with no console to watch: its turn is followed in the task's detail.
        onFollow?.(useAgentTasksStore.getState().tasks.find((candidate) => candidate.id === saved.id) ?? saved);
      } else if (kind === "start" && preset && project) {
        await tasks.start(saved.id, {
          preset,
          cwd: project.local_path,
          worktree: launch.worktree ? { name } : undefined,
          agentId: launch.agent,
          agentName: resolved.agent?.name,
          // Only a program that takes them is started on them (AGT-036).
          ...(engine !== "" ? { model: launch.model, effort: launch.effort } : {}),
        });
      }
      onClose();
    } catch (e) {
      fail(e);
    } finally {
      setPending(null);
    }
  };

  // Keeps what the dialog is on under a name: a new template, or the one chosen, replaced.
  const keepTemplate = async (id: string) => {
    setPending("template");
    setError(null);
    try {
      const kept = await saveAgentLaunchTemplate(task.workspace_id, { id, name: templateName, launch, builtin: false });
      setTemplates((current) => (id === "" ? [...current, kept] : current.map((item) => (item.id === kept.id ? kept : item))));
      setTemplateId(kept.id);
      setManaging(false);
    } catch (e) {
      fail(e);
    } finally {
      setPending(null);
    }
  };
  const dropTemplate = async (id: string) => {
    setPending("template");
    setError(null);
    try {
      await deleteAgentLaunchTemplate(task.workspace_id, id);
      setTemplates((current) => current.filter((item) => item.id !== id));
      setTemplateId("");
      setManaging(false);
    } catch (e) {
      fail(e);
    } finally {
      setPending(null);
    }
  };

  const who = resolved.teaming ? TEAM : resolved.racing ? String(launch.contenders.length) : "1";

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

            {/* A launch kept under a name sets everything below at once; each can still be changed. */}
            <div className="flex flex-col gap-2">
              <div className="flex items-end gap-2">
                <label className="flex min-w-0 flex-1 flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                  {t("tasks.template")}
                  <Select
                    value={template?.id ?? ""}
                    onChange={(id) => {
                      const picked = templates.find((item) => item.id === id);
                      setTemplateId(id);
                      setTouched(true);
                      if (picked) setStored(picked.launch);
                    }}
                    ariaLabel={t("tasks.template")}
                    options={[
                      { value: "", label: t("tasks.template.none") },
                      ...templates.map((item) => ({ value: item.id, label: templateLabel(item, t) })),
                    ]}
                  />
                </label>
                <Button
                  size="sm"
                  onClick={() => {
                    // A built-in one is kept under a name of the person's own: theirs to choose.
                    setTemplateName(managed && !managed.builtin ? managed.name : "");
                    setManaging(!managing);
                  }}
                >
                  {t("tasks.template.manage")}
                </Button>
              </div>
              {managing && (
                <div className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-2">
                  <input
                    value={templateName}
                    onChange={(e) => setTemplateName(e.target.value)}
                    aria-label={t("tasks.template.name")}
                    placeholder={t("tasks.template.namePlaceholder")}
                    maxLength={80}
                    className={FIELD}
                  />
                  <div className="flex flex-wrap items-center gap-2">
                    <Button size="sm" icon={Save} disabled={templateName.trim() === "" || pending !== null} onClick={() => void keepTemplate("")}>
                      {t("tasks.template.saveNew")}
                    </Button>
                    {/* One that comes with the application is not replaced or deleted (TASK-036): only kept anew. */}
                    {managed && !managed.builtin && (
                      <>
                        <Button size="sm" disabled={templateName.trim() === "" || pending !== null} onClick={() => void keepTemplate(managed.id)}>
                          {t("tasks.template.update", { name: managed.name })}
                        </Button>
                        <Button size="sm" icon={Trash2} disabled={pending !== null} onClick={() => void dropTemplate(managed.id)}>
                          {t("tasks.template.delete")}
                        </Button>
                      </>
                    )}
                  </div>
                  <span className="text-badge text-[var(--cf-text-muted)]">
                    {t(managed?.builtin ? "tasks.template.builtinHint" : "tasks.template.hint")}
                  </span>
                </div>
              )}
            </div>

            <LaunchGroup title={t("tasks.group.where")}>
            <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
              {t("tasks.mode")}
              <Select
                value={launch.mode}
                onChange={(next) => change({ mode: next === "background" ? "background" : "console" })}
                ariaLabel={t("tasks.mode")}
                options={[
                  { value: "console", label: t("tasks.mode.console") },
                  { value: "background", label: t("tasks.mode.background") },
                ]}
              />
              <span className="text-badge">{t(background ? "tasks.mode.backgroundHint" : "tasks.mode.consoleHint")}</span>
            </label>
            {!background && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("agents.preset")}
                <Select
                  value={launch.preset}
                  onChange={(id) => {
                    change({ preset: id });
                    setName(worktreeNameFor(id, new Date()));
                  }}
                  ariaLabel={t("agents.preset")}
                  placeholder={t("tasks.noAgent")}
                  options={presets.map((p) => ({ value: p.id, label: `${p.label} — ${p.command}` }))}
                />
              </label>
            )}
            {/* A pipeline, a race and a team always work in worktrees of their own: nothing to choose. */}
            {choosesWorktree(resolved) && (
              <label className="flex items-center gap-2 text-ui text-[var(--cf-text)]">
                <Checkbox checked={launch.worktree} onChange={(worktree) => change({ worktree })} />
                {t("agents.useWorktree")}
              </label>
            )}
            {launch.worktree && !background && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("agents.worktreeName")}
                <input value={name} onChange={(e) => setName(e.target.value)} className={FIELD} aria-invalid={!nameValid} />
                <span className={nameValid ? "text-badge" : "text-badge text-[var(--cf-danger)]"}>
                  {nameValid ? t("agents.worktreeHint", { branch: `agent/${name}` }) : t("agents.worktreeNameInvalid")}
                </span>
              </label>
            )}
            </LaunchGroup>

            {/* The steps and who takes them are a background run's: a console is one agent, one conversation. */}
            {background && (
            <LaunchGroup title={t("tasks.group.flow")}>
            {pipelines.length > 0 && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("tasks.pipeline")}
                <Select
                  value={launch.pipeline}
                  onChange={(pipeline) => change({ pipeline })}
                  ariaLabel={t("tasks.pipeline")}
                  options={[
                    { value: "", label: t("tasks.pipeline.single") },
                    // One that a race or a team cannot run is not offered to them (TASK-020).
                    ...pipelines.map((p) => ({ value: p.id, label: pipelineName(p, t), disabled: launch.who !== "one" && groupBlock(p) !== null })),
                  ]}
                />
                <span className="text-badge">{t(launch.pipeline === "" ? "tasks.pipeline.singleHint" : "tasks.pipeline.hint")}</span>
              </label>
            )}
            {resolved.canApprovePlan && (
              <label className="flex flex-col gap-1 text-ui">
                <span className="flex items-center gap-2">
                  <Checkbox checked={launch.approve_plan} onChange={(approve_plan) => change({ approve_plan })} />
                  {t("tasks.approvePlan")}
                </span>
                <span className="text-badge text-[var(--cf-text-muted)]">
                  {t(launch.pipeline === "" ? "tasks.approvePlan.singleHint" : "tasks.approvePlan.hint")}
                </span>
              </label>
            )}
            {background && !resolved.racing && !resolved.teaming && cast.length > 0 && (
              <div className="flex flex-col gap-1 text-badge text-[var(--cf-text-muted)]">
                <span>{t("tasks.cast.title")}</span>
                <ul className="flex flex-col gap-0.5">
                  {cast.map((member) => (
                    <li key={member.step} className={member.agent ? "" : "text-[var(--cf-warning)]"}>
                      {member.agent
                        ? t("tasks.cast.member", {
                            step: member.step,
                            agent: member.agent.name,
                            // What the step works on: its agent's own, and where it names none, what is chosen
                            // below — the model only for an agent on the engine it is a model of.
                            model:
                              modelAndEffort(
                                member.agent.model || (["", engine].includes(member.agent.provider) ? launch.model : ""),
                                effortName(member.agent.effort || launch.effort),
                              ) || t("tasks.race.routed"),
                          })
                        : t("tasks.cast.nobody", { step: member.step, role: member.role })}
                    </li>
                  ))}
                </ul>
              </div>
            )}
                <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                  {t("tasks.race")}
                  <Select
                    value={who}
                    onChange={(count) => {
                      if (count === TEAM) return change({ who: "team" });
                      const n = Number(count);
                      // Keeps what was already chosen for the contenders that stay.
                      change(n < 2 ? { who: "one" } : { who: "race", contenders: contendersFor(n, launch.contenders) });
                    }}
                    ariaLabel={t("tasks.race")}
                    options={[
                      { value: "1", label: t("tasks.race.one") },
                      ...[2, 3, 4].map((n) => ({ value: String(n), label: t("tasks.race.many", { count: n }), disabled: blocked !== null })),
                      { value: TEAM, label: t("tasks.team.option"), disabled: blocked !== null },
                    ]}
                  />
                  <span className="text-badge">{t(resolved.racing ? "tasks.race.hint" : resolved.teaming ? "tasks.team.hint" : "tasks.race.oneHint")}</span>
                  {/* Why two of the choices cannot be made, said where they are and before starting. A
                      warning only when one of them was asked for and taken off (the launch's note
                      says so): with one agent chosen nothing is wrong, and the sentence only
                      explains the choices that are greyed out. */}
                  {blocked && <span className={tookOff ? "text-badge text-[var(--cf-warning)]" : "text-badge"}>{t(blocked)}</span>}
                </label>
                {resolved.teaming && (
                  <label className="flex items-center gap-2 text-ui">
                    <Checkbox checked={launch.review_plan} onChange={(review_plan) => change({ review_plan })} />
                    {t("tasks.team.reviewPlan")}
                  </label>
                )}
            </LaunchGroup>
            )}

            {(showsAgent || showsEngine || resolved.racing) && (
            <LaunchGroup title={t("tasks.group.with")}>
            {showsAgent && (
              <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
                {t("tasks.agent")}
                <Select
                  value={launch.agent}
                  // Another agent's engine may not have the model chosen for this one.
                  onChange={(agent) => change({ agent, model: "" })}
                  ariaLabel={t("tasks.agent")}
                  options={[
                    { value: "", label: t("tasks.agent.none") },
                    ...(agents ?? []).map((agent) => ({ value: agent.id, label: agentLabel(agent) })),
                  ]}
                />
                <span className="text-badge">{t(background ? "tasks.agent.hint" : "tasks.agent.consoleHint")}</span>
              </label>
            )}
            {/* What it thinks with (TASK-034): one turn's, a console's, or what a pipeline's steps and a team's parts fall back to. */}
            {showsEngine && (
              <div className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]" role="group" aria-label={t("tasks.model")}>
                {t(effortLevels(engine).length > 0 ? "tasks.modelEffort" : "tasks.model")}
                <ModelEffortFields
                  engine={engine}
                  model={launch.model}
                  effort={launch.effort}
                  onModel={(model) => change({ model })}
                  onEffort={(effort) => change({ effort })}
                  modelDefault={
                    background && !shared && resolved.agent?.model
                      ? t("tasks.model.agents", { model: resolved.agent.model })
                      : t(background ? "tasks.race.routed" : "tasks.model.default")
                  }
                  effortDefault={
                    background && !shared && resolved.agent?.effort
                      ? t("tasks.effort.agents", { effort: effortName(resolved.agent.effort) })
                      : t("tasks.effort.default")
                  }
                  effortLabel={t("effort.label")}
                />
                <span className="text-badge">{t(!background ? "tasks.model.consoleHint" : shared ? "tasks.model.sharedHint" : "tasks.model.hint")}</span>
              </div>
            )}
            {resolved.racing && (
              <div className="flex flex-col gap-2">
                {launch.contenders.map((contender, i) => {
                    const set = (patch: Partial<typeof contender>) =>
                      change({ contenders: launch.contenders.map((c, at) => (at === i ? { ...c, ...patch } : c)) });
                    return (
                      // The position is the identity: contenders are a list of slots, never reordered.
                      <div key={i} className="flex items-start gap-2">
                        <span className="w-4 shrink-0 pt-1.5 text-badge tabular-nums text-[var(--cf-text-muted)]">{i + 1}</span>
                        <div className="min-w-0 flex-1">
                          <Select
                            value={contender.provider}
                            // Another engine's models are not this one's.
                            onChange={(provider) => set({ provider, model: "" })}
                            ariaLabel={t("tasks.race.engine", { n: i + 1 })}
                            options={[
                              { value: "", label: t("tasks.race.routed") },
                              ...engines.map((p) => ({ value: p.id, label: providerDisplayLabel(p.id, t) })),
                            ]}
                          />
                        </div>
                        <div className="min-w-0 flex-[2]" role="group" aria-label={t("tasks.race.model", { n: i + 1 })}>
                          <ModelEffortFields
                            engine={contender.provider || routedEngine}
                            model={contender.model}
                            effort={contender.effort}
                            onModel={(model) => set({ model })}
                            onEffort={(effort) => set({ effort })}
                            modelDefault={t("tasks.model.default")}
                            effortDefault={t("tasks.effort.default")}
                            effortLabel={t("tasks.race.effort", { n: i + 1 })}
                          />
                        </div>
                      </div>
                    );
                })}
              </div>
            )}
            </LaunchGroup>
            )}

            {/* What pressing Start will do, in words, and what the launch named that is gone. */}
            <div className="flex flex-col gap-1 rounded-md bg-[var(--cf-surface)] p-2 text-ui" aria-label={t("tasks.summary.title")} role="note">
              <span className="text-badge text-[var(--cf-text-muted)]">{t("tasks.summary.title")}</span>
              {summary.map((sentence) => (
                <span key={sentence.key}>{t(sentence.key, sentence.params)}</span>
              ))}
              {resolved.notes.map((note) => (
                <span key={note.key} className="text-[var(--cf-warning)]">
                  {t(note.key, note.params)}
                </span>
              ))}
            </div>
            {!project && <span className="text-badge text-[var(--cf-text-muted)]">{t("tasks.needsProject")}</span>}
          </fieldset>
        )}

        {/* A task already started says what it was started with; starting it again begins from there. */}
        {!startable && chosen && (
          <fieldset className="flex flex-col gap-1 rounded-md border border-[var(--cf-border)] p-3 text-ui">
            <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.launch.startedWith")}</legend>
            {summary.map((sentence) => (
              <span key={sentence.key}>{t(sentence.key, sentence.params)}</span>
            ))}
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
