import { useEffect, useState } from "react";
import { FolderPlus, SquareTerminal, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { IconButton } from "../common/IconButton";
import { Select } from "../common/Select";
import { Tooltip } from "../common/Tooltip";
import { deleteContextFolder, listContextFolders, pickFolder, upsertContextFolder } from "../../lib/ipc/commands";
import { useAgentsStore } from "../../state/agentsStore";
import { confirmAction } from "../../state/confirmStore";
import { useT } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import type { ContextFolder } from "../../types/domain";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** Who may change a folder (WS-013): nobody, a pipeline's closing step alone, or every agent. */
type WriteMode = "never" | "closing" | "always";

const WRITE_MODES: Record<WriteMode, Pick<ContextFolder, "writable" | "closing_only">> = {
  never: { writable: false, closing_only: false },
  closing: { writable: true, closing_only: true },
  always: { writable: true, closing_only: false },
};

const WRITE_MODE_ORDER: readonly WriteMode[] = ["never", "closing", "always"];

const WRITE_MODE_HINT = {
  never: "settings.contextFolderWritableHint",
  closing: "settings.contextFolderWriteClosingHint",
  always: "settings.contextFolderWriteAlwaysHint",
} as const;

const writeModeOf = (folder: ContextFolder): WriteMode => (!folder.writable ? "never" : folder.closing_only ? "closing" : "always");

/**
 * The folders outside a repository that a workspace's agents are handed (WS-012): each with what
 * it is for, in the person's words, and whether an agent may change it. Nothing here knows what a
 * folder holds — that is what the line is for.
 */
export function ContextFoldersSettings() {
  const t = useT();
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const [loaded, setLoaded] = useState<{ workspaceId: string; folders: ContextFolder[] } | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    listContextFolders(workspaceId)
      .then((folders) => alive && setLoaded({ workspaceId, folders }))
      .catch((e: unknown) => alive && setError(message(e)));
    return () => {
      alive = false;
    };
  }, [workspaceId]);

  if (!workspaceId) return null;
  const folders = loaded?.workspaceId === workspaceId ? loaded.folders : [];

  const reload = async () => {
    setLoaded({ workspaceId, folders: await listContextFolders(workspaceId) });
  };

  // Every change goes through here: the list is read back, and a refusal is said where it shows.
  const run = async (change: () => Promise<unknown>) => {
    try {
      await change();
      setError(null);
    } catch (e) {
      setError(message(e));
    }
    await reload().catch((e: unknown) => setError(message(e)));
  };

  const add = async () => {
    const path = await pickFolder();
    if (!path) return;
    await run(() => upsertContextFolder(undefined, { workspace_id: workspaceId, path, purpose: "", ...WRITE_MODES.never, enabled: true }));
  };

  const save = (folder: ContextFolder, patch: Partial<ContextFolder>) =>
    run(() => upsertContextFolder(folder.id, { ...folder, ...patch }));

  const remove = async (folder: ContextFolder) => {
    if (!(await confirmAction(t("settings.contextFolderRemoveConfirm", { path: folder.path })))) return;
    await run(() => deleteContextFolder(folder.id));
  };

  return (
    <div className="mt-6">
      <div className="mb-1 flex items-center justify-between">
        <h4 className="text-body font-semibold">{t("settings.contextFolders")}</h4>
        <Button variant="ghost" size="sm" icon={FolderPlus} onClick={() => void add()}>
          {t("settings.contextFolderAdd")}
        </Button>
      </div>
      <p className="mb-2 text-relaxed text-[var(--cf-text-muted)]">{t("settings.contextFoldersHint")}</p>
      <p className="mb-3 rounded-md border border-[var(--cf-border)] bg-[color-mix(in_oklab,var(--cf-warning)_10%,transparent)] px-2.5 py-1.5 text-body text-[var(--cf-text-muted)]">
        {t("settings.contextFoldersPrivacy")}
      </p>
      {error && (
        <p role="alert" className="mb-2 text-body text-[var(--cf-danger)]">
          {error}
        </p>
      )}

      <ul className="space-y-2">
        {folders.map((folder) => (
          <li key={folder.id} className="rounded-lg border border-[var(--cf-border)] p-2.5">
            <div className="mb-1.5 flex items-center gap-2">
              <Tooltip label={folder.path}>
                <span
                  className={`min-w-0 flex-1 truncate font-mono text-body ${folder.enabled ? "" : "text-[var(--cf-text-muted)]"}`}
                >
                  {folder.path}
                </span>
              </Tooltip>
              <label className="flex shrink-0 items-center gap-1.5 text-body text-[var(--cf-text-muted)]">
                <Checkbox checked={folder.enabled} onChange={(enabled) => void save(folder, { enabled })} />
                {t("settings.enabled")}
              </label>
              <IconButton
                label="settings.contextFolderOpen"
                icon={SquareTerminal}
                className="shrink-0"
                onClick={() => useAgentsStore.getState().openInFolder(folder.path)}
              />
              <IconButton
                label="settings.contextFolderRemove"
                icon={Trash2}
                variant="danger"
                className="shrink-0"
                onClick={() => void remove(folder)}
              />
            </div>
            <PurposeField folder={folder} onSave={(purpose) => void save(folder, { purpose })} />
            <label className="mt-1.5 flex flex-col gap-1 text-body text-[var(--cf-text-muted)]">
              {t("settings.contextFolderWritable")}
              <div className="w-72 max-w-full">
                <Select
                  value={writeModeOf(folder)}
                  ariaLabel={t("settings.contextFolderWritable")}
                  onChange={(picked) => {
                    // The Select answers a string; only one of the three it was given can come back.
                    const mode = WRITE_MODE_ORDER.find((known) => known === picked);
                    if (mode) void save(folder, WRITE_MODES[mode]);
                  }}
                  options={[
                    { value: "never", label: t("settings.contextFolderWriteNever") },
                    { value: "closing", label: t("settings.contextFolderWriteClosing") },
                    { value: "always", label: t("settings.contextFolderWriteAlways") },
                  ]}
                />
              </div>
            </label>
            <p className="mt-0.5 text-caption text-[var(--cf-text-muted)]">{t(WRITE_MODE_HINT[writeModeOf(folder)])}</p>
          </li>
        ))}
      </ul>
      {loaded && folders.length === 0 && <p className="text-body text-[var(--cf-text-muted)]">{t("settings.contextFolderNone")}</p>}
    </div>
  );
}

/** The line saying what a folder is for: typed freely, saved when the field is left. */
function PurposeField({ folder, onSave }: { folder: ContextFolder; onSave: (purpose: string) => void }) {
  const t = useT();
  const [draft, setDraft] = useState<{ of: string; text: string } | null>(null);
  // A draft belongs to the stored text it was started from: once that changes, it is stale.
  const text = draft?.of === folder.purpose ? draft.text : folder.purpose;

  return (
    <textarea
      value={text}
      rows={2}
      aria-label={t("settings.contextFolderPurpose")}
      placeholder={t("settings.contextFolderPurposePlaceholder")}
      onChange={(e) => setDraft({ of: folder.purpose, text: e.target.value })}
      onBlur={() => {
        if (text.trim() !== folder.purpose) onSave(text);
      }}
      className="w-full resize-none rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 text-body outline-none focus:border-[var(--cf-accent)]"
    />
  );
}
