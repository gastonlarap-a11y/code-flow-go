import type { AgentContextUsage, FileDiffInfo, TerminalStatus } from "../../types/domain";
import { cliOfCommand } from "./cliRestart";

/**
 * The composer under an agent console (AGT-053): what the person writes there reaches the agent's
 * CLI as if pasted into its prompt box and sent.
 *
 * Measured 2026-12-15 against Claude Code 2.1.348 in a pty, with a `UserPromptSubmit` hook that
 * recorded the prompt and blocked it (nothing reached the model):
 * - a bracketed paste followed by Enter **in the same write** arrived whole, line breaks included;
 * - a long paste arrived whole too (Claude folds it into a `<pasted_content>` block of its own);
 * - `@path` arrived as written, also at the very end of the prompt;
 * - an image's path pasted **on its own** was attached (`[Image #1]`); inside a longer paste it
 *   stayed text. So each image goes as a paste of its own, after the text.
 */

const PASTE_START = "\x1b[200~";
const PASTE_END = "\x1b[201~";

/** A paste with its end marker taken out of the text, so nothing inside can end it early. */
const paste = (text: string) => PASTE_START + text.replaceAll(PASTE_END, "") + PASTE_END;

/** What a prompt is written to the console as: the text, each image's path, then Enter. */
export function promptInput(text: string, images: readonly string[] = []): string {
  let out = text.trim() ? paste(text.replace(/\r\n?/g, "\n")) : "";
  for (const image of images) out += paste(image);
  return out + "\r";
}

/** One prompt the composer holds: its text and the paths of the images pasted with it. */
export interface QueuedPrompt {
  text: string;
  images: string[];
}

/** Whether a prompt can go now: the agent is not in a turn and is not asking the person something. */
export function readyForPrompt(status: TerminalStatus | undefined): boolean {
  if (!status || status.dialog) return false;
  return status.state === "waiting_input" || status.state === "idle";
}

/**
 * Whether a prompt sent now would land in the middle of a turn — and so waits in the queue: one
 * under way, or one stopped at a menu, whose Enter would pick the option it has marked.
 */
export const inTurn = (status: TerminalStatus | undefined): boolean =>
  status?.state === "running" || status?.dialog === true;

/** The CLIs a console gets a composer and a bar for: the agents', not a plain shell's. */
export type ComposerCli = "claude" | "codex" | "agy" | "opencode";

export function composerCli(command: string): ComposerCli | null {
  const cli = cliOfCommand(command);
  return cli === "claude" || cli === "codex" || cli === "agy" || cli === "opencode" ? cli : null;
}

/** One button of the agent bar (AGT-054): what it is called and what it writes to the console. */
export interface BarAction {
  id: "interrupt" | "compact" | "clear" | "mode";
  input: string;
}

const ESCAPE = "\x1b";
/** Shift+Tab, which Claude Code cycles its permission modes with. */
const SHIFT_TAB = "\x1b[Z";

/**
 * The bar's buttons per CLI. Every CLI here stops its turn on Escape; the slash commands are each
 * CLI's own, from its documentation — Claude Code and Codex both have `/compact` and a command that
 * starts a new conversation (`/clear`, `/new`); agy and opencode are given only what is certain.
 */
export function barActions(cli: ComposerCli): BarAction[] {
  const interrupt: BarAction = { id: "interrupt", input: ESCAPE };
  switch (cli) {
    case "claude":
      return [interrupt, { id: "compact", input: "/compact\r" }, { id: "clear", input: "/clear\r" }, { id: "mode", input: SHIFT_TAB }];
    case "codex":
      return [interrupt, { id: "compact", input: "/compact\r" }, { id: "clear", input: "/new\r" }];
    default:
      return [interrupt];
  }
}

/** The models the bar offers to switch to, per CLI, as `/model` takes them. Claude's aliases. */
export const BAR_MODELS: Partial<Record<ComposerCli, readonly string[]>> = {
  claude: ["opus", "sonnet", "haiku", "fable"],
};

/** What switching model writes: Claude takes the alias after `/model`. */
export const modelInput = (model: string) => `/model ${model}\r`;

/** How full a context reads: comfortable, worth a `/compact` soon, or about to be compacted by the agent. */
export type ContextLevel = "ok" | "warn" | "high";

export function contextLevel(context: AgentContextUsage): ContextLevel {
  if (context.percent >= 85) return "high";
  if (context.percent >= 65) return "warn";
  return "ok";
}

/** A token count as the bar says it: 1 234 → "1.2k", 1 000 000 → "1M". */
export function tokens(count: number): string {
  if (count >= 1_000_000) return `${Number((count / 1_000_000).toFixed(1))}M`;
  if (count >= 1000) return `${Number((count / 1000).toFixed(1))}k`;
  return String(count);
}

/**
 * The `@file` being typed at the caret: from the `@` to the caret, with no space in it, the `@` at
 * the start or after a space. Null when the caret is not in one.
 */
export function mentionAt(text: string, caret: number): { start: number; query: string } | null {
  const before = text.slice(0, caret);
  const at = before.lastIndexOf("@");
  if (at < 0) return null;
  if (at > 0 && !/\s/.test(before[at - 1] ?? "")) return null;
  const query = before.slice(at + 1);
  if (/\s/.test(query)) return null;
  return { start: at, query };
}

/** The text with the mention at `start` (up to the caret) replaced by `@path ` — and where the caret goes. */
export function completeMention(text: string, start: number, caret: number, path: string): { text: string; caret: number } {
  const inserted = `@${path} `;
  return { text: text.slice(0, start) + inserted + text.slice(caret), caret: start + inserted.length };
}

/**
 * The files a mention offers, best first: a name that starts with the query, then a path that holds
 * it, then one whose letters come in order. At most `limit`.
 */
export function matchFiles(files: readonly string[], query: string, limit = 8): string[] {
  const q = query.toLowerCase();
  if (!q) return files.slice(0, limit);
  const scored: { path: string; score: number }[] = [];
  for (const path of files) {
    const lower = path.toLowerCase();
    const name = lower.slice(lower.lastIndexOf("/") + 1);
    let score = -1;
    if (name.startsWith(q)) score = 0;
    else if (lower.includes(q)) score = 1;
    else if (inOrder(lower, q)) score = 2;
    if (score >= 0) scored.push({ path, score });
  }
  scored.sort((a, b) => a.score - b.score || a.path.length - b.path.length || a.path.localeCompare(b.path));
  return scored.slice(0, limit).map((s) => s.path);
}

function inOrder(text: string, letters: string): boolean {
  let at = 0;
  for (const letter of letters) {
    at = text.indexOf(letter, at);
    if (at < 0) return false;
    at++;
  }
  return true;
}

/** How many prompts the composer remembers, across consoles. */
export const HISTORY_LIMIT = 100;

/** The history with `prompt` added as the latest: once, and no longer than HISTORY_LIMIT. */
export function remember(history: readonly string[], prompt: string): string[] {
  const text = prompt.trim();
  if (!text) return [...history];
  return [text, ...history.filter((h) => h !== text)].slice(0, HISTORY_LIMIT);
}

/** A file's changes as the text of a unified diff, for an agent to read (AGT-055). */
export function diffText(files: readonly FileDiffInfo[]): string {
  const out: string[] = [];
  for (const file of files) {
    const oldPath = file.old_path ?? file.new_path ?? "";
    const newPath = file.new_path ?? file.old_path ?? "";
    out.push(`--- a/${oldPath}`, `+++ b/${newPath}`);
    for (const hunk of file.hunks) {
      out.push(hunk.header.trimEnd());
      for (const line of hunk.lines) {
        const origin = line.origin === "+" || line.origin === "-" ? line.origin : " ";
        out.push(origin + line.content.replace(/\r?\n$/, ""));
      }
    }
  }
  return out.join("\n");
}

/** A fenced block whose fence no line inside can close. */
export function fenced(body: string, language = ""): string {
  let fence = "```";
  while (body.includes(fence)) fence += "`";
  return `${fence}${language}\n${body}\n${fence}`;
}

/** How much of a failed command's output is handed to the agent, from its end. */
export const FIX_OUTPUT_LINES = 200;

/** The last `FIX_OUTPUT_LINES` lines of a command's output. */
export function outputTail(output: string): string {
  const lines = output.replace(/\s+$/, "").split("\n");
  return lines.slice(-FIX_OUTPUT_LINES).join("\n");
}
