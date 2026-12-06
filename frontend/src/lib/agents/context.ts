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

/**
 * The opening task a console's command is handed on its first launch, or "" when there is none
 * or the command has no place for one (AGT-034). Only the first launch: the stored command stays
 * the preset's, so restarting a console never sends the task again.
 *
 * The task is sent beside the command, never inside it: Go writes it to a file of the session's
 * and types a short line that reads it, because a goal of thousands of characters typed into a
 * shell depends on its line editor.
 */
export function initialTaskFor(command: string, task: string): string {
  const text = task.trim();
  return text && acceptsInitialTask(command) ? text : "";
}

/**
 * The line a console is launched with, as the launch dialog shows it: the task is named by the
 * file it travels in, as `withTask` in `backend/terminal/task.go` types it.
 */
export function shownWithTask(command: string, task: string): string {
  return initialTaskFor(command, task) ? `${command.trimEnd()} -- "$(cat task.md)"` : command;
}
