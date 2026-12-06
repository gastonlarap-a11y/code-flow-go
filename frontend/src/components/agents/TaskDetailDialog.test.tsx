// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { AgentTask, AgentTaskRun } from "../../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../../lib/bridge/host";
import { useAiRunStore } from "../../state/aiRunStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { draftTask } from "../../lib/agents/tasks";
import { TaskDetailDialog } from "./TaskDetailDialog";

const run = (fields: Partial<AgentTaskRun>): AgentTaskRun => ({
  id: "r1",
  task_id: "t1",
  state: "done",
  step: "",
  provider: "claude",
  model: "opus",
  session_id: "",
  repo_path: "/repo",
  work_path: "/repo",
  branch: "",
  base: "",
  prompt: "",
  text: "",
  error: "",
  billed_tokens: null,
  cached_tokens: null,
  cost_usd: null,
  activity: null,
  started_at: "",
  ended_at: "",
  ...fields,
});

const task = (latest: AgentTaskRun): AgentTask => ({ ...draftTask("w1", null), id: "t1", title: "Review the requirements", status: "review", run: latest });

function open(runs: AgentTaskRun[]) {
  // Typed by what the dialog asks for: its turns, and nothing of a worktree it does not have.
  vi.mocked(invoke).mockImplementation((command: string) => Promise.resolve(command === "list_agent_task_runs" ? runs : []));
  const latest = runs[runs.length - 1];
  if (!latest) throw new Error("a detail is opened on a task with a turn");
  return render(<TaskDetailDialog task={task(latest)} onClose={() => undefined} />);
}

beforeEach(() => {
  // jsdom has no Popover API, which the tooltips over the read places open through.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  useAgentTasksStore.setState({ tasks: [], workspaceId: "w1" });
  useAiRunStore.setState({ linesByRun: {} });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("a task's detail (TASK-029)", () => {
  it("reads a turn's answer as markdown and offers to copy it", async () => {
    open([run({ text: "## Found\n\n| IS | State |\n|---|---|\n| IS-54 | missing |" })]);

    // The dialog is a portal: read from the document, and inside the answer — the dialog has a heading of its own.
    await waitFor(() => expect(document.querySelector(".cf-markdown-preview table")).not.toBeNull());
    expect(document.querySelector(".cf-markdown-preview h2")?.textContent).toBe("Found");
    expect(screen.getByRole("button", { name: "Copy answer" })).toBeTruthy();
  });

  it("says where a finished turn read, a context folder it never opened included", async () => {
    open([
      run({
        text: "Done.",
        activity: {
          tools: [
            { name: "Read", count: 36 },
            { name: "Bash", count: 20 },
          ],
          reads: [
            { root: "/wt/task-1", kind: "work", files: 14 },
            { root: "/git/AI.Harness.Arquitectura", kind: "context", files: 20 },
            { root: "/git/notes", kind: "context", files: 0 },
          ],
        },
      }),
    ]);

    expect(await screen.findByText("Worktree — files read: 14")).toBeTruthy();
    expect(screen.getByText("AI.Harness.Arquitectura — files read: 20")).toBeTruthy();
    expect(screen.getByText("notes — files read: 0")).toBeTruthy();
    expect(screen.getByText("Read 36 · Bash 20")).toBeTruthy();
  });

  it("shows a running turn's lines as they are, and none for a turn that ended", async () => {
    useAiRunStore.setState({ linesByRun: { r2: [{ stream: "stdout", text: "✻ …\n⏵ Read: /git/AI.Harness.Arquitectura/adr-001.md" }] } });
    open([run({ id: "r1", text: "First answer." }), run({ id: "r2", state: "running" })]);

    expect((await screen.findAllByText(/Read: \/git\/AI\.Harness\.Arquitectura\/adr-001\.md/)).length).toBeGreaterThan(0);
    // The log is read, not driven: stopping a task is the card's, which also settles it.
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull();
  });
});

describe("the detail of a task that works in a console (TASK-032)", () => {
  const inConsole: AgentTask = { ...draftTask("w1", null), id: "t1", title: "Validate", status: "active", console_key: "k1" };
  const session: AgentSession = {
    key: "k1", sessionId: "go-1", title: "Validate", presetId: "claude", command: "claude", cwd: "/w", projectId: null,
    worktree: null, repoContext: true, workspaceId: "w1", agentId: null,
  };

  it("says how its console is and takes the person there", async () => {
    vi.mocked(invoke).mockResolvedValue([]);
    useAgentsStore.setState({ sessions: [session], statuses: {} });
    const opened: string[] = [];
    render(<TaskDetailDialog task={inConsole} onClose={() => undefined} onOpenConsole={(key) => opened.push(key)} />);

    expect(await screen.findByText("This task works in a console: what the agent does is read there.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Open its console" }));
    expect(opened).toEqual(["k1"]);
  });

  it("says so when the console it worked in is gone", async () => {
    vi.mocked(invoke).mockResolvedValue([]);
    useAgentsStore.setState({ sessions: [], statuses: {} });
    render(<TaskDetailDialog task={inConsole} onClose={() => undefined} onOpenConsole={() => undefined} />);

    expect(await screen.findByText("Its console was removed")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Open its console" })).toBeNull();
  });
});
