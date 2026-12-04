import { create } from "zustand";
import { deleteAgentTask, listAgentTasks, saveAgentTask } from "../lib/ipc/commands";
import { openingPrompt, reconcile } from "../lib/agents/tasks";
import type { AgentPreset } from "../lib/agents/presets";
import type { AgentTask } from "../types/domain";
import { useAgentsStore } from "./agentsStore";

/** What starting a task needs beyond the task itself: who works on it, and where. */
export interface StartRequest {
  preset: AgentPreset;
  /** The project's folder. */
  cwd: string;
  /** With a name, the task runs in a new worktree of the project (GIT-050). */
  worktree?: { name: string; base?: string | undefined } | undefined;
}

interface AgentTasksState {
  /** The workspace the tasks below belong to; null before the first load. */
  workspaceId: string | null;
  tasks: AgentTask[];
  loading: boolean;
  error: string | null;

  load: (workspaceId: string) => Promise<void>;
  /** Creates or replaces a task and puts the stored row in the list. */
  save: (task: AgentTask) => Promise<AgentTask>;
  remove: (id: string) => Promise<void>;
  /** Launches a console on the task's goal and links the two (TASK-004). */
  start: (id: string, request: StartRequest) => Promise<void>;
}

let watching = false;

export const useAgentTasksStore = create<AgentTasksState>((set, get) => {
  const put = (task: AgentTask) =>
    set((s) => ({
      tasks: s.tasks.some((t) => t.id === task.id) ? s.tasks.map((t) => (t.id === task.id ? task : t)) : [...s.tasks, task],
    }));

  /**
   * Stores what a console's report changes for its task (TASK-003). The board is not open most of
   * the time, and an agent calling its task done must reach the database either way — so this
   * listens for the app's lifetime, like the consoles' own state.
   */
  const settle = (task: AgentTask) => {
    if (!task.console_key) return;
    const agents = useAgentsStore.getState();
    const sessionId = agents.sessions.find((s) => s.key === task.console_key)?.sessionId;
    const next = sessionId ? reconcile(task, agents.statuses[sessionId]) : null;
    if (!next) return;
    put(next); // at once, so the same report is not acted on twice while the save is in flight
    saveAgentTask(next)
      .then(put)
      // Not stored: the card goes back to where the database has it.
      .catch(() => put(task));
  };

  const watch = () => {
    if (watching) return;
    watching = true;
    useAgentsStore.subscribe((agents, before) => {
      if (agents.statuses === before.statuses) return;
      for (const task of get().tasks) settle(task);
    });
  };

  return {
    workspaceId: null,
    tasks: [],
    loading: false,
    error: null,

    load: async (workspaceId) => {
      watch();
      set({ loading: true, error: null, workspaceId });
      try {
        const tasks = await listAgentTasks(workspaceId);
        // A slower answer for a workspace the user has already left must not replace the new one's.
        if (get().workspaceId !== workspaceId) return;
        set({ tasks, loading: false });
        // What an agent said while this workspace's tasks were not loaded is caught up here.
        for (const task of tasks) settle(task);
      } catch (e) {
        if (get().workspaceId === workspaceId) set({ tasks: [], loading: false, error: String(e) });
      }
    },

    save: async (task) => {
      const stored = await saveAgentTask(task);
      if (stored.workspace_id === get().workspaceId) put(stored);
      return stored;
    },

    remove: async (id) => {
      await deleteAgentTask(id);
      set((s) => ({ tasks: s.tasks.filter((t) => t.id !== id) }));
    },

    start: async (id, { preset, cwd, worktree }) => {
      const task = get().tasks.find((t) => t.id === id);
      if (!task) return;
      const key = await useAgentsStore.getState().launch({
        preset,
        cwd,
        projectId: task.project_id,
        worktree: worktree ? { repoPath: cwd, name: worktree.name, base: worktree.base } : undefined,
        // The tools a task is finished with travel on the map's server (AGT-022).
        repoContext: true,
        workspaceId: task.workspace_id,
        title: task.title,
        initialTask: openingPrompt(task),
      });
      // The console exists whatever happens next; a link that fails to store is said, not hidden.
      await get().save({ ...task, status: "active", console_key: key, result: "" });
    },
  };
});
