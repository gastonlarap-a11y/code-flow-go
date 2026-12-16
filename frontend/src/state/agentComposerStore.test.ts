import { beforeEach, describe, expect, it, vi } from "vitest";
import type { TerminalStatus } from "../types/domain";
import type { AgentSession } from "./agentsStore";

// The one module that reaches Go, and the event bridge; nothing here should reach either.
const written: Array<{ id: string; data: string }> = [];
const settings = new Map<string, string>();
vi.mock("../lib/ipc/commands", () => ({
  closeTerminal: vi.fn(() => Promise.resolve()),
  getSetting: vi.fn((key: string) => Promise.resolve(settings.get(key) ?? null)),
  setSetting: vi.fn((key: string, value: string) => {
    settings.set(key, value);
    return Promise.resolve();
  }),
  listTerminals: vi.fn(() => Promise.resolve([])),
  openAgentTerminal: vi.fn(() => Promise.resolve("go-1")),
  worktreeAdd: vi.fn(),
  worktreeSync: vi.fn(),
  writeTerminal: vi.fn((id: string, data: string) => {
    written.push({ id, data });
    return Promise.resolve();
  }),
}));
vi.mock("../lib/ipc/events", () => ({
  onTerminalState: vi.fn(() => Promise.resolve(() => {})),
  onTerminalExit: vi.fn(() => Promise.resolve(() => {})),
  onGitDone: vi.fn(() => Promise.resolve(() => {})),
}));
vi.mock("../lib/bridge/host", () => ({ host: { notify: vi.fn(() => Promise.resolve()) } }));
vi.mock("./toastStore", () => ({ useToastStore: { getState: () => ({ pushToast: () => {} }) } }));

const { useAgentsStore } = await import("./agentsStore");
const { useAgentComposerStore, agentTarget, followQueues, sendToAgent, HISTORY_SETTING } = await import("./agentComposerStore");
const { useUiStore } = await import("./uiStore");
const { useWorkspaceStore } = await import("./workspaceStore");

const S = "\x1b[200~";
const E = "\x1b[201~";

const session = (key: string, sessionId: string | null, command = "claude", workspaceId: string | null = "w1"): AgentSession => ({
  key,
  sessionId,
  title: key,
  presetId: "claude",
  command,
  cwd: "/repo",
  projectId: "p1",
  worktree: null,
  repoContext: false,
  workspaceId,
  agentId: null,
});

const status = (id: string, state: TerminalStatus["state"]): TerminalStatus => ({
  id,
  state,
  title: "",
  cwd: "/repo",
  command: "claude",
  exit_code: null,
  shell_integration: true,
  started_at: 0,
  last_output_at: 0,
  exact: true,
  asking: "",
  asking_tool: "",
  agent_session: "",
  declared: "",
  note: "",
  permission_mode: "",
  context: null,
  dialog: false,
});

/** Lets the outbox's write go out: it is sent from a promise. */
const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

beforeEach(() => {
  written.length = 0;
  settings.clear();
  useAgentsStore.setState({
    sessions: [session("a", "go-a"), session("b", "go-b"), session("shell", "go-s", "")],
    statuses: { "go-a": status("go-a", "waiting_input"), "go-b": status("go-b", "running") },
    focusedKey: "a",
    syncKeys: [],
  });
  useAgentComposerStore.setState({ drafts: {}, images: {}, queues: {}, history: [], saved: [] });
  useWorkspaceStore.setState({ activeWorkspaceId: "w1" });
});

describe("the composer (AGT-053, AGT-056)", () => {
  it("sends a draft to a waiting agent at once, with its images, and clears it", async () => {
    const composer = useAgentComposerStore.getState();
    composer.setDraft("a", "fix it");
    composer.addImage("a", "/h/a/attachments/1.png");
    expect(composer.submit("a")).toBe("sent");
    await flush();
    expect(written).toEqual([{ id: "go-a", data: `${S}fix it${E}${S}/h/a/attachments/1.png${E}\r` }]);
    expect(useAgentComposerStore.getState().drafts.a).toBe("");
    expect(useAgentComposerStore.getState().images.a).toEqual([]);
    expect(useAgentComposerStore.getState().history).toEqual(["fix it"]);
    expect(settings.get(HISTORY_SETTING)).toBe(JSON.stringify(["fix it"]));
  });

  it("queues what is written during a turn, and sends it in order when the turn ends", async () => {
    followQueues();
    const composer = useAgentComposerStore.getState();
    composer.setDraft("b", "first");
    expect(composer.submit("b")).toBe("queued");
    composer.setDraft("b", "second");
    expect(useAgentComposerStore.getState().submit("b")).toBe("queued");
    await flush();
    expect(written).toEqual([]);

    // The turn ends: one prompt goes, and the next waits for the turn that one starts.
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-b": status("go-b", "waiting_input") } }));
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-b": status("go-b", "running") } }));
    await flush();
    expect(written.map((w) => w.data)).toEqual([`${S}first${E}\r`]);
    expect(useAgentComposerStore.getState().queues.b?.map((p) => p.text)).toEqual(["second"]);

    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-b": status("go-b", "waiting_input") } }));
    await flush();
    expect(written.map((w) => w.data)).toEqual([`${S}first${E}\r`, `${S}second${E}\r`]);
  });

  it("does not send while the agent asks something, and sends a queued prompt now when told to", async () => {
    followQueues();
    useAgentComposerStore.getState().submitText("b", "later");
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-b": status("go-b", "attention") } }));
    await flush();
    expect(written).toEqual([]);
    useAgentComposerStore.getState().sendQueuedNow("b", 0);
    await flush();
    expect(written.map((w) => w.data)).toEqual([`${S}later${E}\r`]);
    expect(useAgentComposerStore.getState().queues.b).toEqual([]);
  });

  it("queues rather than answer a menu the agent shows, and sends once it is answered (AGT-056)", async () => {
    followQueues();
    const menu: TerminalStatus = { ...status("go-a", "attention"), asking: "permission", asking_tool: "ExitPlanMode", dialog: true };
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-a": menu } }));
    expect(useAgentComposerStore.getState().submitText("a", "also add tests")).toBe("queued");
    await flush();
    expect(written).toEqual([]);

    // Answered in the console: the turn goes on, then ends, and the prompt goes.
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-a": status("go-a", "running") } }));
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-a": status("go-a", "waiting_input") } }));
    await flush();
    expect(written.map((w) => w.data)).toEqual([`${S}also add tests${E}\r`]);
  });

  it("answers at once a question asked after the turn, where the agent's box is free", async () => {
    const question: TerminalStatus = { ...status("go-a", "attention"), asking: "input", note: "Postgres or SQLite?" };
    useAgentsStore.setState((s) => ({ statuses: { ...s.statuses, "go-a": question } }));
    expect(useAgentComposerStore.getState().submitText("a", "SQLite")).toBe("sent");
    await flush();
    expect(written.map((w) => w.data)).toEqual([`${S}SQLite${E}\r`]);
  });

  it("drops a queue whose console stopped", () => {
    useAgentComposerStore.getState().submitText("b", "never");
    useAgentsStore.setState((s) => ({ sessions: s.sessions.map((x) => (x.key === "b" ? { ...x, sessionId: null } : x)) }));
    useAgentComposerStore.getState().drain("b");
    expect(useAgentComposerStore.getState().queues.b).toEqual([]);
  });

  it("writes to every linked console (AGT-014)", async () => {
    useAgentsStore.setState({ syncKeys: ["a", "b"] });
    useAgentComposerStore.getState().submitText("a", "both");
    await flush();
    expect(written.map((w) => w.id).sort()).toEqual(["go-a", "go-b"]);
  });

  it("keeps slash commands out of the history", () => {
    useAgentComposerStore.getState().submitText("a", "/compact");
    expect(useAgentComposerStore.getState().history).toEqual([]);
  });

  it("saves a prompt once, and forgets it when asked", async () => {
    const composer = useAgentComposerStore.getState();
    await composer.savePrompt("review the diff");
    await useAgentComposerStore.getState().savePrompt(" review the diff ");
    const saved = useAgentComposerStore.getState().saved;
    expect(saved.map((p) => p.text)).toEqual(["review the diff"]);
    await useAgentComposerStore.getState().deleteSaved(saved[0]?.id ?? "");
    expect(useAgentComposerStore.getState().saved).toEqual([]);
  });

  it("loads what was saved, and ignores a setting it cannot read", async () => {
    settings.set(HISTORY_SETTING, "not json");
    settings.set("agents_saved_prompts", JSON.stringify([{ id: "p1", text: "kept" }, { id: 2, text: "bad" }, "bad"]));
    await useAgentComposerStore.getState().load();
    expect(useAgentComposerStore.getState().history).toEqual([]);
    expect(useAgentComposerStore.getState().saved).toEqual([{ id: "p1", text: "kept" }]);
  });
});

describe("sending to an agent (AGT-055)", () => {
  it("picks the focused agent console, else the last one running in the workspace", () => {
    const sessions = [session("a", "go-a"), session("b", "go-b"), session("shell", "go-s", ""), session("c", null)];
    expect(agentTarget(sessions, "a", "w1")).toBe("a");
    expect(agentTarget(sessions, "shell", "w1")).toBe("b");
    expect(agentTarget(sessions, "c", "w1")).toBe("b");
    expect(agentTarget([session("x", "go-x", "claude", "w2")], null, "w1")).toBeNull();
  });

  it("puts the text in the chosen console's draft and shows it", () => {
    useAgentComposerStore.getState().setDraft("a", "about this:");
    expect(sendToAgent("```ts\nx\n```")).toBe("draft");
    expect(useAgentComposerStore.getState().drafts.a).toBe("about this:\n\n```ts\nx\n```");
    expect(useUiStore.getState().activeView).toBe("agents");
    expect(useAgentsStore.getState().focusedKey).toBe("a");
  });

  it("sends at once when asked to — queued behind a turn", () => {
    useAgentsStore.setState({ focusedKey: "b" });
    expect(sendToAgent("fix it", { submit: true })).toBe("queued");
  });

  it("opens the new-console dialog with the text as its task when no agent runs", () => {
    useAgentsStore.setState({ sessions: [session("shell", "go-s", "")], opening: null });
    expect(sendToAgent("fix it")).toBe("new");
    expect(useAgentsStore.getState().opening?.task).toBe("fix it");
  });
});
