import { useEffect, useState } from "react";
import { FolderPlus, LayoutPanelLeft, Play, Trash2 } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { Select } from "../common/Select";
import { allPresets, useAgentsStore } from "../../state/agentsStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { isValidWorktreeName, worktreeNameFor } from "../../lib/agents/status";
import { branchChoices, type BranchChoices } from "../../lib/agents/branches";
import { acceptsInitialTask, CONTEXT_HINT, contextCliOf, takesPlanMode } from "../../lib/agents/context";
import { autonomyLevels, type Autonomy } from "../../lib/agents/autonomy";
import { agentLabel, useWorkspaceAgents } from "../../lib/agents/useWorkspaceAgents";
import { listBranches, listContextFolders, pickFolder } from "../../lib/ipc/commands";
import type { ConsoleFolder } from "../../lib/agents/persist";
import { IconButton } from "../common/IconButton";
import { CommandPreview } from "./CommandPreview";
import { ModelEffortFields } from "../settings/ModelEffortFields";
import type { Project } from "../../types/domain";
import { TextArea } from "../common/TextArea";
import { TextField } from "../common/TextField";

/** How a context folder is told apart from a project in the one "where" list: project ids are UUIDs. */
const FOLDER = "folder:";

const lastSegment = (path: string) => path.split(/[\\/]/).filter(Boolean).pop() ?? path;

/**
 * What to run, where, and whether in a worktree of its own (AGT-010, GIT-050).
 *
 * "Where" is a project of the workspace or one of its context folders (AGT-029). A folder is not a
 * project: the console runs in it as it stands, with no worktree made of it.
 */
export function NewAgentDialog({
  initialPresetId,
  initialFolder,
  initialTask,
  onClose,
}: {
  initialPresetId?: string | undefined;
  /** A context folder to open on, in place of the active project. */
  initialFolder?: string | undefined;
  /** The opening task, already written. */
  initialTask?: string | undefined;
  onClose: () => void;
}) {
  const t = useT();
  const userPresets = useAgentsStore((s) => s.userPresets);
  const presets = allPresets(userPresets);
  const activeProject = useWorkspaceStore((s) => s.activeProject());
  const projects = useWorkspaceStore((s) =>
    s.activeWorkspaceId ? (s.projectsByWorkspace[s.activeWorkspaceId] ?? []) : [],
  );

  const [presetId, setPresetId] = useState(initialPresetId ?? presets[0]?.id ?? "shell");
  const preset = presets.find((p) => p.id === presetId) ?? presets[0];
  const [projectId, setProjectId] = useState(activeProject?.id ?? projects[0]?.id ?? "");
  const project: Project | undefined = projects.find((p) => p.id === projectId);
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);

  // The workspace's context folders that are on, offered after its projects. One the dialog was
  // opened on is offered whether or not the list has arrived.
  const [folderPath, setFolderPath] = useState<string | null>(initialFolder ?? null);
  const [loadedFolders, setLoadedFolders] = useState<{ workspaceId: string; paths: string[] } | null>(null);
  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    listContextFolders(workspaceId)
      .then((list) => alive && setLoadedFolders({ workspaceId, paths: list.filter((f) => f.enabled).map((f) => f.path) }))
      // Without the list the dialog still launches in a project: the folders are an extra.
      .catch(() => alive && setLoadedFolders({ workspaceId, paths: [] }));
    return () => {
      alive = false;
    };
  }, [workspaceId]);
  const listedFolders = loadedFolders?.workspaceId === workspaceId ? loadedFolders.paths : [];
  const folders = folderPath && !listedFolders.includes(folderPath) ? [folderPath, ...listedFolders] : listedFolders;
  const cwd = folderPath ?? project?.local_path;
  const pickWhere = (value: string) => {
    if (value.startsWith(FOLDER)) {
      setFolderPath(value.slice(FOLDER.length));
      return;
    }
    setFolderPath(null);
    setProjectId(value);
  };

  const [wantsWorktree, setUseWorktree] = useState(preset?.worktree ?? false);
  // A worktree is made of a project's repository; a context folder is worked in as it stands.
  const useWorktree = wantsWorktree && !folderPath;
  const [name, setName] = useState(() => worktreeNameFor(preset?.id ?? "agent", new Date()));
  const [title, setTitle] = useState("");
  // On by default where it applies: it costs nothing until the agent asks the map something.
  const [repoContext, setRepoContext] = useState(true);
  const contextCli = preset ? contextCliOf(preset.command) : null;
  // The workspace's agent the console works as (AGT-033): its prompt goes with the context, so it
  // is offered only where the context is.
  const agents = useWorkspaceAgents(workspaceId);
  const [agentId, setAgentId] = useState("");
  const offersAgent = !!contextCli && repoContext && agents.length > 0;
  const agent = offersAgent ? agents.find((a) => a.id === agentId) : undefined;
  // What the console's program thinks with (AGT-036), for the two it can be told to. Kept apart by
  // program: another one's models are not this one's, so a preset of the other starts on its own.
  const [engineChoice, setEngineChoice] = useState<{ cli: string; model: string; effort: string } | null>(null);
  const model = contextCli && engineChoice?.cli === contextCli ? engineChoice.model : "";
  const effort = contextCli && engineChoice?.cli === contextCli ? engineChoice.effort : "";
  const chooseEngine = (patch: { model?: string; effort?: string }) => contextCli && setEngineChoice({ cli: contextCli, model, effort, ...patch });
  // Folders of this console's own, beside the workspace's (AGT-044): for a console that needs what
  // the rest of the workspace's do not.
  const [extraFolders, setExtraFolders] = useState<ConsoleFolder[]>([]);
  const addFolder = async () => {
    const path = await pickFolder();
    if (path) setExtraFolders((held) => (held.some((f) => f.path === path) ? held : [...held, { path, writable: false }]));
  };
  // The agent starts by proposing a plan, not by changing things (AGT-046): on unless unchecked.
  const [planMode, setPlanMode] = useState(true);
  const offersPlanMode = !!preset && takesPlanMode(preset.command);
  // How much the agent may do without asking (AGT-048): its CLI's levels, the person's own
  // configuration until one is picked. A level the next preset is not offered falls back to it.
  const [autonomyChoice, setAutonomy] = useState<Autonomy | "">("");
  const levels = preset ? autonomyLevels(preset.command) : [];
  const autonomy = autonomyChoice && levels.includes(autonomyChoice) ? autonomyChoice : "";
  const [task, setTask] = useState(initialTask ?? "");
  const takesTask = !!preset && acceptsInitialTask(preset.command);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // The branches of the chosen project, for the worktree's starting point (GIT-050). Loaded once a
  // worktree is asked for. Both the list and the pick remember which repository they belong to, so
  // switching project never offers — or launches from — another repository's branch; until the user
  // picks, the base is the checked-out branch.
  const repoPath = useWorktree ? project?.local_path : undefined;
  const [branches, setBranches] = useState<{ repoPath: string; choices: BranchChoices } | null>(null);
  const [picked, setBase] = useState<{ repoPath: string; branch: string } | null>(null);
  const base = picked && picked.repoPath === repoPath ? picked.branch : "";
  useEffect(() => {
    if (!repoPath) return;
    let alive = true;
    listBranches(repoPath)
      .then((list) => alive && setBranches({ repoPath, choices: branchChoices(list) }))
      .catch(() => alive && setBranches({ repoPath, choices: { local: [], remote: [], current: null } }));
    return () => {
      alive = false;
    };
  }, [repoPath]);
  const choices = branches && branches.repoPath === repoPath ? branches.choices : null;
  const chosenBase = base || choices?.current || "";

  const pickPreset = (id: string) => {
    setPresetId(id);
    const next = presets.find((p) => p.id === id);
    setUseWorktree(next?.worktree ?? false);
    setName(worktreeNameFor(id, new Date()));
  };

  const nameValid = !useWorktree || isValidWorktreeName(name);
  const canLaunch = !!preset && !!cwd && nameValid && !pending;

  const launch = async () => {
    if (!preset || !cwd) return;
    setPending(true);
    setError(null);
    try {
      await useAgentsStore.getState().launch({
        preset,
        cwd,
        projectId: folderPath ? null : (project?.id ?? null),
        worktree: useWorktree && project ? { repoPath: project.local_path, name, base: chosenBase || undefined } : undefined,
        // A console in a context folder says which, or two of them would read alike.
        title: title || (folderPath ? `${preset.label} · ${lastSegment(folderPath)}` : undefined),
        repoContext: !!contextCli && repoContext,
        workspaceId,
        agentId: agent?.id,
        agentName: agent?.name,
        model,
        effort,
        initialTask: takesTask ? task : undefined,
        extraFolders: contextCli ? extraFolders : undefined,
        planMode: offersPlanMode && planMode,
        ...(autonomy ? { autonomy } : {}),
      });
      onClose();
    } catch (e) {
      setError(String(e));
    } finally {
      setPending(false);
    }
  };

  return (
    <Modal
      title="agents.newTitle"
      icon={LayoutPanelLeft}
      // The opening task and the command preview make it taller than a laptop screen; without
      // scrolling, the Launch button went off the bottom.
      scroll
      onClose={onClose}
      dismissible={!pending}
      footer={
        <>
          <Button onClick={onClose} disabled={pending}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" icon={Play} pending={pending} disabled={!canLaunch} onClick={() => void launch()}>
            {t("agents.launch")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("agents.preset")}
          <Select
            value={presetId}
            onChange={pickPreset}
            ariaLabel={t("agents.preset")}
            options={presets.map((p) => ({ value: p.id, label: p.command ? `${p.label} — ${p.command}` : p.label }))}
          />
        </label>
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("agents.project")}
          <Select
            value={folderPath ? FOLDER + folderPath : projectId}
            onChange={pickWhere}
            ariaLabel={t("agents.project")}
            placeholder={t("agents.noProject")}
            options={[
              ...projects.map((p) => ({ value: p.id, label: p.name })),
              ...folders.map((path) => ({ value: FOLDER + path, label: t("agents.whereFolder", { path }) })),
            ]}
          />
          {folderPath && <span className="text-badge">{t("agents.whereFolderHint")}</span>}
        </label>
        {contextCli && (
          <div className="flex flex-col gap-1">
            <label className="flex items-center gap-2 text-ui text-[var(--cf-text)]">
              <Checkbox checked={repoContext} onChange={setRepoContext} />
              {t("agents.repoContext")}
            </label>
            <span className="text-badge text-[var(--cf-text-muted)]">
              {t(CONTEXT_HINT[contextCli])}
            </span>
          </div>
        )}
        {offersAgent && (
          <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
            {t("tasks.agent")}
            <Select
              value={agentId}
              onChange={setAgentId}
              ariaLabel={t("tasks.agent")}
              options={[{ value: "", label: t("tasks.agent.none") }, ...agents.map((a) => ({ value: a.id, label: agentLabel(a) }))]}
            />
            <span className="text-badge">{t("tasks.agent.consoleHint")}</span>
          </label>
        )}
        {contextCli && (
          <div className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]" role="group" aria-label={t("agents.extraFolders")}>
            {t("agents.extraFolders")}
            {extraFolders.map((folder) => (
              <div key={folder.path} className="flex items-center gap-2">
                <span className="min-w-0 flex-1 break-all font-mono text-badge text-[var(--cf-text)]">{folder.path}</span>
                <label className="flex shrink-0 items-center gap-1.5 text-badge text-[var(--cf-text)]">
                  <Checkbox
                    checked={folder.writable}
                    onChange={(writable) => setExtraFolders((held) => held.map((f) => (f.path === folder.path ? { ...f, writable } : f)))}
                  />
                  {t("agents.extraFolderWritable")}
                </label>
                <IconButton
                  label="agents.extraFolderRemove"
                  icon={Trash2}
                  onClick={() => setExtraFolders((held) => held.filter((f) => f.path !== folder.path))}
                />
              </div>
            ))}
            <div>
              <Button size="sm" icon={FolderPlus} onClick={() => void addFolder().catch((e: unknown) => setError(String(e)))}>
                {t("settings.contextFolderAdd")}
              </Button>
            </div>
            <span className="text-badge">{t("agents.extraFoldersHint")}</span>
          </div>
        )}
        {contextCli && (
          <div className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]" role="group" aria-label={t("tasks.model")}>
            {t("tasks.modelEffort")}
            <ModelEffortFields
              engine={contextCli}
              model={model}
              effort={effort}
              onModel={(next) => chooseEngine({ model: next })}
              onEffort={(next) => chooseEngine({ effort: next })}
              modelDefault={t("tasks.model.default")}
              effortDefault={t("tasks.effort.default")}
              effortLabel={t("effort.label")}
            />
            <span className="text-badge">{t("tasks.model.consoleHint")}</span>
          </div>
        )}
        {!folderPath && (
          <label className="flex items-center gap-2 text-ui text-[var(--cf-text)]">
            <Checkbox checked={useWorktree} onChange={setUseWorktree} />
            {t("agents.useWorktree")}
          </label>
        )}
        {useWorktree && (
          <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
            {t("agents.worktreeName")}
            <TextField look="dialog" value={name} onChange={(e) => setName(e.target.value)} aria-invalid={!nameValid} />
            <span className={nameValid ? "text-badge" : "text-badge text-[var(--cf-danger)]"}>
              {nameValid ? t("agents.worktreeHint", { branch: `agent/${name}` }) : t("agents.worktreeNameInvalid")}
            </span>
          </label>
        )}
        {useWorktree && (
          <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
            {t("agents.baseBranch")}
            <Select
              value={chosenBase}
              onChange={(value) => repoPath && setBase({ repoPath, branch: value })}
              ariaLabel={t("agents.baseBranch")}
              placeholder={choices ? t("agents.baseBranchHead") : t("agents.loading")}
              options={[
                ...(choices?.local ?? []).map((b) => ({ value: b, label: b === choices?.current ? t("agents.branchCurrent", { branch: b }) : b })),
                ...(choices?.remote ?? []).map((b) => ({ value: b, label: b })),
              ]}
            />
          </label>
        )}
        {offersPlanMode && (
          <div className="flex flex-col gap-1">
            <label className="flex items-center gap-2 text-ui text-[var(--cf-text)]">
              <Checkbox checked={planMode} onChange={setPlanMode} />
              {t("agents.planMode")}
            </label>
            <span className="text-badge text-[var(--cf-text-muted)]">{t("agents.planModeHint")}</span>
          </div>
        )}
        {levels.length > 0 && (
          <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
            {t("agents.autonomy")}
            <Select
              value={autonomy}
              onChange={(value) => setAutonomy(value as Autonomy | "")} // the options below are exactly these values
              ariaLabel={t("agents.autonomy")}
              options={[
                { value: "", label: t("agents.autonomyOwn") },
                ...levels.map((level) => ({ value: level, label: t(`agents.autonomy_${level}`) })),
              ]}
            />
            <span className={autonomy === "free" ? "text-badge text-[var(--cf-warning)]" : "text-badge"}>
              {t(autonomy ? `agents.autonomyHint_${autonomy}` : "agents.autonomyOwnHint")}
            </span>
          </label>
        )}
        {takesTask && (
          <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
            {t("agents.initialTask")}
            <TextArea
              look="dialog"
              value={task}
              onChange={(e) => setTask(e.target.value)}
              rows={3}
              placeholder={t("agents.initialTaskPlaceholder")}
              className="resize-y"
            />
            <span className="text-badge">{t("agents.initialTaskHint")}</span>
          </label>
        )}
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("agents.titleOptional")}
          <TextField look="dialog" value={title} onChange={(e) => setTitle(e.target.value)} placeholder={preset?.label} />
        </label>
        {preset?.command && cwd && (
          <CommandPreview
            cwd={cwd}
            command={preset.command}
            workspaceId={workspaceId}
            withContext={!!contextCli && repoContext}
            model={model}
            effort={effort}
            {...(contextCli ? { extraFolders } : {})}
            planMode={offersPlanMode && planMode}
            autonomy={autonomy}
            task={takesTask ? task : ""}
          />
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
