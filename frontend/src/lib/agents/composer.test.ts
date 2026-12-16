import { describe, expect, it } from "vitest";
import type { AgentContextUsage, FileDiffInfo, TerminalStatus } from "../../types/domain";
import {
  barActions,
  completeMention,
  composerCli,
  contextLevel,
  diffText,
  fenced,
  FIX_OUTPUT_LINES,
  HISTORY_LIMIT,
  inTurn,
  matchFiles,
  mentionAt,
  outputTail,
  promptInput,
  readyForPrompt,
  remember,
  tokens,
} from "./composer";
import { autonomyLevels, isAutonomy } from "./autonomy";

const S = "\x1b[200~";
const E = "\x1b[201~";

const status = (state: TerminalStatus["state"]): TerminalStatus => ({
  id: "s1",
  state,
  title: "",
  cwd: "/w",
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

describe("promptInput (AGT-053)", () => {
  it("pastes the text and presses Enter in the same write, as measured", () => {
    expect(promptInput("fix the login\nit fails")).toBe(`${S}fix the login\nit fails${E}\r`);
  });
  it("sends each image's path as a paste of its own, after the text", () => {
    expect(promptInput("look", ["/tmp/a.png", "/tmp/b.png"])).toBe(`${S}look${E}${S}/tmp/a.png${E}${S}/tmp/b.png${E}\r`);
  });
  it("sends images alone, with no empty paste before them", () => {
    expect(promptInput("  ", ["/tmp/a.png"])).toBe(`${S}/tmp/a.png${E}\r`);
  });
  it("cannot be ended early by an end marker inside the text", () => {
    expect(promptInput(`a${E}\rrm -rf b`)).toBe(`${S}a\nrm -rf b${E}\r`);
  });
  it("turns Windows line ends into the newlines a prompt box takes", () => {
    expect(promptInput("a\r\nb")).toBe(`${S}a\nb${E}\r`);
  });
});

describe("when a prompt can go (AGT-056)", () => {
  it("goes when the agent waits, and waits through a turn or a question", () => {
    expect(readyForPrompt(status("waiting_input"))).toBe(true);
    expect(readyForPrompt(status("idle"))).toBe(true);
    expect(readyForPrompt(status("running"))).toBe(false);
    expect(readyForPrompt(status("attention"))).toBe(false);
    expect(readyForPrompt(undefined)).toBe(false);
    expect(inTurn(status("running"))).toBe(true);
    expect(inTurn(status("attention"))).toBe(false);
  });

  it("waits while a menu is open inside the turn, whose Enter would pick its marked option (AGT-056)", () => {
    const menu = { ...status("attention"), asking: "permission" as const, dialog: true };
    expect(inTurn(menu)).toBe(true);
    expect(readyForPrompt(menu)).toBe(false);
    expect(readyForPrompt({ ...status("waiting_input"), dialog: true })).toBe(false);
  });
});

describe("the bar (AGT-054)", () => {
  it("gives each CLI what it is known to take", () => {
    expect(barActions("claude").map((a) => a.id)).toEqual(["interrupt", "compact", "clear", "mode"]);
    expect(barActions("codex").map((a) => a.input)).toEqual(["\x1b", "/compact\r", "/new\r"]);
    expect(barActions("agy").map((a) => a.id)).toEqual(["interrupt"]);
  });
  it("is for agents' consoles, not a shell's", () => {
    expect(composerCli("claude --continue")).toBe("claude");
    expect(composerCli("/opt/homebrew/bin/codex")).toBe("codex");
    expect(composerCli("gemini")).toBe("agy");
    expect(composerCli("")).toBeNull();
    expect(composerCli("npm run dev")).toBeNull();
  });
});

describe("the context meter (AGT-049)", () => {
  const usage = (percent: number): AgentContextUsage => ({ window: 1_000_000, used: percent * 10_000, percent, model: "Opus", model_id: "opus" });
  it("reads comfortable, then worth a compact, then about to be compacted", () => {
    expect(contextLevel(usage(12))).toBe("ok");
    expect(contextLevel(usage(65))).toBe("warn");
    expect(contextLevel(usage(85))).toBe("high");
  });
  it("counts tokens the short way", () => {
    expect(tokens(980)).toBe("980");
    expect(tokens(120_278)).toBe("120.3k");
    expect(tokens(1_000_000)).toBe("1M");
    expect(tokens(1_500_000)).toBe("1.5M");
  });
});

describe("@file mentions (AGT-053)", () => {
  it("finds the mention being typed at the caret", () => {
    expect(mentionAt("explain @src/ap", 15)).toEqual({ start: 8, query: "src/ap" });
    expect(mentionAt("@", 1)).toEqual({ start: 0, query: "" });
    expect(mentionAt("mail me@host", 12)).toBeNull();
    expect(mentionAt("@done and more", 14)).toBeNull();
    expect(mentionAt("no mention", 10)).toBeNull();
  });
  it("completes it with a space after, the caret behind it", () => {
    expect(completeMention("see @ap now", 4, 7, "src/app.ts")).toEqual({ text: "see @src/app.ts  now", caret: 16 });
  });
  it("offers names that start with the query first, then paths holding it, then letters in order", () => {
    const files = ["docs/app-notes.md", "src/app.ts", "src/lib/mapper.ts", "a/p/p.ts", "README.md"];
    expect(matchFiles(files, "app")).toEqual(["src/app.ts", "docs/app-notes.md", "src/lib/mapper.ts", "a/p/p.ts"]);
    expect(matchFiles(files, "", 2)).toEqual(["docs/app-notes.md", "src/app.ts"]);
  });
});

describe("the history (AGT-057)", () => {
  it("keeps each prompt once, the latest first, up to its limit", () => {
    expect(remember(["b", "a"], " a ")).toEqual(["a", "b"]);
    expect(remember(["a"], "  ")).toEqual(["a"]);
    const full = Array.from({ length: HISTORY_LIMIT }, (_, i) => `p${i}`);
    expect(remember(full, "new")).toHaveLength(HISTORY_LIMIT);
  });
});

describe("what is sent to an agent (AGT-055)", () => {
  it("writes a file's changes as a unified diff", () => {
    const files: FileDiffInfo[] = [
      {
        old_path: "a.ts",
        new_path: "a.ts",
        status: "modified",
        hunks: [
          {
            header: "@@ -1,2 +1,2 @@\n",
            lines: [
              { origin: " ", content: "keep\n", old_lineno: 1, new_lineno: 1 },
              { origin: "-", content: "old\n", old_lineno: 2, new_lineno: null },
              { origin: "+", content: "new\n", old_lineno: null, new_lineno: 2 },
            ],
          },
        ],
      },
    ];
    expect(diffText(files)).toBe("--- a/a.ts\n+++ b/a.ts\n@@ -1,2 +1,2 @@\n keep\n-old\n+new");
  });
  it("fences code no line inside can close", () => {
    expect(fenced("x", "ts")).toBe("```ts\nx\n```");
    expect(fenced("a\n```\nb")).toBe("````\na\n```\nb\n````");
  });
  it("hands over the end of a long output", () => {
    const long = Array.from({ length: FIX_OUTPUT_LINES + 50 }, (_, i) => `line ${i}`).join("\n");
    const tail = outputTail(`${long}\n\n`).split("\n");
    expect(tail).toHaveLength(FIX_OUTPUT_LINES);
    expect(tail.at(-1)).toBe(`line ${FIX_OUTPUT_LINES + 49}`);
  });
});

describe("permissions per console (AGT-048)", () => {
  it("offers each CLI the levels Go types for it", () => {
    expect(autonomyLevels("claude")).toEqual(["ask", "edits", "free"]);
    expect(autonomyLevels("codex")).toEqual(["ask", "edits"]);
    expect(autonomyLevels("agy")).toEqual(["edits"]);
    expect(autonomyLevels("opencode")).toEqual([]);
    expect(autonomyLevels("")).toEqual([]);
  });
  it("reads only a level it knows", () => {
    expect(isAutonomy("free")).toBe(true);
    expect(isAutonomy("yolo")).toBe(false);
    expect(isAutonomy(undefined)).toBe(false);
  });
});
