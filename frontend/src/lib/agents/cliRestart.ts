/**
 * Which agent CLI a console runs: what tells the consoles a CLI's update left on the old binary
 * (AGT-042). A console types its CLI into a shell, so its process keeps that binary until the
 * person starts it again.
 */

/** The agent CLIs `agent_cli_status` reports, by the word that starts their command. */
const CLI_BY_WORD: Record<string, string> = {
  claude: "claude",
  codex: "codex",
  agy: "agy",
  // The Antigravity preset's old name for the same binary (AGT-040).
  gemini: "agy",
  opencode: "opencode",
};

/** The agent CLI a console's command runs, or null for a shell or anything else. */
export function cliOfCommand(command: string): string | null {
  const word = command.trim().split(/\s+/)[0] ?? "";
  const name = word.split(/[\\/]/).pop() ?? "";
  return CLI_BY_WORD[name] ?? null;
}
