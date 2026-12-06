// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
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

const pending = (launch?: Partial<AgentTaskLaunch>): AgentTask => ({
  ...draftTask("w1", "p1"),
  id: "t1",
  title: "Export CSV",
  ...(launch ? { launch: { ...defaultLaunch("claude"), ...launch } } : {}),
});

const choose = (select: string, option: string) => {
  fireEvent.click(screen.getByRole("button", { name: select }));
  fireEvent.click(screen.getByRole("option", { name: option }));
};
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
    choose("How", "In the background");
    choose("What it goes through", "Build and check");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]?.launch).toMatchObject({ mode: "background", pipeline: "plain", who: "one" });
    expect(started).toEqual([]);

    // Opened again on the task as stored: the same choices, not the defaults.
    view.unmount();
    render(<TaskDialog task={saved[0] as AgentTask} onClose={() => undefined} />);
    expect(screen.getByRole("button", { name: "How" }).textContent).toContain("In the background");
    expect(screen.getByRole("button", { name: "What it goes through" }).textContent).toContain("Build and check");
    expect(summary()).toContain("2 steps, one after another");
  });

  it("starts with what is chosen, and remembers it for the workspace's next task", async () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "plain" })} onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));

    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ task_id: "t1", pipeline: "plain", worktree: true, approve_plan: false });
    expect(JSON.parse(settings[lastLaunchKey("w1")] ?? "{}")).toMatchObject({ template: "", launch: { mode: "background", pipeline: "plain" } });
  });

  it("opens a new task on what the workspace started last", async () => {
    settings[lastLaunchKey("w1")] = JSON.stringify({ template: "", launch: { ...defaultLaunch("claude"), mode: "background", pipeline: "plain" } });
    render(<TaskDialog task={draftTask("w1", "p1")} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "What it goes through" }).textContent).toContain("Build and check"));
  });

  // TASK-020: said where the choice is, before starting — not by the engine after.
  it("does not offer a race or a team for a pipeline that updates a context folder before its end, and says why", () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "midway" })} onClose={() => undefined} />);
    expect(screen.getByText(/is run by one task at a time/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "How many agents" }));
    expect(screen.getByRole("option", { name: "A team with a lead" }).getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByRole("option", { name: "One agent" }).getAttribute("aria-disabled")).not.toBe("true");
  });

  it("offers a team for a pipeline that only ends in a context folder, and says the folder is updated once", () => {
    render(<TaskDialog task={pending({ mode: "background", pipeline: "closing" })} onClose={() => undefined} />);
    expect(screen.queryByText(/is run by one task at a time/)).toBeNull();
    choose("How many agents", "A team with a lead");
    expect(summary()).toContain("AI.Harness is updated once from all of it");
  });

  it("closes an open menu on Escape, not the dialog and what was chosen in it", () => {
    const onClose = vi.fn();
    render(<TaskDialog task={pending({ mode: "background" })} onClose={onClose} />);
    const how = screen.getByRole("button", { name: "How" });
    fireEvent.click(how);
    fireEvent.keyDown(how, { key: "Escape" });
    expect(screen.queryByRole("option")).toBeNull();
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
    await waitFor(() => expect(screen.getByRole("button", { name: "Template" }).textContent).toContain("Build and check, unattended"));

    // Changed for this task: the choices are no longer the template's, and it says none.
    choose("How", "In a console");
    expect(summary()).toContain("Opens a console");
    expect(screen.getByRole("button", { name: "Template" }).textContent).toContain("None");
    // Set back, all at once, by choosing it again.
    choose("Template", "Build and check, unattended");
    expect(screen.getByRole("button", { name: "How" }).textContent).toContain("In the background");
    expect(summary()).toContain("2 steps, one after another");
  });

  it("says which template a task opened again was left on", async () => {
    const kept = { ...defaultLaunch("claude"), mode: "background" as const, pipeline: "plain" };
    templates = [{ id: "tpl-1", name: "Build and check, unattended", launch: kept }];
    render(<TaskDialog task={pending(kept)} onClose={() => undefined} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Template" }).textContent).toContain("Build and check, unattended"));
  });

  it("offers a single turn's model from the engine's own list", async () => {
    render(<TaskDialog task={pending({ mode: "background" })} onClose={() => undefined} />);
    await waitFor(() => expect(useAiModelsStore.getState().byProvider.claude).toBeDefined());
    // The field's own select, under its label.
    const model = screen.getByText("Model").querySelector("button");
    if (!model) throw new Error("no model field");
    fireEvent.click(model);
    // What the engine itself listed, beside the built-in ones.
    fireEvent.click(await screen.findByRole("option", { name: "zeta-9" }));
    fireEvent.click(screen.getByRole("button", { name: "Save and start" }));
    await waitFor(() => expect(started).toHaveLength(1));
    expect(started[0]).toMatchObject({ pipeline: "", model: "zeta-9" });
  });

  it("says what a task already started was started with", () => {
    const active: AgentTask = { ...pending({ mode: "background", pipeline: "plain" }), status: "active" };
    render(<TaskDialog task={active} onClose={() => undefined} />);
    expect(screen.getByRole("group", { name: "Started with" }).textContent).toContain("2 steps, one after another");
    expect(screen.queryByRole("button", { name: "Save and start" })).toBeNull();
  });
});
