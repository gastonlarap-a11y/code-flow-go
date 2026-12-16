import { useEffect, useState } from "react";
import { planAgentCommand } from "../../lib/ipc/commands";
import { shownWithTask } from "../../lib/agents/context";
import { useT } from "../../state/languageStore";
import type { ConsoleFolder } from "../../lib/agents/persist";
import type { AgentCommandPreview, AgentPreviewFolder } from "../../types/domain";

const NO_FOLDERS: readonly ConsoleFolder[] = [];

type Loaded = { key: string } & ({ preview: AgentCommandPreview } | { error: string });

/** The line that says how a console gets one context folder, or why it does not (AGT-028). */
function folderLine(folder: AgentPreviewFolder) {
  if (folder.skipped === "missing") return "agents.previewFolderMissing" as const;
  if (folder.skipped === "inside") return "agents.previewFolderInside" as const;
  if (folder.writable) return "agents.previewFolderWrite" as const;
  return folder.protected ? ("agents.previewFolderRead" as const) : ("agents.previewFolderReadAdvisory" as const);
}

/**
 * What the launch will type and hand the agent (AGT-020), asked of Go before anything is written,
 * so "Give it the workspace's context" stops being a promise the user has to take on trust.
 */
export function CommandPreview({
  cwd,
  command,
  workspaceId,
  withContext,
  model = "",
  effort = "",
  extraFolders = NO_FOLDERS,
  planMode = false,
  autonomy = "",
  task,
}: {
  cwd: string;
  command: string;
  workspaceId: string | null;
  withContext: boolean;
  /** The model and the effort the console is started on, "" for its program's own (AGT-036). */
  model?: string;
  effort?: string;
  /** The console's own folders, handed over with or without the context (AGT-044). */
  extraFolders?: readonly ConsoleFolder[];
  /** The console's agent starts in plan mode (AGT-046). */
  planMode?: boolean;
  /** How much its agent may do without asking (AGT-048); "" for the person's own configuration. */
  autonomy?: string;
  task: string;
}) {
  const t = useT();
  // Go writes the line whenever it is not the command as the preset has it: with the context, or
  // on a model or an effort, with folders of its own or in plan mode — which a console is started
  // on with or without the context.
  const asked = withContext || model !== "" || effort !== "" || extraFolders.length > 0 || planMode || autonomy !== "";
  const foldersKey = extraFolders.map((f) => `${f.path}:${f.writable}`).join("|");
  const key = `${cwd}\n${command}\n${workspaceId ?? ""}\n${withContext}\n${model}\n${effort}\n${foldersKey}\n${planMode}\n${autonomy}`;
  const [loaded, setLoaded] = useState<Loaded | null>(null);

  useEffect(() => {
    if (!asked) return;
    let alive = true;
    planAgentCommand(cwd, command, workspaceId, { model, effort, repoContext: withContext, extraFolders, planMode, autonomy })
      .then((preview) => alive && setLoaded({ key, preview }))
      .catch((e: unknown) => alive && setLoaded({ key, error: String(e) }));
    return () => {
      alive = false;
    };
  }, [cwd, command, workspaceId, withContext, model, effort, extraFolders, planMode, autonomy, asked, key]);

  const current = asked && loaded?.key === key ? loaded : null;
  const base = current && "preview" in current ? current.preview.command : command;
  const line = shownWithTask(base, task);
  // What the workspace hands over is said only when it is handed over; the folders, whenever
  // there are any.
  const preview = (withContext || extraFolders.length > 0) && current && "preview" in current ? current.preview : null;

  return (
    <details className="rounded-md border border-[var(--cf-border)] px-2 py-1.5 text-badge text-[var(--cf-text-muted)]">
      <summary className="cursor-pointer select-none">{t("agents.previewCommand")}</summary>
      <code className="mt-1.5 block max-h-32 overflow-auto break-all whitespace-pre-wrap font-mono text-[var(--cf-text)]">
        {asked && !current ? t("agents.loading") : line}
      </code>
      {current && "error" in current && (
        <p role="alert" className="mt-1 text-[var(--cf-danger)]">
          {current.error}
        </p>
      )}
      {preview && (
        <ul className="mt-1.5 flex flex-col gap-0.5">
          {withContext && <li>{t("agents.previewServers", { list: preview.servers.join(", ") || "—" })}</li>}
          {preview.servers_blocked !== "" ? (
            <li>{t("agents.previewServersBlocked", { path: preview.servers_blocked })}</li>
          ) : (
            preview.skipped_servers.length > 0 && (
              <li>{t("agents.previewSkippedServers", { list: preview.skipped_servers.join(", ") })}</li>
            )
          )}
          {withContext && (
            <li>
              {t(
                preview.instructions
                  ? "agents.previewInstructionsYes"
                  : preview.instructions_skipped
                    ? "agents.previewInstructionsShell"
                    : "agents.previewInstructionsNone",
              )}
            </li>
          )}
          {withContext && <li>{t("agents.previewSkills", { list: preview.skills.join(", ") || "—" })}</li>}
          {preview.context_folders.length > 0 && (
            <li>
              {t("agents.previewFolders")}
              <ul className="ml-3 flex flex-col gap-0.5">
                {preview.context_folders.map((folder) => (
                  <li key={folder.path} className="break-all">
                    {t(folderLine(folder), { path: folder.path })}
                  </li>
                ))}
              </ul>
            </li>
          )}
          {preview.protected_commands.length > 0 && (
            <li>
              {t(preview.protected_enforced ? "agents.previewProtectedAsk" : "agents.previewProtectedTold", {
                n: preview.protected_commands.length,
              })}
            </li>
          )}
        </ul>
      )}
    </details>
  );
}
