/** The `agent_transport` setting (AI-063): how a background agent turn reaches a CLI that can be
 * driven two ways. Anything but `acp` is the CLI's own run command, which is how
 * `ai.Router.AgentsOverACP` reads it. */
export type AgentTransport = "cli" | "acp";

export const AGENT_TRANSPORT_KEY = "agent_transport";

export function parseAgentTransport(stored: string | null): AgentTransport {
  return stored?.trim().toLowerCase() === "acp" ? "acp" : "cli";
}
