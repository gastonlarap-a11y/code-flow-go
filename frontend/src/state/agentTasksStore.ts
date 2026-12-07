import { create } from "zustand";
import {
  deleteAgentPipeline,
  deleteAgentTask,
  keepAgentRaceContender,
  listAgentPipelines,
  saveAgentPipeline,
  startAgentRace,
  startAgentTeam,
  listAgentTasks,
  saveAgentTask,
  startAgentTaskRun,
  stopAgentTaskRun,
} from "../lib/ipc/commands";
import { onAgentTaskChanged } from "../lib/ipc/events";
import { isLive, isStaleAnswer, TEAM, openingPrompt, reconcile, resumeInConsole } from "../lib/agents/tasks";
import { CALL_TEXT, callCount, callOf, type TaskCall } from "../lib/agents/taskCalls";
import { resumeCommandOf, type AgentPreset } from "../lib/agents/presets";
import { host } from "../lib/bridge/host";
import type { AgentContender, AgentPipeline, AgentTask } from "../types/domain";
import { allPresets, useAgentsStore } from "./agentsStore";
import { useAiRunStore } from "./aiRunStore";
import { translate } from "./languageStore";
import { useToastStore } from "./toastStore";
import { useUiStore } from "./uiStore";

/** What starting a task needs beyond the task itself: who works on it, and where. */
export interface StartRequest {
  preset: AgentPreset;
  /** The project's folder. */
  cwd: string;
  /** With a name, the task runs in a new worktree of the project (GIT-050). */
  worktree?: { name: string; base?: string | undefined } | undefined;
  /** The workspace's agent the console works as, "" or absent for none (AGT-031). */
  agentId?: string | undefined;
  /** Its name, for the console's header (AGT-033). */
  agentName?: string | undefined;
  /** The model and the effort the console is started on; "" or absent for its program's own (AGT-036). */
  model?: string | undefined;
  effort?: string | undefined;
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
  /** Begins a turn with no console (TASK-005); `message` is what to tell the agent after the first. */
  startUnattended: (
    id: string,
    options: {
      worktree: boolean;
      message?: string;
      pipeline?: string;
      agent?: string;
      /**
       * The model of a single turn, over the agent's own; "" or absent for the agent's (TASK-030).
       * For a pipeline, what its steps work on where their own agent names none (TASK-034).
       */
      model?: string;
      /** The engine `model` is a model of, for a pipeline; "" or absent for as routed. */
      provider?: string;
      /** The reasoning effort that goes with it, on the same terms; "" or absent for the engine's own. */
      effort?: string;
      /** Stop after each plan for it to be approved (TASK-028). */
      approvePlan?: boolean;
      /** The plan the run waits on stands: go on (TASK-028). */
      approve?: boolean;
    },
  ) => Promise<void>;
  /** Gives the task to several agents at once, each in a worktree of its own (TASK-012). */
  startRace: (id: string, contenders: AgentContender[], pipeline: string) => Promise<void>;
  /** Has a lead plan the task and its parts worked on, or goes on with a team that halted (TASK-014). */
  /**
   * With `reviewPlan`, the lead's plan waits to be read before its parts start (TASK-018). `model`
   * and `effort` are what its lead and parts work on where their own agent names none (TASK-034);
   * a team gone on with keeps the ones it was started with.
   */
  startTeam: (
    id: string,
    pipeline: string,
    options?: { reviewPlan?: boolean; provider?: string; model?: string; effort?: string },
  ) => Promise<void>;
  /** Ends a race in favour of one contender; the others are discarded (TASK-013). */
  keepContender: (taskId: string) => Promise<void>;
  /** The pipelines a task can be run through; empty until loaded (TASK-009). */
  pipelines: AgentPipeline[];
  /** The workspace `pipelines` was read for: each has its own beside the built-in ones (TASK-017). */
  pipelinesOf: string | null;
  loadPipelines: () => Promise<void>;
  /** Creates or replaces one of the workspace's own pipelines; rejects with the backend's reason. */
  savePipeline: (pipeline: AgentPipeline) => Promise<AgentPipeline>;
  deletePipeline: (id: string) => Promise<void>;
  /** Ends the task's unattended turn. */
  stopUnattended: (id: string) => Promise<void>;
  /**
   * Opens a console where the task's unattended turns worked, continuing their conversation, and
   * links it to the task (TASK-008) — from there on the task is the console's, like any other.
   */
  openInConsole: (id: string) => Promise<string | null>;
}

let watching = false;
/** What each task was last announced for, until it stops calling: the same halt is said once. */
const called = new Map<string, TaskCall>();
/** The task the last system notification was about: where the window goes when it comes back. */
let notifiedTask: string | null = null;
/** Why notifications cannot be shown, said once in the console rather than on every task. */
let notifyFailure: string | null = null;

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

  /**
   * Says that a task working with no console has come to need the person (TASK-043), once per
   * time it does: a system notification when the window is not in front — where nothing in the app
   * can be seen — and a toast when it is but the board is not on screen. On the board itself the
   * card moving to "Needs you" is the announcement.
   */
  const announce = (task: AgentTask) => {
    const mine = task.workspace_id === get().workspaceId;
    const peers = mine ? get().tasks.filter((other) => other.group_id !== "" && other.group_id === task.group_id && other.id !== task.id) : null;
    const call = callOf(task, peers);
    if (!call) {
      called.delete(task.id);
      return;
    }
    if (called.get(task.id) === call) return;
    called.set(task.id, call);

    const title = translate(call === "review" ? "tasks.notify.titleReview" : "tasks.notify.title", { title: task.title });
    const body = translate(CALL_TEXT[call], { n: callCount(task, call) });
    if (document.hasFocus()) {
      const onBoard = useUiStore.getState().activeView === "agents" && useAgentsStore.getState().mode === "board";
      if (!onBoard) useToastStore.getState().pushToast(`${title} — ${body}`, "info");
      return;
    }
    if (!useAgentsStore.getState().notify) return;
    // The board shows one workspace's tasks: coming back leads there only for one of them.
    if (mine) notifiedTask = task.id;
    host.notify(title, body).catch((error: unknown) => {
      // No bundle (server mode, `go run`) or turned off in System Settings: the board still says
      // it. Reported once, not on every task.
      const reason = String(error);
      if (reason !== notifyFailure) console.warn(`[tasks] system notification not shown: ${reason}`);
      notifyFailure = reason;
    });
  };

  const watch = () => {
    if (watching) return;
    watching = true;
    // Back from a task's notification: the board, where the card that called is.
    window.addEventListener("focus", () => {
      const id = notifiedTask;
      notifiedTask = null;
      if (!id || !get().tasks.some((task) => task.id === id)) return;
      useAgentsStore.getState().setMode("board");
      useUiStore.getState().setActiveView("agents");
    });
    useAgentsStore.subscribe((agents, before) => {
      if (agents.statuses === before.statuses) return;
      for (const task of get().tasks) settle(task);
    });
    // An unattended turn began or ended (TASK-005): the row comes whole, from Go. For the app's
    // lifetime, so the unsubscribe handle is not kept.
    void onAgentTaskChanged((task) => {
      if (task.workspace_id === get().workspaceId) put(task);
      announce(task);
      // A turn that ended is read from what it stored; its live lines are not kept beside it.
      if (task.run && !isLive(task.run)) useAiRunStore.getState().clear(task.run.id);
    });
    // A background turn's lines are read in the task's detail (TASK-029), which may be opened
    // long after the turn began: the log listens from here on, not from the detail's first render.
    useAiRunStore.getState().init();
  };

  return {
    workspaceId: null,
    tasks: [],
    loading: false,
    error: null,
    pipelines: [],
    pipelinesOf: null,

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

    start: async (id, { preset, cwd, worktree, agentId, agentName, model, effort }) => {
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
        agentId,
        agentName,
        model,
        effort,
        title: task.title,
        initialTask: openingPrompt(task),
      });
      // The console exists whatever happens next; a link that fails to store is said, not hidden.
      await get().save({ ...task, status: "active", console_key: key, result: "" });
    },

    startUnattended: async (id, { worktree, message, pipeline, agent, model, provider, effort, approvePlan, approve }) => {
      const answered = await startAgentTaskRun({
        task_id: id,
        worktree,
        message: message ?? "",
        provider: provider ?? "",
        model: model ?? "",
        effort: effort ?? "",
        pipeline: pipeline ?? "",
        agent: agent ?? "",
        approve_plan: approvePlan ?? false,
        approve: approve ?? false,
      });
      // The turn's own event may have arrived first, and says more.
      if (!isStaleAnswer(get().tasks.find((t) => t.id === id), answered)) put(answered);
    },

    startRace: async (id, contenders, pipeline) => {
      const workspaceId = get().workspaceId;
      try {
        const started = await startAgentRace({ task_id: id, contenders, pipeline });
        for (const task of started) {
          if (!isStaleAnswer(get().tasks.find((t) => t.id === task.id), task)) put(task);
        }
      } catch (e) {
        // Some contenders may have been made and started all the same: show what there is.
        if (workspaceId) await get().load(workspaceId);
        throw e;
      }
    },

    startTeam: async (id, pipeline, { reviewPlan = false, provider = "", model = "", effort = "" } = {}) => {
      const answered = await startAgentTeam({ task_id: id, pipeline, review_plan: reviewPlan, provider, model, effort });
      // As for a turn: the team's own news may have arrived first. A team's card has no live run
      // while its parts work, so what tells the two apart is the progress it carries.
      const held = get().tasks.find((t) => t.id === id);
      if (held?.pipeline === TEAM && held.progress && answered.progress && held.progress.step === "parts" && answered.progress.step === "plan") return;
      put(answered);
    },

    keepContender: async (taskId) => {
      // Read before asking: the one kept leaves the race at once, and when it goes on to its
      // pipeline's closing (TASK-020) its event says so before this answer arrives.
      const groupId = get().tasks.find((t) => t.id === taskId)?.group_id;
      const kept = await keepAgentRaceContender(taskId);
      // The others are gone from the database; drop them from the board with it.
      set((s) => ({
        tasks: s.tasks
          .filter((t) => t.id === taskId || !groupId || t.group_id !== groupId)
          // What its closing has announced meanwhile says more than the answer.
          .map((t) => (t.id === taskId && !isStaleAnswer(t, kept) ? kept : t)),
      }));
    },

    loadPipelines: async () => {
      const workspaceId = get().workspaceId;
      if (!workspaceId || (get().pipelinesOf === workspaceId && get().pipelines.length > 0)) return;
      try {
        const pipelines = await listAgentPipelines(workspaceId);
        // A slower answer for a workspace the user has already left must not replace the new one's.
        if (get().workspaceId === workspaceId) set({ pipelines, pipelinesOf: workspaceId });
      } catch {
        // Without the list the dialog offers a single turn, which always works.
      }
    },

    savePipeline: async (pipeline) => {
      const workspaceId = get().workspaceId;
      if (!workspaceId) throw new Error("no workspace");
      const stored = await saveAgentPipeline(workspaceId, pipeline);
      if (get().workspaceId !== workspaceId) return stored;
      set((s) => ({
        pipelines: s.pipelines.some((p) => p.id === stored.id)
          ? s.pipelines.map((p) => (p.id === stored.id ? stored : p))
          : [...s.pipelines, stored],
      }));
      return stored;
    },

    deletePipeline: async (id) => {
      const workspaceId = get().workspaceId;
      if (!workspaceId) return;
      await deleteAgentPipeline(workspaceId, id);
      if (get().workspaceId === workspaceId) set((s) => ({ pipelines: s.pipelines.filter((p) => p.id !== id) }));
    },

    stopUnattended: (id) => stopAgentTaskRun(id),

    openInConsole: async (id) => {
      const task = get().tasks.find((t) => t.id === id);
      const run = task?.run;
      if (!task || !run || isLive(run)) return null;
      const agents = useAgentsStore.getState();
      const preset = allPresets(agents.userPresets).find((p) => p.id === run.provider) ?? allPresets(agents.userPresets)[0];
      if (!preset) return null;
      const key = await agents.launch({
        preset,
        cwd: run.work_path,
        projectId: task.project_id,
        // Shown as the console's own worktree, so its changes, the check and the merge are where
        // they are for any other agent (AGT-023).
        // The task's, not the console's: closing the console leaves it (AGT-038).
        existingWorktree: run.branch ? { path: run.work_path, branch: run.branch, repoPath: run.repo_path, base: null, ofTask: true } : undefined,
        repoContext: true,
        workspaceId: task.workspace_id,
        title: task.title,
        openingCommand: resumeInConsole(run) ?? resumeCommandOf(preset, preset.command),
      });
      await get().save({ ...task, console_key: key });
      return key;
    },
  };
});
