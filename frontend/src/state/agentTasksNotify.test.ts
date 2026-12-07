import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AgentTask, AgentTaskProgress } from "../types/domain";

// The module that reaches Go: commands answer nothing, and the task event is handed to the test.
const events: { task?: (event: { payload: AgentTask }) => void } = {};
const notified: Array<{ title: string; body: string }> = [];
vi.mock("../lib/bridge/host", () => ({
  invoke: vi.fn(() => Promise.resolve([])),
  listen: vi.fn((name: string, handler: (event: { payload: AgentTask }) => void) => {
    if (name === "agent-task:changed") events.task = handler;
    return Promise.resolve(() => undefined);
  }),
  host: {
    notify: vi.fn((title: string, body: string) => {
      notified.push({ title, body });
      return Promise.resolve();
    }),
  },
}));
// This file runs in the node environment: the two browser globals the store reads are stood in for.
const focusListeners: Array<() => void> = [];
const windowState = { focused: false };
vi.stubGlobal("window", {
  addEventListener: (type: string, listener: () => void) => {
    if (type === "focus") focusListeners.push(listener);
  },
});
vi.stubGlobal("document", { hasFocus: () => windowState.focused });
const toasts: string[] = [];
vi.mock("./toastStore", () => ({ useToastStore: { getState: () => ({ pushToast: (m: string) => toasts.push(m) }) } }));

const { draftTask } = await import("../lib/agents/tasks");
const { useAgentTasksStore } = await import("./agentTasksStore");
const { useAgentsStore } = await import("./agentsStore");
const { useUiStore } = await import("./uiStore");

const halted = (change: Partial<AgentTaskProgress>): AgentTaskProgress => ({
  step: "plan",
  step_index: 1,
  steps: 2,
  attempt: 1,
  dispatches: 1,
  state: "halted",
  note: "",
  resume_at: null,
  updated: [],
  asks: 0,
  questions: [],
  review: null,
  awaiting: "",
  approve_plan: true,
  provider: "",
  model: "",
  effort: "",
  ...change,
});
const task = (change: Partial<AgentTask>): AgentTask => ({ ...draftTask("w1", "p1"), id: "t1", title: "Export", status: "active", pipeline: "plan-implement", ...change });
const working = task({ progress: halted({ state: "running" }) });
const planWaits = task({ progress: halted({ awaiting: "plan" }) });
const says = (changed: AgentTask) => events.task?.({ payload: changed });

beforeEach(async () => {
  notified.length = 0;
  toasts.length = 0;
  windowState.focused = false;
  useAgentsStore.setState({ notify: true, mode: "consoles" });
  useUiStore.setState({ activeView: "home" });
  await useAgentTasksStore.getState().load("w1");
  says(working); // whatever a test before left it calling for is over
});

describe("a background task that comes to need the person (TASK-043)", () => {
  it("is announced by the system once, with the window in the back", () => {
    says(planWaits);
    expect(notified).toEqual([{ title: "\"Export\" needs you", body: "Its plan is ready: read it and decide." }]);
    expect(toasts).toEqual([]);

    // The same halt said again — a card saved, a list reloaded — is not news.
    says(planWaits);
    expect(notified).toHaveLength(1);

    // Asked for changes, it works and then waits again: that is news.
    says(working);
    says(planWaits);
    expect(notified).toHaveLength(2);
  });

  it("leads back to the board when the window returns", () => {
    says(planWaits);
    for (const listener of focusListeners) listener();
    expect(useUiStore.getState().activeView).toBe("agents");
    expect(useAgentsStore.getState().mode).toBe("board");

    // Only once: coming back later, for something else, goes nowhere.
    useUiStore.setState({ activeView: "home" });
    for (const listener of focusListeners) listener();
    expect(useUiStore.getState().activeView).toBe("home");
  });

  it("is a toast with the window in front, unless the board is on screen", () => {
    windowState.focused = true;
    says(planWaits);
    expect(notified).toEqual([]);
    expect(toasts).toEqual(["\"Export\" needs you — Its plan is ready: read it and decide."]);

    useUiStore.setState({ activeView: "agents" });
    useAgentsStore.setState({ mode: "board" });
    says(working);
    says(planWaits);
    expect(toasts).toHaveLength(1);
  });

  it("says nothing to the system when notifications are off", () => {
    useAgentsStore.setState({ notify: false });
    says(planWaits);
    expect(notified).toEqual([]);
  });

  it("is announced for a task of another workspace, without taking the board there", () => {
    says(task({ id: "t9", workspace_id: "w2", title: "Other", status: "review", pipeline: "" }));
    expect(notified).toEqual([{ title: "\"Other\" is ready to review", body: "The work is done and waits to be read." }]);
    for (const listener of focusListeners) listener();
    expect(useUiStore.getState().activeView).toBe("home");
  });
});
