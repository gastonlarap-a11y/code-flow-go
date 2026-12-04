import { useEffect, useState } from "react";
import { planAgentCommand } from "../../lib/ipc/commands";
import { withInitialTask } from "../../lib/agents/context";
import { useT } from "../../state/languageStore";
import type { AgentCommandPreview } from "../../types/domain";

type Loaded = { key: string } & ({ preview: AgentCommandPreview } | { error: string });

/**
 * What the launch will type and hand the agent (AGT-020), asked of Go before anything is written,
 * so "Give it the workspace's context" stops being a promise the user has to take on trust.
 */
export function CommandPreview({
  cwd,
  command,
  workspaceId,
  withContext,
  task,
}: {
  cwd: string;
  command: string;
  workspaceId: string | null;
  withContext: boolean;
  task: string;
}) {
  const t = useT();
  const key = `${cwd}\n${command}\n${workspaceId ?? ""}`;
  const [loaded, setLoaded] = useState<Loaded | null>(null);

  useEffect(() => {
    if (!withContext) return;
    let alive = true;
    planAgentCommand(cwd, command, workspaceId)
      .then((preview) => alive && setLoaded({ key, preview }))
      .catch((e: unknown) => alive && setLoaded({ key, error: String(e) }));
    return () => {
      alive = false;
    };
  }, [cwd, command, workspaceId, withContext, key]);

  const current = withContext && loaded?.key === key ? loaded : null;
  const base = current && "preview" in current ? current.preview.command : command;
  const line = withInitialTask(base, task);
  const preview = current && "preview" in current ? current.preview : null;

  return (
    <details className="rounded-md border border-[var(--cf-border)] px-2 py-1.5 text-badge text-[var(--cf-text-muted)]">
      <summary className="cursor-pointer select-none">{t("agents.previewCommand")}</summary>
      <code className="mt-1.5 block max-h-32 overflow-auto break-all whitespace-pre-wrap font-mono text-[var(--cf-text)]">
        {withContext && !current ? t("agents.loading") : line}
      </code>
      {current && "error" in current && (
        <p role="alert" className="mt-1 text-[var(--cf-danger)]">
          {current.error}
        </p>
      )}
      {preview && (
        <ul className="mt-1.5 flex flex-col gap-0.5">
          <li>{t("agents.previewServers", { list: preview.servers.join(", ") || "—" })}</li>
          {preview.skipped_servers.length > 0 && (
            <li>{t("agents.previewSkippedServers", { list: preview.skipped_servers.join(", ") })}</li>
          )}
          <li>
            {t(
              preview.instructions
                ? "agents.previewInstructionsYes"
                : preview.instructions_skipped
                  ? "agents.previewInstructionsShell"
                  : "agents.previewInstructionsNone",
            )}
          </li>
          <li>{t("agents.previewSkills", { list: preview.skills.join(", ") || "—" })}</li>
        </ul>
      )}
    </details>
  );
}
