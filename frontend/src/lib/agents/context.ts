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
