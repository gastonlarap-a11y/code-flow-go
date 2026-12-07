import type { AgentTaskRefusal } from "../../types/domain";

/**
 * What a workspace allows its agents without asking (TASK-040), as the renderer reads it: Settings
 * says which lines of the list are no rule before the person leaves them there, and the Journey
 * offers the rule for something a turn was refused.
 *
 * `parseAllowed` is the mirror of `protected.Allowed` in Go, which is what a turn is started on;
 * both are held to the same cases (`backend/shared/protected/testdata/allowed.json`).
 */

/** The `workspace_prompts` kind the list is kept under. */
export const AGENT_ALLOWED_KIND = "agent_allowed";

const MAX_RULES = 64;
const MAX_PATTERN_BYTES = 200;

/** The engine's own tools, spelled as it spells them: `task` is a command, `Task` is a tool. */
const TOOL_NAMES = new Set(["Bash", "Edit", "Write", "Read", "Grep", "Glob", "NotebookEdit", "Task", "Agent", "MultiEdit"]);

const WEB_HOST = /^(\*\.)?[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$/;

export interface AllowedList {
  /** The rules as Claude Code reads them, each once, in the person's order. */
  rules: string[];
  /** The lines that are no rule this list takes. */
  ignored: string[];
}

export function parseAllowed(text: string): AllowedList {
  const rules: string[] = [];
  const ignored: string[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim().split(/\s+/).join(" ");
    if (line === "" || line.startsWith("#")) continue;
    const rule = allowedRule(line);
    if (rule === null) ignored.push(line);
    else if (!rules.includes(rule) && rules.length < MAX_RULES) rules.push(rule);
  }
  return { rules, ignored };
}

/** The lines of the list that are no rule: what Settings says under the field. */
export const linesLeftOut = (text: string): string[] => parseAllowed(text).ignored;

/** One line as a rule; null when it is not one. */
function allowedRule(line: string): string | null {
  const lower = line.toLowerCase();
  if (lower === "websearch") return "WebSearch";
  if (lower === "webfetch") return "WebFetch";
  if (lower.startsWith("webfetch(")) {
    const prefix = "webfetch(domain:";
    if (!lower.startsWith(prefix) || !lower.endsWith(")")) return null;
    const host = lower.slice(prefix.length, -1);
    return WEB_HOST.test(host) ? `WebFetch(domain:${host})` : null;
  }
  if (TOOL_NAMES.has(line) || line.startsWith("mcp__")) return null;

  let pattern = line;
  if (line.startsWith("Bash(")) {
    if (!line.endsWith(")")) return null;
    pattern = line.slice("Bash(".length, -1).trim();
  }
  // Counted in bytes, as Go counts it.
  const tooLong = new TextEncoder().encode(pattern).length > MAX_PATTERN_BYTES;
  if (tooLong || /[()]/.test(pattern) || pattern.replace(/[* :]/g, "") === "") return null;
  return `Bash(${pattern})`;
}

/** A subcommand: `test` in `go test ./...`, not a flag and not a path. */
const SUBCOMMAND = /^[A-Za-z][A-Za-z0-9_:-]*$/;

/**
 * The line that would allow what a turn was refused, for the person to read and change before it
 * is saved; "" when this list cannot allow it (a file it may not edit, an MCP tool).
 *
 * A command is offered by its first words — `go test *` for `go test ./...` — because the next
 * turn will not spell its arguments the same way. Only the first command of a line that chains
 * several is read: the person sees the whole of what was refused beside it.
 */
export function ruleFor(refusal: AgentTaskRefusal): string {
  switch (refusal.tool) {
    case "WebSearch":
      return "WebSearch";
    case "WebFetch": {
      const host = hostOf(refusal.what);
      return host === "" ? "" : `WebFetch(domain:${host})`;
    }
    case "Bash": {
      const first = refusal.what.split(/&&|\|\||[;|\n]/)[0] ?? "";
      const words = first.trim().split(/\s+/).filter(Boolean);
      const [command, second] = words;
      if (command === undefined || /[()$`<>]/.test(command)) return "";
      const head = second !== undefined && SUBCOMMAND.test(second) ? `${command} ${second}` : command;
      return `${head} *`;
    }
    default:
      return "";
  }
}

function hostOf(url: string): string {
  try {
    const host = new URL(url).hostname.toLowerCase();
    return WEB_HOST.test(host) ? host : "";
  } catch {
    // Not a URL the engine could have fetched either: nothing to offer.
    return "";
  }
}

/**
 * The stored list with `line` added at its end; unchanged when the list already holds that rule,
 * and null when `line` is not exactly one rule.
 */
export function withAllowed(stored: string, line: string): string | null {
  const added = parseAllowed(line);
  const rule = added.rules[0];
  if (rule === undefined || added.rules.length !== 1 || added.ignored.length > 0) return null;
  if (parseAllowed(stored).rules.includes(rule)) return stored;
  const kept = stored.trimEnd();
  return kept === "" ? line.trim() : `${kept}\n${line.trim()}`;
}
