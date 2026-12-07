import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { getWorkspacePrompt, setWorkspacePrompt } from "../../lib/ipc/commands";
import { AGENT_PERMISSIONS_KIND, parsePermissions, type AgentPermissions } from "../../lib/agents/allowed";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";

/**
 * How the workspace's agents are held in a background turn (TASK-044): left to the engine's own
 * classifier — a command runs unless it is stopped — or held to what the two lists below say.
 * The workspace's, not the application's: what is safe to leave alone depends on what the
 * workspace's projects can reach.
 */
export function AgentPermissionsSetting() {
  const t = useT();
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  // The choice with the workspace it is of: one read for another workspace is not this one's, and
  // reads as "not loaded yet" until this one's arrives.
  const [held, setHeld] = useState<{ workspaceId: string; mode: AgentPermissions } | null>(null);
  const mode = held && held.workspaceId === workspaceId ? held.mode : null;

  useEffect(() => {
    let cancelled = false;
    if (!workspaceId) return;
    void getWorkspacePrompt(workspaceId, AGENT_PERMISSIONS_KIND)
      // An unreadable choice is shown as the default; the backend reads it as the stricter one,
      // and the next change here writes what the person then sees.
      .catch(() => null)
      .then((stored) => {
        if (!cancelled) setHeld({ workspaceId, mode: parsePermissions(typeof stored === "string" ? stored : null) });
      });
    return () => {
      cancelled = true;
    };
  }, [workspaceId]);

  const change = async (next: string) => {
    if (!workspaceId) return;
    const previous = held;
    const parsed = parsePermissions(next);
    setHeld({ workspaceId, mode: parsed });
    try {
      await setWorkspacePrompt(workspaceId, AGENT_PERMISSIONS_KIND, parsed);
    } catch (e: unknown) {
      setHeld(previous);
      pushErrorToast(String(e));
    }
  };

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.agentPermissions")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">
          {t(mode === "rules" ? "settings.agentPermissionsRulesHint" : "settings.agentPermissionsAutoHint")}
        </p>
      </div>
      <Select
        size="sm"
        ariaLabel={t("settings.agentPermissions")}
        value={mode ?? "auto"}
        disabled={mode === null}
        onChange={(v) => void change(v)}
        options={[
          { value: "auto", label: t("settings.agentPermissionsAuto") },
          { value: "rules", label: t("settings.agentPermissionsRules") },
        ]}
      />
    </div>
  );
}
