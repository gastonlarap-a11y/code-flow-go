import { useMemo, useState } from "react";
import { changedPath, changedTree, lineCounts, shownFile } from "../../lib/changedFiles";
import { useT } from "../../state/languageStore";
import type { FileDiffInfo } from "../../types/domain";
import { ChangesFileTree } from "./ChangesFileTree";
import { DiffView, type DiffNotes } from "./DiffView";
import type { FileAction } from "./changesActions";

/** A read-only tree offers nothing to do to a row: one array, so no row sees a new one per render. */
const NO_ACTIONS: FileAction[] = [];
const noActions = () => NO_ACTIONS;

/**
 * A diff read the way the Changes tab is: its folders and files on the left, and on the right the
 * diff of the one file picked. Every file's diff one under the other made a long change something
 * to scroll through rather than to read.
 *
 * The tree is the Changes tab's own (`ChangesFileTree`), with no actions on its rows. Which file is
 * open and which folders are closed live here: they are how this diff is being read, nothing more.
 */
export function ChangedFilesBrowser({ files, notes }: { files: FileDiffInfo[]; notes?: DiffNotes | undefined }) {
  const t = useT();
  const [picked, setPicked] = useState<string | null>(null);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const tree = useMemo(() => changedTree(files), [files]);
  const shown = shownFile(files, tree, picked);
  // One array per shown file: `DiffView` is memoized on it.
  const shownFiles = useMemo(() => (shown ? [shown] : []), [shown]);
  const totals = useMemo(() => {
    let added = 0;
    let removed = 0;
    for (const file of files) {
      const counts = lineCounts(file);
      added += counts.added;
      removed += counts.removed;
    }
    return { added, removed };
  }, [files]);
  const shownPath = shown ? changedPath(shown) : null;

  const toggleDir = (path: string) =>
    setCollapsed((held) => {
      const next = new Set(held);
      if (!next.delete(path)) next.add(path);
      return next;
    });

  return (
    <div className="flex h-full min-h-0">
      <nav aria-label={t("changed.files")} className="flex w-64 shrink-0 flex-col border-r border-[var(--cf-border)]">
        <p className="flex items-center gap-2 border-b border-[var(--cf-border)] px-3 py-1.5 text-badge text-[var(--cf-text-muted)]">
          <span className="min-w-0 flex-1 truncate">{t("changed.count", { n: files.length })}</span>
          <span className="tabular-nums text-[var(--cf-success)]">+{totals.added}</span>
          <span className="tabular-nums text-[var(--cf-danger)]">−{totals.removed}</span>
        </p>
        <div className="min-h-0 flex-1 overflow-auto p-1">
          <ChangesFileTree
            tree={tree}
            collapsed={collapsed}
            onToggleDir={toggleDir}
            isSelected={(entry) => entry.path === shownPath}
            onSelectEntry={(entry) => setPicked(entry.path)}
            buildActions={noActions}
            buildDirActions={noActions}
          />
        </div>
      </nav>
      <div className="min-w-0 flex-1">
        {/* Keyed on the file, so the diff of the next one starts at its top. */}
        <DiffView key={shownPath ?? ""} files={shownFiles} notes={notes} />
      </div>
    </div>
  );
}
