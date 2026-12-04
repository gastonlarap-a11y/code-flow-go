/**
 * Which consoles can be handed the code map and the workspace's MCP servers (AGT-018): the CLIs
 * whose command line takes a server. Mirrors `agentCLI` in `backend/terminal/context.go`, which
 * makes the final call — this one only decides whether the launch dialog offers it.
 */
export type ContextCli = "claude" | "codex";

export function contextCliOf(command: string): ContextCli | null {
  const program = command.trim().split(/\s+/)[0] ?? "";
  const name = program.split(/[\\/]/).pop()?.replace(/\.exe$/i, "") ?? "";
  return name === "claude" || name === "codex" ? name : null;
}

export const takesRepoContext = (command: string) => contextCliOf(command) !== null;

/**
 * The subcommands after which a positional argument is not the opening prompt — `codex resume`,
 * `claude mcp`. Both CLIs otherwise read one positional as the first message (`claude [prompt]`,
 * `codex [PROMPT]`).
 */
const SUBCOMMANDS: Record<ContextCli, readonly string[]> = {
  claude: ["mcp", "config", "doctor", "update", "install", "plugin", "setup-token", "migrate-installer", "agents"],
  codex: [
    "exec", "e", "resume", "fork", "login", "logout", "mcp", "mcp-server", "apply", "a", "completion",
    "sandbox", "debug", "app-server", "cloud", "review", "help",
  ],
};

/** Whether a preset's command can be given an opening task: Claude or Codex, with no subcommand. */
export function acceptsInitialTask(command: string): boolean {
  const cli = contextCliOf(command);
  if (!cli) return false;
  const words = command.trim().split(/\s+/).slice(1);
  // `-p`/`--print` makes Claude answer once and exit: a task there is a different feature.
  if (cli === "claude" && words.some((w) => w === "-p" || w === "--print")) return false;
  return !words.some((w) => !w.startsWith("-") && SUBCOMMANDS[cli].includes(w));
}

/** Single quotes for the POSIX shells consoles run in, as `shellQuote` in the backend. */
export function shellQuote(text: string): string {
  return `'${text.replaceAll("'", `'\\''`)}'`;
}

/**
 * The command a console is first launched with when it is given an opening task. Only the first
 * launch: the stored command stays the preset's, so restarting a console never sends the task again.
 */
export function withInitialTask(command: string, task: string): string {
  const text = task.trim();
  if (!text || !acceptsInitialTask(command)) return command;
  // Claude's `--add-dir` and `--mcp-config` take several values, and the context flags go in
  // before anything the preset has: a bare prompt after them was read as one more directory
  // (Claude Code 2.1.336 says so and starts without it). `--` ends the options; both CLIs then read
  // the next word as their prompt (checked with Claude Code 2.1.336 and Codex 0.153.2).
  return `${command.trimEnd()} -- ${shellQuote(text)}`;
}
