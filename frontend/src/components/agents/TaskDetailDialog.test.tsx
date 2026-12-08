// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { AgentTask, AgentTaskRun, FileDiffInfo, Worktree } from "../../types/domain";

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
import { useConfirmStore } from "../../state/confirmStore";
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
        { tool: "Bash", what: "go test ./... | tail -5", outside: false },
        { tool: "WebFetch", what: "https://pkg.go.dev/net/http", outside: false },
        { tool: "Edit", what: "/etc/hosts", outside: false },
        { tool: "Bash", what: "terraform apply -auto-approve", outside: false },
        { tool: "Bash", what: 'git commit -m "wip"', outside: false },
      ],
      undone: 2,
    },
  });

  /** The dialog on a workspace whose list of allowed rules is `stored`; answers what was saved. */
  function openOn(stored: string, failing = false) {
    const saved: { workspaceId: unknown; kind: unknown; content: unknown }[] = [];
    let held = stored;
    vi.mocked(invoke).mockImplementation((command: string, params?: Record<string, unknown>) => {
      if (command === "list_agent_task_runs") return Promise.resolve([refusedRun]);
      if (command === "get_workspace_prompt") return Promise.resolve(params?.kind === "protected_commands" ? "terraform apply *" : held);
      if (command === "set_workspace_prompt") {
        if (failing) return Promise.reject(new Error("the store is closed"));
        saved.push({ workspaceId: params?.workspaceId, kind: params?.kind, content: params?.content });
        held = String(params?.content);
        return Promise.resolve(null);
      }
      return Promise.resolve([]);
    });
    render(<TaskDetailDialog task={task(refusedRun)} onClose={() => undefined} />);
    return saved;
  }

  /** The one list of the task, opened: nothing waits on it, so it is closed until asked for. */
  async function openList() {
    fireEvent.click(await screen.findByText("Refused and not allowed yet (2)"));
    return screen.getAllByRole("textbox", { name: "Rules to add" });
  }

  it("says in the turn what it was refused and where each stands now, with nothing to decide there", async () => {
    openOn("");

    const inTurn = await screen.findByRole("region", { name: "Refused in this turn" });
    await waitFor(() => expect(inTurn.textContent).toContain("protected: yours to run"));
    expect(inTurn.textContent).toContain("go test ./... | tail -5");
    expect(inTurn.textContent).toContain("not allowed");
    expect(inTurn.textContent).toContain("no rule here can allow it");
    expect(inTurn.textContent).toContain("never left to an agent");
    expect(inTurn.querySelector("button")).toBeNull();
    expect(screen.getByText("Files this turn left in its worktree, removed because it was only to read: 2")).toBeTruthy();
  });

  it("offers a rule for each command of a line that chains several, and adds what is ticked to the workspace's list", async () => {
    const saved = openOn("# checks\ngo vet *");

    const [command, site] = await openList();
    // The DOM's own type for a text field.
    expect((command as HTMLTextAreaElement).value).toBe("go test *\ntail *");
    expect((site as HTMLTextAreaElement).value).toBe("WebFetch(domain:pkg.go.dev)");
    expect(saved).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "Allow 2" }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved).toEqual([{ workspaceId: "w1", kind: "agent_allowed", content: "# checks\ngo vet *\ngo test *\ntail *\nWebFetch(domain:pkg.go.dev)" }]);
    // Allowed, it is no longer something to decide: the list goes, and the turn says so.
    await waitFor(() => expect(screen.queryByText(/Refused and not allowed yet/)).toBeNull());
    expect(screen.getByRole("region", { name: "Refused in this turn" }).textContent).toContain("already allowed in this workspace");
  });

  it("does not ask again for what the workspace already allows", async () => {
    openOn("go test *\ntail *\nWebFetch(domain:pkg.go.dev)");

    const inTurn = await screen.findByRole("region", { name: "Refused in this turn" });
    await waitFor(() => expect(inTurn.textContent).toContain("already allowed in this workspace"));
    expect(screen.queryByText(/Refused and not allowed yet/)).toBeNull();
  });

  it("saves the rules as the person changed them, and only what is ticked", async () => {
    const saved = openOn("");

    const [command] = await openList();
    if (!command) throw new Error("no refusal to allow");
    fireEvent.change(command, { target: { value: "go test ./backend/...\ntail *" } });
    const boxes = screen.getAllByRole("checkbox");
    const site = boxes[1];
    if (!site) throw new Error("no second refusal");
    fireEvent.click(site);
    fireEvent.click(screen.getByRole("button", { name: "Allow 1" }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]?.content).toBe("go test ./backend/...\ntail *");
  });

  it("refuses a line that is no rule, and saves nothing", async () => {
    const saved = openOn("");

    const [command] = await openList();
    if (!command) throw new Error("no refusal to allow");
    fireEvent.change(command, { target: { value: "Bash" } });
    fireEvent.click(screen.getByRole("button", { name: "Allow 2" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Not a rule this list takes");
    expect(saved).toHaveLength(0);
  });

  it("says why the rules could not be saved, and keeps them to try again", async () => {
    openOn("", true);

    await openList();
    fireEvent.click(screen.getByRole("button", { name: "Allow 2" }));

    expect((await screen.findByRole("alert")).textContent).toContain("the store is closed");
    // The DOM's own type for a text field.
    expect((screen.getAllByRole("textbox", { name: "Rules to add" })[0] as HTMLTextAreaElement).value).toBe("go test *\ntail *");
  });

  it("says at the top that the work rests on a turn that was refused something", async () => {
    openOn("");

    const pending = await screen.findByRole("region", { name: "Waiting on you" });
    expect(pending.textContent).toContain("Its last turn was refused 4 thing(s): what it says may not be verified.");
  });
});

// TASK-044: a step that was refused something stops the run, and the person decides in one place.
describe("a run stopped because its step was refused something", () => {
  const refusedRun = run({
    id: "r2",
    step: "write",
    text: "Added the export; could not run Docker.",
    activity: {
      tools: [{ name: "Bash", count: 4 }],
      reads: [],
      refused: [
        { tool: "Bash", what: "docker ps --format '{{.Names}}' | head -3", outside: true },
        { tool: "Bash", what: "az account show", outside: false },
      ],
      undone: 0,
    },
  });
  const earlier = run({
    id: "r1",
    step: "write",
    text: "First pass.",
    activity: { tools: [], reads: [], refused: [{ tool: "Bash", what: "pnpm install --frozen-lockfile", outside: true }], undone: 0 },
  });
  const halted: AgentTask = {
    ...draftTask("w1", null),
    id: "t1",
    title: "Export CSV",
    status: "active",
    pipeline: "implement-verify-repair",
    run: refusedRun,
    progress: {
      step: "write", step_index: 1, steps: 2, attempt: 1, dispatches: 2, state: "halted", note: 'Step "write" finished, but it was refused 2 thing(s)',
      resume_at: null, updated: [], asks: 0, questions: [], review: null, awaiting: "refused", approve_plan: false, provider: "", model: "", effort: "",
    },
  };

  /** The dialog on the halted run; answers what was saved to the list and what the run was started again with. */
  function show() {
    const saved: unknown[] = [];
    const started: Record<string, unknown>[] = [];
    vi.mocked(invoke).mockImplementation((command: string, params?: Record<string, unknown>) => {
      if (command === "list_agent_task_runs") return Promise.resolve([earlier, refusedRun]);
      if (command === "get_workspace_prompt") return Promise.resolve(params?.kind === "protected_commands" ? "az *" : "");
      if (command === "set_workspace_prompt") {
        saved.push(params?.content);
        return Promise.resolve(null);
      }
      if (command === "start_agent_task_run") {
        // The command's one argument, an object of the request's fields: read here by name only.
        started.push(params?.request as Record<string, unknown>);
        return Promise.resolve(halted);
      }
      return Promise.resolve([]);
    });
    useAgentsStore.setState({ sessions: [], statuses: {} });
    useAgentTasksStore.setState({ tasks: [halted], workspaceId: "w1" });
    render(<TaskDetailDialog task={halted} onClose={() => undefined} />);
    return { saved, started };
  }

  it("lists what stopped it once, ticked, with what an earlier turn was refused left for the person to add", async () => {
    show();

    const list = await screen.findByRole("region", { name: "What it was refused" });
    await waitFor(() => expect(list.textContent).toContain("protected: yours to run"));
    expect(list.textContent).toContain("It asked to run outside the sandbox");
    const fields = screen.getAllByRole("textbox", { name: "Rules to add" });
    // The DOM's own type for a text field.
    expect(fields.map((field) => (field as HTMLTextAreaElement).value)).toEqual(["docker ps *\nhead *", "pnpm install *"]);
    // The checkbox's own type.
    expect(screen.getAllByRole("checkbox").map((box) => (box as HTMLInputElement).checked)).toEqual([true, false]);
    // What it waits for is said at the top, and the box to "resume" with no decision is not offered.
    expect(screen.getByRole("region", { name: "Waiting on you" }).textContent).toContain("It was refused 2 thing(s): allow them or go on without.");
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull();
  });

  it("allows what is ticked and has the step repeated, saying what was allowed", async () => {
    const { saved, started } = show();

    fireEvent.click(await screen.findByRole("button", { name: "Allow 1 and repeat “write”" }));

    await waitFor(() => expect(started).toHaveLength(1));
    expect(saved).toEqual(["docker ps *\nhead *"]);
    expect(started[0]?.message).toBe("Allowed: docker ps *, head *");
    expect(started[0]?.approve).toBe(false);
  });

  it("repeats the step with nothing allowed when the person fixed it themselves, with what they add", async () => {
    const { saved, started } = show();

    await screen.findByRole("button", { name: "Allow 1 and repeat “write”" });
    const box = screen.getAllByRole("checkbox")[0];
    if (!box) throw new Error("nothing to untick");
    fireEvent.click(box);
    fireEvent.change(screen.getByRole("textbox", { name: "Anything else to tell it" }), { target: { value: "Docker is running now." } });
    fireEvent.click(screen.getByRole("button", { name: "Repeat “write”" }));

    await waitFor(() => expect(started).toHaveLength(1));
    expect(saved).toHaveLength(0);
    expect(started[0]?.message).toBe("Docker is running now.");
  });

  it("goes on without it", async () => {
    const { saved, started } = show();

    fireEvent.click(await screen.findByRole("button", { name: "Go on without it" }));

    await waitFor(() => expect(started).toHaveLength(1));
    expect(saved).toHaveLength(0);
    expect(started[0]?.approve).toBe(true);
    expect(started[0]?.message).toBe("");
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

describe("the journey folded (TASK-045)", () => {
  const answers = () => document.querySelectorAll(".cf-markdown-preview").length;

  it("shows a turn as one line until it is opened, and the one the task waits on open", async () => {
    open([run({ id: "r1", step: "plan", text: "## The plan\n\n1. first" }), run({ id: "r2", step: "work", text: "All of it is done." })]);

    // The task is under review: its last turn is what there is to read, and it is open.
    await waitFor(() => expect(answers()).toBe(1));
    const first = screen.getByRole("button", { name: /1\. plan/ });
    expect(first.getAttribute("aria-expanded")).toBe("false");
    // Folded, it says the first thing its answer said.
    expect(first.textContent).toContain("The plan");
    expect(screen.getByRole("button", { name: /2\. work/ }).getAttribute("aria-expanded")).toBe("true");

    fireEvent.click(first);
    await waitFor(() => expect(answers()).toBe(2));
    expect(first.getAttribute("aria-expanded")).toBe("true");
  });

  it("opens and folds every turn at once", async () => {
    open([run({ id: "r1", step: "plan", text: "The plan." }), run({ id: "r2", step: "work", text: "Done." })]);
    await waitFor(() => expect(answers()).toBe(1));

    fireEvent.click(screen.getByRole("button", { name: "Fold all" }));
    await waitFor(() => expect(answers()).toBe(0));
    fireEvent.click(screen.getByRole("button", { name: "Open all" }));
    await waitFor(() => expect(answers()).toBe(2));
  });

  it("says in a folded turn's line what a reviewer decided", async () => {
    open([run({ id: "r1", step: "review", text: '{"verdict":"fix","must":[{"file":"a.ts","line":3,"text":"wrong"}],"should":[],"nit":[]}' }), run({ id: "r2", step: "work", text: "Fixed." })]);

    const review = await screen.findByRole("button", { name: /1\. review/ });
    expect(review.textContent).toContain("The reviewer asks for changes");
    // Its remarks are inside, not in the line.
    expect(screen.queryByText("wrong")).toBeNull();
  });
});

describe("a task's work, read and brought in (TASK-027)", () => {
  const diffOf = (path: string, added: string): FileDiffInfo => ({
    old_path: path,
    new_path: path,
    status: "modified",
    hunks: [{ header: "@@ -1 +1 @@", lines: [{ origin: "+", content: added, old_lineno: null, new_lineno: 1 }] }],
  });
  const listed = (path: string, branch: string, fields: Partial<Worktree> = {}): Worktree => ({
    path,
    branch,
    head: "abc",
    main: false,
    managed: true,
    ahead: 0,
    behind: 0,
    changed: 0,
    prunable: false,
    ...fields,
  });
  const site = run({ branch: "agent/task-1", base: "abc", work_path: "/wt/task-1", text: "Done." });
  const closed = vi.fn();
  const called = (command: string) => vi.mocked(invoke).mock.calls.filter(([name]) => name === command);

  // `checkedOut`: whether the branch the work would go into is checked out anywhere.
  function changes(checkedOut = true) {
    const held = task(site);
    useAgentTasksStore.setState({ tasks: [held], workspaceId: "w1" });
    const answers: Record<string, unknown> = {
      list_agent_task_runs: [site],
      worktree_changes_since: [diffOf("src/app/a.ts", "const a = 1;"), diffOf("docs/b.md", "# Notes")],
      get_status: { staged: [], unstaged: [], untracked: [], conflicted: [] },
      list_branches: [
        { name: "main", is_head: checkedOut, is_remote: false, upstream: null, ahead: 0, behind: 0, target: null },
        { name: "agent/task-1", is_head: false, is_remote: false, upstream: null, ahead: 0, behind: 0, target: null },
      ],
      worktree_list: [listed("/repo", checkedOut ? "main" : "", { main: true, managed: false }), listed("/wt/task-1", "agent/task-1", { ahead: 2 })],
      worktree_land: { status: "landed", target: "main", checkout: "/repo", files: ["src/app/a.ts", "docs/b.md"], conflicts: [], removed: true, remove_error: null },
      save_agent_task: { ...held, status: "done" },
    };
    vi.mocked(invoke).mockImplementation((command: string) => Promise.resolve(answers[command] ?? []));
    return render(<TaskDetailDialog task={held} initialTab="changes" onClose={closed} />);
  }

  it("reads the changes as folders and files, one file's diff at a time", async () => {
    changes();

    const tree = await screen.findByRole("navigation", { name: "Changed files" });
    expect(tree.textContent).toContain("2 file(s)");
    // Folders first, each opening into the next; the first file drawn is the one shown.
    expect(screen.getByRole("button", { name: "docs" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "app" })).toBeTruthy();
    // A diff line is its sign and its text: matched by the text.
    await screen.findByText(/# Notes/);
    expect(screen.queryByText(/const a = 1;/)).toBeNull();

    fireEvent.click(screen.getByText("a.ts"));
    await screen.findByText(/const a = 1;/);
    expect(screen.queryByText(/# Notes/)).toBeNull();
  });

  it("brings the work into the branch as uncommitted changes and finishes the task", async () => {
    changes();

    // The button is drawn disabled until the target's checkout is known, and a click on a disabled
    // button is ignored: clicking as soon as it was found lost the race on a busy machine.
    const bring = await screen.findByRole("button", { name: "Bring in" });
    await waitFor(() => expect(bring).toHaveProperty("disabled", false));
    fireEvent.click(bring);
    await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    useConfirmStore.getState().respond("confirm");

    await waitFor(() => expect(closed).toHaveBeenCalledTimes(1));
    expect(called("worktree_land")[0]?.[1]).toEqual({ repoPath: "/repo", path: "/wt/task-1", target: "main" });
    expect(called("save_agent_task")[0]?.[1]).toMatchObject({ task: { id: "t1", status: "done" } });
    // Nothing was committed for the person.
    expect(called("worktree_merge")).toHaveLength(0);
  });

  it("offers only a merge commit into a branch nothing has checked out, and says why", async () => {
    changes(false);

    const bring = await screen.findByRole("button", { name: "Bring in" });
    await screen.findByText(/main is not checked out anywhere/);
    expect(bring).toHaveProperty("disabled", true);
    expect(screen.getByRole("button", { name: "Merge with a commit" })).toHaveProperty("disabled", false);
  });
});
