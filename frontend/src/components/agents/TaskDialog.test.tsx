// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { AgentLaunchTemplate, AgentPipeline, AgentPipelineStep, AgentTask, AgentTaskLaunch } from "../../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../../lib/bridge/host";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useAiModelsStore } from "../../state/aiModelsStore";
import { useAiProviderStore } from "../../state/aiProviderStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { draftTask } from "../../lib/agents/tasks";
import { defaultLaunch, lastLaunchKey } from "../../lib/agents/taskLaunch";
import { TaskDialog } from "./TaskDialog";
import { chooseOption, openSelect } from "../common/selectTesting";

const step = (id: string, kind: AgentPipelineStep["kind"]): AgentPipelineStep => ({
  id, kind, role: "", check: false, on_fail: "", retries: 0, folder: kind === "context" ? "/ctx/AI.Harness" : "", prompt: "", ask: false, object_to: "",
});
const closing: AgentPipeline = { id: "closing", name: "Full change", steps: [step("build", "work"), step("close", "context")], max_minutes: 0, max_usd: 0, builtin: false };
const midway: AgentPipeline = { id: "midway", name: "Note, then build", steps: [step("note", "context"), step("build", "work")], max_minutes: 0, max_usd: 0, builtin: false };
const plain: AgentPipeline = { id: "plain", name: "Build and check", steps: [step("build", "work"), step("check", "review")], max_minutes: 0, max_usd: 0, builtin: false };

/** What Go holds, for the commands the dialog calls. */
let settings: Record<string, string>;
let templates: AgentLaunchTemplate[];
let saved: AgentTask[];
let started: unknown[];
let raced: unknown[];

const pending = (launch?: Partial<AgentTaskLaunch>): AgentTask => ({
  ...draftTask("w1", "p1"),
  id: "t1",
  title: "Export CSV",
  ...(launch ? { launch: { ...defaultLaunch("claude"), ...launch } } : {}),
});

const choose = (select: string, option: string) => chooseOption(screen.getByRole("combobox", { name: select }), option);
const summary = () => screen.getByRole("note", { name: "What this will do" }).textContent ?? "";

beforeEach(() => {
  // jsdom has no Popover API, which the tooltips open through.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  // Nor does it lay anything out, so there is nothing to scroll a menu's option into.
  Element.prototype.scrollIntoView = () => {};
  settings = {};
  templates = [];
  saved = [];
  started = [];
  raced = [];
  // The casts: the mock stands for every command, and each branch reads the parameters its command takes.
  vi.mocked(invoke).mockImplementation((method, params) => {
    const p = (params ?? {}) as Record<string, unknown>;
    switch (method) {
      case "get_setting":
        return Promise.resolve(settings[p.key as string] ?? null);
      case "set_setting":
        settings[p.key as string] = p.value as string;
        return Promise.resolve(null);
      case "list_agent_launch_templates":
        return Promise.resolve(templates);
      case "save_agent_launch_template": {
        const template = { ...(p.template as AgentLaunchTemplate) };
        if (template.id === "") template.id = `tpl-${templates.length + 1}`;
        templates = [...templates.filter((item) => item.id !== template.id), template];
        return Promise.resolve(template);
      }
      case "delete_agent_launch_template":
        templates = templates.filter((item) => item.id !== p.id);
        return Promise.resolve(null);
      case "save_agent_task":
        saved.push(p.task as AgentTask);
        return Promise.resolve(p.task);
      case "start_agent_task_run":
        started.push(p.request);
        return Promise.resolve(saved[saved.length - 1]);
      case "start_agent_race":
        raced.push(p.request);
        return Promise.resolve([]);
      case "list_ai_models":
        return Promise.resolve(p.provider === "claude" ? ["zeta-9"] : []);
      default:
        return Promise.resolve([]);
    }
  });
  useWorkspaceStore.setState({
    activeWorkspaceId: "w1",
    // The cast: a project has many more fields than the dialog reads.
    projectsByWorkspace: { w1: [{ id: "p1", name: "code-flow", local_path: "/repo" }] } as never,
  });
  useAgentTasksStore.setState({ tasks: [], workspaceId: "w1", pipelines: [closing, plain, midway], pipelinesOf: "w1" });
  useAiProviderStore.setState({ providerId: "claude", taskProviders: {} });
  useAiModelsStore.setState({ byProvider: {} });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("a task's dialog", () => {
  // TASK-033: what is chosen under "Start with" is kept by a save, and shown again.
  it("keeps what it was left on when the task is saved without being started", async () => {
    const view = render(<TaskDialog task={pending()} onClose={() => undefined} />);
    await choose("How", "In the background");
    await choose("What it goes through", "Build and check");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]?.launch).toMatchObject({ mode: "background", pipeline: "plain", who: "one" });
    expect(started).toEqual([]);

    // Opened again on the task as stored: the same choices, not the defaults.
    view.unmount();
    render(<TaskDialog task={saved[0] as AgentTask} onClose={() => undefined} />);
    expect(screen.getByRole("combobox", { name: "How" }).textContent).toContain("In the background");
    expect(screen.getByRole("combobox", { name: "What it goes through" }).textContent).toContain("Build and check");
    expect(summary()).toContain("2 steps, one after another");
  });

  it("starts with what is chosen, and remembers it for the workspace's next task", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "plain" })} onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));

    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ task_id: "t1", pipeline: "plain", worktree: true, approve_plan: false });
    expect(JSON.parse(settings[lastLaunchKey("w1")] ?? "{}")).toMatchObject({ template: "", launch: { mode: "background", pipeline: "plain" } });
  });

  // TASK-041: a turn with no console is read in the task's detail, which the board opens on it.
  it("says which task to follow once one agent is started in the background, and only then", async () => {
    const followed: string[] = [];
    const view = render(<TaskDialog task={pending({ mode: "background", pipeline: "plain" })} onClose={() => undefined} onFollow={(task) => followed.push(task.id)} />);
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(followed).toEqual(["t1"]));

    // Saved and not started: there is no turn to follow.
    view.unmount();
    render(<TaskDialog task={pending({ mode: "background", pipeline: "plain" })} onClose={() => undefined} onFollow={(task) => followed.push(task.id)} />);
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved).toHaveLength(2));
    expect(followed).toEqual(["t1"]);
  });

  it("opens a new task on what the workspace started last", async () => {
    settings[lastLaunchKey("w1")] = JSON.stringify({ template: "", launch: { ...defaultLaunch("claude"), mode: "background", pipeline: "plain" } });
    render(<TaskDialog task={draftTask("w1", "p1")} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByRole("combobox", { name: "What it goes through" }).textContent).toContain("Build and check"));
  });

  // TASK-020: said where the choice is, before starting — not by the engine after.
  it("does not offer a race or a team for a pipeline that updates a context folder before its end, and says why", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "midway" })} onClose={() => undefined} />);
    expect(screen.getByText(/is run by one task at a time/)).toBeTruthy();
    await openSelect(screen.getByRole("combobox", { name: "How many agents" }));
    expect(screen.getByRole("option", { name: "A team with a lead" }).getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByRole("option", { name: "One agent" }).getAttribute("aria-disabled")).not.toBe("true");
  });

  it("offers a team for a pipeline that only ends in a context folder, and says the folder is updated once", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "closing" })} onClose={() => undefined} />);
    expect(screen.queryByText(/is run by one task at a time/)).toBeNull();
    await choose("How many agents", "A team with a lead");
    expect(summary()).toContain("AI.Harness is updated once from all of it");
  });

  it("closes an open menu on Escape, not the dialog and what was chosen in it", async () => {
    const onClose = vi.fn();
    render(<TaskDialog task={pending({ mode: "background" })} onClose={onClose} />);
    const how = screen.getByRole("combobox", { name: "How" });
    await openSelect(how);
    fireEvent.keyDown(how, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("option")).toBeNull());
    expect(onClose).not.toHaveBeenCalled();
    // With no menu open, Escape is the dialog's.
    fireEvent.keyDown(how, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("says in words what the engine refused a start with", async () => {
    vi.mocked(invoke).mockImplementation((method, params) => {
      // The cast: a save's parameters are the task it saves.
      if (method === "save_agent_task") return Promise.resolve((params as { task: AgentTask }).task);
      if (method === "start_agent_task_run") return Promise.reject(new Error("this task is already running"));
      return Promise.resolve(method === "get_setting" ? null : []);
    });
    render(<TaskDialog task={pending({ mode: "background" })} onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    expect((await screen.findByRole("alert")).textContent).toBe("This task is already running.");
  });

  it("keeps the choices under a name, and sets them all at once from it", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "plain" })} onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Templates…" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Template name" }), { target: { value: "Build and check, unattended" } });
    fireEvent.click(screen.getByRole("button", { name: "Save as a new template" }));

    await waitFor(() => expect(templates).toHaveLength(1));
    expect(templates[0]).toMatchObject({ name: "Build and check, unattended", launch: { mode: "background", pipeline: "plain" } });
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Template" }).textContent).toContain("Build and check, unattended"));

    // Changed for this task: the choices are no longer the template's, and it says none.
    await choose("How", "In a console");
    expect(summary()).toContain("Opens a console");
    expect(screen.getByRole("combobox", { name: "Template" }).textContent).toContain("None");
    // Set back, all at once, by choosing it again.
    await choose("Template", "Build and check, unattended");
    expect(screen.getByRole("combobox", { name: "How" }).textContent).toContain("In the background");
    expect(summary()).toContain("2 steps, one after another");
  });

  it("says which template a task opened again was left on", async () => {
    const kept = { ...defaultLaunch("claude"), mode: "background" as const, pipeline: "plain" };
    templates = [{ id: "tpl-1", name: "Build and check, unattended", launch: kept, builtin: false }];
    render(<TaskDialog task={pending(kept)} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Template" }).textContent).toContain("Build and check, unattended"));
  });

  // TASK-036: the templates that come with the application name no console preset and no engine,
  // are called in the person's language, and are kept anew rather than replaced or deleted.
  it("starts from a built-in template, which it can only keep under another name", async () => {
    const report: AgentPipeline = { id: "investigate", name: "Investigate → report", steps: [step("report", "plan")], max_minutes: 60, max_usd: 0, builtin: true };
    useAgentTasksStore.setState({ pipelines: [report, plain], pipelinesOf: "w1" });
    templates = [
      {
        id: "builtin:investigate",
        name: "Investigate (as Go calls it)",
        builtin: true,
        launch: { ...defaultLaunch(""), mode: "background", pipeline: "investigate", effort: "high" },
      },
    ];
    render(<TaskDialog task={pending()} onClose={() => undefined} />);
    await waitFor(() => expect(invoke).toHaveBeenCalledWith("list_agent_launch_templates", { workspaceId: "w1" }));

    // The built-in template is listed once the templates have loaded; the open list follows.
    await openSelect(screen.getByRole("combobox", { name: "Template" }));
    await userEvent.click(await screen.findByRole("option", { name: "Investigate without changing anything" }));

    // Recognised by what choosing it does: it names no preset, and the dialog has one.
    expect(screen.getByRole("combobox", { name: "Template" }).textContent).toContain("Investigate without changing anything");
    expect(screen.getByRole("combobox", { name: "What it goes through" }).textContent).toContain("Investigate → report");
    expect(summary()).toContain("high");

    fireEvent.click(screen.getByRole("button", { name: "Templates…" }));
    expect(screen.getByText(/comes with CodeFlow and cannot be changed or deleted/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete it" })).toBeNull();
    expect(screen.queryByRole("button", { name: /^Update/ })).toBeNull();
    // The textbox's value is read as a property: the name is the person's to give.
    expect((screen.getByRole("textbox", { name: "Template name" }) as HTMLInputElement).value).toBe("");

    fireEvent.change(screen.getByRole("textbox", { name: "Template name" }), { target: { value: "Investigate, on max" } });
    fireEvent.click(screen.getByRole("button", { name: "Save as a new template" }));
    await waitFor(() => expect(templates).toHaveLength(2));
    expect(templates[1]).toMatchObject({ id: "tpl-2", name: "Investigate, on max", builtin: false, launch: { pipeline: "investigate", effort: "high" } });
  });

  // TASK-035: nothing is written, so there is nothing for a race to compare or a team to merge.
  it("does not offer a race or a team for a pipeline that only reads, and says why", async () => {
    const report: AgentPipeline = { id: "investigate", name: "Investigate → report", steps: [step("report", "plan")], max_minutes: 60, max_usd: 0, builtin: true };
    useAgentTasksStore.setState({ pipelines: [report, plain], pipelinesOf: "w1" });
    render(<TaskDialog task={pending({ mode: "background", pipeline: "investigate" })} onClose={() => undefined} />);

    expect(screen.getByText(/only reads leaves nothing to compare or merge/)).toBeTruthy();
    await openSelect(screen.getByRole("combobox", { name: "How many agents" }));
    expect(screen.getByRole("option", { name: "A team with a lead" }).getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByRole("option", { name: "Race: 2 agents at once" }).getAttribute("aria-disabled")).toBe("true");
  });

  // With one agent chosen nothing is wrong: the sentence explains the greyed-out choices, as a hint.
  it("says it as a hint with one agent chosen, and as a warning when a race was asked for and taken off", () => {
    const report: AgentPipeline = { id: "investigate", name: "Investigate → report", steps: [step("report", "plan")], max_minutes: 60, max_usd: 0, builtin: true };
    useAgentTasksStore.setState({ pipelines: [report, plain], pipelinesOf: "w1" });
    const warned = () => screen.getAllByText(/only reads leaves nothing to compare or merge/).filter((line) => line.className.includes("cf-warning"));

    render(<TaskDialog task={pending({ mode: "background", pipeline: "investigate" })} onClose={() => undefined} />);
    expect(warned()).toHaveLength(0);
    cleanup();

    render(<TaskDialog task={pending({ mode: "background", pipeline: "investigate", who: "race" })} onClose={() => undefined} />);
    expect(warned().length).toBeGreaterThan(0);
  });

  it("asks where it runs, what flow and with what — the flow only for background work", async () => {
    render(<TaskDialog task={pending({ mode: "background" })} onClose={() => undefined} />);
    const within = (group: string, control: string) =>
      screen.getByRole("group", { name: group }).querySelector(`[aria-label="${control}"]`) !== null;
    expect(within("Where it runs", "How")).toBe(true);
    expect(within("What flow", "What it goes through")).toBe(true);
    expect(within("What flow", "How many agents")).toBe(true);
    expect(screen.getByRole("group", { name: "With what" }).contains(screen.getByRole("group", { name: "Model" }))).toBe(true);

    await choose("How", "In a console");
    expect(screen.queryByRole("group", { name: "What flow" })).toBeNull();
    expect(within("Where it runs", "Runs")).toBe(true);
  });

  it("offers a single turn's model from the engine's own list", async () => {
    render(<TaskDialog task={pending({ mode: "background" })} onClose={() => undefined} />);
    await waitFor(() => expect(useAiModelsStore.getState().byProvider.claude).toBeDefined());
    // The field's own select, the first of its group: the effort's is beside it.
    const model = screen.getByRole("group", { name: "Model" }).querySelector<HTMLElement>("[role=combobox]");
    if (!model) throw new Error("no model field");
    await openSelect(model);
    // What the engine itself listed, beside the built-in ones.
    await userEvent.click(await screen.findByRole("option", { name: "zeta-9" }));
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ pipeline: "", model: "zeta-9", effort: "" });
  });

  // TASK-034: the effort is chosen beside the model, from the levels the engine takes.
  it("asks a single turn for the effort chosen, and says so before starting", async () => {
    render(<TaskDialog task={pending({ mode: "background" })} onClose={() => undefined} />);
    await choose("Effort", "High");
    expect(summary()).toContain("At high effort.");
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ pipeline: "", model: "", effort: "high" });
    expect(saved[0]?.launch.effort).toBe("high");
  });

  it("gives a pipeline the model and the effort its steps fall back to", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "plain", model: "opus", effort: "xhigh" })} onClose={() => undefined} />);
    await waitFor(() => expect(summary()).toContain("Each step whose agent names none of its own works on opus · extra high."));
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(started).toHaveLength(1));
    // With the engine it is a model of: a step whose agent is on another one is not handed it.
    expect(started[0]).toMatchObject({ pipeline: "plain", agent: "", provider: "claude", model: "opus", effort: "xhigh" });
  });

  it("names no engine for a pipeline that is given an effort alone", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "plain", effort: "low" })} onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ pipeline: "plain", provider: "", model: "", effort: "low" });
  });

  // A single turn is one conversation on one engine, as one agent: going on with it is on the same.
  it("goes on with a single turn as the agent, model and effort it was started with", async () => {
    const was = { ...defaultLaunch("claude"), mode: "background" as const, agent: "a1", model: "opus", effort: "high" };
    const ran = { ...pending(was), status: "review" as const, run: { state: "done" } as AgentTask["run"] };
    useAgentTasksStore.setState({ tasks: [ran] });
    render(<TaskDialog task={ran} onClose={() => undefined} />);
    fireEvent.change(screen.getByRole("textbox", { name: "Send back to the agent" }), { target: { value: "Add a test." } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ message: "Add a test.", pipeline: "", agent: "a1", model: "opus", effort: "high" });
  });

  it("offers no effort for an engine that takes none, and promises none", async () => {
    useAiProviderStore.setState({ taskProviders: { fix: "opencode" } });
    render(<TaskDialog task={pending({ mode: "background", effort: "high" })} onClose={() => undefined} />);
    expect(screen.queryByRole("combobox", { name: "Effort" })).toBeNull();
    expect(summary()).not.toContain("effort");
  });

  it("names an effort for each contender of a race", async () => {
    const none = { provider: "claude", model: "", effort: "" };
    render(<TaskDialog task={pending({ mode: "background", who: "race", contenders: [none, none] })} onClose={() => undefined} />);
    await choose("Contender 2's effort", "Max");
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(raced).toHaveLength(1));
    expect(raced[0]).toMatchObject({ contenders: [none, { ...none, effort: "max" }] });
    // A race has no model of its own to choose: each contender names its own.
    expect(screen.queryByRole("group", { name: "Model" })).toBeNull();
  });

  // The board hands the dialog a copy of the task. A save rewrites the whole row, so one made from
  // that copy put back the column, the result and the console the task had when the dialog opened.
  it("saves over the task as it stands now, not as it was when the dialog opened", async () => {
    const opened: AgentTask = { ...pending({ mode: "background", pipeline: "plain" }), status: "active", console_key: "console-1" };
    // Its agent finished while the dialog was open: the card moved, with a result, and the console let go.
    const finished: AgentTask = { ...opened, status: "review", result: "Added the export; tests pass.", console_key: "" };
    useAgentTasksStore.setState({ tasks: [finished] });

    render(<TaskDialog task={opened} onClose={() => undefined} />);
    fireEvent.change(screen.getByDisplayValue("Export CSV"), { target: { value: "Export CSV and TSV" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]).toMatchObject({
      id: "t1",
      title: "Export CSV and TSV",
      status: "review",
      result: "Added the export; tests pass.",
      console_key: "",
    });
    expect(saved[0]?.launch).toMatchObject({ mode: "background", pipeline: "plain" });
  });

  it("says what a task already started was started with", () => {
    const active: AgentTask = { ...pending({ mode: "background", pipeline: "plain" }), status: "active" };
    render(<TaskDialog task={active} onClose={() => undefined} />);
    expect(screen.getByRole("group", { name: "Started with" }).textContent).toContain("2 steps, one after another");
    expect(screen.queryByRole("button", { name: "Save and start" })).toBeNull();
  });
});
