import { create } from "zustand";
import {
  closeTerminal,
  getSetting,
  listTerminals,
  openAgentTerminal,
  setSetting,
  worktreeAdd,
  writeTerminal,
} from "../lib/ipc/commands";
import { onTerminalExit, onTerminalState } from "../lib/ipc/events";
import type { TerminalStatus } from "../types/domain";
import {
  BUILTIN_PRESETS,
  PRESETS_SETTING,
  parseUserPresets,
  resumeCommandOf,
  serializeUserPresets,
  type AgentPreset,
} from "../lib/agents/presets";
import { AGENTS_SETTING, parseAgents, serializeAgents, type AgentSessionRecord } from "../lib/agents/persist";
import type { AgentLayout } from "../lib/agents/layout";
import { useUiStore } from "./uiStore";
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
  title?: string | undefined;
}

interface AgentsState {
  sessions: AgentSession[];
  /** Every Go session's last reported state — the dock's too — keyed by Go session id. */
  statuses: Record<string, TerminalStatus>;
  layout: AgentLayout;
  focusedKey: string | null;
  maximizedKey: string | null;
  /** Keys whose input is mirrored to each other (AGT-014). */
  syncKeys: string[];
  userPresets: AgentPreset[];
  ready: boolean;

  init: () => Promise<void>;
  launch: (request: LaunchRequest) => Promise<string>;
  /** Starts a stopped console again, with its preset's resume command. */
  start: (key: string) => Promise<void>;
  startAll: () => Promise<void>;
  stop: (key: string) => Promise<void>;
  /** Stops it and forgets it. A worktree it ran in stays — removing one is its own decision. */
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

  const presetById = (id: string) => allPresets(get().userPresets).find((p) => p.id === id);

  /**
   * A console asked for the user while they look elsewhere: say so once, by name (AGT-012). Not
   * while the agents view is open — the pane's border and dot already say it there.
   */
  const announceAttention = (sessionId: string) => {
    const session = get().sessions.find((s) => s.sessionId === sessionId);
    if (!session || useUiStore.getState().activeView === "agents") return;
    useToastStore.getState().pushToast(translate("agents.toastAttention", { title: session.title }), "info");
  };

  return {
    sessions: [],
    statuses: {},
    layout: "auto",
    focusedKey: null,
    maximizedKey: null,
    syncKeys: [],
    userPresets: [],
    ready: false,

    init: async () => {
      if (!listening) {
        listening = true;
        // Subscribed once for the app's lifetime: the badge and the toasts need states while the
        // view is closed, which is most of the time.
        await onTerminalState((status) => {
          const before = get().statuses[status.id]?.state;
          set((s) => ({ statuses: { ...s.statuses, [status.id]: status } }));
          if (status.state === "attention" && before !== "attention") announceAttention(status.id);
        });
        await onTerminalExit(({ id }) => {
          set((s) => ({ sessions: s.sessions.map((session) => (session.sessionId === id ? { ...session, sessionId: null } : session)) }));
          persist();
        });
      }

      const [rawLayout, rawPresets, live] = await Promise.all([
        getSetting(AGENTS_SETTING).catch(() => null),
        getSetting(PRESETS_SETTING).catch(() => null),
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
        statuses: { ...statuses, ...s.statuses },
        focusedKey: s.focusedKey ?? saved.sessions[0]?.key ?? null,
        ready: true,
      }));
    },

    launch: async ({ preset, cwd, projectId, worktree, title }) => {
      let runIn = cwd;
      let worktreeRef: AgentSession["worktree"] = null;
      if (worktree) {
        const created = await worktreeAdd(worktree.repoPath, worktree.name, worktree.base);
        runIn = created.path;
        worktreeRef = { path: created.path, branch: created.branch, repoPath: worktree.repoPath, base: worktree.base || null };
      }

      const sessionId = await openAgentTerminal({ cwd: runIn, command: preset.command, shellIntegration: true });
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
      };
      // A console maximized when another is launched gives the screen to the new one: focused but
      // hidden behind the old one would read as nothing having opened.
      set((s) => ({ sessions: [...s.sessions, session], focusedKey: key, maximizedKey: s.maximizedKey ? key : null }));
      persist();
      return key;
    },

    start: async (key) => {
      const session = get().sessions.find((s) => s.key === key);
      if (!session || session.sessionId) return;
      const command = resumeCommandOf(presetById(session.presetId), session.command);
      const sessionId = await openAgentTerminal({ cwd: session.cwd, command, shellIntegration: true });
      update(key, { sessionId });
      persist();
    },

    startAll: async () => {
      const stopped = get().sessions.filter((s) => !s.sessionId);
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
      persist();
    },

    remove: async (key) => {
      await get().stop(key);
      set((s) => {
        const sessions = s.sessions.filter((session) => session.key !== key);
        return {
          sessions,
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

    focus: (key) => set({ focusedKey: key }),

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

/** How many agent consoles want the user right now — the rail's badge (AGT-012). */
export function attentionCount(state: Pick<AgentsState, "sessions" | "statuses">): number {
  let count = 0;
  for (const session of state.sessions) {
    if (session.sessionId && needsUser(state.statuses[session.sessionId])) count++;
  }
  return count;
}
