import { open, save } from "../bridge/dialog";
import { host, invoke } from "../bridge/host";
import { openUrl } from "../bridge/shell";
import type {
  ProjectFetchOnOpen,
  ActivityLogEntry,
  AgentCommandPreview,
  AgentConversation,
  AgentTask,
  AgentContender,
  AgentLaunchTemplate,
  AgentPipeline,
  AgentRace,
  AgentTaskRun,
  AgentTeam,
  AgentTeamPlan,
  AgentTurn,
  AgentWorkReport,
  ArchifyAiKind,
  ArchifyClassDiagram,
  ArchifyDrawn,
  ArchifyRendered,
  ArchifyStaleness,
  ArchifyStatus,
  ArchifySuggestion,
  RequirementTool,
  TerminalSnapshot,
  TerminalStatus,
  Worktree,
  WorktreeSync,
  AdoProject,
  AdoRepo,
  AutoLinkResult,
  BranchInfo,
  ChatConversationSummary,
  CodemapArchifyResult,
  CodemapAskAnswer,
  CodemapFlow,
  CodemapImpact,
  CodemapKind,
  CodemapLang,
  CodemapOverview,
  CodemapStatus,
  CodemapSymbolLookup,
  CodemapSymbolRef,
  CommitFileInfo,
  CommitInfo,
  ConflictFile,
  DbmlAssistMode,
  DbmlConnection,
  DbmlSchemaSnapshot,
  DbApplyResult,
  DbBrowseRequest,
  DbChanges,
  DbConsoleResult,
  DbPage,
  DbSchemaInfo,
  DbTableRef,
  DbmlTablePosition,
  UsageSnapshot,
  NewDbmlConnection,
  FileDiffInfo,
  FileEntry,
  GitIdentity,
  JobHistoryEntry,
  LandOutcome,
  Landing,
  MergeOutcome,
  NewProject,
  PrActionOutcome,
  PrCheck,
  CiFailureAnalysis,
  PrCommentThread,
  PrDecision,
  PrDescriptionDraft,
  PrLinkResolution,
  Project,
  PullRequestSummary,
  RemoteInfo,
  RepoMapDeclHit,
  RepoMapFileDetail,
  RepoMapUsageReport,
  RepoMapView,
  RepoStatusInfo,
  ReviewContext,
  SecretHit,
  StashApplyOutcome,
  StashInfo,
  ReviewRunDetail,
  ReviewRunSummary,
  Workspace,
  WorkspaceAgent,
  WorkspaceMcp,
  ContextFolder,
  FolderContextPreview,
  WorkspaceSkill,
  AgentCliStatus,
  AgentCliUpdateResult,
} from "../../types/domain";
import type { FindingLocation } from "../parseAnalysis";
import { storyUrlParam } from "../storyUrl";

// ---------- app lifecycle ----------

/**
 * Three wrappers below keep their exported signature but no longer reach the backend, because what
 * they do belongs to the process that owns the window. They could be served from the sidecar since the
 * backend and the UI shared a process; here they do not, and there is no reverse-RPC channel from
 * the sidecar to the shell — adding one to open a folder picker would not pay for itself.
 */

export const quitApp = () => host.quit("Settings' Quit button");

/**
 * Marks the wipe and quits. The two halves are split across processes: the sidecar writes the
 * marker (it owns the paths, and startup is what actually deletes anything), and only once that
 * resolves does the app go down. Quitting first would leave the marker unwritten and the reset
 * silently not happening.
 */
export const resetAppData = async () => {
  await invoke<void>("reset_app_data");
  await host.quit("reset_app_data, to let startup do the deleting");
};

// ---------- workspaces / projects ----------

/** Resolves to the chosen directory, or `null` when the user cancels. */
export const pickFolder = async () => {
  const selected = await open({ directory: true });
  return typeof selected === "string" ? selected : null;
};

/**
 * The same picker, opened inside `startPath` — for choosing a folder of a project rather than a
 * project. The native dialog offers "New Folder", so a folder that does not exist yet can be made
 * and chosen in one go. Resolves to the absolute path, or `null` when the user cancels.
 */
export const pickFolderIn = async (startPath: string) => {
  const selected = await open({ directory: true, defaultPath: startPath });
  return typeof selected === "string" ? selected : null;
};

export const defaultCloneDir = () => invoke<string>("default_clone_dir");

export const createWorkspace = (name: string, icon: string, color: string) =>
  invoke<Workspace>("create_workspace", { name, icon, color });

export const listWorkspaces = () => invoke<Workspace[]>("list_workspaces");

export const deleteWorkspace = (id: string) => invoke<void>("delete_workspace", { id });

/** Renames a workspace (WS-009). The sidecar trims and refuses a blank name. */
export const renameWorkspace = (id: string, name: string) =>
  invoke<void>("rename_workspace", { id, name });

export const updateWorkspaceColor = (id: string, color: string) =>
  invoke<void>("update_workspace_color", { id, color });

/** Sets the workspace's commit-identity override; both nulls clear it (WS-008). */
export const updateWorkspaceGitIdentity = (id: string, name: string | null, email: string | null) =>
  invoke<void>("update_workspace_git_identity", { id, name, email });

export const createProject = (input: NewProject) => invoke<Project>("create_project", { input });

export const listProjects = (workspaceId: string) =>
  invoke<Project[]>("list_projects", { workspaceId });

export const getProject = (id: string) => invoke<Project | null>("get_project", { id });

export const deleteProject = (id: string) => invoke<void>("delete_project", { id });

export const moveProjectToWorkspace = (id: string, workspaceId: string) =>
  invoke<void>("move_project_to_workspace", { id, workspaceId });

export const updateProjectColor = (id: string, color: string) =>
  invoke<void>("update_project_color", { id, color });

/** A project's own answer to "fetch when I am opened?"; null gives it back to the setting (GIT-056). */
export const setProjectFetchOnOpen = (id: string, mode: ProjectFetchOnOpen | null) =>
  invoke<void>("set_project_fetch_on_open", { id, mode });

// ---------- git: read ----------

/**
 * Whether a folder is inside a git working tree (GIT-039).
 *
 * The one git command safe to call on a project that may not be a repository — a project is any
 * folder the user picked. Everything else in this section throws without a repository, so this is
 * what `repoStore.setRepoPath` asks before it fires the rest.
 */
export const isGitRepo = (path: string) => invoke<boolean>("is_git_repo", { path });

export const getStatus = (repoPath: string) => invoke<RepoStatusInfo>("get_status", { repoPath });

export const listCommits = (repoPath: string, allRefs: boolean, limit: number) =>
  invoke<CommitInfo[]>("list_commits", { repoPath, allRefs, limit });

export const listUnpushedCommits = (repoPath: string) =>
  invoke<CommitInfo[]>("list_unpushed_commits", { repoPath });

export const listBranches = (repoPath: string) => invoke<BranchInfo[]>("list_branches", { repoPath });

export const listStashes = (repoPath: string) => invoke<StashInfo[]>("list_stashes", { repoPath });

export const getWorkingDiff = (repoPath: string) =>
  invoke<FileDiffInfo[]>("get_working_diff", { repoPath });

export const getStagedDiff = (repoPath: string) =>
  invoke<FileDiffInfo[]>("get_staged_diff", { repoPath });

export const getCommitDiff = (repoPath: string, oid: string) =>
  invoke<FileDiffInfo[]>("get_commit_diff", { repoPath, oid });

export const listCommitFiles = (repoPath: string, oid: string) =>
  invoke<CommitFileInfo[]>("list_commit_files", { repoPath, oid });

/** `oldPath` is what keeps a renamed file from arriving as a wholly-new one — see GIT-035. */
export const getCommitFileDiff = (repoPath: string, oid: string, filePath: string, oldPath: string | null) =>
  invoke<FileDiffInfo[]>("get_commit_file_diff", { repoPath, oid, filePath, oldPath });

// ---------- git: branches ----------

export const createBranch = (repoPath: string, name: string, startPoint?: string) =>
  invoke<void>("create_branch", { repoPath, name, startPoint: startPoint ?? null });

export const deleteBranch = (repoPath: string, name: string, isRemote: boolean) =>
  invoke<void>("delete_branch", { repoPath, name, isRemote });

export const checkoutLocalBranch = (repoPath: string, name: string) =>
  invoke<void>("checkout_local_branch", { repoPath, name });

export const checkoutDetached = (repoPath: string, refname: string) =>
  invoke<void>("checkout_detached", { repoPath, refname });

export const checkoutRemoteTracking = (repoPath: string, remoteBranch: string) =>
  invoke<string>("checkout_remote_tracking", { repoPath, remoteBranch });

export const resetToCommit = (repoPath: string, oid: string, mode: "soft" | "mixed" | "hard") =>
  invoke<void>("reset_to_commit", { repoPath, oid, mode });

// ---------- git: stash ----------

export const stashSave = (repoPath: string, message: string | undefined, includeUntracked: boolean) =>
  invoke<void>("stash_save", { repoPath, message: message ?? null, includeUntracked });

/** Both answer with a `StashApplyOutcome`: a conflicting apply is an outcome, not an error (GIT-015). */
export const stashApply = (repoPath: string, index: number) =>
  invoke<StashApplyOutcome>("stash_apply", { repoPath, index });

export const stashPop = (repoPath: string, index: number) =>
  invoke<StashApplyOutcome>("stash_pop", { repoPath, index });

export const stashDrop = (repoPath: string, index: number) =>
  invoke<void>("stash_drop", { repoPath, index });

export const renameStash = (repoPath: string, index: number, newMessage: string) =>
  invoke<void>("rename_stash", { repoPath, index, newMessage });

// ---------- git: staging / commit ----------

export const stageFile = (repoPath: string, filePath: string) =>
  invoke<void>("stage_file", { repoPath, filePath });

export const stageAll = (repoPath: string) => invoke<void>("stage_all", { repoPath });

export const unstageFile = (repoPath: string, filePath: string) =>
  invoke<void>("unstage_file", { repoPath, filePath });

export const unstageAll = (repoPath: string) => invoke<void>("unstage_all", { repoPath });

export const discardFileChanges = (repoPath: string, filePath: string) =>
  invoke<void>("discard_file_changes", { repoPath, filePath });

/** Reverts every unstaged change and deletes every untracked file. Staged content survives. */
export const discardAllChanges = (repoPath: string) => invoke<void>("discard_all_changes", { repoPath });

// A folder's files or a multi-selection in one call (GIT-040/041). Real paths only: a rename's
// "old → new" display string goes through `pathspecsOf` first.

export const stagePaths = (repoPath: string, paths: readonly string[]) =>
  invoke<void>("stage_paths", { repoPath, paths });

export const unstagePaths = (repoPath: string, paths: readonly string[]) =>
  invoke<void>("unstage_paths", { repoPath, paths });

/** Same rules as `discardAllChanges`, limited to `paths`: staged and conflicted files survive. */
export const discardPaths = (repoPath: string, paths: readonly string[]) =>
  invoke<void>("discard_paths", { repoPath, paths });

export const commitChanges = (
  repoPath: string,
  message: string,
  authorName?: string,
  authorEmail?: string,
) =>
  invoke<string>("commit", {
    repoPath,
    message,
    authorName: authorName ?? null,
    authorEmail: authorEmail ?? null,
  });

/** Scans the staged diff for hardcoded credentials. Empty array = clean. */
export const scanStagedSecrets = (repoPath: string) =>
  invoke<SecretHit[]>("scan_staged_secrets", { repoPath });

// ---------- git: remotes ----------

export const listRemotes = (repoPath: string) => invoke<RemoteInfo[]>("list_remotes", { repoPath });

export const setRemoteUrl = (repoPath: string, name: string, url: string) =>
  invoke<void>("set_remote_url", { repoPath, name, url });

// ---------- git: identity ----------

export const getGitIdentity = () => invoke<GitIdentity>("get_git_identity");

export const setGitIdentity = (name: string, email: string) =>
  invoke<void>("set_git_identity", { name, email });

// ---------- git: merge / conflicts ----------

export const mergeBranch = (repoPath: string, branchName: string) =>
  invoke<MergeOutcome>("merge_branch", { repoPath, branchName });

export const isMerging = (repoPath: string) => invoke<boolean>("is_merging", { repoPath });

export const listConflicts = (repoPath: string) => invoke<ConflictFile[]>("list_conflicts", { repoPath });

export const resolveConflictSide = (repoPath: string, relPath: string, side: "ours" | "theirs") =>
  invoke<void>("resolve_conflict_side", { repoPath, relPath, side });

export const markConflictResolved = (repoPath: string, relPath: string) =>
  invoke<void>("mark_conflict_resolved", { repoPath, relPath });

/** Proposes an AI-merged version of a conflicted file. Returns the resolved content (no markers). */
export const resolveConflictWithAi = (repoPath: string, relPath: string, runId?: string) =>
  invoke<string>("resolve_conflict_with_ai", { repoPath, relPath, runId });

export const completeMerge = (repoPath: string, message: string) =>
  invoke<string>("complete_merge", { repoPath, message });

export const abortMerge = (repoPath: string) => invoke<void>("abort_merge", { repoPath });

// ---------- git: worktrees for agents (GIT-050..052) ----------

/** A worktree on a new `agent/<name>` branch, under CoraFlow's own directory. */
export const worktreeAdd = (repoPath: string, name: string, base?: string) =>
  invoke<Worktree>("worktree_add", { repoPath, name, base: base ?? "" });

/**
 * Keeps a console's worktree up with the branch it was made from (AGT-041): a fast-forward when
 * its branch has no commits of its own, otherwise only a report. `base` is the one the console
 * saved, for a worktree made before the base was recorded in git.
 */
export const worktreeSync = (path: string, base?: string | null, checkOnly = false) =>
  invoke<WorktreeSync>("worktree_sync", { repoPath: path, base: base ?? "", checkOnly });

/** The repository's worktrees, its own checkout first. */
/** Ahead/behind are counted against `against` (a local branch), or the checkout's HEAD. */
export const worktreeList = (repoPath: string, against?: string) =>
  invoke<Worktree[]>("worktree_list", { repoPath, against: against ?? "" });

/** Merges an agent's branch into any local branch; the user's checkout is only touched when
 * `target` is the branch it has checked out (GIT-053). */
export const worktreeMerge = (repoPath: string, branch: string, target: string) =>
  invoke<MergeOutcome>("worktree_merge", { repoPath, branch, target });

/** Brings everything a worktree holds, committed or not, into the checkout of `target` as
 * uncommitted changes, then removes the worktree and its agent branch (GIT-057). Nothing is
 * committed; a conflict is left in the checkout's index for the conflict panel. */
export const worktreeLand = (repoPath: string, path: string, target: string) =>
  invoke<LandOutcome>("worktree_land", { repoPath, path, target });

/** Whether the conflicts a checkout holds were left by a landing, and from which branch (GIT-057):
 * conflicts with no merge in progress are otherwise a stash's, and are discarded as such. */
export const landedConflicts = (repoPath: string) => invoke<Landing>("landed_conflicts", { repoPath });

/** Refused for uncommitted work unless `force`; only an `agent/` branch is ever deleted. */
export const worktreeRemove = (repoPath: string, path: string, opts: { force: boolean; deleteBranch: boolean }) =>
  invoke<void>("worktree_remove", { repoPath, path, force: opts.force, deleteBranch: opts.deleteBranch });

// ---------- terminal ----------

export const openTerminal = (cwd: string) => invoke<string>("open_terminal", { cwd });

export const writeTerminal = (id: string, data: string) => invoke<void>("write_terminal", { id, data });

export const resizeTerminal = (id: string, cols: number, rows: number) =>
  invoke<void>("resize_terminal", { id, cols, rows });

export const closeTerminal = (id: string) => invoke<void>("close_terminal", { id });

export interface OpenAgentTerminalOptions {
  cwd: string;
  /** Typed into the shell as its first line; omitted for a plain shell. */
  command?: string;
  /** What `command` is first told; Go hands it over through a file, never typed (AGT-034). */
  task?: string;
  shellIntegration: boolean;
  cols?: number;
  rows?: number;
  /** Hand a `claude`/`codex` command the code map and the workspace's MCP servers (AGT-018). */
  repoContext?: boolean;
  workspaceId?: string | null;
  /** The workspace's agent the console works as; its prompt joins the instructions (AGT-031). */
  agentId?: string | null;
  /** The model and the effort a `claude`/`codex` command is started on; "" for its own (AGT-036). */
  model?: string;
  effort?: string;
  /** The conversation the console was last in: a `claude --continue` resumes that one by id (AGT-043). */
  resumeSession?: string;
  /** Folders of the console's own, handed over beside the workspace's (AGT-044). */
  extraFolders?: readonly { path: string; writable: boolean }[];
  /** Start its agent in plan mode, for a command that has a flag for it (AGT-046). */
  planMode?: boolean;
  /** How much its agent may do without asking (AGT-048); absent for the person's own configuration. */
  autonomy?: string;
}

/** A session that runs a command, with the shell integration on request (AGT-006). */
export const openAgentTerminal = (opts: OpenAgentTerminalOptions) =>
  invoke<string>("open_agent_terminal", {
    cwd: opts.cwd,
    command: opts.command ?? "",
    task: opts.task ?? "",
    shell_integration: opts.shellIntegration,
    cols: opts.cols ?? 0,
    rows: opts.rows ?? 0,
    repo_context: opts.repoContext ?? false,
    workspace_id: opts.workspaceId ?? "",
    agent_id: opts.agentId ?? "",
    model: opts.model ?? "",
    effort: opts.effort ?? "",
    resume_session: opts.resumeSession ?? "",
    extra_folders: opts.extraFolders ?? [],
    plan_mode: opts.planMode ?? false,
    autonomy: opts.autonomy ?? "",
  });

/**
 * What launching `command` in `cwd` with the workspace's context would type and hand it (AGT-020),
 * on the model and effort chosen for it (AGT-036).
 */
export const planAgentCommand = (
  cwd: string,
  command: string,
  workspaceId: string | null,
  /** `repoContext: false` previews the command on its model and effort alone, with nothing of the workspace's. */
  {
    model = "",
    effort = "",
    repoContext = true,
    extraFolders = [],
    planMode = false,
    autonomy = "",
  }: {
    model?: string;
    effort?: string;
    repoContext?: boolean;
    extraFolders?: readonly { path: string; writable: boolean }[];
    planMode?: boolean;
    autonomy?: string;
  } = {},
) =>
  invoke<AgentCommandPreview>("plan_agent_command", {
    cwd,
    command,
    workspace_id: workspaceId ?? "",
    model,
    effort,
    repo_context: repoContext,
    extra_folders: extraFolders,
    plan_mode: planMode,
    autonomy,
  });

/** A folder's past Claude conversations, the latest first (AGT-051). */
export const listAgentConversations = (cwd: string) => invoke<AgentConversation[]>("list_agent_conversations", { cwd });

/** Keeps a pasted image in an agent console's folder, and answers its path (AGT-052). */
export const saveAgentAttachment = (id: string, data: string, ext: string) =>
  invoke<string>("save_agent_attachment", { id, data, ext });

/**
 * Runs the project's verification command in the worktree of `branch` and reads its changes
 * against `target` for removed, skipped or silenced checks (AGT-023). Can take minutes.
 */
export const checkAgentWork = (repoPath: string, branch: string, target: string, projectId: string | null) =>
  invoke<AgentWorkReport>("check_agent_work", { repoPath, branch, target, projectId: projectId ?? "" });

/**
 * What a checkout looked like as each turn of the agent in it began, newest first (AGT-027). Each
 * carries the paths that going back to it would change right now.
 */
export const listAgentTurns = (repoPath: string) => invoke<AgentTurn[]>("list_agent_turns", { repoPath });

/**
 * Puts files back as they were when a turn began: the named paths, or every path that differs when
 * none is named. Returns what it wrote. Nothing is committed, reset or checked out.
 */
export const restoreAgentTurn = (repoPath: string, turnId: string, paths: string[] = []) =>
  invoke<string[]>("restore_agent_turn", { repoPath, turnId, paths });

/** A workspace's agent tasks, oldest first (TASK-002). */
export const listAgentTasks = (workspaceId: string) => invoke<AgentTask[]>("list_agent_tasks", { workspaceId });

/** Creates a task when its id is "", replaces it otherwise; answers the row as stored. */
export const saveAgentTask = (task: AgentTask) => invoke<AgentTask>("save_agent_task", { task });

export const deleteAgentTask = (id: string) => invoke<void>("delete_agent_task", { id });

/** What one unattended turn is asked (TASK-005). */
export interface AgentTaskRunRequest {
  task_id: string;
  /** A worktree of its own; only read on the task's first turn. */
  worktree: boolean;
  /** What to tell the agent on a turn after the first. */
  message: string;
  /** "" for the engine fixes are routed to. */
  provider: string;
  model: string;
  /** The reasoning effort asked for; "" for the engine's own default (TASK-034). */
  effort: string;
  /**
   * A pipeline's id runs the task through its steps, always in a worktree (TASK-009). "" is one
   * turn — or, on a task whose pipeline halted, going on with it where it stopped.
   */
  pipeline: string;
  /** The workspace's agent a single turn works as, by its id; "" is nobody in particular (TASK-026). */
  agent: string;
  /** Starts a pipeline that stops after each plan for the person to approve it (TASK-028). */
  approve_plan: boolean;
  /** On a run halted for its plan: the plan stands, go on with the step after it (TASK-028). */
  approve: boolean;
}

/** The pipelines a workspace's tasks can be run through: the built-in ones, then its own (TASK-009, TASK-017). */
export const listAgentPipelines = (workspaceId: string) => invoke<AgentPipeline[]>("list_agent_pipelines", { workspaceId });

/** Creates a workspace's pipeline when its id is "" and replaces it otherwise; answers it as stored (TASK-017). */
export const saveAgentPipeline = (workspaceId: string, pipeline: AgentPipeline) =>
  invoke<AgentPipeline>("save_agent_pipeline", { workspaceId, pipeline });

export const deleteAgentPipeline = (workspaceId: string, id: string) => invoke<null>("delete_agent_pipeline", { workspaceId, id });

/** A workspace's launch templates, oldest first (TASK-033). */
export const listAgentLaunchTemplates = (workspaceId: string) =>
  invoke<AgentLaunchTemplate[]>("list_agent_launch_templates", { workspaceId });

/** Creates when `id` is "", replaces otherwise; answers the template as stored. */
export const saveAgentLaunchTemplate = (workspaceId: string, template: AgentLaunchTemplate) =>
  invoke<AgentLaunchTemplate>("save_agent_launch_template", { workspaceId, template });

export const deleteAgentLaunchTemplate = (workspaceId: string, id: string) =>
  invoke<null>("delete_agent_launch_template", { workspaceId, id });

/**
 * Turns a task into the first contender of a race and starts them all, each in a worktree of its
 * own (TASK-012). Answers the contenders; rejects when one of them could not be started.
 */
export const startAgentRace = (request: { task_id: string; contenders: AgentContender[]; pipeline: string }) =>
  invoke<AgentTask[]>("start_agent_race", { request });

/** The last comparison made of a race; null when none was. */
export const getAgentRace = (groupId: string) => invoke<AgentRace | null>("get_agent_race", { groupId });

/** Measures a race's contenders and waits for the judge's ranking (TASK-013). */
export const compareAgentRace = (groupId: string) => invoke<AgentRace>("compare_agent_race", { groupId });

/** Ends a race in favour of one contender: the others' worktrees and tasks are discarded. */
export const keepAgentRaceContender = (taskId: string) => invoke<AgentTask>("keep_agent_race_contender", { taskId });

/**
 * Makes a task a team's: a lead plans it and its parts are worked on as a graph (TASK-014). On a
 * team that halted it goes on with the parts that did not get in. Stopped with `stopAgentTaskRun`.
 */
export const startAgentTeam = (request: {
  task_id: string;
  pipeline: string;
  review_plan: boolean;
  /** What its lead and parts work on where their own agent names none (TASK-034); `provider` is whose `model` is. */
  provider: string;
  model: string;
  effort: string;
}) =>
  invoke<AgentTask>("start_agent_team", { request });

/** Replaces the plan of a team that waits for it to be reviewed; answers the team (TASK-018). */
export const saveAgentTeamPlan = (groupId: string, plan: AgentTeamPlan) => invoke<AgentTeam>("save_agent_team_plan", { groupId, plan });

/** A team's plan and where each part stands; null for a group that is not a team. */
export const getAgentTeam = (groupId: string) => invoke<AgentTeam | null>("get_agent_team", { groupId });

/** Begins an unattended turn and answers the task as it now stands; the turn outlives the call. */
export const startAgentTaskRun = (request: AgentTaskRunRequest) => invoke<AgentTask>("start_agent_task_run", { request });

/** Ends what is running for a task. Not an error when nothing is. */
export const stopAgentTaskRun = (taskId: string) => invoke<void>("stop_agent_task_run", { taskId });

/** A task's unattended turns, oldest first. */
export const listAgentTaskRuns = (taskId: string) => invoke<AgentTaskRun[]>("list_agent_task_runs", { taskId });

/** What a task's worktree holds that the commit it was made from does not, uncommitted edits included (TASK-024). */
export const worktreeChangesSince = (repoPath: string, commit: string) =>
  invoke<FileDiffInfo[]>("worktree_changes_since", { repoPath, commit });

/** A task's work as one commit of `paths` under `message`; what is left out stays uncommitted (TASK-025). */
export const deliverAgentTask = (taskId: string, message: string, paths: string[]) =>
  invoke<AgentTask>("deliver_agent_task", { taskId, message, paths });

/** What merging an agent's branch into `target` would bring in (GIT-054). */
export const worktreeDiff = (repoPath: string, branch: string, target: string) =>
  invoke<FileDiffInfo[]>("worktree_diff", { repoPath, branch, target });

/** What a session has printed, to rebuild a pane that was unmounted (AGT-002). */
export const terminalSnapshot = (id: string) => invoke<TerminalSnapshot>("terminal_snapshot", { id });
/** The pane drew the batch starting at `offset`; -1 when it unmounts (AGT-007, flow control). */
export const terminalAck = (id: string, offset: number) => invoke<void>("terminal_ack", { id, offset });

/** Every session still running in Go, oldest first. */
export const listTerminals = () => invoke<TerminalStatus[]>("list_terminals");

// ---------- git: remote (streamed) ----------

export const gitClone = (url: string, dest: string) => invoke<void>("git_clone", { url, dest });

export const gitFetch = (repoPath: string, remoteName?: string) =>
  invoke<void>("git_fetch", { repoPath, remoteName: remoteName ?? null });

/** A fetch nobody asked for (GIT-056): from `origin`, and failing rather than asking to sign in. */
export const gitFetchUnattended = (repoPath: string) => invoke<void>("git_fetch", { repoPath, unattended: true });

/** When the repository last heard from a remote — its last fetch, or its clone; null for neither. */
export const gitLastFetch = (repoPath: string) => invoke<{ at: string | null }>("git_last_fetch", { repoPath });

export const gitPull = (repoPath: string) => invoke<void>("git_pull", { repoPath });

export const gitPush = (repoPath: string, setUpstream: boolean) =>
  invoke<void>("git_push", { repoPath, setUpstream });

// ---------- settings ----------

export const getSetting = (key: string) => invoke<string | null>("get_setting", { key });

export const setSetting = (key: string, value: string) => invoke<void>("set_setting", { key, value });

/** Models the given provider's CLI reports as available (e.g. `opencode models`). Empty for
 * providers whose CLI has no listing command — the caller falls back to a curated list. */
export const listAiModels = (provider: string) => invoke<string[]>("list_ai_models", { provider });

// AI provider API keys live in the OS keyring. There's deliberately no "get" — the key is only
// read backend-side when building a request, so the UI can only ask whether one is set.
export const setAiApiKey = (provider: string, key: string) =>
  invoke<void>("set_ai_api_key", { provider, key });

export const hasAiApiKey = (provider: string) => invoke<boolean>("has_ai_api_key", { provider });

export const deleteAiApiKey = (provider: string) => invoke<void>("delete_ai_api_key", { provider });

/**
 * Opens an http(s) link in the default browser — e.g. a provider's billing page from its own error
 * message.
 *
 * Keeps its exported signature but no longer reaches the backend, for the reason `quitApp` and
 * `resetAppData` above don't: opening a window belongs to the process that owns one, and the shell
 * already rejects anything that isn't http or https. Routing it through the sidecar would mean a
 * second scheme gate and a background process spawning GUI applications.
 */
export const openExternalUrl = (url: string) => openUrl(url);

export interface ProviderStatus {
  available: boolean;
  /** Resolved path/endpoint when available; the missing binary name or connection error when not. */
  detail: string;
  /** What was actually checked — the configured binary path or endpoint. */
  binary: string;
  /** `"missing"` when the CLI is installed and no sign-in of its was found on this machine; ""
   * otherwise. A hint beside `available`, never a reason to refuse a run. */
  session: string;
}

/** Whether a provider's CLI is installed (or Ollama's endpoint answers), for the Settings badge. */
export const checkAiProvider = (provider: string) =>
  invoke<ProviderStatus>("check_ai_provider", { provider });

// ---------- workspace prompts (review standard, PR description) ----------

/** `kind` is "review_standard" | "pr_description" — provider-independent, per-workspace. */
export const getWorkspacePrompt = (workspaceId: string, kind: string) =>
  invoke<string>("get_workspace_prompt", { workspaceId, kind });

export const setWorkspacePrompt = (workspaceId: string, kind: string, content: string) =>
  invoke<void>("set_workspace_prompt", { workspaceId, kind, content });

export const defaultWorkspacePrompt = (kind: string) =>
  invoke<string>("default_workspace_prompt", { kind });

// ---------- SDD/Harness agents ----------

export const listWorkspaceAgents = (workspaceId: string) =>
  invoke<WorkspaceAgent[]>("list_workspace_agents", { workspaceId });

export const upsertWorkspaceAgent = (
  id: string | undefined,
  workspaceId: string,
  name: string,
  role: string,
  provider: string,
  model: string,
  prompt: string,
  enabled: boolean,
  /** The reasoning effort its turns ask for; "" for the engine's own default (TASK-034). */
  effort = "",
) =>
  invoke<WorkspaceAgent>("upsert_workspace_agent", {
    id: id ?? null,
    workspaceId,
    name,
    role,
    provider,
    model,
    effort,
    prompt,
    enabled,
  });

export const deleteWorkspaceAgent = (id: string) => invoke<void>("delete_workspace_agent", { id });

/**
 * Gives the workspace an agent for each built-in role it has nobody for (TASK-036), and answers its
 * agents as they then are. Asked again it adds nothing.
 */
export const seedWorkspaceAgents = (workspaceId: string) =>
  invoke<WorkspaceAgent[]>("seed_workspace_agents", { workspaceId });

// ---------- review memory (review_runs) ----------

export const listReviewRuns = (workspaceId: string) =>
  invoke<ReviewRunSummary[]>("list_review_runs", { workspaceId });

export const getReviewRun = (id: string) => invoke<ReviewRunDetail | null>("get_review_run", { id });

/** The change a saved review judged, read from the project's clone (REVIEW-049). `null` when the
 * run cannot say what it looked at — it is gone, or older than the version that records it. */
export const getReviewRunDiff = (id: string) => invoke<FileDiffInfo[] | null>("get_review_run_diff", { id });

/** Why a review is confirmed before it runs (REVIEW-052). */
export type ReviewNotice = "nothing_to_review" | "docs_only" | "large" | "draft" | "closed";

/** How a pull request would be reviewed, without reviewing it (REVIEW-052). */
export interface ReviewPreview {
  files: number;
  reviewable_files: number;
  /** Added and removed lines of the reviewable files. */
  lines: number;
  /** The split among reviewers; empty when one reads the change whole. */
  parts: { label: string; files: string[] }[];
  /** A reviewer reads across the parts, which needs the repository's index. */
  cross_file: boolean;
  /** An estimate of the model calls. */
  calls: number;
  notices: ReviewNotice[];
  /** The pull request has not moved since its last review: running again calls no model. */
  unchanged: boolean;
}

export const previewPrReview = (projectId: string, prId: number, level: string) =>
  invoke<ReviewPreview>("preview_pr_review", { projectId, prId, level });

/** `estado` is "falso_positivo" | "ignorado" to mark, or "abierto" to clear the mark. */
export const markReviewFinding = (runId: string, findingId: string, estado: string, motivo?: string) =>
  invoke<void>("mark_review_finding", { runId, findingId, estado, motivo: motivo ?? null });

export const deleteReviewRun = (id: string) => invoke<void>("delete_review_run", { id });

export const deleteReviewRunsForPr = (projectId: string, prId: number) =>
  invoke<void>("delete_review_runs_for_pr", { projectId, prId });

export const purgeWorkspaceReviewRuns = (workspaceId: string) =>
  invoke<void>("purge_workspace_review_runs", { workspaceId });

/** Exports one run (by `id`) or all of the workspace's runs (`id` undefined) to `destDir`.
 * Returns how many runs were written. */
export const exportReviewRuns = (workspaceId: string, id: string | undefined, destDir: string) =>
  invoke<number>("export_review_runs", { workspaceId, id: id ?? null, destDir });

export const listReviewContexts = (workspaceId: string) =>
  invoke<ReviewContext[]>("list_review_contexts", { workspaceId });

export const upsertReviewContext = (
  id: string | undefined,
  workspaceId: string,
  name: string,
  content: string,
  enabled: boolean,
  /**
   * Where it is read from when it is not its own text (REVIEW-056), and the one project it is for
   * (REVIEW-057) — "" being every review of the workspace.
   */
  source: { folderId: string; patterns: string; projectId?: string } = { folderId: "", patterns: "" },
) =>
  invoke<ReviewContext>("upsert_review_context", {
    id: id ?? null,
    workspaceId,
    name,
    content,
    enabled,
    folderId: source.folderId,
    patterns: source.patterns,
    projectId: source.projectId ?? "",
  });

/** What a review context would read from a context folder with these patterns (REVIEW-056). */
export const previewFolderContext = (folderId: string, patterns: string) =>
  invoke<FolderContextPreview>("preview_folder_context", { folderId, patterns });

export const deleteReviewContext = (id: string) => invoke<void>("delete_review_context", { id });

// ---------- workspace skills ----------

export const listWorkspaceSkills = (workspaceId: string) =>
  invoke<WorkspaceSkill[]>("list_workspace_skills", { workspaceId });

export const installWorkspaceSkill = (workspaceId: string, sourceRepo: string, skillName: string) =>
  invoke<WorkspaceSkill>("install_workspace_skill", { workspaceId, sourceRepo, skillName });

export const removeWorkspaceSkill = (id: string) => invoke<void>("remove_workspace_skill", { id });

export const setWorkspaceSkillEnabled = (id: string, enabled: boolean) =>
  invoke<void>("set_workspace_skill_enabled", { id, enabled });

export const createCustomSkill = (workspaceId: string, name: string, skillMd: string) =>
  invoke<WorkspaceSkill>("create_custom_skill", { workspaceId, name, skillMd });

export const importSkillFromFolder = (workspaceId: string, srcDir: string) =>
  invoke<WorkspaceSkill>("import_skill_from_folder", { workspaceId, srcDir });

export const listSkillFiles = (workspaceId: string, skillName: string) =>
  invoke<string[]>("list_skill_files", { workspaceId, skillName });

export const readSkillFile = (workspaceId: string, skillName: string, relPath: string) =>
  invoke<string>("read_skill_file", { workspaceId, skillName, relPath });

export const writeSkillFile = (workspaceId: string, skillName: string, relPath: string, content: string) =>
  invoke<void>("write_skill_file", { workspaceId, skillName, relPath, content });

export const deleteSkillFile = (workspaceId: string, skillName: string, relPath: string) =>
  invoke<void>("delete_skill_file", { workspaceId, skillName, relPath });

// ---------- workspace MCP servers ----------

export const listWorkspaceMcps = (workspaceId: string) =>
  invoke<WorkspaceMcp[]>("list_workspace_mcps", { workspaceId });

export const upsertWorkspaceMcp = (
  id: string | undefined,
  workspaceId: string,
  name: string,
  command: string,
  args: string,
  env: string,
  enabled: boolean,
) =>
  invoke<WorkspaceMcp>("upsert_workspace_mcp", {
    id: id ?? null,
    workspaceId,
    name,
    command,
    args,
    env,
    enabled,
  });

export const deleteWorkspaceMcp = (id: string) => invoke<void>("delete_workspace_mcp", { id });

// ---------- workspace context folders (WS-012) ----------

export const listContextFolders = (workspaceId: string) =>
  invoke<ContextFolder[]>("list_context_folders", { workspaceId });

/** Saves a context folder; `id` undefined creates one. Rejects with why a folder cannot be one. */
export const upsertContextFolder = (
  id: string | undefined,
  folder: Pick<ContextFolder, "workspace_id" | "path" | "purpose" | "writable" | "closing_only" | "enabled">,
) =>
  invoke<ContextFolder>("upsert_context_folder", {
    id: id ?? null,
    workspaceId: folder.workspace_id,
    path: folder.path,
    purpose: folder.purpose,
    writable: folder.writable,
    closingOnly: folder.closing_only,
    enabled: folder.enabled,
  });

export const deleteContextFolder = (id: string) => invoke<void>("delete_context_folder", { id });

/** What `export_workspace_config` wrote, and where (WS-014). */
export interface WorkspaceConfigExported {
  path: string;
  agents: number;
  pipelines: number;
  context_folders: number;
  skills: number;
}

/** What an import did (WS-014); `skipped` is what the file asked for and this machine could not take. */
export interface WorkspaceConfigReport {
  prompts: string[];
  agents_created: number;
  agents_updated: number;
  pipelines_created: number;
  pipelines_updated: number;
  folders_created: number;
  folders_updated: number;
  skills_installed: string[];
  skipped: { kind: "agent" | "pipeline" | "context_folder" | "skill"; name: string; reason: string }[];
}

/** Writes what a workspace's agents are told and allowed to the file at `path`, a full one. */
export const exportWorkspaceConfig = (workspaceId: string, path: string) =>
  invoke<WorkspaceConfigExported>("export_workspace_config", { workspaceId, path });

/** Applies the file at `path` to a workspace: it adds and replaces, and never removes. */
export const importWorkspaceConfig = (workspaceId: string, path: string) =>
  invoke<WorkspaceConfigReport>("import_workspace_config", { workspaceId, path });

// ---------- secrets ----------

// No wrapper here reads a secret back, and none may be added. The sidecar has no command that
// returns one: `set`/`has`/`delete` is the whole surface for all three credential families
// (DIVERGENCE-SEC-d). A renderer that cannot ask for a token cannot leak one.

export const setAdoPat = (org: string, pat: string) => invoke<void>("set_ado_pat", { org, pat });

export const hasAdoPat = (org: string) => invoke<boolean>("has_ado_pat", { org });

export const deleteAdoPat = (org: string) => invoke<void>("delete_ado_pat", { org });
// Moves the token to the new name inside the keychain; the renderer never sees it (SEC-016).
export const renameAdoPat = (from: string, to: string) => invoke<void>("rename_ado_pat", { from, to });

export const setGithubToken = (host: string, token: string) =>
  invoke<void>("set_github_token", { host, token });

export const hasGithubToken = (host: string) => invoke<boolean>("has_github_token", { host });

export const deleteGithubToken = (host: string) => invoke<void>("delete_github_token", { host });

/** Validates the token saved for `host`, returning the login it authenticates as. */
export const githubAuthenticatedUser = (host: string) =>
  invoke<string>("github_authenticated_user", { host });

// ---------- claude ----------

export const generateCommitMessage = (diff: string, runId?: string) =>
  invoke<string>("generate_commit_message", { diff, runId });

/** Stops a run by the id it was started with. Resolves `false` when it had already finished. */
export const cancelAiRun = (runId: string) => invoke<boolean>("cancel_ai_run", { runId });

export interface AiCheckpoint {
  id: string;
  /** Stable action key (`chat`, `fix-finding`, …) — translated in the UI, not here. */
  kind: string;
  /** Unix seconds. */
  created_at: number;
  /** Files that differ from the snapshot right now — exactly what restoring would put back. */
  changed_paths: string[];
}

export const listAiCheckpoints = (repoPath: string) =>
  invoke<AiCheckpoint[]>("list_ai_checkpoints", { repoPath });

/** Restores the checkpoint's files. Returns the paths that were put back. */
export const restoreAiCheckpoint = (repoPath: string, checkpointId: string) =>
  invoke<string[]>("restore_ai_checkpoint", { repoPath, checkpointId });

export const deleteAiCheckpoint = (repoPath: string, checkpointId: string) =>
  invoke<void>("delete_ai_checkpoint", { repoPath, checkpointId });

export const defaultCommitTemplate = () => invoke<string>("default_commit_template");

export const defaultAnalyzeTemplate = () => invoke<string>("default_analyze_template");

export const defaultPrDescriptionTemplate = () => invoke<string>("default_pr_description_template");

export const defaultResolveConflictTemplate = () => invoke<string>("default_resolve_conflict_template");

/**
 * Reviews local changes (STORY-005): what is not committed yet, or everything the branch
 * contributes over `baseRef`. `storyUrl` is the user story the person attached, read by the backend
 * and handed to the model (STORY-004); blank sends none.
 *
 * Returns the review markdown, which is what `jobsStore` keeps.
 */
export const reviewChanges = (args: {
  projectId: string;
  jobId: string;
  branch: string;
  scope: "working" | "branch";
  baseRef: string;
  storyUrl: string;
  agent?: ChatAgentOverride | null;
}) =>
  invoke<string>("review_changes", {
    projectId: args.projectId,
    jobId: args.jobId,
    branch: args.branch,
    scope: args.scope,
    baseRef: args.baseRef,
    storyUrl: storyUrlParam(args.storyUrl),
    agentProvider: args.agent?.provider ?? null,
    agentModel: args.agent?.model ?? null,
    agentPrompt: args.agent?.prompt ?? null,
  });

/**
 * Has the AI review what an agent changed in its worktree over `target` (AGT-025): the analysis of
 * local changes, pointed at the agent's checkout. Returns the review markdown; nothing is stored.
 * `runId` streams the run on `ai:output` and makes it stoppable with `cancel_ai_run`.
 */
export const reviewAgentWork = (args: {
  repoPath: string;
  branch: string;
  target: string;
  projectId: string;
  runId: string;
  storyUrl: string;
}) => invoke<string>("review_agent_work", { ...args, storyUrl: storyUrlParam(args.storyUrl) });

export const resolveFindingWithAi = (projectId: string, findingPrompt: string, runId?: string) =>
  invoke<string>("resolve_finding_with_ai", { projectId, findingPrompt, runId });

/** How the project's own command judged a fix (AI-062). */
export interface FixVerification {
  command: string;
  passed: boolean;
  /** The first attempt failed the command and the engine was given one turn to correct it. */
  repaired: boolean;
  /** The end of the command's last output; empty when it passed. */
  output: string;
}

/** What a fix made in a worktree came to (AI-062). */
export interface WorktreeFix {
  text: string;
  /** Both empty when the engine changed nothing and the worktree was removed. */
  branch: string;
  path: string;
  /** False with a `path`: the commit failed and the change is still there; `commit_error` says why. */
  committed: boolean;
  commit_error: string;
  /** `null` when the project has no verification command. */
  verification: FixVerification | null;
}

/** "Fix with AI" in a worktree of `branch`: the working tree is never written to. */
export const resolveFindingInWorktree = (
  projectId: string,
  findingPrompt: string,
  branch: string,
  label: string,
  runId?: string,
) => invoke<WorktreeFix>("resolve_finding_in_worktree", { projectId, findingPrompt, branch, label, runId });

export interface ChatReply {
  text: string;
  session_id: string | null;
  /** Model id the CLI reported for this turn, or `null` when it didn't report exactly one. */
  model: string | null;
  /** Provider id that answered this turn — the engine that actually ran, not the one currently
   * configured (they differ the moment the routing is changed mid-conversation). */
  provider: string;
  /** Version of the engine CLI, or `null` when it couldn't be read (HTTP engines have none). */
  engine_version: string | null;
  /** When the turn was recorded, RFC 3339 — taken from the persisted row, so the live timestamp
   * and the one on a reopened conversation are the same instant. */
  created_at: string;
  /** How long the engine took to answer, in milliseconds. */
  response_time_ms: number;
}

/** `sessionId` is the engine's resume token; `conversationId` is *our* identity for the chat and
 * is what groups turns into one activity. See the sidecar command's docs for why they're separate. */
/** When an SDD/Harness agent is active, its provider + model + prompt run this turn as that role.
 * `id` is carried for the UI to show which agent is selected; the backend only uses the rest. */
export interface ChatAgentOverride {
  id?: string;
  provider: string;
  model: string;
  prompt: string;
}

export const sendChatMessage = (
  projectId: string,
  message: string,
  sessionId: string | null,
  conversationId: string,
  runId?: string,
  agent?: ChatAgentOverride | null,
) =>
  invoke<ChatReply>("send_chat_message", {
    projectId,
    message,
    sessionId,
    conversationId,
    runId,
    agentProvider: agent?.provider ?? null,
    agentModel: agent?.model ?? null,
    agentPrompt: agent?.prompt ?? null,
  });

// ---------- pull requests (Azure DevOps / GitHub) ----------

export const adoListProjects = (org: string) => invoke<AdoProject[]>("ado_list_projects", { org });

export const adoListRepos = (org: string, project: string) =>
  invoke<AdoRepo[]>("ado_list_repos", { org, project });

/** Auto-detects the PR host (Azure DevOps or GitHub) straight from the repo's git remote. */
export const autoLinkProject = (projectId: string) =>
  invoke<AutoLinkResult>("auto_link_project", { projectId });

export const linkProjectAdo = (id: string, adoOrg: string, adoProject: string, adoRepoId: string) =>
  invoke<void>("link_project_ado", { id, adoOrg, adoProject, adoRepoId });

export const linkProjectGithub = (id: string, githubOwner: string, githubRepo: string, githubHost: string) =>
  invoke<void>("link_project_github", { id, githubOwner, githubRepo, githubHost });

/** Clears whichever VCS link (Azure DevOps or GitHub) the project currently has. */
export const unlinkProject = (id: string) => invoke<void>("unlink_project", { id });

/**
 * Opens the project's repository home page (GitHub / Azure DevOps) in the default browser.
 *
 * Split across the two processes rather than done in one: working out the URL needs the project row
 * and its git remotes, which only the sidecar has, while opening it belongs to the shell. The
 * exported signature is unchanged, so no call site knows.
 */
export const openRepoInBrowser = async (projectId: string) => {
  await openUrl(await invoke<string>("repo_web_url", { projectId }));
};

export const listPullRequests = (projectId: string) =>
  invoke<PullRequestSummary[]>("list_pull_requests", { projectId });

/** Resolves a pasted pull-request URL (GitHub, GitHub Enterprise or Azure DevOps) into the PR
 * plus the local repository it belongs to — linking that repository to its host when it wasn't
 * already, so the review runs with the project's full context. */
export const resolvePrLink = (url: string) => invoke<PrLinkResolution>("resolve_pr_link", { url });

export const listPrCommentThreads = (projectId: string, prId: number) =>
  invoke<PrCommentThread[]>("list_pr_comment_threads", { projectId, prId });

/** What CI says about the pull request's head (REVIEW-054). */
export const listPrChecks = (projectId: string, prId: number) =>
  invoke<PrCheck[]>("list_pr_checks", { projectId, prId });

/** Asks the model why the pull request's failed checks failed (REVIEW-054). Read-only. */
export const analyzePrCiFailure = (projectId: string, prId: number, runId: string) =>
  invoke<CiFailureAnalysis>("analyze_pr_ci_failure", { projectId, prId, runId });

/** Drafts an answer to one of the pull request's threads (REVIEW-055). Posts nothing. */
export const draftPrThreadReply = (projectId: string, prId: number, threadId: number, runId: string) =>
  invoke<string>("draft_pr_thread_reply", { projectId, prId, threadId, runId });

/** Posts the user's answer to a thread, leaving it open (REVIEW-055). */
export const replyPrThread = (projectId: string, prId: number, threadId: number, content: string) =>
  invoke<null>("reply_pr_thread", { projectId, prId, threadId, content });

export const reviewPullRequest = (
  projectId: string,
  prId: number,
  jobId: string,
  level: string,
  agent?: ChatAgentOverride | null,
  storyUrl = "",
) =>
  invoke<string>("review_pull_request", {
    projectId,
    prId,
    jobId,
    level,
    storyUrl: storyUrlParam(storyUrl),
    agentProvider: agent?.provider ?? null,
    agentModel: agent?.model ?? null,
    agentPrompt: agent?.prompt ?? null,
  });

/** Reviews a pull request from its link alone: the diff comes from the host's API, not from a
 * working copy. Weaker than {@link reviewPullRequest} by construction — the model sees the diff
 * but not the surrounding codebase — and nothing is written to job history, since a run with no
 * project has no project to file itself under. `jobId` doubles as the run id the CLI streams on,
 * which is what makes the live log and the stop button work. */
export const reviewPrFromLink = (url: string, jobId: string, level: string, workspaceId: string, storyUrl = "") =>
  invoke<string>("review_pr_from_link", {
    url,
    jobId,
    level,
    workspaceId,
    storyUrl: storyUrlParam(storyUrl),
    agentProvider: null,
    agentModel: null,
    agentPrompt: null,
  });

/** One human-selected finding to post — identity (`file` + `category`) reuses its stored thread. */
export interface PostFindingItem {
  file: string | null;
  category: string;
  content: string;
  location: FindingLocation | null;
}

/** Posts the selected findings to the PR, reconciling threads (new / reply / resolve) against the
 * saved run (`runId`), plus an optional summary comment. */
export const postPrReviewComment = (
  projectId: string,
  prId: number,
  runId: string,
  items: PostFindingItem[],
  postSummary: boolean,
  summary: string | null,
) => invoke<void>("post_pr_review_comment", { projectId, prId, runId, items, postSummary, summary });

/** Posts the findings of a link-only review, addressed by URL. There's no saved run to reconcile
 * against, so each finding opens a fresh thread rather than continuing an earlier one. */
export const postPrLinkReviewComment = (
  url: string,
  items: PostFindingItem[],
  postSummary: boolean,
  summary: string | null,
) => invoke<void>("post_pr_link_review_comment", { url, items, postSummary, summary });

export type PrAction = "approve" | "request_changes" | "close";

/** Approves / requests changes on / closes the PR on its host, returning the pull request as the
 * host reports it afterwards plus the Activity row the action was filed under. */
export const actOnPullRequest = (projectId: string, prId: number, action: PrAction, body?: string) =>
  invoke<PrActionOutcome>("act_on_pull_request", { projectId, prId, action, body });

/** What the signed-in user has already decided on this PR, read from the host. */
export const prReviewDecision = (projectId: string, prId: number) =>
  invoke<PrDecision>("pr_review_decision", { projectId, prId });

/** AI-drafts a PR title + body from the diff between two branches (no host call — local git). */
export const generatePrDescription = (
  projectId: string,
  sourceBranch: string,
  targetBranch: string,
  runId?: string,
) => invoke<PrDescriptionDraft>("generate_pr_description", { projectId, sourceBranch, targetBranch, runId });

/** Opens a PR on the project's linked host. Returns the created PR. */
export const createPullRequest = (
  projectId: string,
  title: string,
  description: string,
  sourceBranch: string,
  targetBranch: string,
  draft: boolean,
) => invoke<PullRequestSummary>("create_pull_request", { projectId, title, description, sourceBranch, targetBranch, draft });

// ---------- filesystem (embedded editor) ----------

export const listDir = (repoPath: string, subPath?: string) =>
  invoke<FileEntry[]>("list_dir", { repoPath, subPath: subPath ?? null });

export const readFileText = (repoPath: string, relPath: string) =>
  invoke<string>("read_file_text", { repoPath, relPath });

export const writeFileText = (repoPath: string, relPath: string, content: string) =>
  invoke<void>("write_file_text", { repoPath, relPath, content });

/** Writes an exported binary to an absolute path — the one the user picked in a native save
 * dialog, which is what authorises writing outside the repo. */
export const writeFileBytes = (path: string, contents: Uint8Array) =>
  invoke<void>("write_file_bytes", { path, contents: Array.from(contents) });

/**
 * Native "save file" dialog followed by the write, for anything the app generates — an exported
 * schema, a collection, a snapshot. Resolves to the chosen path, or `null` when the user cancels.
 *
 * The dialog is served by the shell, because a modal window belongs to the process that owns one,
 * and the write goes through `writeFileBytes` rather than `writeFileText` for the reason above: the
 * chosen path is by definition anywhere, and only the dialog authorises it.
 */
export const saveTextFile = async (defaultName: string, contents: string) => {
  const path = await save({ defaultPath: defaultName });
  if (path === null) return null;

  await writeFileBytes(path, new TextEncoder().encode(contents));
  return path;
};

/** Moves a file or folder into `destDir` (repo-relative; `""` is the repo root), keeping its
 * name. Returns the new repo-relative path. */
export const movePath = (repoPath: string, fromRel: string, destDir: string) =>
  invoke<string>("move_path", { repoPath, fromRel, destDir });

export const createDir = (repoPath: string, relPath: string) =>
  invoke<void>("create_dir", { repoPath, relPath });

export const createFile = (repoPath: string, relPath: string) =>
  invoke<void>("create_file", { repoPath, relPath });

export const openInDefaultApp = (repoPath: string, relPath: string) =>
  invoke<void>("open_in_default_app", { repoPath, relPath });

export const revealInFileManager = (path: string) => invoke<void>("reveal_in_file_manager", { path });

/** Gives a file or folder a new name in its own folder; answers its new repo-relative path (FILE-020). */
export const renamePath = (repoPath: string, relPath: string, newName: string) =>
  invoke<string>("rename_path", { repoPath, relPath, newName });

/** Moves a file or folder to the system's trash, never deleting it for good (FILE-021). */
export const trashPath = (repoPath: string, relPath: string) => invoke<void>("trash_path", { repoPath, relPath });

/** Shows a repo-relative file or folder selected in Finder or Explorer; "" is the repository (FILE-022). */
export const revealPath = (repoPath: string, relPath: string) => invoke<void>("reveal_path", { repoPath, relPath });

export const openInVsCode = (path: string) => invoke<void>("open_in_vscode", { path });

/** Every non-ignored file in the repo, repo-relative — the corpus "go to file" filters over. */
export const listRepoFiles = (repoPath: string) => invoke<string[]>("list_repo_files", { repoPath });

// ---------- schema designer ----------

/**
 * Every `.dbml` document in the project folder, project-relative and sorted (DBML-001).
 *
 * Not `listRepoFiles`, which opens a repository: a schema designer has to work in a plain folder
 * (GIT-039). Build and dependency directories are pruned by the sidecar.
 */
export const dbmlListDocuments = (rootPath: string) =>
  invoke<string[]>("dbml_list_documents", { rootPath });

/**
 * Every `*.mmd` in the project folder, project-relative and sorted (DIAG-002).
 *
 * The diagram editor's only command. Opening, saving and creating a document are the file commands
 * above, because a diagram is a file in the user's folder like a schema is — which is also why the
 * backend has to do the walking: a webview cannot read a directory.
 */
export const diagramListDocuments = (rootPath: string) =>
  invoke<string[]>("diagram_list_documents", { rootPath });

/**
 * Deletes one diagram document — a `.mmd` or an `.archify.json` inside the folder, never another
 * file, a directory or a link (DIAG-020). The folder it sat in stays.
 */
export const diagramDeleteDocument = (rootPath: string, relPath: string) =>
  invoke<void>("diagram_delete_document", { rootPath, relPath });

// ---------- code map (18-code-map.md) ----------
//
// Every command takes the repository's folder and builds its map on first use — seconds on a cold
// start, while `codemap:progress` says which stage it is in — then answers from memory until a file
// changes.

/** What the map covers per language, and what it could not do (CODEMAP-002). */
export const codemapStatus = (rootPath: string) => invoke<CodemapStatus>("codemap_status", { rootPath });

/** The map at a glance: areas, Wails services, endpoints, tables and hotspots (CODEMAP-011). */
export const codemapOverview = (rootPath: string) => invoke<CodemapOverview>("codemap_overview", { rootPath });

/** Symbols ranked by how well their name matches: exact, prefix, camel humps, substring (CODEMAP-007). */
export const codemapSearch = (
  rootPath: string,
  query: string,
  options: { kind?: CodemapKind; lang?: CodemapLang; limit?: number } = {},
) => invoke<CodemapSymbolRef[]>("codemap_search", { rootPath, query, ...options });

/** A symbol by ID, name or `file:line`, with its neighbourhood — or the candidates (CODEMAP-008). */
export const codemapSymbol = (rootPath: string, symbol: string) =>
  invoke<CodemapSymbolLookup>("codemap_symbol", { rootPath, symbol });

/** Everything a symbol leads to, across languages, down to the tables (CODEMAP-009). */
export const codemapFlow = (rootPath: string, symbol: string, options: { depth?: number; dataOnly?: boolean } = {}) =>
  invoke<CodemapFlow>("codemap_flow", { rootPath, symbol, ...options });

/** What may break when a symbol changes, and the exact tests to run (CODEMAP-010). */
export const codemapImpact = (rootPath: string, symbol: string, depth?: number) =>
  invoke<CodemapImpact>("codemap_impact", { rootPath, symbol, depth });

/**
 * Asks the configured AI engine about the code, with the map's facts about `symbol` on its stdin
 * and the map itself offered as tools (CODEMAP-014). Read-only: the engine may read and ask, never
 * write. `runId` streams the run on `ai:output` and makes it stoppable with `cancel_ai_run`.
 */
export const codemapAsk = (request: {
  rootPath: string;
  question: string;
  symbol?: string;
  runId?: string;
  sessionId?: string;
  language?: string;
}) => invoke<CodemapAskAnswer>("codemap_ask", request);

/**
 * Draws a symbol's flow as an Archify sequence — or, with no symbol, the repository's architecture —
 * with the user's own Archify install, and opens the page (CODEMAP-017). Offered only when
 * `CodemapStatus.archify` names an install.
 */
export const codemapArchify = (rootPath: string, options: { symbol?: string; language?: string } = {}) =>
  invoke<CodemapArchifyResult>("codemap_archify", { rootPath, ...options });

// ---------- the drawn map (19-repo-map.md) ----------
//
// One index per repository, read with tree-sitter and kept on disk between runs: the first call
// reads every code file, later ones only what changed. None needs a toolchain installed.

/** The whole project as cards, folded into folders when it would not fit (REPOMAP-005). */
export const repomapProject = (rootPath: string) => invoke<RepoMapView>("repomap_project", { rootPath });

/** One folder's subfolders and files; a folder holding only one subfolder opens it (REPOMAP-005). */
export const repomapFolder = (rootPath: string, focus: string) =>
  invoke<RepoMapView>("repomap_folder", { rootPath, focus });

/** What a file declares and how it connects; null when the map does not hold it (REPOMAP-006). */
export const repomapFile = (rootPath: string, path: string) =>
  invoke<RepoMapFileDetail | null>("repomap_file", { rootPath, path });

/** Declarations by name — `save`, `Cart.total` — the closest and most used first (REPOMAP-006). */
export const repomapSearch = (rootPath: string, query: string) =>
  invoke<RepoMapDeclHit[]>("repomap_search", { rootPath, query });

/** The files that use a name, confirmed by an import or kept by name only (REPOMAP-006). */
export const repomapUsages = (rootPath: string, name: string, path?: string) =>
  invoke<RepoMapUsageReport>("repomap_usages", { rootPath, name, path });

/** The top-level declarations the most other files use (REPOMAP-006). */
export const repomapMostUsed = (rootPath: string) => invoke<RepoMapDeclHit[]>("repomap_most_used", { rootPath });

// ---------- Archify documents (20-archify-diagrams.md) ----------

/** Whether the user's Archify is installed, which version, and whether it draws class diagrams. */
export const archifyStatus = (rootPath: string) => invoke<ArchifyStatus>("archify_status", { rootPath });

/**
 * Draws a repository's `.archify.json` with the user's Archify into the viewer's folder, once per
 * document, version and repository (ARCHIFY-003).
 */
export const archifyRender = (rootPath: string, path: string) =>
  invoke<ArchifyRendered>("archify_render", { rootPath, path });

/**
 * A class diagram of the types under `scope` — a folder, a file, or "" for the repository — read
 * from the map rather than asked of a model, and checked by Archify when it is installed (ARCHIFY-006).
 */
export const archifyClassDiagram = (rootPath: string, scope: string, language: string) =>
  invoke<ArchifyClassDiagram>("archify_class_diagram", { rootPath, scope, language });

/**
 * Asks the AI routed to the diagram task for a diagram of the repository, read-only, checked by the
 * user's Archify — and sent back to the model to be fixed when it is refused (ARCHIFY-007). Nothing
 * is written: the caller saves the document it answers.
 */
export const archifyGenerate = (request: {
  rootPath: string;
  kind: ArchifyAiKind;
  topic: string;
  runId: string;
  language: string;
}) => invoke<ArchifyDrawn>("archify_generate", request);

/** Asks for a changed version of a document in the repository; the caller writes it (ARCHIFY-008). */
export const archifyRefine = (request: { rootPath: string; path: string; instruction: string; runId: string; language: string }) =>
  invoke<ArchifyDrawn>("archify_refine", request);

/** Topics the map suggests for a kind of diagram (ARCHIFY-009). */
export const archifySuggestions = (rootPath: string, kind: ArchifyAiKind) =>
  invoke<ArchifySuggestion[]>("archify_suggestions", { rootPath, kind });

/**
 * Git, Node.js, Go and Archify as found on this machine: installed or not, the version, and whether
 * it will do (REQ-002). `rootPath` lets an Archify installed for that repository only be found.
 */
export const requirementsStatus = (rootPath?: string) =>
  invoke<RequirementTool[]>("requirements_status", rootPath ? { rootPath } : {});

/** What each agent CLI runs and the latest its installer offers (CLI-004). */
export const agentCliStatus = () => invoke<AgentCliStatus[]>("agent_cli_status");

/** Updates one agent CLI with the installer it came from (CLI-004). Waits for the installer. */
export const agentCliUpdate = (id: string) => invoke<AgentCliUpdateResult>("agent_cli_update", { id });

/** Opens a rendered page in the browser, where Archify's own export and sharing work (ARCHIFY-004). */
export const archifyOpenExternal = (htmlPath: string) => invoke<void>("archify_open_external", { htmlPath });

/**
 * For each document, whether a file it cites changed since the commit it pins (ARCHIFY-011): one
 * answer a path, in the order asked. Git answers it; nothing is drawn and nothing is run.
 */
export const archifyStale = (rootPath: string, paths: readonly string[]) =>
  invoke<ArchifyStaleness[]>("archify_stale", { rootPath, paths });

/**
 * Everything the usage indicator draws, in one answer (USAGE-001).
 *
 * One command rather than four, because the pill shows AI consumption, this process's resources,
 * the app's data size and the week's activity side by side — four round trips would be four chances
 * for them to disagree about what "now" is.
 */
export const usageSnapshot = () => invoke<UsageSnapshot>("usage_snapshot", {});

/** The positions a person dragged this document's tables to (DBML-005). Tables absent here are auto-laid out. */
export const dbmlLoadLayout = (projectId: string, relPath: string) =>
  invoke<DbmlTablePosition[]>("dbml_load_layout", { projectId, relPath });

/**
 * Stores positions, moving any table that already had one. The objects keep their snake_case keys —
 * they are the rows `dbmlLoadLayout` returned, sent back.
 */
export const dbmlSavePositions = (projectId: string, relPath: string, positions: DbmlTablePosition[]) =>
  invoke<void>("dbml_save_positions", { projectId, relPath, positions });

/** Forgets every position of one document, so the auto-layout places all of it again. */
export const dbmlClearLayout = (projectId: string, relPath: string) =>
  invoke<void>("dbml_clear_layout", { projectId, relPath });

/**
 * Runs the schema designer's assistant over a document (DBML-016).
 *
 * `edit` answers with the whole schema rewritten, which `checkProposal` parses before anything is
 * offered; `review` and `explain` answer with Spanish markdown that is read, never applied. The
 * instruction is optional for those two and required for `edit`, which the sidecar enforces — asking
 * to apply nothing has no meaning.
 *
 * `runId` is minted by the caller with `newRunId`, and is what the stop button and the `ai:output`
 * log are keyed on. Omitting it runs untracked.
 */
export const dbmlAssist = (mode: DbmlAssistMode, dbml: string, instruction: string, runId?: string) =>
  invoke<string>("dbml_assist", { mode, dbml, instruction, runId });

// ---------- reading a real database (DBML-023) ----------

/** A workspace's saved connections. Never carries a password — Go has no way to return one. */
export const dbmlListConnections = (workspaceId: string) =>
  invoke<DbmlConnection[]>("dbml_list_connections", { workspaceId });

/**
 * Creates or updates a connection.
 *
 * A blank `password` leaves whatever is stored alone, which is what makes editing the port possible
 * without retyping the secret (DBML-024). The object keeps its snake_case keys in both directions.
 */
export const dbmlSaveConnection = (connection: NewDbmlConnection) =>
  invoke<DbmlConnection>("dbml_save_connection", { connection });

/** Removes a connection and its stored password. */
export const dbmlDeleteConnection = (connectionId: string) =>
  invoke<void>("dbml_delete_connection", { connectionId });

/** Opens the connection and closes it. Rejects with `DB_CONNECTION_REFUSED: ` and the driver's own words. */
export const dbmlTestConnection = (connectionId: string) =>
  invoke<void>("dbml_test_connection", { connectionId });

/** Reads every table, key, relation, index and enum the login can see. */
export const dbmlIntrospectDatabase = (connectionId: string) =>
  invoke<DbmlSchemaSnapshot>("dbml_introspect_database", { connectionId });

// ---------- the table browser (26-db-browser.md) ----------

/**
 * The schemas the connection picked, read through the browser's kept handle, so the first table
 * opened does not read them again. `refresh` reads them from the database instead of the one kept.
 */
export const dbReadSchema = (connectionId: string, refresh = false) =>
  invoke<DbmlSchemaSnapshot>("db_read_schema", { connectionId, refresh });

/** Every schema holding a table, with how many, for choosing which to read (DBB-015). */
export const dbListSchemas = (connectionId: string) =>
  invoke<DbSchemaInfo[]>("db_list_schemas", { connectionId });

/** One page of a table. `refreshSchema` re-reads the catalogue instead of the one read moments ago. */
export const dbBrowseRows = (connectionId: string, request: DbBrowseRequest, refreshSchema = false) =>
  invoke<DbPage>("db_browse_rows", { connectionId, request, refreshSchema });

/** How many rows the filter leaves. Asked for only on demand: a large table is slow to count. */
export const dbCountRows = (connectionId: string, request: DbBrowseRequest) =>
  invoke<number>("db_count_rows", { connectionId, request });

/** Saves the grid's pending edits in one transaction; with `dryRun`, only says what would run. */
export const dbApplyChanges = (connectionId: string, table: DbTableRef, changes: DbChanges, dryRun: boolean) =>
  invoke<DbApplyResult>("db_apply_changes", { connectionId, table, changes, dryRun });

/** Runs a script; one that writes comes back asking for `confirmed` first (DBB-006). */
export const dbRunSql = (connectionId: string, sql: string, confirmed: boolean) =>
  invoke<DbConsoleResult>("db_run_sql", { connectionId, sql, confirmed });

export interface SearchHit {
  path: string;
  /** 1-based. */
  line_no: number;
  line: string;
}

export interface SearchOutcome {
  hits: SearchHit[];
  /** True when `maxResults` cut the list short. */
  truncated: boolean;
}

/** The find box's toggles. `include`/`exclude` are comma-separated globs; a pattern without a
 * slash matches by file name at any depth (`*.ts`). */
export interface SearchOptions {
  caseSensitive: boolean;
  wholeWord: boolean;
  regex: boolean;
  include: string;
  exclude: string;
}

export interface ReplaceOutcome {
  replacements: number;
  files: number;
  /** Snapshot taken before anything was written — restorable from the restore-points list. */
  checkpoint_id: string | null;
}

export const searchRepo = (repoPath: string, query: string, options: SearchOptions, maxResults = 500) =>
  invoke<SearchOutcome>("search_repo", { repoPath, query, options, maxResults });

/** Rewrites every match, across the repo or within `onlyPath`. Writes to disk — the backend
 * checkpoints first so the whole thing can be undone as a unit. */
export const replaceInRepo = (
  repoPath: string,
  query: string,
  replacement: string,
  options: SearchOptions,
  onlyPath?: string | null,
) => invoke<ReplaceOutcome>("replace_in_repo", { repoPath, query, replacement, options, onlyPath: onlyPath ?? null });

/** Rewrites `selection` per `instruction` and returns the replacement text. Nothing is written
 * to disk — the editor applies it to its buffer, so it stays undoable. */
export const inlineEditWithAi = (
  relPath: string,
  fileContent: string,
  selection: string,
  instruction: string,
  runId?: string,
) => invoke<string>("inline_edit_with_ai", { relPath, fileContent, selection, instruction, runId });

// ---------- activity log (AI chat history / conversations) ----------

export const listChatConversations = (projectId: string, search?: string) =>
  invoke<ChatConversationSummary[]>("list_chat_conversations", { projectId, search: search ?? null });

export const getChatConversation = (projectId: string, sessionId: string) =>
  invoke<ActivityLogEntry[]>("get_chat_conversation", { projectId, sessionId });

export const deleteChatConversation = (projectId: string, sessionId: string) =>
  invoke<void>("delete_chat_conversation", { projectId, sessionId });

export const renameChatConversation = (projectId: string, sessionId: string, title: string) =>
  invoke<void>("rename_chat_conversation", { projectId, sessionId, title });

export const listJobHistory = (projectId: string) => invoke<JobHistoryEntry[]>("list_job_history", { projectId });

export const renameJobHistoryEntry = (id: string, label: string) => invoke<void>("rename_job_history_entry", { id, label });

export const deleteJobHistoryEntry = (id: string) => invoke<void>("delete_job_history_entry", { id });

// ---------- debugger (Node / JavaScript) ----------

export interface StackFrame {
  id: string;
  name: string;
  /** Absolute path, or the raw script url for runtime internals. */
  file: string;
  /** 1-based. */
  line: number;
  scope_id: string | null;
}

export interface DebugVariable {
  name: string;
  value: string;
  /** Present when the value can be expanded. */
  object_id: string | null;
}

/** Launches `program` under Node with the inspector attached. `breakpoints` maps absolute file
 * paths to 1-based lines and is applied before the first statement runs. */
export const debugStart = (
  cwd: string,
  program: string,
  args: string[],
  breakpoints: Record<string, number[]>,
  nodeBinary?: string,
) => invoke<void>("debug_start", { cwd, program, args, breakpoints, nodeBinary: nodeBinary ?? null });

/** Starts a session through a DAP adapter — every language other than Node. `launchConfig` is
 * that adapter's own launch object. */
export const debugStartAdapter = (
  cwd: string,
  command: string,
  args: string[],
  launchConfig: Record<string, unknown>,
  breakpoints: Record<string, number[]>,
) => invoke<void>("debug_start_adapter", { cwd, command, args, launchConfig, breakpoints });

export const debugStop = () => invoke<void>("debug_stop");
export const debugContinue = () => invoke<void>("debug_continue");
export const debugPause = () => invoke<void>("debug_pause");
export const debugStep = (kind: "over" | "into" | "out") => invoke<void>("debug_step", { kind });
export const debugSetBreakpoints = (breakpoints: Record<string, number[]>) =>
  invoke<void>("debug_set_breakpoints", { breakpoints });
export const debugProperties = (objectId: string) =>
  invoke<DebugVariable[]>("debug_properties", { objectId });
export const debugEvaluate = (frameId: string, expression: string) =>
  invoke<DebugVariable>("debug_evaluate", { frameId, expression });

// ---------- filesystem watcher ----------

export const startWatching = (repoPath: string) => invoke<void>("start_watching", { repoPath });

export const stopWatching = (repoPath: string) => invoke<void>("stop_watching", { repoPath });

// ---------- pull requests addressed by link (no local clone) ----------

/** The PR behind a link, re-read from its host. */
export const prLinkPullRequest = (url: string) =>
  invoke<PullRequestSummary>("pr_link_pull_request", { url });

/** The PR's existing comment threads, addressed by link. */
export const prLinkCommentThreads = (url: string) =>
  invoke<PrCommentThread[]>("pr_link_comment_threads", { url });

/** What the signed-in user has already decided on the PR behind a link. */
export const prLinkDecision = (url: string) => invoke<PrDecision>("pr_link_decision", { url });

/** Approve / request changes / close the PR behind a link. Returns it as the host now reports it. */
export const actOnPrLink = (url: string, action: PrAction, body?: string) =>
  invoke<PullRequestSummary>("act_on_pr_link", { url, action, body });
