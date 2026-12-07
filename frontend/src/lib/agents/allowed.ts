import type { AgentTaskRefusal } from "../../types/domain";

/**
 * What a workspace allows its agents without asking (TASK-040), as the renderer reads it: Settings
 * says which lines of the list are no rule before the person leaves them there, and the Journey
 * offers the rule for something a turn was refused.
 *
 * `parseAllowed` is the mirror of `protected.Allowed` in Go, which is what a turn is started on;
 * both are held to the same cases (`backend/shared/protected/testdata/allowed.json`).
 */

/** What was refused, as these rules read it: the tool and what it was called with. */
type Refused = Pick<AgentTaskRefusal, "tool" | "what">;

/** The `workspace_prompts` kind the list is kept under. */
export const AGENT_ALLOWED_KIND = "agent_allowed";

/** The `workspace_prompts` kind of the workspace's protected commands (AGT-030). */
export const PROTECTED_COMMANDS_KIND = "protected_commands";

/**
 * The `workspace_prompts` kind of how the workspace's agents are held in a background turn
 * (TASK-044), and its two values as `protected.Mode` in Go reads them: anything but `rules` is
 * `auto`.
 */
export const AGENT_PERMISSIONS_KIND = "agent_permissions";
export type AgentPermissions = "auto" | "rules";
export const parsePermissions = (stored: string | null | undefined): AgentPermissions =>
  (stored ?? "").trim().toLowerCase() === "rules" ? "rules" : "auto";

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

/** What separates the commands of one shell line, as `commandBreaks` in Go's `activity.go`. */
const COMMAND_BREAKS = /&&|\|\||[;|\n]/;

/** The commands of one shell line, each with its spacing collapsed. */
export function commandsOf(line: string): string[] {
  return line
    .split(COMMAND_BREAKS)
    .map((command) => command.trim().split(/\s+/).join(" "))
    .filter((command) => command !== "");
}

/**
 * One command by its first words — `go test *` for `go test ./...` — because the next turn will
 * not spell its arguments the same way; "" for what is no command's name: a substitution, an
 * assignment, the half of a quoted string a separator cut.
 */
function headOf(command: string): string {
  const [name, second] = command.split(" ");
  if (name === undefined || /[()$`<>="']/.test(name)) return "";
  return second !== undefined && SUBCOMMAND.test(second) ? `${name} ${second} *` : `${name} *`;
}

/**
 * The lines that would allow what a turn was refused, for the person to read and change before
 * they are saved; none when this list cannot allow it (a file it may not edit, an MCP tool).
 *
 * One line for each command of a line that chains several: Claude Code lets a compound command
 * through only when every command in it is allowed — measured 2026-12-07 (2.1.337), `docker ps |
 * head` was still refused with `docker ps *` alone and ran with `head *` beside it (TASK-044).
 */
export function rulesFor(refusal: Refused): string[] {
  switch (refusal.tool) {
    case "WebSearch":
      return ["WebSearch"];
    case "WebFetch": {
      const host = hostOf(refusal.what);
      return host === "" ? [] : [`WebFetch(domain:${host})`];
    }
    case "Bash": {
      const lines: string[] = [];
      for (const command of commandsOf(refusal.what)) {
        const line = headOf(command);
        if (line !== "" && !lines.includes(line)) lines.push(line);
      }
      return lines;
    }
    default:
      return [];
  }
}

const escaped = (text: string): string => text.replace(/[.+?^${}()|[\]\\]/g, "\\$&");

/**
 * Whether a command pattern holds a command, as Claude Code matches a `Bash(...)` rule: `*` is
 * anything, a trailing ` *` also holds the command with nothing after it, and `:*` is the older
 * spelling of that.
 */
export function patternHolds(pattern: string, command: string): boolean {
  const spelled = pattern.endsWith(":*") ? `${pattern.slice(0, -2)} *` : pattern;
  const glob = (text: string) => new RegExp(`^${text.split("*").map(escaped).join(".*")}$`, "s");
  if (glob(spelled).test(command)) return true;
  return spelled.endsWith(" *") && glob(spelled.slice(0, -2)).test(command);
}

const bashPattern = (rule: string): string | null => (rule.startsWith("Bash(") && rule.endsWith(")") ? rule.slice("Bash(".length, -1) : null);

/**
 * Whether the workspace's rules already allow what was refused (TASK-044) — which is what a
 * refusal read again later is told by: it was refused then, and would not be now. A command line
 * is allowed when every command in it that a rule can name is held by one.
 */
export function covers(rules: readonly string[], refusal: Refused): boolean {
  switch (refusal.tool) {
    case "WebSearch":
      return rules.includes("WebSearch");
    case "WebFetch": {
      if (rules.includes("WebFetch")) return true;
      const host = hostOf(refusal.what);
      if (host === "") return false;
      return rules.some((rule) => {
        if (!rule.startsWith("WebFetch(domain:")) return false;
        const allowed = rule.slice("WebFetch(domain:".length, -1);
        return allowed === host || (allowed.startsWith("*.") && host.endsWith(allowed.slice(1)));
      });
    }
    case "Bash": {
      const patterns = rules.map(bashPattern).filter((pattern) => pattern !== null);
      const named = commandsOf(refusal.what).filter((command) => headOf(command) !== "");
      return named.length > 0 && named.every((command) => patterns.some((pattern) => patternHolds(pattern, command)));
    }
    default:
      return false;
  }
}

/**
 * The workspace's protected commands as patterns (AGT-030), read as `protected.Parse` in Go reads
 * them: one a line, comments and blanks left out, and so are a line with a parenthesis and one of
 * wildcards alone — which would otherwise mark every refusal here as the person's to run.
 */
export function protectedPatterns(text: string): string[] {
  const patterns: string[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim().split(/\s+/).join(" ");
    if (line === "" || line.startsWith("#") || /[()]/.test(line) || line.replace(/[* :]/g, "") === "") continue;
    if (!patterns.includes(line)) patterns.push(line);
  }
  return patterns;
}

/** What every unattended turn is refused whatever the workspace allows (AI-067). */
const ALWAYS_REFUSED = ["git commit *", "git push *"];

/**
 * Whether what was refused is kept to the person — a protected command of the workspace's, a
 * commit, a push — so that no rule here would let it through.
 */
export function isKept(patterns: readonly string[], refusal: Refused): boolean {
  if (refusal.tool !== "Bash") return false;
  const kept = [...ALWAYS_REFUSED, ...patterns];
  return commandsOf(refusal.what).some((command) => kept.some((pattern) => patternHolds(pattern, command)));
}

/** Whether a refusal is one every turn gets and nobody decides on: a commit or a push (AI-067). */
export const isAlwaysRefused = (refusal: Refused): boolean => isKept([], refusal);

/**
 * Where a refusal stands now, against the workspace's two lists:
 *
 * - `kept` — a protected command, a commit or a push: the person's to run, never a rule's to allow;
 * - `allowed` — the rules already let it through, so the next turn is not refused it;
 * - `open` — a rule would allow it, and none does yet;
 * - `fixed` — nothing this list can allow: a file outside the turn's reach, an MCP tool.
 */
export type RefusalStanding = "kept" | "allowed" | "open" | "fixed";

export function standingOf(refusal: Refused, rules: readonly string[], patterns: readonly string[]): RefusalStanding {
  if (isKept(patterns, refusal)) return "kept";
  if (covers(rules, refusal)) return "allowed";
  return rulesFor(refusal).length > 0 ? "open" : "fixed";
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

/** The stored list with each of `lines` added; null when one of them is not exactly one rule. */
export function withAllowedLines(stored: string, lines: readonly string[]): string | null {
  let next: string | null = stored;
  for (const line of lines) {
    next = withAllowed(next, line);
    if (next === null) return null;
  }
  return next;
}
