import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AgentSession } from "../../state/agentsStore";
import type { AgentTaskRun, BranchInfo, LandOutcome, Worktree } from "../../types/domain";

// The one module that reaches Go, and the stores this reads or tells: none is the real one.
vi.mock("../ipc/commands", () => ({
  listAgentTaskRuns: vi.fn(),
  listBranches: vi.fn(),
  worktreeList: vi.fn(),
  worktreeRemove: vi.fn(() => Promise.resolve()),
}));
const removedConsoles: string[] = [];
vi.mock("../../state/agentsStore", () => ({
  useAgentsStore: {
    getState: () => ({
      remove: (key: string) => {
        removedConsoles.push(key);
        return Promise.resolve();
      },
    }),
  },
}));
const board: { tasks: { console_key: string; run: object | null }[] } = { tasks: [] };
vi.mock("../../state/agentTasksStore", () => ({ useAgentTasksStore: { getState: () => board } }));
const toasts: { message: string; tone: string }[] = [];
vi.mock("../../state/toastStore", () => ({
  useToastStore: { getState: () => ({ pushToast: (message: string, tone: string) => toasts.push({ message, tone }) }) },
}));
const repo = { repoPath: "/w/repo" as string | null, refreshAll: vi.fn(() => Promise.resolve()) };
vi.mock("../../state/repoStore", () => ({ useRepoStore: { getState: () => repo } }));
const ui = { setActiveView: vi.fn() };
vi.mock("../../state/uiStore", () => ({ useUiStore: { getState: () => ui } }));
vi.mock("../../state/languageStore", () => ({ translate: (key: string) => key }));

const api = vi.mocked(await import("../ipc/commands"));
const { closeConsole, landingNotices, reportLanding, taskWorktree } = await import("./worktreeEnd");

const branch = (name: string, head = false): BranchInfo => ({ name, is_head: head, is_remote: false, upstream: null, ahead: 0, behind: 0, target: null });
const listed = (name: string, opts: Partial<Worktree> = {}): Worktree => ({
  path: `/data/worktrees/${name}`,
  branch: name,
  head: "abc",
  main: false,
  managed: true,
  ahead: 0,
  behind: 0,
  changed: 0,
  prunable: false,
  ...opts,
});
const ref = { path: "/data/worktrees/agent/fix", branch: "agent/fix", repoPath: "/w/repo", base: "develop" };
// Only what closing a console reads; the rest of a session is not this test's subject.
const session = (worktree: AgentSession["worktree"]) => ({ key: "agent-1", worktree }) as AgentSession;
const outcome = (opts: Partial<LandOutcome>): LandOutcome => ({
  status: "landed",
  target: "main",
  checkout: "/w/repo",
  files: ["a.ts", "b.ts"],
  conflicts: [],
  removed: true,
  remove_error: null,
  ...opts,
});

beforeEach(() => {
  vi.clearAllMocks();
  removedConsoles.length = 0;
  toasts.length = 0;
  board.tasks = [];
  repo.repoPath = "/w/repo";
  api.listBranches.mockResolvedValue([branch("main", true), branch("develop"), branch("agent/fix")]);
});

describe("closing a console (AGT-038)", () => {
  it("closes one with no worktree and touches no branch", async () => {
    expect(await closeConsole(session(null))).toBe("closed");
    expect(removedConsoles).toEqual(["agent-1"]);
    expect(api.worktreeList).not.toHaveBeenCalled();
    expect(api.worktreeRemove).not.toHaveBeenCalled();
  });

  it("removes a worktree that holds no work, and its branch, without asking", async () => {
    api.worktreeList.mockResolvedValue([listed("agent/fix")]);
    expect(await closeConsole(session(ref))).toBe("closed");
    // Measured against the branch it started from, which is where its work would go.
    expect(api.worktreeList).toHaveBeenCalledWith("/w/repo", "develop");
    expect(removedConsoles).toEqual(["agent-1"]);
    expect(api.worktreeRemove).toHaveBeenCalledWith("/w/repo", ref.path, { force: false, deleteBranch: true });
    expect(toasts).toEqual([{ message: "agents.closedEmptyWorktree", tone: "info" }]);
  });

  it.each([
    { name: "commits of its own", held: { ahead: 1 } },
    { name: "files that are not committed", held: { changed: 2 } },
  ])("closes nothing while the worktree holds $name", async ({ held }) => {
    api.worktreeList.mockResolvedValue([listed("agent/fix", held)]);
    expect(await closeConsole(session(ref))).toBe("holds_work");
    expect(removedConsoles).toEqual([]);
    expect(api.worktreeRemove).not.toHaveBeenCalled();
  });

  it.each([
    { name: "git no longer lists", list: () => Promise.resolve([] as Worktree[]) },
    { name: "could not be read", list: () => Promise.reject(new Error("not a git repository")) },
  ])("closes the console and leaves a worktree that $name", async ({ list }) => {
    api.worktreeList.mockImplementation(list);
    expect(await closeConsole(session(ref))).toBe("closed");
    expect(removedConsoles).toEqual(["agent-1"]);
    expect(api.worktreeRemove).not.toHaveBeenCalled();
  });

  it("leaves a task's worktree, which the console was only opened on", async () => {
    expect(await closeConsole(session({ ...ref, ofTask: true }))).toBe("closed");
    expect(removedConsoles).toEqual(["agent-1"]);
    expect(api.worktreeList).not.toHaveBeenCalled();
    expect(api.worktreeRemove).not.toHaveBeenCalled();
  });

  it("knows a task's worktree by its task when the console was opened before it was marked", async () => {
    board.tasks = [{ console_key: "agent-1", run: {} }];
    expect(await closeConsole(session(ref))).toBe("closed");
    expect(api.worktreeRemove).not.toHaveBeenCalled();
  });

  it("removes the worktree of a task that was started in the console: it is the console's", async () => {
    board.tasks = [{ console_key: "agent-1", run: null }];
    api.worktreeList.mockResolvedValue([listed("agent/fix")]);
    expect(await closeConsole(session(ref))).toBe("closed");
    expect(api.worktreeRemove).toHaveBeenCalled();
  });
});

describe("a task's worktree, read before the task is deleted", () => {
  // Only what locating a worktree reads of a turn.
  const turn = (opts: Partial<AgentTaskRun>) => ({ branch: "", base: "", work_path: "", repo_path: "/w/repo", ...opts }) as AgentTaskRun;

  it("is where its latest turn worked, measured against the checked-out branch", async () => {
    api.listAgentTaskRuns.mockResolvedValue([turn({ branch: "agent/task-x", base: "abc", work_path: "/data/worktrees/agent/task-x" })]);
    api.worktreeList.mockResolvedValue([listed("agent/task-x", { ahead: 3 })]);
    expect(await taskWorktree("t1")).toEqual({ repoPath: "/w/repo", worktree: listed("agent/task-x", { ahead: 3 }) });
    expect(api.worktreeList).toHaveBeenCalledWith("/w/repo", "main");
  });

  it("is none for a task whose turns had no worktree, or whose worktree is gone", async () => {
    api.listAgentTaskRuns.mockResolvedValue([turn({})]);
    expect(await taskWorktree("t1")).toBeNull();
    api.listAgentTaskRuns.mockResolvedValue([turn({ branch: "agent/task-x", base: "abc", work_path: "/gone" })]);
    api.worktreeList.mockResolvedValue([]);
    expect(await taskWorktree("t1")).toBeNull();
  });
});

describe("telling how a landing went (GIT-057)", () => {
  it.each([
    { name: "landed", given: outcome({}), keys: [["agents.landed", "success"]] },
    { name: "conflicts", given: outcome({ status: "conflicts", conflicts: ["a.ts"] }), keys: [["agents.landConflicts", "info"]] },
    { name: "nothing to bring", given: outcome({ status: "nothing", files: [] }), keys: [["agents.landedNothing", "info"]] },
    {
      name: "landed, but git would not remove the worktree",
      given: outcome({ removed: false, remove_error: "locked" }),
      keys: [
        ["agents.landed", "success"],
        ["agents.landNotRemoved", "error"],
      ],
    },
  ])("$name", ({ given, keys }) => {
    expect(landingNotices(given, "agent/fix").map((notice) => [notice.key, notice.tone])).toEqual(keys);
  });

  it("counts what it names", () => {
    expect(landingNotices(outcome({}), "agent/fix")[0]!.params).toEqual({ n: 2, target: "main" });
    expect(landingNotices(outcome({ removed: false, remove_error: "locked" }), "agent/fix")[1]!.params).toEqual({ target: "main", reason: "locked" });
  });

  it("reads the repository on screen again when it received the work, and opens its conflicts", () => {
    reportLanding(outcome({ status: "conflicts", conflicts: ["a.ts"] }), "agent/fix");
    expect(repo.refreshAll).toHaveBeenCalledOnce();
    expect(ui.setActiveView).toHaveBeenCalledWith("changes");
    expect(toasts).toEqual([{ message: "agents.landConflicts", tone: "info" }]);
  });

  it("leaves the screen alone when the work went to another checkout", () => {
    reportLanding(outcome({ status: "conflicts", conflicts: ["a.ts"], checkout: "/data/worktrees/feat-x" }), "agent/fix");
    expect(repo.refreshAll).not.toHaveBeenCalled();
    expect(ui.setActiveView).not.toHaveBeenCalled();
  });

  it("does not leave the view for a landing without conflicts", () => {
    reportLanding(outcome({}), "agent/fix");
    expect(repo.refreshAll).toHaveBeenCalledOnce();
    expect(ui.setActiveView).not.toHaveBeenCalled();
  });
});
