import { create } from "zustand";
import {
  closeTerminal,
  getSetting,
  listTerminals,
  openAgentTerminal,
  setSetting,
  worktreeAdd,
  worktreeSync,
  writeTerminal,
} from "../lib/ipc/commands";
import { onGitDone, onTerminalExit, onTerminalState } from "../lib/ipc/events";
import type { TerminalStatus, WorktreeSync } from "../types/domain";
import { mayAdvance, startAdvanced } from "../lib/agents/worktreeFollow";
import { cliOfCommand } from "../lib/agents/cliRestart";
import {
  BUILTIN_PRESETS,
  PRESETS_SETTING,
  parseUserPresets,
  resumeCommandOf,
  serializeUserPresets,
  type AgentPreset,
} from "../lib/agents/presets";
import {
  AGENTS_SETTING,
  parseAgents,
  serializeAgents,
  type AgentSessionRecord,
  type AgentWorktreeRef,
  type ConsoleFolder,
} from "../lib/agents/persist";
import { initialTaskFor, takesPlanMode, takesRepoContext } from "../lib/agents/context";
import { autonomyLevels, type Autonomy } from "../lib/agents/autonomy";
import { attentionKind, NOTIFY_SETTING, notifyEnabled, type AttentionKind } from "../lib/agents/attention";
import { host } from "../lib/bridge/host";
import type { AgentLayout } from "../lib/agents/layout";
import { useUiStore } from "./uiStore";
import { useWorkspaceStore } from "./workspaceStore";
import { inWorkspace } from "../lib/agents/workspaceScope";
import { useToastStore } from "./toastStore";
import { translate } from "./languageStore";

/**
 * A console in the agents view: what it runs and where, and the Go session behind it, if any —
 * `sessionId` is null while stopped (after an exit, or restored from the last run).
 */
export type AgentSession = AgentSessionRecord;

export interface LaunchRequest {
  preset: AgentPreset;
  cwd: string;
  projectId: string | null;
  /**
   * With a repository path, the session runs in a new worktree of it named `name`, branched from
   * `base` — the repository's checked-out branch when empty (GIT-050).
   */
  worktree?: { repoPath: string; name: string; base?: string | undefined } | undefined;
  /** Hand it the code map and the workspace's MCP servers, when its command takes them (AGT-018). */
  repoContext?: boolean | undefined;
  workspaceId?: string | null | undefined;
  /** The workspace's agent the console works as: its prompt joins the instructions (AGT-031). */
  agentId?: string | null | undefined;
  /** Its name, shown on the console (AGT-033). */
  agentName?: string | undefined;
  /** The model and the effort a `claude`/`codex` console is started on; "" or absent for its own (AGT-036). */
  model?: string | undefined;
  effort?: string | undefined;
  title?: string | undefined;
  /** An opening task for Claude or Codex, sent on this first launch only (AGT-020). */
  initialTask?: string | undefined;
  /**
   * A worktree that already exists, to run in and to show as the console's own — the one an
   * unattended turn worked in (TASK-008). Not with `worktree`, which makes a new one.
   */
  existingWorktree?: AgentWorktreeRef | undefined;
  /** The command for this first launch only, in place of the preset's: resuming a conversation by id. */
  openingCommand?: string | undefined;
  /** Folders of the console's own, beside the workspace's, for a command that takes them (AGT-044). */
  extraFolders?: readonly ConsoleFolder[] | undefined;
  /** Start its agent in plan mode, now and on every start, for a command that has a flag for it (AGT-046). */
  planMode?: boolean | undefined;
  /** How much its agent may do without asking, now and on every start (AGT-048); absent for the person's own configuration. */
  autonomy?: Autonomy | undefined;
}

interface AgentsState {
  sessions: AgentSession[];
  /** Every Go session's last reported state — the dock's too — keyed by Go session id. */
  statuses: Record<string, TerminalStatus>;
  /**
   * When this run of the app opened each Go session, in Unix milliseconds: how long one that has
   * reported nothing is still given to start (TASK-031). Not stored — a session from before a
   * reload is known by the state Go lists for it.
   */
  openedAt: Record<string, number>;
  /**
   * Asks Go for every session's state again and takes what it says for the ones not heard from
   * (TASK-031): a console that never reported is then read from what Go holds, and one Go no
   * longer has is stopped.
   */
  refreshStatuses: () => Promise<void>;
  layout: AgentLayout;
  focusedKey: string | null;
  maximizedKey: string | null;
  /** Keys whose input is mirrored to each other (AGT-014). */
  syncKeys: string[];
  userPresets: AgentPreset[];
  /** System notifications when a console needs the user and the window is not in front (AGT-012). */
  notify: boolean;
  /**
   * What the agents view shows: its consoles or the task board (23-agent-tasks.md). Held here and
   * not in the view, so that what happens outside it — a task's notification the person came back
   * from (TASK-043) — can ask for the board.
   */
  mode: "consoles" | "board";
  setMode: (mode: "consoles" | "board") => void;
  ready: boolean;
  /**
   * A console someone asked for from outside the agents view, in a context folder (AGT-029): the
   * view opens its new-console dialog on it. Null once that dialog is closed.
   */
  opening: { folder: string; task: string } | null;

  /**
   * What keeping each console's worktree up with its base last found, by console key (AGT-041).
   * Not stored: it is read again whenever it matters.
   */
  worktreeSyncs: Record<string, WorktreeSync>;
  /**
   * Keeps a console's worktree up with the branch it was made from — a fast-forward only between
   * turns of an agent no hook follows (`mayAdvance`), otherwise a look — and returns what it found;
   * null for a console with no worktree, or when Go could not say.
   */
  followBase: (key: string, checkOnly?: boolean) => Promise<WorktreeSync | null>;

  /**
   * Consoles still running the binary from before their CLI was updated (AGT-042), by console key:
   * which CLI, the version it moved to, and when. Only said, never acted on: the person restarts.
   */
  pendingRestarts: Record<string, { cli: string; version: string; since: number }>;
  /**
   * A CLI changed version (CoraFlow updated it, or its own updater did): every open console running
   * it is marked, and stays as it is until the person restarts it.
   */
  cliUpdated: (cli: string, version: string) => void;
  /** Stops a console and starts it again, in the conversation it had: onto the updated CLI. */
  restartNow: (key: string) => Promise<void>;
  /** The same for every marked console, one after another. */
  restartPending: () => Promise<void>;

  init: () => Promise<void>;
  /** Goes to the agents view and opens the new-console dialog on a context folder (AGT-029). */
  openInFolder: (folder: string, task?: string) => void;
  clearOpening: () => void;
  setNotify: (on: boolean) => Promise<void>;
  launch: (request: LaunchRequest) => Promise<string>;
  /**
   * Starts a stopped console again, with its preset's resume command — or with `opening` in its
   * place, for this start only.
   */
  start: (key: string, opening?: string) => Promise<void>;
  /**
   * Changes the workspace's agent a console works as, null for none (AGT-033). A running console
   * is stopped and started again, since its instructions are handed over at start.
   */
  setAgent: (key: string, agent: { id: string; name: string } | null) => Promise<void>;
  /**
   * Goes on in another of its folder's conversations (AGT-051): the console is stopped if running
   * and started again in that one — the same resume a restart does (AGT-043), on the id chosen.
   */
  resumeIn: (key: string, conversation: string) => Promise<void>;
  /** Starts every stopped console of the workspace in view (AGT-047). */
  startAll: () => Promise<void>;
  stop: (key: string) => Promise<void>;
  /**
   * Stops it and forgets it. A worktree it ran in stays: what becomes of one is decided by whoever
   * closes the console (`closeConsole`, AGT-038), not here.
   */
  remove: (key: string) => Promise<void>;
  rename: (key: string, title: string) => void;
  focus: (key: string) => void;
  toggleMaximized: (key: string) => void;
  setLayout: (layout: AgentLayout) => void;
  toggleSync: (key: string) => void;
  /** Sends input typed into `key` — to every synced console when `key` is one of them. */
  write: (key: string, data: string) => void;
  savePresets: (presets: AgentPreset[]) => Promise<void>;
}

/** Every preset, the user's after the built-in ones. */
export const allPresets = (user: readonly AgentPreset[]): AgentPreset[] => [...BUILTIN_PRESETS, ...user];

/** A status that wants the user: the program asked, or an agent's turn ended. */
export const needsUser = (status: TerminalStatus | undefined): boolean =>
  status?.state === "attention" || status?.state === "waiting_input";

/**
 * Keystrokes, one queue per session (AGT-014).
 *
 * Each `write_terminal` is its own asynchronous call, and two in flight at once may arrive in either
 * order — measured: "echo" typed quickly reached the shell as "ehco". So a session has at most one
 * write in flight, and whatever is typed meanwhile is joined and sent next, which also turns a burst
 * of keys into one call.
 */
const outbox = new Map<string, { sending: boolean; pending: string }>();

function sendInOrder(sessionId: string, data: string) {
  const box = outbox.get(sessionId) ?? { sending: false, pending: "" };
  box.pending += data;
  outbox.set(sessionId, box);
  if (box.sending) return;
  box.sending = true;
  void (async () => {
    while (box.pending) {
      const chunk = box.pending;
      box.pending = "";
      // A keystroke to a session that just died has nowhere to go; the exit event says so.
      await writeTerminal(sessionId, chunk).catch(() => {});
    }
    box.sending = false;
    outbox.delete(sessionId);
  })();
}

let persistTimer: ReturnType<typeof setTimeout> | undefined;
let listening = false;
/** The console the last system notification was about: shown when the window comes back. */
let notifiedKey: string | null = null;
/** Why notifications cannot be shown, said once in the console rather than on every state change. */
let notifyFailure: string | null = null;

const newKey = () => `agent-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;

export const useAgentsStore = create<AgentsState>((set, get) => {
  /** Saved a moment after the last change: dragging through a rename or a layout switch writes once. */
  const persist = () => {
    clearTimeout(persistTimer);
    persistTimer = setTimeout(() => {
      const { layout, sessions } = get();
      // A failed save costs the restored layout on the next launch, not the session in front of the user.
      setSetting(AGENTS_SETTING, serializeAgents({ layout, sessions })).catch(() => {});
    }, 300);
  };

  const update = (key: string, patch: Partial<AgentSession>) =>
    set((s) => ({ sessions: s.sessions.map((session) => (session.key === key ? { ...session, ...patch } : session)) }));

  /** A console that stopped no longer runs the old binary: its mark goes (AGT-042). */
  const unmark = (key: string | undefined) => {
    if (!key || !get().pendingRestarts[key]) return;
    set((s) => {
      const { [key]: _gone, ...rest } = s.pendingRestarts;
      return { pendingRestarts: rest };
    });
  };

  const presetById = (id: string) => allPresets(get().userPresets).find((p) => p.id === id);

  /** Notes when a Go session was opened: the start of the time it is given to report (TASK-031). */
  const opened = (sessionId: string) => set((s) => ({ openedAt: { ...s.openedAt, [sessionId]: Date.now() } }));

  /**
   * A console asked for the user while they look elsewhere: say so once, by name (AGT-012). Not
   * while the agents view is open — the pane's border and dot already say it there.
   */
  const announceAttention = (sessionId: string) => {
    const session = get().sessions.find((s) => s.sessionId === sessionId);
    if (!session || useUiStore.getState().activeView === "agents") return;
    useToastStore.getState().pushToast(translate("agents.toastAttention", { title: session.title }), "info");
  };

  /**
   * The same, as a system notification, when the window is not in front — the case where neither
   * the toast nor the badge can be seen. Clicking it brings the window back (Go), and the focus
   * listener in `init` then shows this console.
   */
  const notifySystem = (sessionId: string, kind: AttentionKind) => {
    const session = get().sessions.find((s) => s.sessionId === sessionId);
    if (!session || !get().notify || document.hasFocus()) return;
    notifiedKey = session.key;
    const body = translate(kind === "attention" ? "agents.notifyAttention" : "agents.notifyDone");
    host.notify(translate("agents.notifyTitle", { title: session.title }), body).catch((error: unknown) => {
      // No bundle (server mode, `go run`) or turned off in System Settings: the toast and the badge
      // still say it in-app. Reported once, not on every state change.
      const reason = String(error);
      if (reason !== notifyFailure) console.warn(`[agents] system notification not shown: ${reason}`);
      notifyFailure = reason;
    });
  };

  /** Says that a console's worktree was brought up to its base, by name. */
  const announceFollowed = (key: string, sync: WorktreeSync, commits: number) => {
    const session = get().sessions.find((s) => s.key === key);
    if (!session) return;
    useToastStore
      .getState()
      .pushToast(translate("agents.worktreeFollowed", { title: session.title, base: sync.base, count: commits }), "info");
  };

  return {
    sessions: [],
    statuses: {},
    openedAt: {},
    worktreeSyncs: {},
    pendingRestarts: {},

    cliUpdated: (cli, version) => {
      const since = Date.now();
      const pending = { ...get().pendingRestarts };
      for (const session of get().sessions) {
        if (session.sessionId && cliOfCommand(session.command) === cli) pending[session.key] = { cli, version, since };
      }
      set({ pendingRestarts: pending });
    },

    restartNow: async (key) => {
      await get().stop(key);
      await get().start(key);
    },

    restartPending: async () => {
      // One at a time, for the same reason `startAll` is: each start resolves the user's shell.
      for (const key of Object.keys(get().pendingRestarts)) await get().restartNow(key);
    },

    followBase: async (key, checkOnly = false) => {
      const session = get().sessions.find((s) => s.key === key);
      if (!session?.worktree) return null;
      const status = session.sessionId ? get().statuses[session.sessionId] : undefined;
      const look = checkOnly || !mayAdvance(status);
      let sync: WorktreeSync;
      try {
        sync = await worktreeSync(session.worktree.path, session.worktree.base, look);
      } catch {
        // A worktree that is gone or a git that failed: the badge goes, nothing else depends on it.
        set((s) => {
          const { [key]: _gone, ...rest } = s.worktreeSyncs;
          return { worktreeSyncs: rest };
        });
        return null;
      }
      set((s) => ({ worktreeSyncs: { ...s.worktreeSyncs, [key]: sync } }));
      if (sync.status === "advanced") announceFollowed(key, sync, sync.behind);
      return sync;
    },

    refreshStatuses: async () => {
      let live: TerminalStatus[];
      try {
        live = await listTerminals();
      } catch {
        // Unanswered: what is held stands, and a silent console reads as silent.
        return;
      }
      const listed: Record<string, TerminalStatus> = {};
      for (const status of live) listed[status.id] = status;
      set((s) => ({
        // An event is newer than a list: only the sessions not heard from take the list's word.
        statuses: { ...listed, ...s.statuses },
        sessions: s.sessions.map((session) =>
          session.sessionId && (!listed[session.sessionId] || listed[session.sessionId]?.state === "exited")
            ? { ...session, sessionId: null }
            : session,
        ),
      }));
      persist();
    },

    layout: "auto",
    focusedKey: null,
    maximizedKey: null,
    syncKeys: [],
    userPresets: [],
    notify: true,
    mode: "consoles",
    setMode: (mode) => set({ mode }),
    ready: false,
    opening: null,

    openInFolder: (folder, task = "") => {
      set({ opening: { folder, task } });
      useUiStore.getState().setActiveView("agents");
    },
    clearOpening: () => set({ opening: null }),

    setNotify: async (on) => {
      const before = get().notify;
      set({ notify: on });
      try {
        await setSetting(NOTIFY_SETTING, on ? "true" : "false");
      } catch (e) {
        // Not stored: the checkbox goes back to what will hold after a restart.
        set({ notify: before });
        throw e;
      }
    },

    init: async () => {
      if (!listening) {
        listening = true;
        // Subscribed once for the app's lifetime: the badge and the toasts need states while the
        // view is closed, which is most of the time.
        await onTerminalState((status) => {
          const before = get().statuses[status.id]?.state;
          set((s) => ({ statuses: { ...s.statuses, [status.id]: status } }));
          // The conversation the console's agent says it is in: what its next start resumes (AGT-043).
          if (status.agent_session) {
            const held = get().sessions.find((session) => session.sessionId === status.id);
            if (held && held.agentSession !== status.agent_session) {
              update(held.key, { agentSession: status.agent_session });
              persist();
            }
          }
          // A turn ended: the worktree may follow its base now, before the next one (AGT-041).
          if (before === "running" && status.state !== "running") {
            const key = get().sessions.find((session) => session.sessionId === status.id)?.key;
            if (key) void get().followBase(key);
          }
          if (status.state === "attention" && before !== "attention") announceAttention(status.id);
          const kind = attentionKind(before, status.state);
          if (kind) notifySystem(status.id, kind);
        });
        window.addEventListener("focus", () => {
          const key = notifiedKey;
          notifiedKey = null;
          if (!key || !get().sessions.some((s) => s.key === key)) return;
          get().focus(key);
          useUiStore.getState().setActiveView("agents");
        });
        // A fetch or a pull may have moved a base: every console with a worktree looks (AGT-041).
        await onGitDone(({ success }) => {
          if (!success) return;
          for (const session of get().sessions) if (session.worktree) void get().followBase(session.key);
        });
        await onTerminalExit(({ id }) => {
          unmark(get().sessions.find((session) => session.sessionId === id)?.key);
          set((s) => ({ sessions: s.sessions.map((session) => (session.sessionId === id ? { ...session, sessionId: null } : session)) }));
          persist();
        });
      }

      const [rawLayout, rawPresets, rawNotify, live] = await Promise.all([
        getSetting(AGENTS_SETTING).catch(() => null),
        getSetting(PRESETS_SETTING).catch(() => null),
        getSetting(NOTIFY_SETTING).catch(() => null),
        listTerminals().catch(() => [] as TerminalStatus[]),
      ]);
      const saved = parseAgents(rawLayout);
      const statuses: Record<string, TerminalStatus> = {};
      for (const status of live) statuses[status.id] = status;
      // AGT-013: after a relaunch no saved id is alive, so every console comes back stopped; after a
      // renderer reload Go still runs them, and reattaching is what keeps them from being orphaned.
      const alive = (id: string | null) => (id && statuses[id] && statuses[id].state !== "exited" ? id : null);

      set((s) => ({
        sessions: s.sessions.length > 0 ? s.sessions : saved.sessions.map((record) => ({ ...record, sessionId: alive(record.sessionId) })),
        layout: saved.layout,
        userPresets: parseUserPresets(rawPresets),
        notify: notifyEnabled(rawNotify),
        statuses: { ...statuses, ...s.statuses },
        focusedKey: s.focusedKey ?? saved.sessions[0]?.key ?? null,
        ready: true,
      }));
    },

    launch: async ({
      preset,
      cwd,
      projectId,
      worktree,
      title,
      repoContext,
      workspaceId,
      agentId,
      agentName,
      model,
      effort,
      initialTask,
      existingWorktree,
      openingCommand,
      extraFolders,
      planMode,
      autonomy,
    }) => {
      let runIn = existingWorktree?.path ?? cwd;
      let worktreeRef: AgentSession["worktree"] = existingWorktree ?? null;
      if (worktree) {
        const created = await worktreeAdd(worktree.repoPath, worktree.name, worktree.base);
        runIn = created.path;
        worktreeRef = { path: created.path, branch: created.branch, repoPath: worktree.repoPath, base: worktree.base || null };
      }

      const context = {
        repoContext: !!repoContext && takesRepoContext(preset.command),
        workspaceId: workspaceId ?? null,
        agentId: agentId || null,
      };
      // Kept with the session, so every start of it is on them (AGT-036); Go leaves a command that
      // is neither CLI as it was written.
      const engine = { ...(model ? { model } : {}), ...(effort ? { effort } : {}) };
      // The console's own folders, kept with it like its model: every start hands them over again.
      const own = extraFolders?.length && takesRepoContext(preset.command) ? { extraFolders: [...extraFolders] } : {};
      // Kept with it too: a restart goes back to planning, as the person chose (AGT-046).
      const plan = planMode && takesPlanMode(preset.command) ? { planMode: true } : {};
      // And how much it may do without asking (AGT-048), at a level its CLI is offered.
      const permissions = autonomy && autonomyLevels(preset.command).includes(autonomy) ? { autonomy } : {};
      // The task rides on this launch only; the session below stores the preset's own command.
      // An opening command resumes a conversation: it is whole as it is, and takes no task.
      const task = openingCommand ? "" : initialTaskFor(preset.command, initialTask ?? "");
      const sessionId = await openAgentTerminal({
        cwd: runIn,
        command: openingCommand ?? preset.command,
        // Beside the command, never inside it: Go hands it over through a file (AGT-034).
        ...(task ? { task } : {}),
        shellIntegration: true,
        ...context,
        ...engine,
        ...own,
        ...plan,
        ...permissions,
      });
      opened(sessionId);
      const key = newKey();
      const session: AgentSession = {
        key,
        sessionId,
        title: title?.trim() || (worktree ? `${preset.label} · ${worktree.name}` : preset.label),
        presetId: preset.id,
        command: preset.command,
        cwd: runIn,
        projectId,
        worktree: worktreeRef,
        ...context,
        ...(context.agentId && agentName ? { agentName } : {}),
        ...engine,
        ...own,
        ...plan,
        ...permissions,
      };
      // A console maximized when another is launched gives the screen to the new one: focused but
      // hidden behind the old one would read as nothing having opened.
      set((s) => ({ sessions: [...s.sessions, session], focusedKey: key, maximizedKey: s.maximizedKey ? key : null }));
      persist();
      return key;
    },

    start: async (key, opening) => {
      const session = get().sessions.find((s) => s.key === key);
      if (!session || session.sessionId) return;
      const command = opening ?? resumeCommandOf(presetById(session.presetId), session.command);
      // Go keeps the worktree up as the console opens, and leaves its agent a note (AGT-041); a look
      // either side is how the person hears of it too.
      const before = session.worktree ? await get().followBase(key, true) : null;
      const sessionId = await openAgentTerminal({
        cwd: session.cwd,
        command,
        shellIntegration: true,
        repoContext: session.repoContext,
        workspaceId: session.workspaceId,
        agentId: session.agentId,
        ...(session.model ? { model: session.model } : {}),
        ...(session.effort ? { effort: session.effort } : {}),
        ...(session.agentSession && !opening ? { resumeSession: session.agentSession } : {}),
        ...(session.extraFolders ? { extraFolders: session.extraFolders } : {}),
        ...(session.planMode ? { planMode: true } : {}),
        ...(session.autonomy ? { autonomy: session.autonomy } : {}),
      });
      opened(sessionId);
      update(key, { sessionId });
      persist();
      if (!session.worktree) return;
      const after = await get().followBase(key, true);
      if (startAdvanced(before, after) && before && after) announceFollowed(key, after, before.behind);
    },

    setAgent: async (key, agent) => {
      const session = get().sessions.find((s) => s.key === key);
      if (!session || (session.agentId ?? "") === (agent?.id ?? "")) return;
      const running = !!session.sessionId;
      // The prompt is handed over when the console starts, so one that is running starts again —
      // with its preset's resume command, which goes on in the conversation it had.
      if (running) await get().stop(key);
      const { agentName: _was, ...rest } = session;
      const next: AgentSession = { ...rest, sessionId: null, agentId: agent?.id ?? null, ...(agent ? { agentName: agent.name } : {}) };
      set((s) => ({ sessions: s.sessions.map((held) => (held.key === key ? next : held)) }));
      persist();
      if (running) await get().start(key);
    },

    resumeIn: async (key, conversation) => {
      const session = get().sessions.find((s) => s.key === key);
      if (!session || !/^[A-Za-z0-9-]{8,64}$/.test(conversation)) return;
      await get().stop(key);
      update(key, { agentSession: conversation });
      persist();
      // By id, whatever the preset's resume command is; the id is letters, digits and dashes only.
      await get().start(key, `${session.command} --resume ${conversation}`);
    },

    startAll: async () => {
      // The consoles in view (AGT-047): another workspace's are started from that workspace.
      const active = useWorkspaceStore.getState().activeWorkspaceId;
      const stopped = get().sessions.filter((s) => !s.sessionId && inWorkspace(s, active));
      // One at a time: each spawn resolves the user's shell, and a burst of them races its rc files.
      for (const session of stopped) await get().start(session.key);
    },

    stop: async (key) => {
      const session = get().sessions.find((s) => s.key === key);
      if (!session?.sessionId) return;
      // Close answers once the shell is gone; the exit event clears `sessionId`. Doing it here too
      // keeps the pane honest if the event was missed.
      await closeTerminal(session.sessionId).catch(() => {});
      update(key, { sessionId: null });
      unmark(key);
      persist();
    },

    remove: async (key) => {
      await get().stop(key);
      set((s) => {
        const sessions = s.sessions.filter((session) => session.key !== key);
        const { [key]: _gone, ...worktreeSyncs } = s.worktreeSyncs;
        return {
          sessions,
          worktreeSyncs,
          syncKeys: s.syncKeys.filter((k) => k !== key),
          focusedKey: s.focusedKey === key ? (sessions[0]?.key ?? null) : s.focusedKey,
          maximizedKey: s.maximizedKey === key ? null : s.maximizedKey,
        };
      });
      persist();
    },

    rename: (key, title) => {
      const trimmed = title.trim();
      if (!trimmed) return;
      update(key, { title: trimmed });
      persist();
    },

    focus: (key) => {
      // A console of another workspace is shown in its own (AGT-047): going to it goes there.
      const owner = get().sessions.find((s) => s.key === key)?.workspaceId;
      const workspaces = useWorkspaceStore.getState();
      if (owner && workspaces.activeWorkspaceId && owner !== workspaces.activeWorkspaceId) workspaces.setActiveWorkspace(owner);
      set({ focusedKey: key });
    },

    toggleMaximized: (key) => set((s) => ({ maximizedKey: s.maximizedKey === key ? null : key, focusedKey: key })),

    setLayout: (layout) => {
      set({ layout, maximizedKey: null });
      persist();
    },

    toggleSync: (key) =>
      set((s) => ({ syncKeys: s.syncKeys.includes(key) ? s.syncKeys.filter((k) => k !== key) : [...s.syncKeys, key] })),

    write: (key, data) => {
      const { sessions, syncKeys } = get();
      const targets = syncKeys.includes(key) ? syncKeys : [key];
      for (const target of targets) {
        const sessionId = sessions.find((s) => s.key === target)?.sessionId;
        if (sessionId) sendInOrder(sessionId, data);
      }
    },

    savePresets: async (presets) => {
      set({ userPresets: presets.filter((p) => !p.builtin) });
      await setSetting(PRESETS_SETTING, serializeUserPresets(presets));
    },
  };
});

/** How many agent consoles want the user right now — the badge on Agents in the navigation (AGT-012). */
export function attentionCount(state: Pick<AgentsState, "sessions" | "statuses">): number {
  let count = 0;
  for (const session of state.sessions) {
    if (session.sessionId && needsUser(state.statuses[session.sessionId])) count++;
  }
  return count;
}

/**
 * The same count for one project's consoles — the chip beside that repository in the navigation
 * (AGT-012). A console opened in a context folder belongs to no project and counts toward none.
 *
 * A number per project rather than one map of all of them: a selector that builds an object hands
 * the store a new one on every read, and each row only needs its own.
 */
export function projectAttentionCount(state: Pick<AgentsState, "sessions" | "statuses">, projectId: string): number {
  let count = 0;
  for (const session of state.sessions) {
    if (session.projectId === projectId && session.sessionId && needsUser(state.statuses[session.sessionId])) count++;
  }
  return count;
}
