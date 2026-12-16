import { isAutonomy, type Autonomy } from "./autonomy";
import { isAgentLayout, type AgentLayout } from "./layout";

/**
 * What the agents view remembers between runs (AGT-013): which consoles there were, what each ran
 * and where, and how they were laid out — never their output. On the next launch they come back
 * **stopped**, each with a way to start it again; nothing is started on its own, because an agent
 * that resumes unasked is spending the user's quota unasked. A renderer reload under a running app is
 * different: Go still holds the sessions, and the consoles reattach to them.
 */
export interface AgentWorktreeRef {
  /** The worktree's directory, where the session runs. */
  path: string;
  /** Its `agent/<name>` branch. */
  branch: string;
  /** The repository it belongs to — where it is merged back and removed from. */
  repoPath: string;
  /** The branch it started from, offered as the merge target; null for one made before 3.15. */
  base: string | null;
  /**
   * The worktree is a task's, which the console was opened on (TASK-008): closing the console
   * leaves it, since the task's turns still work in it (AGT-038). Absent for the console's own.
   */
  ofTask?: true;
}

/** A folder a console is handed beside its own and its workspace's (AGT-044). */
export interface ConsoleFolder {
  path: string;
  /** Whether its agent may change files there; read-only otherwise. */
  writable: boolean;
}

export interface AgentSessionRecord {
  /** Stable across runs; the Go session id is not. */
  key: string;
  title: string;
  presetId: string;
  command: string;
  cwd: string;
  projectId: string | null;
  /** The workspace it was launched in, whose MCP servers it is handed; null when none. */
  workspaceId: string | null;
  /** The workspace's agent it works as, whose prompt it is told on every start; null for none (AGT-031). */
  agentId: string | null;
  /** That agent's name when it was chosen, for the console's header (AGT-033); absent with no agent or a save from before 3.32. */
  agentName?: string | undefined;
  /**
   * The model and the effort it is started on, each time (AGT-036); absent for its program's own,
   * and in a save from before 3.37.
   */
  model?: string | undefined;
  effort?: string | undefined;
  worktree: AgentWorktreeRef | null;
  /** Whether it is handed the code map and the workspace's MCP servers (AGT-018). */
  repoContext: boolean;
  /**
   * The conversation its agent was last in, as the agent names it (AGT-043): what a restart resumes,
   * so two consoles in one folder each go back to their own. Absent until the agent reports one —
   * only Claude's hooks do — and in a save from before 3.51.
   */
  agentSession?: string | undefined;
  /** Folders of its own, handed over on every start beside the workspace's (AGT-044); absent for none. */
  extraFolders?: ConsoleFolder[] | undefined;
  /** Its agent starts in plan mode, on every start (AGT-046); absent for not, and in a save from before 3.51. */
  planMode?: boolean | undefined;
  /** How much its agent may do without asking, on every start (AGT-048); absent for the person's own configuration. */
  autonomy?: Autonomy | undefined;
  /**
   * The Go session it ran in last, or null when stopped. Only a hint: it is kept on restore when Go
   * still lists that session alive — the renderer reloaded under a running app — and dropped
   * otherwise, since no session outlives the app.
   */
  sessionId: string | null;
}

export interface AgentsSnapshot {
  layout: AgentLayout;
  sessions: AgentSessionRecord[];
}

export const AGENTS_SETTING = "agents_layout";
const VERSION = 1;

export function serializeAgents(snapshot: AgentsSnapshot): string {
  return JSON.stringify({ version: VERSION, layout: snapshot.layout, sessions: snapshot.sessions });
}

/** Reads a stored snapshot; anything malformed is dropped, never thrown. */
export function parseAgents(raw: string | null | undefined): AgentsSnapshot {
  const empty: AgentsSnapshot = { layout: "auto", sessions: [] };
  if (!raw) return empty;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return empty;
  }
  if (typeof parsed !== "object" || parsed === null) return empty;
  const record = parsed as Record<string, unknown>; // narrowed field by field below
  if (record.version !== VERSION) return empty;

  const sessions: AgentSessionRecord[] = [];
  const keys = new Set<string>();
  for (const entry of Array.isArray(record.sessions) ? record.sessions : []) {
    const session = toSession(entry);
    if (session && !keys.has(session.key)) {
      keys.add(session.key);
      sessions.push(session);
    }
  }
  return { layout: isAgentLayout(record.layout) ? record.layout : "auto", sessions };
}

function toSession(entry: unknown): AgentSessionRecord | null {
  if (typeof entry !== "object" || entry === null) return null;
  const e = entry as Record<string, unknown>; // narrowed field by field below
  if (typeof e.key !== "string" || e.key === "") return null;
  if (typeof e.title !== "string" || typeof e.presetId !== "string") return null;
  if (typeof e.command !== "string" || typeof e.cwd !== "string" || e.cwd === "") return null;
  const projectId = typeof e.projectId === "string" ? e.projectId : null;
  const sessionId = typeof e.sessionId === "string" && e.sessionId !== "" ? e.sessionId : null;
  return {
    key: e.key,
    title: e.title,
    presetId: e.presetId,
    command: e.command,
    cwd: e.cwd,
    projectId,
    workspaceId: typeof e.workspaceId === "string" && e.workspaceId !== "" ? e.workspaceId : null,
    // Saved before 3.31: none.
    agentId: typeof e.agentId === "string" && e.agentId !== "" ? e.agentId : null,
    ...(typeof e.agentId === "string" && e.agentId !== "" && typeof e.agentName === "string" && e.agentName !== "" ? { agentName: e.agentName } : {}),
    ...(typeof e.model === "string" && e.model !== "" ? { model: e.model } : {}),
    ...(typeof e.effort === "string" && e.effort !== "" ? { effort: e.effort } : {}),
    ...(typeof e.agentSession === "string" && e.agentSession !== "" ? { agentSession: e.agentSession } : {}),
    ...toFolders(e.extraFolders),
    ...(e.planMode === true ? { planMode: true } : {}),
    ...(isAutonomy(e.autonomy) ? { autonomy: e.autonomy } : {}),
    worktree: toWorktree(e.worktree),
    // Saved before 3.15: off, which is how those consoles ran.
    repoContext: e.repoContext === true,
    sessionId,
  };
}

function toFolders(value: unknown): { extraFolders?: ConsoleFolder[] } {
  if (!Array.isArray(value)) return {};
  const folders: ConsoleFolder[] = [];
  for (const entry of value) {
    if (typeof entry !== "object" || entry === null) continue;
    const f = entry as Record<string, unknown>; // narrowed field by field below
    if (typeof f.path !== "string" || f.path === "" || folders.some((held) => held.path === f.path)) continue;
    folders.push({ path: f.path, writable: f.writable === true });
  }
  return folders.length > 0 ? { extraFolders: folders } : {};
}

function toWorktree(value: unknown): AgentWorktreeRef | null {
  if (typeof value !== "object" || value === null) return null;
  const w = value as Record<string, unknown>; // narrowed field by field below
  if (typeof w.path !== "string" || typeof w.branch !== "string" || typeof w.repoPath !== "string") return null;
  const base = typeof w.base === "string" && w.base !== "" ? w.base : null;
  return { path: w.path, branch: w.branch, repoPath: w.repoPath, base, ...(w.ofTask === true ? { ofTask: true as const } : {}) };
}
