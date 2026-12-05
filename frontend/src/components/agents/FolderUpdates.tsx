import { SquareTerminal } from "lucide-react";
import { IconButton } from "../common/IconButton";
import { useAgentsStore } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import type { AgentTask } from "../../types/domain";

/** How many of a folder's changed files a card names before it only counts the rest. */
const SHOWN_FILES = 4;

const lastSegment = (path: string) => path.split(/[\\/]/).filter(Boolean).pop() ?? path;

/**
 * What a task's context steps left uncommitted in their folders (TASK-020): each folder with the
 * files changed in it, and a way into a console there — where the person reads the changes and
 * decides what becomes of them. Nothing here commits or discards anything.
 */
export function FolderUpdates({ task }: { task: AgentTask }) {
  const t = useT();
  // A state stored before context steps existed may come without the list.
  const updates = task.progress?.updated ?? [];
  if (updates.length === 0) return null;

  return (
    <ul className="mt-1 flex flex-col gap-1">
      {updates.map((update) => (
        <li key={`${update.step}\n${update.folder}`} className="rounded border border-[var(--cf-border)] px-1.5 py-1 text-badge">
          <div className="flex items-center gap-1">
            <span className="min-w-0 flex-1 truncate">
              {update.files.length === 0
                ? t("tasks.folderUpdate.none", { folder: lastSegment(update.folder) })
                : t("tasks.folderUpdate.changed", { folder: lastSegment(update.folder), count: update.files.length })}
            </span>
            <IconButton
              label="tasks.folderUpdate.open"
              icon={SquareTerminal}
              onClick={() =>
                useAgentsStore.getState().openInFolder(update.folder, t("tasks.folderUpdate.reviewTask", { title: task.title }))
              }
            />
          </div>
          {update.files.length > 0 && (
            <ul className="font-mono text-[var(--cf-text-muted)]">
              {update.files.slice(0, SHOWN_FILES).map((file) => (
                <li key={file.path} className="flex gap-1.5">
                  <span className="min-w-0 flex-1 truncate">{file.path}</span>
                  <span className="shrink-0 tabular-nums">
                    +{file.added} −{file.removed}
                  </span>
                </li>
              ))}
              {update.files.length > SHOWN_FILES && <li>{t("tasks.folderUpdate.more", { count: update.files.length - SHOWN_FILES })}</li>}
            </ul>
          )}
        </li>
      ))}
    </ul>
  );
}
