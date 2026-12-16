// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { TerminalStatus } from "../../types/domain";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  closeTerminal: vi.fn(() => Promise.resolve()),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  listTerminals: vi.fn(() => Promise.resolve([])),
  listRepoFiles: vi.fn(() => Promise.resolve(["src/app.ts", "src/lib/api.ts", "README.md"])),
  listAgentConversations: vi.fn(() => Promise.resolve([])),
  saveAgentAttachment: vi.fn(() => Promise.resolve("/h/attachments/1.png")),
  openAgentTerminal: vi.fn(() => Promise.resolve("go-new")),
  worktreeAdd: vi.fn(),
  writeTerminal: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { useAgentsStore } = await import("../../state/agentsStore");
const { useAgentComposerStore } = await import("../../state/agentComposerStore");
const { AgentPrompt } = await import("./AgentPrompt");

const t = translate;
const S = "\x1b[200~";
const E = "\x1b[201~";

const session = (command: string) => ({
  key: "a",
  title: "Builder",
  presetId: "claude",
  command,
  cwd: "/repo",
  projectId: null,
  workspaceId: null,
  agentId: null,
  worktree: null,
  repoContext: false,
  sessionId: "go-a",
});

const status = (state: TerminalStatus["state"], extra: Partial<TerminalStatus> = {}): TerminalStatus => ({
  id: "go-a",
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
  ...extra,
});

/** The outbox writes from a promise. */
const flush = () => new Promise((resolve) => setTimeout(resolve, 0));
const writes = () => api.writeTerminal.mock.calls.map((call) => call[1]);

const show = (command: string, state: TerminalStatus) => {
  useAgentsStore.setState({ sessions: [session(command)], statuses: { "go-a": state }, syncKeys: [] });
  return render(<AgentPrompt session={session(command)} status={state} />);
};

beforeEach(() => {
  vi.clearAllMocks();
  useAgentComposerStore.setState({ drafts: {}, images: {}, queues: {}, history: [], saved: [] });
});
afterEach(cleanup);

describe("AgentPrompt (AGT-053, AGT-054)", () => {
  it("sends with Enter and leaves Shift+Enter a new line", async () => {
    show("claude", status("waiting_input"));
    const box = screen.getByRole("textbox", { name: t("agents.promptLabel", { title: "Builder" }) });
    fireEvent.change(box, { target: { value: "fix it", selectionStart: 6 } });
    fireEvent.keyDown(box, { key: "Enter", shiftKey: true });
    await flush();
    expect(writes()).toEqual([]);
    fireEvent.keyDown(box, { key: "Enter" });
    await flush();
    expect(writes()).toEqual([`${S}fix it${E}\r`]);
    expect(useAgentComposerStore.getState().drafts.a).toBe("");
  });

  it("queues during a turn and lists what waits", async () => {
    show("claude", status("running"));
    const box = screen.getByRole("textbox", { name: t("agents.promptLabel", { title: "Builder" }) });
    fireEvent.change(box, { target: { value: "next step", selectionStart: 9 } });
    fireEvent.keyDown(box, { key: "Enter" });
    await flush();
    expect(writes()).toEqual([]);
    cleanup();
    show("claude", status("running"));
    expect(screen.getByRole("list", { name: t("agents.promptQueue") }).textContent).toContain("next step");
  });

  it("brings back the last prompt with ↑ on an empty draft", () => {
    useAgentComposerStore.setState({ history: ["earlier prompt"] });
    show("claude", status("waiting_input"));
    const box = screen.getByRole("textbox", { name: t("agents.promptLabel", { title: "Builder" }) });
    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(useAgentComposerStore.getState().drafts.a).toBe("earlier prompt");
  });

  it("walks further back with ↑ from a recalled prompt's first line, and ↓ only from its last", () => {
    useAgentComposerStore.setState({ history: ["newest", "two\nlines", "oldest"] });
    show("claude", status("waiting_input"));
    const box = screen.getByRole("textbox", { name: t("agents.promptLabel", { title: "Builder" }) }) as HTMLTextAreaElement;
    const draft = () => useAgentComposerStore.getState().drafts.a;
    const caret = (at: number) => box.setSelectionRange(at, at);

    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(draft()).toBe("newest");
    caret(box.value.length);
    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(draft()).toBe("two\nlines");

    // On the second line ↑ moves the caret, not the history; on the first it goes on.
    caret(box.value.length);
    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(draft()).toBe("two\nlines");
    caret(1);
    fireEvent.keyDown(box, { key: "ArrowDown" });
    expect(draft()).toBe("two\nlines");
    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(draft()).toBe("oldest");
  });

  it("offers the repository's files after @ and completes the one picked", async () => {
    show("claude", status("waiting_input"));
    const box = screen.getByRole("textbox", { name: t("agents.promptLabel", { title: "Builder" }) });
    fireEvent.change(box, { target: { value: "read @api", selectionStart: 9 } });
    await flush();
    const options = await screen.findAllByRole("option");
    expect(options[0]?.textContent).toContain("src/lib/api.ts");
    expect(api.listRepoFiles).toHaveBeenCalledWith("/repo");
  });

  it("gives Claude its bar: stop, compact, new conversation, mode, model, past conversations", async () => {
    show("claude", status("waiting_input", { permission_mode: "acceptEdits" }));
    fireEvent.click(screen.getByRole("button", { name: t("agents.barInterrupt") }));
    fireEvent.click(screen.getByRole("button", { name: t("agents.barCompact") }));
    fireEvent.click(screen.getByText(t("agents.mode_acceptEdits")));
    await flush();
    expect(writes().join("")).toBe(`\x1b${S}/compact${E}\r\x1b[Z`);
    expect(screen.getByRole("button", { name: t("agents.barModel") })).toBeTruthy();
    expect(screen.getByRole("button", { name: t("agents.conversations") })).toBeTruthy();
  });

  it("stops naming the mode once it is switched, until the agent reports one again", () => {
    const view = show("claude", status("waiting_input", { permission_mode: "acceptEdits" }));
    fireEvent.click(screen.getByText(t("agents.mode_acceptEdits")));
    expect(screen.queryByText(t("agents.mode_acceptEdits"))).toBeNull();
    expect(screen.getByText(t("agents.barMode"))).toBeTruthy();

    const next = status("running", { permission_mode: "plan" });
    view.rerender(<AgentPrompt session={session("claude")} status={next} />);
    expect(screen.getByText(t("agents.mode_plan"))).toBeTruthy();
  });

  it("gives Codex what it takes, and no mode or past conversations", () => {
    show("codex", status("waiting_input"));
    expect(screen.getByRole("button", { name: t("agents.barClear") })).toBeTruthy();
    expect(screen.queryByText(t("agents.barMode"))).toBeNull();
    expect(screen.queryByRole("button", { name: t("agents.conversations") })).toBeNull();
  });

  it("shows how full the context is", () => {
    show("claude", status("waiting_input", { context: { window: 1_000_000, used: 120_278, percent: 12, model: "Opus 5.5", model_id: "claude-opus-5-5" } }));
    const meter = screen.getByRole("meter");
    expect(meter.getAttribute("aria-valuenow")).toBe("12");
    expect(meter.getAttribute("aria-label")).toBe(t("agents.contextHint", { used: "120.3k", window: "1M", percent: 12, model: "Opus 5.5" }));
  });

  it("is not there for a shell", () => {
    const { container } = show("", status("idle"));
    expect(container.textContent).toBe("");
  });
});
