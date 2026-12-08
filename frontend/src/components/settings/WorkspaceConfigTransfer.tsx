import { useState } from "react";
import { Download, Upload } from "lucide-react";
import { Button } from "../common/Button";
import { open, save } from "../../lib/bridge/dialog";
import { exportWorkspaceConfig, importWorkspaceConfig } from "../../lib/ipc/commands";
import type { WorkspaceConfigExported, WorkspaceConfigReport } from "../../lib/ipc/commands";
import { confirmAction } from "../../state/confirmStore";
import { useT } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

const FILTERS = [{ name: "JSON", extensions: ["json"] }];

/** What the last export or import came to; nothing until one was run. */
type Outcome =
  | { kind: "none" }
  | { kind: "exported"; result: WorkspaceConfigExported }
  | { kind: "imported"; report: WorkspaceConfigReport }
  | { kind: "failed"; reason: string };

const SKIPPED_KIND = {
  agent: "settings.workspaceConfigKindAgent",
  pipeline: "settings.workspaceConfigKindPipeline",
  context_folder: "settings.workspaceConfigKindFolder",
  skill: "settings.workspaceConfigKindSkill",
} as const;

/** A file name a save dialog can offer: the workspace's name, without what a file system refuses. */
const fileNameFor = (workspace: string) => `${workspace.trim().replace(/[^\p{L}\p{N}._-]+/gu, "-") || "workspace"}.codeflow.json`;

/**
 * A workspace's configuration as one file (WS-014): what its agents are told and allowed, written
 * out to be kept under version control or taken to another machine, and read back in. `onImported`
 * tells the panel around it that what it shows was replaced underneath it.
 */
export function WorkspaceConfigTransfer({ onImported }: { onImported: () => void }) {
  const t = useT();
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const workspaceName = useWorkspaceStore((s) => s.workspaces.find((w) => w.id === s.activeWorkspaceId)?.name ?? "");
  const [outcome, setOutcome] = useState<Outcome>({ kind: "none" });
  const [busy, setBusy] = useState(false);

  if (!workspaceId) return null;

  // One at a time: an import under way must not be read by an export of the half it has applied.
  const run = async (work: () => Promise<Outcome | null>) => {
    setBusy(true);
    try {
      const next = await work();
      if (next) setOutcome(next);
    } catch (e) {
      setOutcome({ kind: "failed", reason: message(e) });
    } finally {
      setBusy(false);
    }
  };

  const exportIt = () =>
    run(async () => {
      const path = await save({ title: t("settings.workspaceConfigExport"), defaultPath: fileNameFor(workspaceName), filters: FILTERS });
      if (!path) return null;
      return { kind: "exported", result: await exportWorkspaceConfig(workspaceId, path) };
    });

  const importIt = () =>
    run(async () => {
      const path = await open({ title: t("settings.workspaceConfigImport"), filters: FILTERS });
      if (typeof path !== "string") return null;
      if (!(await confirmAction(t("settings.workspaceConfigImportConfirm"), false, t("settings.workspaceConfigImport")))) return null;
      const report = await importWorkspaceConfig(workspaceId, path);
      onImported();
      return { kind: "imported", report };
    });

  return (
    <div className="mt-6">
      <div className="mb-1 flex items-center justify-between gap-2">
        <h4 className="text-body font-semibold">{t("settings.workspaceConfig")}</h4>
        <div className="flex gap-1">
          <Button variant="ghost" size="sm" icon={Download} disabled={busy} onClick={() => void exportIt()}>
            {t("settings.workspaceConfigExport")}
          </Button>
          <Button variant="ghost" size="sm" icon={Upload} disabled={busy} onClick={() => void importIt()}>
            {t("settings.workspaceConfigImport")}
          </Button>
        </div>
      </div>
      <p className="mb-2 text-relaxed text-[var(--cf-text-muted)]">{t("settings.workspaceConfigHint")}</p>

      {outcome.kind === "failed" && (
        <p role="alert" className="text-body text-[var(--cf-danger)]">
          {outcome.reason}
        </p>
      )}
      {outcome.kind === "exported" && (
        <p role="status" className="text-body">
          {t("settings.workspaceConfigExported", {
            path: outcome.result.path,
            agents: outcome.result.agents,
            pipelines: outcome.result.pipelines,
            folders: outcome.result.context_folders,
            skills: outcome.result.skills,
          })}
        </p>
      )}
      {outcome.kind === "imported" && <ImportReport report={outcome.report} />}
    </div>
  );
}

/** What an import did, and — apart, because it is what needs the person — what it could not do. */
function ImportReport({ report }: { report: WorkspaceConfigReport }) {
  const t = useT();
  return (
    <div role="status" className="text-body">
      <p>
        {t("settings.workspaceConfigImported", {
          texts: report.prompts.length,
          agents: report.agents_created + report.agents_updated,
          pipelines: report.pipelines_created + report.pipelines_updated,
          folders: report.folders_created + report.folders_updated,
          skills: report.skills_installed.length,
        })}
      </p>
      {report.skipped.length > 0 && (
        <>
          <p className="mt-2 font-semibold text-[var(--cf-warning)]">{t("settings.workspaceConfigSkipped")}</p>
          <ul className="mt-1 list-disc space-y-1 pl-5">
            {report.skipped.map((skipped) => (
              <li key={`${skipped.kind}:${skipped.name}`}>
                {t(SKIPPED_KIND[skipped.kind])} <span className="font-mono">{skipped.name}</span> — {skipped.reason}
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
