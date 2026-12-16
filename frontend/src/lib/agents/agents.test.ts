import { describe, expect, it } from "vitest";
import { BUILTIN_PRESETS, parseUserPresets, presetIdFor, presetProblem, resumeCommandOf, serializeUserPresets } from "./presets";
import { gridShape, usesWebgl, visibleKeys, WEBGL_PANE_LIMIT } from "./layout";
import { parseAgents, serializeAgents, type AgentSessionRecord } from "./persist";
import { displayState, isValidWorktreeName, sinceLabel, stateLabel, withNote, worktreeNameFor } from "./status";
import { blockHeight, unescapeCommand } from "./blocks";
import type { TerminalStatus } from "../../types/domain";

describe("presetProblem", () => {
  const mine = { id: "aider", label: "Aider", command: "aider", worktree: true, builtin: false };
  it.each([
    [{ label: "  ", command: "x" }, "noLabel"],
    [{ label: "Mine", command: " " }, "noCommand"],
    [{ label: "  claude code ", command: "x" }, "duplicateLabel"],
    [{ label: "AÍDER", command: "x" }, "duplicateLabel"],
    [{ label: "Aider 2", command: "aider --yes" }, null],
  ])("%j → %s", (draft, want) => {
    expect(presetProblem(draft, [...BUILTIN_PRESETS, mine])).toBe(want);
  });
});

describe("presets", () => {
  it("round-trips the user's presets and keeps the built-in ones out of storage", () => {
    const mine = { id: "aider", label: "Aider", command: "aider --yes", resumeCommand: "aider --restore", worktree: true, builtin: false };
    const stored = serializeUserPresets([...BUILTIN_PRESETS, mine]);
    expect(parseUserPresets(stored)).toEqual([mine]);
  });

  it.each([
    ["not JSON", "{"],
    ["not an array", '{"id":"x"}'],
    ["null", "null"],
  ])("reads %s as no presets", (_, raw) => {
    expect(parseUserPresets(raw)).toEqual([]);
  });

  it("drops malformed entries, multi-line commands and ids that shadow a built-in one", () => {
    const raw = JSON.stringify([
      { id: "ok", label: "OK", command: "ok" },
      { id: "claude", label: "Mine", command: "x" },
      { id: "Bad Id", label: "x", command: "x" },
      { id: "two-lines", label: "x", command: "a\nb" },
      { id: "nolabel", label: " ", command: "x" },
      { id: "ok", label: "Duplicate", command: "y" },
      "junk",
    ]);
    expect(parseUserPresets(raw).map((p) => p.id)).toEqual(["ok"]);
  });

  it("derives a unique id from a label", () => {
    expect(presetIdFor("Código Rápido!", new Set())).toBe("codigo-rapido");
    expect(presetIdFor("Claude", new Set(["claude", "claude-2"]))).toBe("claude-3");
    expect(presetIdFor("!!!", new Set())).toBe("preset");
  });

  it("resumes with the preset's resume command, else its command, else what the session ran", () => {
    expect(resumeCommandOf(BUILTIN_PRESETS[0], "x")).toBe("claude --continue");
    expect(resumeCommandOf({ ...BUILTIN_PRESETS[0]!, resumeCommand: undefined } as never, "x")).toBe("claude");
    expect(resumeCommandOf(undefined, "my-agent")).toBe("my-agent");
  });

  it("gives every built-in agent the resume flag its CLI documents (checked against each --help)", () => {
    const resume = Object.fromEntries(BUILTIN_PRESETS.map((p) => [p.id, p.resumeCommand]));
    expect(resume).toEqual({
      claude: "claude --continue",
      codex: "codex resume --last",
      opencode: "opencode --continue",
      gemini: "agy --continue",
      shell: undefined,
    });
  });
});

describe("layout", () => {
  it.each([
    ["auto", 1, { cols: 1, rows: 1 }],
    ["auto", 2, { cols: 2, rows: 1 }],
    ["auto", 4, { cols: 2, rows: 2 }],
    ["auto", 5, { cols: 3, rows: 2 }],
    ["auto", 9, { cols: 3, rows: 3 }],
    ["columns", 3, { cols: 3, rows: 1 }],
    ["grid", 3, { cols: 2, rows: 2 }],
    ["grid", 1, { cols: 1, rows: 1 }],
    ["single", 6, { cols: 1, rows: 1 }],
    ["auto", 0, { cols: 1, rows: 1 }],
  ] as const)("%s with %i consoles is %o", (layout, count, shape) => {
    expect(gridShape(layout, count)).toEqual(shape);
  });

  it("shows only the maximized console, or only the focused one in single", () => {
    const order = ["a", "b", "c"];
    expect(visibleKeys(order, "auto", "b", null)).toEqual(order);
    expect(visibleKeys(order, "auto", "b", "c")).toEqual(["c"]);
    expect(visibleKeys(order, "single", "b", null)).toEqual(["b"]);
    expect(visibleKeys(order, "single", "gone", null)).toEqual(["a"]);
    expect(visibleKeys([], "single", null, null)).toEqual([]);
    expect(visibleKeys(order, "auto", null, "gone")).toEqual(order);
  });
});

describe("usesWebgl", () => {
  it("gives the GPU to the first consoles on screen, under the browser's cap of 16 contexts", () => {
    const flags = Array.from({ length: 24 }, (_, i) => usesWebgl(i));
    expect(flags.filter(Boolean)).toHaveLength(WEBGL_PANE_LIMIT);
    expect(flags.slice(0, WEBGL_PANE_LIMIT).every(Boolean)).toBe(true);
    expect(WEBGL_PANE_LIMIT).toBeLessThan(16);
    expect(usesWebgl(-1)).toBe(false);
  });
});

describe("persistence", () => {
  const record: AgentSessionRecord = {
    key: "agent-1",
    title: "Claude · fix",
    presetId: "claude",
    command: "claude",
    cwd: "/w/repo-wt",
    projectId: "p1",
    workspaceId: "ws1",
    agentId: "agent-7",
    worktree: { path: "/w/repo-wt", branch: "agent/fix", repoPath: "/w/repo", base: "develop" },
    repoContext: true,
    sessionId: "go-1",
  };

  it("reads a console saved before the repository map as one without it", () => {
    const { repoContext: _r, workspaceId: _w, agentId: _a, ...old } = record;
    const parsed = parseAgents(JSON.stringify({ version: 1, layout: "grid", sessions: [old] })).sessions[0]!;
    expect(parsed.repoContext).toBe(false);
    // Nor as any of the workspace's agents (AGT-031).
    expect(parsed.agentId).toBeNull();
    expect(parsed.workspaceId).toBeNull();
  });

  it("reads a worktree stored before its base was kept as having none", () => {
    const { base: _dropped, ...old } = record.worktree!;
    const raw = JSON.stringify({ version: 1, layout: "grid", sessions: [{ ...record, worktree: old }] });
    expect(parseAgents(raw).sessions[0]!.worktree).toEqual({ ...old, base: null });
  });

  it("round-trips the layout and the consoles, with the last Go session as a hint", () => {
    const raw = serializeAgents({ layout: "grid", sessions: [record] });
    expect(parseAgents(raw)).toEqual({ layout: "grid", sessions: [record] });
    // Written before the hint existed: reads as stopped.
    const { sessionId: _dropped, ...old } = record;
    expect(parseAgents(JSON.stringify({ version: 1, layout: "grid", sessions: [old] })).sessions[0]!.sessionId).toBeNull();
  });

  it("drops what it cannot read instead of failing", () => {
    expect(parseAgents("{")).toEqual({ layout: "auto", sessions: [] });
    expect(parseAgents(JSON.stringify({ version: 99, sessions: [record] })).sessions).toEqual([]);
    const mixed = JSON.stringify({
      version: 1,
      layout: "nonsense",
      sessions: [record, { ...record }, { key: "x" }, { ...record, key: "agent-2", worktree: { path: 1 } }],
    });
    const parsed = parseAgents(mixed);
    expect(parsed.layout).toBe("auto");
    expect(parsed.sessions.map((s) => s.key)).toEqual(["agent-1", "agent-2"]);
    expect(parsed.sessions[1]!.worktree).toBeNull();
  });
});

describe("what a console keeps of its own (AGT-043, AGT-044)", () => {
  const record = { key: "k", title: "t", presetId: "claude", command: "claude", cwd: "/w", repoContext: true };
  const read = (more: object) => parseAgents(JSON.stringify({ version: 1, layout: "auto", sessions: [{ ...record, ...more }] })).sessions[0]!;

  it("round-trips its conversation and its folders", () => {
    const saved = read({ agentSession: "conv-1", extraFolders: [{ path: "/a", writable: true }, { path: "/b" }] });
    expect(saved.agentSession).toBe("conv-1");
    expect(saved.extraFolders).toEqual([
      { path: "/a", writable: true },
      { path: "/b", writable: false },
    ]);
  });

  it("round-trips plan mode, and only a true one (AGT-046)", () => {
    expect(read({ planMode: true }).planMode).toBe(true);
    expect(read({ planMode: "yes" }).planMode).toBeUndefined();
    expect(read({}).planMode).toBeUndefined();
  });

  it("round-trips its permissions, and only a level it knows (AGT-048)", () => {
    expect(read({ autonomy: "free" }).autonomy).toBe("free");
    expect(read({ autonomy: "edits" }).autonomy).toBe("edits");
    expect(read({ autonomy: "yolo" }).autonomy).toBeUndefined();
    expect(read({}).autonomy).toBeUndefined();
  });

  it("drops what is malformed, and a save from before has neither", () => {
    const saved = read({ agentSession: 7, extraFolders: [{ path: "" }, "x", { path: "/a" }, { path: "/a", writable: true }] });
    expect(saved.agentSession).toBeUndefined();
    expect(saved.extraFolders).toEqual([{ path: "/a", writable: false }]);
    expect(read({})).not.toHaveProperty("extraFolders");
    expect(read({ extraFolders: [] })).not.toHaveProperty("extraFolders");
  });
});

describe("status", () => {
  const status = (state: TerminalStatus["state"]) => ({ state }) as TerminalStatus; // only the field read

  it("is stopped without a session and running before the first report", () => {
    expect(displayState(null, status("attention"))).toBe("stopped");
    expect(displayState("id", undefined)).toBe("running");
    expect(displayState("id", status("waiting_input"))).toBe("waiting_input");
  });

  it("names what an agent that reports its state is asking for", () => {
    const reported = (fields: Partial<TerminalStatus>) => ({ exact: true, asking: "", asking_tool: "", ...fields }) as TerminalStatus;

    expect(stateLabel("attention", reported({ asking: "permission", asking_tool: "Bash" }))).toEqual({
      key: "agents.state.permissionFor",
      params: { tool: "Bash" },
    });
    expect(stateLabel("attention", reported({ asking: "permission" }))).toEqual({ key: "agents.state.permission" });
    expect(stateLabel("attention", reported({ asking: "input" }))).toEqual({ key: "agents.state.needsInput" });
    expect(stateLabel("waiting_input", reported({}))).toEqual({ key: "agents.state.turnOver" });
    expect(stateLabel("running", reported({}))).toEqual({ key: "agents.state.running" });
  });

  it("calls a console ready once its agent declared the task done, hooks or not", () => {
    const done = (exact: boolean) => ({ exact, asking: "", asking_tool: "", declared: "done", note: "Exported." }) as TerminalStatus;
    expect(stateLabel("waiting_input", done(true))).toEqual({ key: "agents.state.ready" });
    expect(stateLabel("waiting_input", done(false))).toEqual({ key: "agents.state.ready" });
    expect(stateLabel("running", done(true))).toEqual({ key: "agents.state.running" });

    expect(withNote("Ready for review", done(true))).toBe("Ready for review — Exported.");
    expect(withNote("Working", { note: "" } as TerminalStatus)).toBe("Working");
    expect(withNote("Stopped", undefined)).toBe("Stopped");
  });

  it("keeps the inferred names for a console that reports nothing", () => {
    const inferred = { exact: false, asking: "", asking_tool: "" } as TerminalStatus; // only the fields read
    expect(stateLabel("attention", inferred)).toEqual({ key: "agents.state.attention" });
    expect(stateLabel("waiting_input", inferred)).toEqual({ key: "agents.state.waiting" });
    expect(stateLabel("stopped", undefined)).toEqual({ key: "agents.state.stopped" });
  });

  it("says how long ago, compactly", () => {
    const now = 100_000_000;
    expect(sinceLabel(0, now)).toBe("");
    expect(sinceLabel(now - 3_000, now)).toBe("3 s");
    expect(sinceLabel(now - 4 * 60_000, now)).toBe("4 min");
    expect(sinceLabel(now - 2 * 3_600_000, now)).toBe("2 h");
  });

  it("names worktrees validly", () => {
    const name = worktreeNameFor("claude", new Date(2026, 11, 3, 9, 5, 7));
    expect(name).toBe("claude-1203-090507");
    expect(isValidWorktreeName(name)).toBe(true);
    expect(isValidWorktreeName("../x")).toBe(false);
    expect(isValidWorktreeName("-x")).toBe(false);
  });
});

describe("blocks", () => {
  it("unescapes the command line the shell integration sends", () => {
    expect(unescapeCommand("echo a\\x3bb")).toBe("echo a;b");
    expect(unescapeCommand("printf '\\\\n'")).toBe("printf '\\n'");
    expect(unescapeCommand("one\\x0atwo")).toBe("one\ntwo");
  });

  it("spans a block's strip from its prompt to the line before its end mark", () => {
    expect(blockHeight(10, 14)).toBe(4); // two-line prompt, command, one line of output
    expect(blockHeight(10, 10)).toBe(1); // never zero rows
  });
});
