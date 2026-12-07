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
  effort: "",
  session_id: "",
  repo_path: "/repo",
  work_path: "/repo",
  branch: "",
  base: "",
  prompt: "",
  message: "",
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
  // Nor does it scroll: a turn that is live is brought into view.
  Element.prototype.scrollIntoView = () => {};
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

  // TASK-041: what was answered between two turns is read where it was said.
  it("shows what the person said above the turn it began, and nothing above a turn the run began", async () => {
    open([run({ id: "r1", text: "1. export as JSON" }), run({ id: "r2", message: "Use CSV instead.\nKeep the header.", text: "1. export as CSV" })]);

    const said = await screen.findAllByRole("region", { name: "You said" });
    expect(said).toHaveLength(1);
    expect(said[0]?.textContent).toContain("Use CSV instead.\nKeep the header.");
    // Above the answer it got, inside the second turn.
    const turn = said[0]?.closest("li");
    expect(turn?.textContent).toContain("export as CSV");
    expect(turn?.textContent).not.toContain("export as JSON");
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
          refused: [],
          undone: 0,
        },
      }),
    ]);

    expect(await screen.findByText("Worktree — files read: 14")).toBeTruthy();
    expect(screen.getByText("AI.Harness.Arquitectura — files read: 20")).toBeTruthy();
    expect(screen.getByText("notes — files read: 0")).toBeTruthy();
    expect(screen.getByText("Read 36 · Bash 20")).toBeTruthy();
    // Refused nothing, left nothing: neither is said.
    expect(screen.queryByText("Refused in this turn")).toBeNull();
    expect(screen.queryByText(/removed because it was only to read/)).toBeNull();
  });

  it("shows a running turn's lines as they are, and none for a turn that ended", async () => {
    useAiRunStore.setState({ linesByRun: { r2: [{ stream: "stdout", text: "✻ …\n⏵ Read: /git/AI.Harness.Arquitectura/adr-001.md" }] } });
    open([run({ id: "r1", text: "First answer." }), run({ id: "r2", state: "running" })]);

    expect((await screen.findAllByText(/Read: \/git\/AI\.Harness\.Arquitectura\/adr-001\.md/)).length).toBeGreaterThan(0);
    // The log is read, not driven: stopping a task is the card's, which also settles it.
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull();
  });
});

describe("what a turn was refused (TASK-040) and what it left behind (TASK-039)", () => {
  const refusedRun = run({
    text: "Could not run the tests.",
    activity: {
      tools: [{ name: "Bash", count: 3 }],
      reads: [],
      refused: [
        { tool: "Bash", what: "go test ./..." },
        { tool: "WebFetch", what: "https://pkg.go.dev/net/http" },
        { tool: "Edit", what: "/etc/hosts" },
      ],
      undone: 2,
    },
  });

  /** The dialog on a workspace whose list of allowed rules is `stored`; answers what was saved. */
  function openOn(stored: string, failing = false) {
    const saved: { workspaceId: unknown; kind: unknown; content: unknown }[] = [];
    vi.mocked(invoke).mockImplementation((command: string, params?: Record<string, unknown>) => {
      if (command === "list_agent_task_runs") return Promise.resolve([refusedRun]);
      if (command === "get_workspace_prompt") return Promise.resolve(stored);
      if (command === "set_workspace_prompt") {
        if (failing) return Promise.reject(new Error("the store is closed"));
        saved.push({ workspaceId: params?.workspaceId, kind: params?.kind, content: params?.content });
        return Promise.resolve(null);
      }
      return Promise.resolve([]);
    });
    render(<TaskDetailDialog task={task(refusedRun)} onClose={() => undefined} />);
    return saved;
  }

  it("lists each refusal, and says the files a reading turn left were removed", async () => {
    openOn("");

    expect(await screen.findByText("Refused in this turn")).toBeTruthy();
    expect(screen.getByText("go test ./...")).toBeTruthy();
    expect(screen.getByText("https://pkg.go.dev/net/http")).toBeTruthy();
    expect(screen.getByText("Files this turn left in its worktree, removed because it was only to read: 2")).toBeTruthy();
    // A command and a site can be allowed; a file it may not edit cannot, and says so.
    expect(screen.getAllByRole("button", { name: "Allow in this workspace" })).toHaveLength(2);
    expect(screen.getByText("Cannot be allowed from here")).toBeTruthy();
  });

  it("shows the rule before saving it, and adds it to the workspace's list", async () => {
    const saved = openOn("# checks\ngo vet *");

    const [allowCommand] = await screen.findAllByRole("button", { name: "Allow in this workspace" });
    if (!allowCommand) throw new Error("no refusal to allow");
    fireEvent.click(allowCommand);
    const rule = screen.getByRole("textbox", { name: "Rule" });
    // The DOM's own type for a text field.
    expect((rule as HTMLInputElement).value).toBe("go test *");
    expect(saved).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "Allow" }));

    expect(await screen.findByText("Allowed from the next turn: go test *")).toBeTruthy();
    expect(saved).toEqual([{ workspaceId: "w1", kind: "agent_allowed", content: "# checks\ngo vet *\ngo test *" }]);
  });

  it("saves the rule as the person changed it", async () => {
    const saved = openOn("");

    const [allowCommand] = await screen.findAllByRole("button", { name: "Allow in this workspace" });
    if (!allowCommand) throw new Error("no refusal to allow");
    fireEvent.click(allowCommand);
    fireEvent.change(screen.getByRole("textbox", { name: "Rule" }), { target: { value: "go test ./backend/..." } });
    fireEvent.click(screen.getByRole("button", { name: "Allow" }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]?.content).toBe("go test ./backend/...");
  });

  it("refuses a line that is no rule, and saves nothing", async () => {
    const saved = openOn("");

    const [allowCommand] = await screen.findAllByRole("button", { name: "Allow in this workspace" });
    if (!allowCommand) throw new Error("no refusal to allow");
    fireEvent.click(allowCommand);
    fireEvent.change(screen.getByRole("textbox", { name: "Rule" }), { target: { value: "Bash" } });
    fireEvent.click(screen.getByRole("button", { name: "Allow" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Not a rule this list takes");
    expect(saved).toHaveLength(0);
  });

  it("writes nothing when the list already holds the rule", async () => {
    const saved = openOn("Bash(go test *)");

    const [allowCommand] = await screen.findAllByRole("button", { name: "Allow in this workspace" });
    if (!allowCommand) throw new Error("no refusal to allow");
    fireEvent.click(allowCommand);
    fireEvent.click(screen.getByRole("button", { name: "Allow" }));

    expect(await screen.findByText("Allowed from the next turn: go test *")).toBeTruthy();
    expect(saved).toHaveLength(0);
  });

  it("says why a rule could not be saved, and keeps it to try again", async () => {
    openOn("", true);

    const [allowCommand] = await screen.findAllByRole("button", { name: "Allow in this workspace" });
    if (!allowCommand) throw new Error("no refusal to allow");
    fireEvent.click(allowCommand);
    fireEvent.click(screen.getByRole("button", { name: "Allow" }));

    expect((await screen.findByRole("alert")).textContent).toContain("the store is closed");
    // The DOM's own type for a text field.
    expect((screen.getByRole("textbox", { name: "Rule" }) as HTMLInputElement).value).toBe("go test *");
  });

  it("can be left without allowing anything", async () => {
    const saved = openOn("");

    const [allowCommand] = await screen.findAllByRole("button", { name: "Allow in this workspace" });
    if (!allowCommand) throw new Error("no refusal to allow");
    fireEvent.click(allowCommand);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByRole("textbox", { name: "Rule" })).toBeNull();
    expect(screen.getAllByRole("button", { name: "Allow in this workspace" })).toHaveLength(2);
    expect(saved).toHaveLength(0);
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

// TASK-008: a console opened on a background task's work, or one it was first started in, and
// removed since. The task still names it; nothing has it.
describe("the detail of a background task whose console was removed", () => {
  const planned = run({ step: "plan", text: "## Plan\n\n1. Add the export." });
  const waiting: AgentTask = {
    ...draftTask("w1", null),
    id: "t1",
    title: "Validate",
    status: "active",
    console_key: "k-gone",
    pipeline: "plan-implement",
    run: planned,
    progress: {
      step: "plan", step_index: 1, steps: 2, attempt: 1, dispatches: 1, state: "halted", note: "The plan is ready.", resume_at: null,
      updated: [], asks: 0, questions: [], review: null, awaiting: "plan", approve_plan: true, provider: "", model: "", effort: "",
    },
  };
  const session: AgentSession = {
    key: "k-gone", sessionId: "go-1", title: "Validate", presetId: "claude", command: "claude", cwd: "/w", projectId: null,
    worktree: null, repoContext: true, workspaceId: "w1", agentId: null,
  };
  const show = (sessions: AgentSession[]) => {
    vi.mocked(invoke).mockImplementation((command: string) => Promise.resolve(command === "list_agent_task_runs" ? [planned] : []));
    useAgentsStore.setState({ sessions, statuses: {} });
    render(<TaskDetailDialog task={waiting} onClose={() => undefined} onOpenConsole={() => undefined} />);
  };

  it("offers the plan to approve, to change or to reject, and says nothing of the console", async () => {
    show([]);

    expect(await screen.findByRole("button", { name: "Approve and implement" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Ask for changes" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reject" })).toBeTruthy();
    expect(screen.queryByText("Its console was removed")).toBeNull();
  });

  it("leaves the answer to the console while the agents view still holds it", async () => {
    show([session]);

    expect(await screen.findByRole("button", { name: "Open its console" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve and implement" })).toBeNull();
  });
});

// TASK-041: what the task asks and plans is answered where its turns are read, and answering does
// not send the person back to the board — the next turn is followed in the same place.
describe("a task followed as a session", () => {
  const progress: NonNullable<AgentTask["progress"]> = {
    step: "plan", step_index: 1, steps: 2, attempt: 1, dispatches: 1, state: "halted", note: "Step \"plan\" needs your answer.", resume_at: null,
    updated: [], asks: 1, questions: [], review: null, awaiting: "", approve_plan: true, provider: "", model: "", effort: "",
  };
  const asking = run({ id: "r1", step: "plan", text: '{"signal":"ask","questions":[{"question":"CSV or XLSX?","options":["CSV","XLSX"],"recommended":""}]}' });
  const halted = (fields: Partial<NonNullable<AgentTask["progress"]>>, latest = asking): AgentTask => ({
    ...draftTask("w1", null), id: "t1", title: "Export", status: "active", pipeline: "plan-implement", run: latest, progress: { ...progress, ...fields },
  });
  const closed = vi.fn();
  /** Opens the detail on a halted task; `runs` is what Go lists for it, and starting a turn answers the task at work. */
  const follow = (task: AgentTask, runs: AgentTaskRun[]) => {
    const next = run({ id: "r2", step: "plan", state: "running" });
    vi.mocked(invoke).mockImplementation((command: string) => {
      if (command === "list_agent_task_runs") return Promise.resolve(runs);
      if (command === "start_agent_task_run") return Promise.resolve({ ...task, run: next, progress: { ...progress, state: "running" } });
      if (command === "save_agent_task") return Promise.resolve({ ...task, status: "pending" });
      return Promise.resolve([]);
    });
    useAgentsStore.setState({ sessions: [], statuses: {} });
    useAgentTasksStore.setState({ tasks: [task], workspaceId: "w1" });
    closed.mockClear();
    render(<TaskDetailDialog task={task} onClose={closed} />);
  };
  /** The request the dialog started a turn with. */
  const started = () => {
    const call = vi.mocked(invoke).mock.calls.find(([command]) => command === "start_agent_task_run");
    // The cast: the mock stands for every command, and this is the one whose request is read.
    return (call?.[1] as { request: { message: string; approve: boolean } } | undefined)?.request;
  };

  it("answers what a step asked by choosing, and stays open on the turn that follows", async () => {
    follow(
      halted({
        questions: [
          { question: "CSV or XLSX?", options: ["CSV", "XLSX"], recommended: "CSV: nothing else reads XLSX" },
          { question: "Who may export?", options: [], recommended: "" },
        ],
      }),
      [asking],
    );

    const send = await screen.findByRole("button", { name: "Answer and continue" });
    // The cast: Testing Library answers HTMLElement, and `disabled` is the button's.
    expect((send as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("Unanswered: 2")).toBeTruthy();
    // The turn that asked is read as its questions, not as the JSON it wrote them in.
    expect(screen.getByText("It stopped to ask:")).toBeTruthy();
    expect(screen.getByText("CSV · XLSX")).toBeTruthy();
    expect(screen.queryByText(/"signal"/)).toBeNull();
    // The choice its recommendation begins with carries the mark.
    expect(screen.getByRole("radio", { name: /^CSV\s*Recommended$/ }).getAttribute("aria-checked")).toBe("false");

    fireEvent.click(screen.getByRole("radio", { name: "XLSX" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Your own answer to question 2" }), { target: { value: "Admins only" } });
    expect(screen.getByRole("radio", { name: "XLSX" }).getAttribute("aria-checked")).toBe("true");
    expect((send as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(send);

    await waitFor(() => expect(screen.queryByRole("button", { name: "Answer and continue" })).toBeNull());
    expect(started()).toMatchObject({
      message: "My answers to your questions:\n1. CSV or XLSX?\n   Answer: XLSX\n2. Who may export?\n   Answer: Admins only",
      approve: false,
    });
    expect(closed).not.toHaveBeenCalled();
  });

  it("takes words of the person's own over a choice, and a choice over words left blank", async () => {
    follow(halted({ questions: [{ question: "CSV or XLSX?", options: ["CSV", "XLSX"], recommended: "" }] }), [asking]);

    fireEvent.click(await screen.findByRole("radio", { name: "CSV" }));
    const other = screen.getByRole("textbox", { name: "Your own answer to question 1" });
    fireEvent.change(other, { target: { value: "Both, in a zip" } });
    expect(screen.getByRole("radio", { name: "CSV" }).getAttribute("aria-checked")).toBe("false");
    fireEvent.change(other, { target: { value: "" } });
    expect(screen.getByText("Unanswered: 1")).toBeTruthy();
    fireEvent.click(screen.getByRole("radio", { name: "XLSX" }));
    fireEvent.click(screen.getByRole("button", { name: "Answer and continue" }));

    await waitFor(() => expect(started()?.message).toBe("My answers to your questions:\n1. CSV or XLSX?\n   Answer: XLSX"));
  });

  const planned = run({ id: "r1", step: "plan", text: "## Plan\n\n1. Add the export." });

  it("says the plan once, and goes on to its work without closing when it is approved", async () => {
    follow(halted({ awaiting: "plan", asks: 0, note: "The plan is ready." }, planned), [planned]);

    fireEvent.click(await screen.findByRole("button", { name: "Approve and implement" }));
    expect(document.querySelectorAll(".cf-markdown-preview")).toHaveLength(1);

    await waitFor(() => expect(started()).toMatchObject({ message: "", approve: true }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Approve and implement" })).toBeNull());
    expect(closed).not.toHaveBeenCalled();
  });

  it("writes the plan again, in the same place, when changes are asked for", async () => {
    follow(halted({ awaiting: "plan", asks: 0 }, planned), [planned]);

    fireEvent.change(await screen.findByRole("textbox", { name: "What to change in the plan" }), { target: { value: "Add a test." } });
    fireEvent.click(screen.getByRole("button", { name: "Ask for changes" }));

    await waitFor(() => expect(started()).toMatchObject({ message: "Add a test.", approve: false }));
    expect(closed).not.toHaveBeenCalled();
  });

  it("closes when the plan is rejected: nothing is left to follow", async () => {
    follow(halted({ awaiting: "plan", asks: 0 }, planned), [planned]);

    fireEvent.click(await screen.findByRole("button", { name: "Reject" }));

    await waitFor(() => expect(closed).toHaveBeenCalledTimes(1));
    expect(started()).toBeUndefined();
  });
});
