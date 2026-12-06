// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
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
