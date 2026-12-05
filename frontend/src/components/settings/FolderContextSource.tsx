import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { listContextFolders, previewFolderContext } from "../../lib/ipc/commands";
import { useT } from "../../state/languageStore";
import type { ContextFolder, FolderContextFile, FolderContextPreview, ReviewContext } from "../../types/domain";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** How long typing a pattern rests before the folder is read again. */
const PREVIEW_DELAY_MS = 400;

const SKIPPED_KEY = {
  secret: "settings.contextFolderFileSecret",
  binary: "settings.contextFolderFileBinary",
  unreadable: "settings.contextFolderFileUnreadable",
  budget: "settings.contextFolderFileBudget",
} as const;

/**
 * Where a review context's text comes from (REVIEW-056): written here, or read from one of the
 * workspace's context folders each time a review runs. For a folder it shows what the patterns
 * match and what that weighs, before a review pays for it.
 */
export function FolderContextSource({
  context,
  onChange,
}: {
  context: ReviewContext;
  onChange: (source: Pick<ReviewContext, "folder_id" | "patterns">) => void;
}) {
  const t = useT();
  const [loaded, setLoaded] = useState<{ workspaceId: string; folders: ContextFolder[] } | null>(null);

  useEffect(() => {
    let alive = true;
    listContextFolders(context.workspace_id)
      .then((folders) => alive && setLoaded({ workspaceId: context.workspace_id, folders }))
      // Without the list a context can still be written here; the folders are an extra.
      .catch(() => alive && setLoaded({ workspaceId: context.workspace_id, folders: [] }));
    return () => {
      alive = false;
    };
  }, [context.workspace_id]);

  const folders = loaded?.workspaceId === context.workspace_id ? loaded.folders : [];
  const known = folders.some((f) => f.id === context.folder_id);
  const options = [
    { value: "", label: t("settings.contextSourceWritten") },
    ...folders.map((f) => ({ value: f.id, label: t("settings.contextSourceFolder", { path: f.path }) })),
    // A context whose folder was removed still says it reads one, until the person picks again.
    ...(context.folder_id && loaded && !known ? [{ value: context.folder_id, label: t("settings.contextSourceGone") }] : []),
  ];

  return (
    <div className="mb-2 flex flex-col gap-2">
      <label className="flex flex-col gap-1 text-body text-[var(--cf-text-muted)]">
        {t("settings.contextSource")}
        <Select
          value={context.folder_id}
          onChange={(folder_id) => onChange({ folder_id, patterns: folder_id ? context.patterns : "" })}
          ariaLabel={t("settings.contextSource")}
          options={options}
        />
      </label>
      {context.folder_id && (
        <>
          <label className="flex flex-col gap-1 text-body text-[var(--cf-text-muted)]">
            {t("settings.contextPatterns")}
            <input
              value={context.patterns}
              onChange={(e) => onChange({ folder_id: context.folder_id, patterns: e.target.value })}
              placeholder="*.md"
              className="rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 font-mono text-body text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]"
            />
            <span className="text-caption">{t("settings.contextPatternsHint")}</span>
          </label>
          {known && <FolderContextAccount folderId={context.folder_id} patterns={context.patterns} />}
        </>
      )}
    </div>
  );
}

/** The files the patterns match in the folder, what each weighs, and which are left out and why. */
function FolderContextAccount({ folderId, patterns }: { folderId: string; patterns: string }) {
  const t = useT();
  const key = `${folderId}\n${patterns}`;
  const [answer, setAnswer] = useState<{ key: string } & ({ preview: FolderContextPreview } | { error: string }) | null>(null);

  useEffect(() => {
    let alive = true;
    const timer = setTimeout(() => {
      previewFolderContext(folderId, patterns)
        .then((preview) => alive && setAnswer({ key, preview }))
        .catch((e: unknown) => alive && setAnswer({ key, error: message(e) }));
    }, PREVIEW_DELAY_MS);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [folderId, patterns, key]);

  if (answer?.key !== key) return <p className="text-caption text-[var(--cf-text-muted)]">{t("settings.contextFolderReading")}</p>;
  if ("error" in answer) {
    return (
      <p role="alert" className="text-body text-[var(--cf-danger)]">
        {answer.error}
      </p>
    );
  }

  const { files, chars, limit } = answer.preview;
  if (files.length === 0) return <p className="text-body text-[var(--cf-text-muted)]">{t("settings.contextFolderNoFiles")}</p>;
  const read = files.filter((f) => !f.skipped).length;

  return (
    <div className="rounded-md border border-[var(--cf-border)] p-2">
      <p className="mb-1 text-body text-[var(--cf-text-muted)]">
        {t("settings.contextFolderAccount", { read, total: files.length, chars: chars.toLocaleString(), limit: limit.toLocaleString() })}
      </p>
      <ul className="max-h-40 overflow-y-auto font-mono text-caption">
        {files.map((file) => (
          <li key={file.path} className={`flex gap-2 ${file.skipped ? "text-[var(--cf-text-muted)]" : ""}`}>
            <span className="min-w-0 flex-1 truncate">{file.path}</span>
            <span className="shrink-0">{fileNote(t, file)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function fileNote(t: ReturnType<typeof useT>, file: FolderContextFile) {
  if (file.skipped) return t(SKIPPED_KEY[file.skipped]);
  const size = file.chars.toLocaleString();
  return file.cut ? t("settings.contextFolderFileCut", { chars: size }) : size;
}
