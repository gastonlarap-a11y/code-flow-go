import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { getSetting, setSetting } from "../../lib/ipc/commands";
import { AGENT_TRANSPORT_KEY, parseAgentTransport, type AgentTransport } from "../../lib/agentTransport";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";

/**
 * The `agent_transport` switch (AI-063): whether a background agent turn on OpenCode goes over the
 * Agent Client Protocol instead of `opencode run`. Opt-in — it is what gives the task its cost, a
 * read-only turn that is held to reading, and a stop the agent hears — and global, because it is a
 * call about the installed CLI, not about a project.
 */
export function AgentTransportSetting() {
  const t = useT();
  const [transport, setTransport] = useState<AgentTransport | null>(null);

  useEffect(() => {
    let cancelled = false;
    void getSetting(AGENT_TRANSPORT_KEY)
      // An unreadable setting is the default, which is what the backend reads it as too.
      .catch(() => null)
      .then((stored) => {
        if (!cancelled) setTransport(parseAgentTransport(stored));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const change = async (next: string) => {
    const previous = transport;
    const parsed = parseAgentTransport(next);
    setTransport(parsed);
    try {
      await setSetting(AGENT_TRANSPORT_KEY, parsed);
    } catch (e: unknown) {
      setTransport(previous);
      pushErrorToast(String(e));
    }
  };

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.agentTransport")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.agentTransportHint")}</p>
      </div>
      <Select
        size="sm"
        ariaLabel={t("settings.agentTransport")}
        value={transport ?? "cli"}
        disabled={transport === null}
        onChange={(v) => void change(v)}
        options={[
          { value: "cli", label: t("settings.agentTransportCli") },
          { value: "acp", label: t("settings.agentTransportAcp") },
        ]}
      />
    </div>
  );
}
