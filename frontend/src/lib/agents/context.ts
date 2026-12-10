/**
 * Which consoles can be handed the workspace's context (AGT-018, AGT-019): the CLIs a console
 * knows how to tell things to. Mirrors `agentCLI` in `backend/terminal/context.go`, which makes
 * the final call — this one only decides whether the launch dialog offers it.
 *
 * The answer is the **engine**, the id its models and efforts are listed under (`aiProviders.ts`,
 * `effort.ts`): Antigravity's program is `agy` and its engine is `gemini`.
 */
export type ContextCli = "claude" | "codex" | "gemini";

const ENGINE_OF_PROGRAM: ReadonlyMap<string, ContextCli> = new Map([
  ["claude", "claude"],
  ["codex", "codex"],
  ["agy", "gemini"],
]);

export function contextCliOf(command: string): ContextCli | null {
  const program = command.trim().split(/\s+/)[0] ?? "";
  const name = program.split(/[\\/]/).pop()?.replace(/\.exe$/i, "") ?? "";
  return ENGINE_OF_PROGRAM.get(name) ?? null;
}

export const takesRepoContext = (command: string) => contextCliOf(command) !== null;

/**
 * What the "give it the workspace's context" checkbox says it does, per engine: each is handed
 * what its command line has a place for, and the hint must not promise the rest.
 */
export const CONTEXT_HINT = {
  claude: "agents.repoContextHint",
  codex: "agents.repoContextHintCodex",
  gemini: "agents.repoContextHintGemini",
} as const satisfies Record<ContextCli, string>;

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
  // `agy --help`, 1.5.25.
  gemini: [
    "acp", "agent", "agents", "changelog", "conversations", "help", "install", "mcp", "mic-serve", "models",
    "plugin", "plugins", "remote-control", "update", "usage",
  ],
};

/**
 * The flags with which Antigravity has no place for an opening task: it answers once and exits
 * (`-p`), already carries its own opening prompt (`-i`), or picks up a conversation that was
 * already told (`--continue`, `--conversation`). Antigravity takes no positional prompt: Go hands
 * it the task with `--prompt-interactive` (`withTask` in `backend/terminal/task.go`). Mirrors
 * `agyTakesOpening` in `backend/terminal/antigravity.go`.
 */
const ANTIGRAVITY_NO_TASK = ["-p", "--print", "--prompt", "-i", "--prompt-interactive", "-c", "--continue", "-r", "--resume", "--conversation"];

const carries = (words: readonly string[], flags: readonly string[]) =>
  words.some((w) => flags.some((flag) => w === flag || w.startsWith(`${flag}=`)));

/** Whether a preset's command can be given an opening task: one of the three, with no subcommand. */
export function acceptsInitialTask(command: string): boolean {
  const cli = contextCliOf(command);
  if (!cli) return false;
  const words = command.trim().split(/\s+/).slice(1);
  // `-p`/`--print` makes Claude answer once and exit: a task there is a different feature.
  if (cli === "claude" && words.some((w) => w === "-p" || w === "--print")) return false;
  if (cli === "gemini" && carries(words, ANTIGRAVITY_NO_TASK)) return false;
  return !words.some((w) => !w.startsWith("-") && SUBCOMMANDS[cli].includes(w));
}

/**
 * Whether a console's command can be started in its agent's plan mode (AGT-046): Claude Code
 * (`--permission-mode plan`) and Antigravity (`--mode plan`), starting a session. Codex has a plan
 * mode but no way to start in it, and opencode documents none: neither is offered. Mirrors
 * `withPlanMode` in `backend/terminal/engine.go`, which adds the flag.
 */
export function takesPlanMode(command: string): boolean {
  const cli = contextCliOf(command);
  if (cli !== "claude" && cli !== "gemini") return false;
  const words = command.trim().split(/\s+/).slice(1);
  if (carries(words, ["-p", "--print", "--prompt"])) return false;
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
  if (!initialTaskFor(command, task)) return command;
  const flag = contextCliOf(command) === "gemini" ? "--prompt-interactive" : "--";
  return `${command.trimEnd()} ${flag} "$(cat task.md)"`;
}
