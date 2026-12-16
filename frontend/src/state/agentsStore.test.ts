import { beforeEach, describe, expect, it, vi } from "vitest";
import type { TerminalStatus, WorktreeSync } from "../types/domain";
import type { AgentSession } from "./agentsStore";

// The one module that reaches Go, and the event bridge; nothing here should reach either.
vi.mock("../lib/ipc/commands", () => ({
  closeTerminal: vi.fn(() => Promise.resolve()),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  listTerminals: vi.fn(() => Promise.resolve([])),
  openAgentTerminal: vi.fn(() => Promise.resolve("go-1")),
  worktreeAdd: vi.fn(),
  worktreeSync: vi.fn(() => Promise.resolve(syncOf("current", 0))),
  writeTerminal: vi.fn(() => Promise.resolve()),
}));
const handlers: {
  state?: (s: TerminalStatus) => void;
  exit?: (e: { id: string }) => void;
  gitDone?: (e: { op: string; success: boolean; message: string }) => void;
} = {};
vi.mock("../lib/ipc/events", () => ({
  onTerminalState: vi.fn((h: (s: TerminalStatus) => void) => {
    handlers.state = h;
    return Promise.resolve(() => {});
  }),
  onTerminalExit: vi.fn((h: (e: { id: string }) => void) => {
    handlers.exit = h;
    return Promise.resolve(() => {});
  }),
  onGitDone: vi.fn((h: (e: { op: string; success: boolean; message: string }) => void) => {
    handlers.gitDone = h;
    return Promise.resolve(() => {});
  }),
}));
function syncOf(status: WorktreeSync["status"], behind: number): WorktreeSync {
  return { status, base: "main", target: "main", behind, ahead: 0, files: [], commits: [], message: null };
}
// The window's focus, and the system notification it decides on (AGT-012). This file runs in the
// node environment, so the two browser globals the store reads are stood in for here.
const focusListeners: Array<() => void> = [];
const windowState = { focused: true };
vi.stubGlobal("window", {
  addEventListener: (type: string, listener: () => void) => {
    if (type === "focus") focusListeners.push(listener);
  },
});
vi.stubGlobal("document", { hasFocus: () => windowState.focused });
const notified: string[] = [];
vi.mock("../lib/bridge/host", () => ({
  host: {
    notify: vi.fn((title: string) => {
      notified.push(title);
      return Promise.resolve();
    }),
  },
}));
const toasts: string[] = [];
vi.mock("./toastStore", () => ({ useToastStore: { getState: () => ({ pushToast: (m: string) => toasts.push(m) }) } }));

const api = vi.mocked(await import("../lib/ipc/commands"));
const { useAgentsStore, attentionCount, projectAttentionCount } = await import("./agentsStore");
const { useUiStore } = await import("./uiStore");
const { BUILTIN_PRESETS } = await import("../lib/agents/presets");
const { parseAgents, serializeAgents } = await import("../lib/agents/persist");

const claude = BUILTIN_PRESETS.find((p) => p.id === "claude")!;
const status = (id: string, state: TerminalStatus["state"]): TerminalStatus => ({
  id,
  state,
  title: "",
  cwd: "/w",
  command: "claude",
  exit_code: null,
  shell_integration: true,
  started_at: 1,
  last_output_at: 2,
  exact: false,
  asking: "",
  asking_tool: "",
  agent_session: "",
  declared: "",
  note: "",
  permission_mode: "",
  context: null,
  dialog: false,
});

beforeEach(async () => {
  vi.clearAllMocks();
  toasts.length = 0;
  useAgentsStore.setState({
    sessions: [],
    statuses: {},
    syncKeys: [],
    focusedKey: null,
    maximizedKey: null,
    userPresets: [],
    worktreeSyncs: {},
    pendingRestarts: {},
  });
  await useAgentsStore.getState().init();
});

describe("agentsStore", () => {
  it("launches a preset in a new worktree and focuses it", async () => {
    api.worktreeAdd.mockResolvedValueOnce({
      path: "/data/worktrees/repo-ab/fix",
      branch: "agent/fix",
      head: "abc",
      main: false,
      managed: true,
      ahead: 0,
      behind: 0,
      changed: 0,
      prunable: false,
    });

    const key = await useAgentsStore
      .getState()
      .launch({
        preset: claude,
        cwd: "/w/repo",
        projectId: "p1",
        worktree: { repoPath: "/w/repo", name: "fix", base: "develop" },
        repoContext: true,
        workspaceId: "ws1",
        agentId: "agent-7",
      });

    expect(api.worktreeAdd).toHaveBeenCalledWith("/w/repo", "fix", "develop");
    expect(api.openAgentTerminal).toHaveBeenCalledWith({
      cwd: "/data/worktrees/repo-ab/fix",
      command: "claude",
      shellIntegration: true,
      repoContext: true,
      workspaceId: "ws1",
      // The workspace's agent it works as rides on every start (AGT-031).
      agentId: "agent-7",
    });
    const session = useAgentsStore.getState().sessions[0]!;
    expect(session).toMatchObject({
      key,
      sessionId: "go-1",
      title: "Claude Code · fix",
      worktree: { branch: "agent/fix", repoPath: "/w/repo", base: "develop" },
      repoContext: true,
      workspaceId: "ws1",
      agentId: "agent-7",
    });
    expect(useAgentsStore.getState().focusedKey).toBe(key);
  });

  it("restores the last run's consoles stopped, and resumes one with its preset's resume command", async () => {
    api.getSetting.mockImplementation((key: string) =>
      Promise.resolve(
        key === "agents_layout"
          ? serializeAgents({
              layout: "grid",
              // A session id from the last run that Go no longer has: restored stopped.
              sessions: [
                {
                  key: "k1",
                  title: "Claude",
                  presetId: "claude",
                  command: "claude",
                  cwd: "/w",
                  projectId: null,
                  workspaceId: "ws1",
                  agentId: "agent-7",
                  worktree: null,
                  repoContext: true,
                  sessionId: "go-old",
                },
              ],
            })
          : null,
      ),
    );
    useAgentsStore.setState({ sessions: [] });
    await useAgentsStore.getState().init();

    expect(useAgentsStore.getState().layout).toBe("grid");
    expect(useAgentsStore.getState().sessions[0]).toMatchObject({ key: "k1", sessionId: null });
    expect(api.openAgentTerminal).not.toHaveBeenCalled();

    await useAgentsStore.getState().start("k1");
    // Resumed with the map it was launched with (AGT-018).
    expect(api.openAgentTerminal).toHaveBeenCalledWith({
      cwd: "/w",
      command: "claude --continue",
      shellIntegration: true,
      repoContext: true,
      workspaceId: "ws1",
      // A restart is told the same agent as the launch was.
      agentId: "agent-7",
    });
    expect(useAgentsStore.getState().sessions[0]!.sessionId).toBe("go-1");
    api.getSetting.mockImplementation(() => Promise.resolve(null));
  });

  it("changes who a console works as: a running one is started again, a stopped one is told at its next start (AGT-033)", async () => {
    const session = (fields: Partial<AgentSession>): AgentSession => ({
      key: "k1", title: "Claude", presetId: "claude", command: "claude", cwd: "/w", projectId: null,
      workspaceId: "ws1", agentId: null, worktree: null, repoContext: true, sessionId: null, ...fields,
    });

    useAgentsStore.setState({ sessions: [session({ sessionId: "go-old" })] });
    await useAgentsStore.getState().setAgent("k1", { id: "agent-7", name: "Architect" });

    expect(api.closeTerminal).toHaveBeenCalledWith("go-old");
    // Started again with its resume command, so it goes on in the conversation it had.
    expect(api.openAgentTerminal).toHaveBeenCalledWith(
      expect.objectContaining({ command: "claude --continue", agentId: "agent-7", workspaceId: "ws1" }),
    );
    expect(useAgentsStore.getState().sessions[0]).toMatchObject({ agentId: "agent-7", agentName: "Architect", sessionId: "go-1" });

    // The same agent again changes nothing and restarts nothing.
    api.openAgentTerminal.mockClear();
    await useAgentsStore.getState().setAgent("k1", { id: "agent-7", name: "Architect" });
    expect(api.openAgentTerminal).not.toHaveBeenCalled();

    // A stopped console is only told who it is; nothing is started for it.
    useAgentsStore.setState({ sessions: [session({ agentId: "agent-7", agentName: "Architect" })] });
    await useAgentsStore.getState().setAgent("k1", null);
    expect(api.openAgentTerminal).not.toHaveBeenCalled();
    const stopped = useAgentsStore.getState().sessions[0]!;
    expect(stopped.agentId).toBeNull();
    expect(stopped.agentName).toBeUndefined();
  });

  it("reattaches to the sessions Go still runs after a renderer reload, and only to those", async () => {
    const record = (key: string, sessionId: string) => ({
      key, title: key, presetId: "shell", command: "", cwd: "/w", projectId: null, workspaceId: null, agentId: null, worktree: null, repoContext: false, sessionId,
    });
    api.getSetting.mockImplementation((key: string) =>
      Promise.resolve(
        key === "agents_layout"
          ? serializeAgents({ layout: "auto", sessions: [record("live", "go-live"), record("gone", "go-gone"), record("done", "go-done")] })
          : null,
      ),
    );
    api.listTerminals.mockResolvedValueOnce([status("go-live", "idle"), status("go-done", "exited")]);
    useAgentsStore.setState({ sessions: [], statuses: {} });
    await useAgentsStore.getState().init();

    expect(useAgentsStore.getState().sessions.map((s) => [s.key, s.sessionId])).toEqual([
      ["live", "go-live"],
      ["gone", null],
      ["done", null],
    ]);
    api.getSetting.mockImplementation(() => Promise.resolve(null));
  });

  it("sends an opening task on the first launch only, never storing it", async () => {
    const key = await useAgentsStore
      .getState()
      .launch({ preset: claude, cwd: "/w", projectId: null, initialTask: "arregla el test" });

    // AGT-034: beside the command, as it was written — Go hands it over through a file.
    expect(api.openAgentTerminal).toHaveBeenLastCalledWith(
      expect.objectContaining({ command: claude.command, task: "arregla el test" }),
    );
    const stored = useAgentsStore.getState().sessions.find((s) => s.key === key);
    expect(stored?.command).toBe(claude.command);
  });

  // AGT-036: unlike the task, the model and the effort are the console's for good.
  it("starts a console on the model and effort chosen for it, on every start", async () => {
    const key = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null, model: "opus", effort: "xhigh" });

    expect(api.openAgentTerminal).toHaveBeenLastCalledWith(expect.objectContaining({ command: claude.command, model: "opus", effort: "xhigh" }));
    const session = useAgentsStore.getState().sessions.find((s) => s.key === key);
    expect(session).toMatchObject({ command: claude.command, model: "opus", effort: "xhigh" });
    // Kept across a relaunch of the app: the saved layout carries them, and reads them back.
    const restored = parseAgents(serializeAgents({ layout: "grid", sessions: session ? [session] : [] }));
    expect(restored.sessions[0]).toMatchObject({ model: "opus", effort: "xhigh" });

    await useAgentsStore.getState().stop(key);
    await useAgentsStore.getState().start(key);
    expect(api.openAgentTerminal).toHaveBeenLastCalledWith(expect.objectContaining({ command: "claude --continue", model: "opus", effort: "xhigh" }));
  });

  it("names neither for a console that none was chosen for", async () => {
    const key = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null, model: "", effort: "" });

    const sent = api.openAgentTerminal.mock.lastCall?.[0];
    expect(sent && "model" in sent).toBe(false);
    expect(sent && "effort" in sent).toBe(false);
    const stored = useAgentsStore.getState().sessions.find((s) => s.key === key);
    expect(stored && "model" in stored).toBe(false);
  });

  it("sends no task with a command that resumes a conversation", async () => {
    await useAgentsStore
      .getState()
      .launch({ preset: claude, cwd: "/w", projectId: null, initialTask: "arregla el test", openingCommand: "claude --resume abc" });

    const sent = api.openAgentTerminal.mock.lastCall?.[0];
    expect(sent).toMatchObject({ command: "claude --resume abc" });
    expect(sent).not.toHaveProperty("task");
  });

  // TASK-031: a console not heard from is read from what Go holds, and one Go no longer has is stopped.
  it("notes when a session was opened, and asks Go again for the ones not heard from", async () => {
    api.openAgentTerminal.mockResolvedValueOnce("go-silent");
    const silent = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    api.openAgentTerminal.mockResolvedValueOnce("go-gone");
    const gone = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    expect(useAgentsStore.getState().openedAt["go-silent"]).toBeTypeOf("number");

    handlers.state?.(status("go-silent", "running"));
    api.listTerminals.mockResolvedValueOnce([status("go-silent", "idle")]);
    await useAgentsStore.getState().refreshStatuses();

    const state = useAgentsStore.getState();
    // The event is newer than the list.
    expect(state.statuses["go-silent"]?.state).toBe("running");
    expect(state.sessions.find((s) => s.key === silent)?.sessionId).toBe("go-silent");
    expect(state.sessions.find((s) => s.key === gone)?.sessionId).toBeNull();
  });

  it("shows a console launched while another is maximized", async () => {
    const first = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    useAgentsStore.getState().toggleMaximized(first);
    const second = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    expect(useAgentsStore.getState()).toMatchObject({ focusedKey: second, maximizedKey: second });
  });

  it("marks a console stopped when its shell exits", async () => {
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    handlers.exit?.({ id: "go-1" });
    expect(useAgentsStore.getState().sessions[0]!.sessionId).toBeNull();
  });

  it("mirrors typing to every synced console, and only to them", async () => {
    api.openAgentTerminal.mockResolvedValueOnce("go-a").mockResolvedValueOnce("go-b").mockResolvedValueOnce("go-c");
    const a = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    const b = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });

    useAgentsStore.getState().write(a, "x");
    expect(api.writeTerminal.mock.calls).toEqual([["go-a", "x"]]);

    useAgentsStore.getState().toggleSync(a);
    useAgentsStore.getState().toggleSync(b);
    api.writeTerminal.mockClear();
    useAgentsStore.getState().write(b, "y");
    // Each console has its own queue, so only the set of calls is fixed, not their interleaving.
    await vi.waitFor(() =>
      expect([...api.writeTerminal.mock.calls].sort(([a], [b]) => a.localeCompare(b))).toEqual([
        ["go-a", "y"],
        ["go-b", "y"],
      ]),
    );
  });

  it("counts the consoles that want the user and announces attention only away from the view", async () => {
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    useUiStore.setState({ activeView: "home" });

    handlers.state?.(status("go-1", "running"));
    expect(attentionCount(useAgentsStore.getState())).toBe(0);

    handlers.state?.(status("go-1", "attention"));
    expect(attentionCount(useAgentsStore.getState())).toBe(1);
    expect(toasts).toHaveLength(1);

    // A repeat of the same state is not a new request.
    handlers.state?.(status("go-1", "attention"));
    expect(toasts).toHaveLength(1);

    useUiStore.setState({ activeView: "agents" });
    handlers.state?.(status("go-1", "running"));
    handlers.state?.(status("go-1", "attention"));
    expect(toasts).toHaveLength(1);

    handlers.state?.(status("go-1", "waiting_input"));
    expect(attentionCount(useAgentsStore.getState())).toBe(1);
  });

  it("counts one project's waiting consoles apart, and a console in a context folder toward none", async () => {
    api.openAgentTerminal.mockResolvedValueOnce("go-1").mockResolvedValueOnce("go-2").mockResolvedValueOnce("go-3");
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/a", projectId: "p1" });
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/b", projectId: "p2" });
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/docs", projectId: null });
    useUiStore.setState({ activeView: "agents" });

    handlers.state?.(status("go-1", "waiting_input"));
    handlers.state?.(status("go-2", "running"));
    handlers.state?.(status("go-3", "attention"));

    const state = useAgentsStore.getState();
    expect(projectAttentionCount(state, "p1")).toBe(1);
    expect(projectAttentionCount(state, "p2")).toBe(0);
    // The folder's console still counts toward the whole, which is the badge on Agents.
    expect(attentionCount(state)).toBe(2);
  });

  it("notifies the system only with the window in the back, and shows that console when it returns", async () => {
    const key = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null, title: "Builder" });
    await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null, title: "Other" });
    useUiStore.setState({ activeView: "home" });
    notified.length = 0;

    windowState.focused = true;
    handlers.state?.(status("go-1", "running"));
    handlers.state?.(status("go-1", "waiting_input"));
    expect(notified).toEqual([]);

    windowState.focused = false;
    handlers.state?.(status("go-1", "running"));
    handlers.state?.(status("go-1", "waiting_input")); // its turn ended
    expect(notified).toHaveLength(1);
    expect(notified[0]).toContain("Builder");

    for (const listener of focusListeners) listener();
    expect(useAgentsStore.getState().focusedKey).toBe(key);
    expect(useUiStore.getState().activeView).toBe("agents");

    await useAgentsStore.getState().setNotify(false);
    handlers.state?.(status("go-1", "attention"));
    expect(notified).toHaveLength(1);
    expect(api.setSetting).toHaveBeenCalledWith("agents_notify", "false");
    await useAgentsStore.getState().setNotify(true);
    windowState.focused = true;
  });

  it("sends keystrokes in order, joining what is typed while a write is in flight", async () => {
    const key = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    let release: () => void = () => {};
    api.writeTerminal.mockClear();
    api.writeTerminal.mockImplementationOnce(() => new Promise<void>((resolve) => (release = resolve)));

    for (const ch of "echo") useAgentsStore.getState().write(key, ch);
    expect(api.writeTerminal.mock.calls).toEqual([["go-1", "e"]]);

    release();
    await vi.waitFor(() => expect(api.writeTerminal.mock.calls).toEqual([["go-1", "e"], ["go-1", "cho"]]));
  });

  it("removes a console: stops it, unfocuses it and drops it from sync", async () => {
    const key = await useAgentsStore.getState().launch({ preset: claude, cwd: "/w", projectId: null });
    useAgentsStore.getState().toggleSync(key);
    await useAgentsStore.getState().remove(key);

    expect(api.closeTerminal).toHaveBeenCalledWith("go-1");
    expect(useAgentsStore.getState()).toMatchObject({ sessions: [], syncKeys: [], focusedKey: null });
  });

  describe("a console's worktree follows its base (AGT-041)", () => {
    const inWorktree = (sessionId: string | null): AgentSession =>
      ({
        key: "k1",
        presetId: "codex",
        command: "codex",
        title: "Codex · b",
        cwd: "/wt/b",
        projectId: null,
        sessionId,
        worktree: { path: "/wt/b", branch: "agent/b", repoPath: "/w/repo", base: "main" },
      }) as AgentSession;

    it("looks either side of a start, and says so when Go caught the worktree up", async () => {
      useAgentsStore.setState({ sessions: [inWorktree(null)] });
      api.worktreeSync.mockResolvedValueOnce(syncOf("behind", 2)).mockResolvedValueOnce(syncOf("current", 0));

      await useAgentsStore.getState().start("k1");

      expect(api.worktreeSync).toHaveBeenNthCalledWith(1, "/wt/b", "main", true);
      expect(api.worktreeSync).toHaveBeenNthCalledWith(2, "/wt/b", "main", true);
      const order = (fn: { mock: { invocationCallOrder: number[] } }, i: number) => fn.mock.invocationCallOrder[i]!;
      expect(order(api.worktreeSync, 0)).toBeLessThan(order(api.openAgentTerminal, 0));
      expect(order(api.openAgentTerminal, 0)).toBeLessThan(order(api.worktreeSync, 1));
      expect(toasts).toHaveLength(1);
      expect(toasts[0]).toContain("main");
    });

    it("catches up at a turn's end an agent no hook follows, and only looks at one a hook does", async () => {
      useAgentsStore.setState({ sessions: [inWorktree("go-9")] });
      handlers.state!(status("go-9", "running"));
      api.worktreeSync.mockResolvedValueOnce(syncOf("advanced", 1));

      handlers.state!(status("go-9", "idle"));
      await vi.waitFor(() => expect(api.worktreeSync).toHaveBeenCalledWith("/wt/b", "main", false));
      await vi.waitFor(() => expect(toasts).toHaveLength(1));

      vi.clearAllMocks();
      handlers.state!({ ...status("go-9", "running"), exact: true });
      handlers.state!({ ...status("go-9", "idle"), exact: true });
      await vi.waitFor(() => expect(api.worktreeSync).toHaveBeenCalledWith("/wt/b", "main", true));
    });

    it("looks at every console's worktree after a fetch, and keeps what it found for the pane", async () => {
      useAgentsStore.setState({ sessions: [inWorktree(null)] });
      api.worktreeSync.mockResolvedValueOnce({ ...syncOf("diverged", 3), ahead: 1 });

      handlers.gitDone!({ op: "fetch", success: true, message: "" });

      await vi.waitFor(() => expect(useAgentsStore.getState().worktreeSyncs.k1?.status).toBe("diverged"));
      expect(api.worktreeSync).toHaveBeenCalledWith("/wt/b", "main", true);
      handlers.gitDone!({ op: "fetch", success: false, message: "offline" });
      expect(api.worktreeSync).toHaveBeenCalledTimes(1);
    });
  });

  describe("an updated CLI marks its open consoles and restarts none (AGT-042)", () => {
    const consoleOf = (key: string, command: string, sessionId: string | null): AgentSession =>
      ({ key, presetId: command, command, title: key, cwd: "/w", projectId: null, sessionId, worktree: null }) as AgentSession;

    const open = () =>
      useAgentsStore.setState({
        sessions: [
          consoleOf("waiting", "claude", "go-a"),
          consoleOf("working", "claude --continue", "go-b"),
          consoleOf("other", "codex", "go-c"),
          consoleOf("stopped", "claude", null),
        ],
        statuses: {
          "go-a": status("go-a", "waiting_input"),
          "go-b": status("go-b", "running"),
          "go-c": status("go-c", "waiting_input"),
        },
      });

    it("marks every live console of that CLI, between turns or not, and touches none", () => {
      open();

      useAgentsStore.getState().cliUpdated("claude", "2.2.0");

      expect(api.closeTerminal).not.toHaveBeenCalled();
      expect(api.openAgentTerminal).not.toHaveBeenCalled();
      expect(Object.keys(useAgentsStore.getState().pendingRestarts).sort()).toEqual(["waiting", "working"]);
      expect(useAgentsStore.getState().pendingRestarts.waiting).toMatchObject({ cli: "claude", version: "2.2.0" });

      // A turn ending is no reason to restart either.
      handlers.state!(status("go-b", "waiting_input"));
      expect(api.closeTerminal).not.toHaveBeenCalled();
    });

    it("restarts the one the person asks for, in its conversation, and takes its mark off", async () => {
      open();
      api.openAgentTerminal.mockResolvedValue("go-new");
      useAgentsStore.getState().cliUpdated("claude", "2.2.0");

      await useAgentsStore.getState().restartNow("waiting");

      expect(api.closeTerminal).toHaveBeenCalledTimes(1);
      expect(api.closeTerminal).toHaveBeenCalledWith("go-a");
      expect(api.openAgentTerminal.mock.calls[0]![0]).toMatchObject({ command: "claude --continue" });
      expect(Object.keys(useAgentsStore.getState().pendingRestarts)).toEqual(["working"]);
    });

    it("restarts every marked console on request, and a console that stops loses its mark", async () => {
      open();
      api.openAgentTerminal.mockResolvedValue("go-new");
      useAgentsStore.getState().cliUpdated("claude", "2.2.0");

      await useAgentsStore.getState().stop("working");
      expect(Object.keys(useAgentsStore.getState().pendingRestarts)).toEqual(["waiting"]);

      await useAgentsStore.getState().restartPending();
      expect(api.closeTerminal).toHaveBeenCalledWith("go-a");
      expect(useAgentsStore.getState().pendingRestarts).toEqual({});
    });
  });

  describe("a console keeps its own conversation and its own folders (AGT-043, AGT-044)", () => {
    const consoleOf = (key: string, sessionId: string | null, more: Partial<AgentSession> = {}): AgentSession =>
      ({ key, presetId: "claude", command: "claude", title: key, cwd: "/w", projectId: null, sessionId, worktree: null, ...more }) as AgentSession;

    it("remembers the conversation its agent reports, and asks for that one on the next start", async () => {
      useAgentsStore.setState({ sessions: [consoleOf("a", "go-a"), consoleOf("b", "go-b")] });
      await useAgentsStore.getState().init();
      api.openAgentTerminal.mockResolvedValue("go-new");

      // Two consoles in one folder, each in a conversation of its own.
      handlers.state!({ ...status("go-a", "waiting_input"), agent_session: "conv-a" });
      handlers.state!({ ...status("go-b", "waiting_input"), agent_session: "conv-b" });
      expect(useAgentsStore.getState().sessions.map((s) => s.agentSession)).toEqual(["conv-a", "conv-b"]);

      await useAgentsStore.getState().restartNow("b");

      expect(api.openAgentTerminal.mock.calls[0]![0]).toMatchObject({ command: "claude --continue", resumeSession: "conv-b" });
      // Stopped, it still knows which was its own.
      expect(useAgentsStore.getState().sessions[1]!.agentSession).toBe("conv-b");
    });

    it("sends no conversation for a console whose agent never reported one", async () => {
      useAgentsStore.setState({ sessions: [consoleOf("a", null)] });
      api.openAgentTerminal.mockResolvedValue("go-new");

      await useAgentsStore.getState().start("a");

      expect(api.openAgentTerminal.mock.calls[0]![0]).not.toHaveProperty("resumeSession");
      expect(api.openAgentTerminal.mock.calls[0]![0]).not.toHaveProperty("extraFolders");
    });

    it("hands its own folders over at launch and again on every start", async () => {
      const extraFolders = [{ path: "/other/api", writable: false }];
      api.openAgentTerminal.mockResolvedValue("go-1");

      const key = await useAgentsStore.getState().launch({
        preset: { id: "claude", label: "Claude Code", command: "claude", resumeCommand: "claude --continue", worktree: false, builtin: true },
        cwd: "/w",
        projectId: null,
        repoContext: false,
        extraFolders,
      });

      expect(api.openAgentTerminal.mock.calls[0]![0]).toMatchObject({ repoContext: false, extraFolders });
      expect(useAgentsStore.getState().sessions.find((s) => s.key === key)!.extraFolders).toEqual(extraFolders);

      await useAgentsStore.getState().restartNow(key);
      expect(api.openAgentTerminal.mock.calls[1]![0]).toMatchObject({ command: "claude --continue", extraFolders });
    });

    it("starts in plan mode at launch and again on every start (AGT-046)", async () => {
      api.openAgentTerminal.mockResolvedValue("go-1");

      const key = await useAgentsStore.getState().launch({
        preset: { id: "claude", label: "Claude Code", command: "claude", resumeCommand: "claude --continue", worktree: false, builtin: true },
        cwd: "/w",
        projectId: null,
        planMode: true,
      });

      expect(api.openAgentTerminal.mock.calls[0]![0]).toMatchObject({ planMode: true });
      expect(useAgentsStore.getState().sessions.find((s) => s.key === key)!.planMode).toBe(true);

      await useAgentsStore.getState().restartNow(key);
      expect(api.openAgentTerminal.mock.calls[1]![0]).toMatchObject({ command: "claude --continue", planMode: true });
    });

    it("starts at the permissions chosen, on every start, and only at a level its CLI is offered (AGT-048)", async () => {
      api.openAgentTerminal.mockResolvedValue("go-1");
      const claudePreset = { id: "claude", label: "Claude Code", command: "claude", resumeCommand: "claude --continue", worktree: false, builtin: true };

      const key = await useAgentsStore.getState().launch({ preset: claudePreset, cwd: "/w", projectId: null, autonomy: "free" });
      expect(api.openAgentTerminal.mock.calls[0]![0]).toMatchObject({ autonomy: "free" });
      await useAgentsStore.getState().restartNow(key);
      expect(api.openAgentTerminal.mock.calls[1]![0]).toMatchObject({ command: "claude --continue", autonomy: "free" });

      const codexPreset = { id: "codex", label: "Codex", command: "codex", worktree: false, builtin: true };
      const codex = await useAgentsStore.getState().launch({ preset: codexPreset, cwd: "/w", projectId: null, autonomy: "free" });
      expect(api.openAgentTerminal.mock.calls[2]![0]).not.toHaveProperty("autonomy");
      expect(useAgentsStore.getState().sessions.find((s) => s.key === codex)!.autonomy).toBeUndefined();
    });

    it("resumes another conversation of its folder by id, and keeps it as its own (AGT-051)", async () => {
      api.openAgentTerminal.mockResolvedValue("go-1");
      const preset = { id: "claude", label: "Claude Code", command: "claude", resumeCommand: "claude --continue", worktree: false, builtin: true };
      const key = await useAgentsStore.getState().launch({ preset, cwd: "/w", projectId: null });

      await useAgentsStore.getState().resumeIn(key, "abc12345-0000");
      const call = api.openAgentTerminal.mock.calls.at(-1)![0];
      expect(call).toMatchObject({ command: "claude --resume abc12345-0000" });
      expect(call).not.toHaveProperty("resumeSession");
      expect(useAgentsStore.getState().sessions.find((s) => s.key === key)!.agentSession).toBe("abc12345-0000");

      const calls = api.openAgentTerminal.mock.calls.length;
      await useAgentsStore.getState().resumeIn(key, "x'; rm -rf ~");
      expect(api.openAgentTerminal.mock.calls).toHaveLength(calls);
      expect(useAgentsStore.getState().sessions.find((s) => s.key === key)!.sessionId).toBe("go-1");
    });

    it("keeps no plan mode for a program that cannot start in it", async () => {
      api.openAgentTerminal.mockResolvedValue("go-1");

      const key = await useAgentsStore.getState().launch({
        preset: { id: "codex", label: "Codex", command: "codex", worktree: false, builtin: true },
        cwd: "/w",
        projectId: null,
        planMode: true,
      });

      expect(api.openAgentTerminal.mock.calls[0]![0]).not.toHaveProperty("planMode");
      expect(useAgentsStore.getState().sessions.find((s) => s.key === key)!.planMode).toBeUndefined();
    });

    it("keeps none for a program that takes none", async () => {
      api.openAgentTerminal.mockResolvedValue("go-1");

      const key = await useAgentsStore.getState().launch({
        preset: { id: "shell", label: "Shell", command: "", worktree: false, builtin: true },
        cwd: "/w",
        projectId: null,
        extraFolders: [{ path: "/other/api", writable: true }],
      });

      expect(api.openAgentTerminal.mock.calls[0]![0]).not.toHaveProperty("extraFolders");
      expect(useAgentsStore.getState().sessions.find((s) => s.key === key)!.extraFolders).toBeUndefined();
    });
  });
});
