import { X } from "lucide-react";
import { useT } from "../../state/languageStore";
import { IconButton } from "../common/IconButton";
import type { FileAction } from "./changesActions";
import { RowActions } from "./FileRow";

/**
 * Shown above a list while two or more of its files are selected: how many, what can be done to
 * all of them at once, and a way out. One file is a row like any other and needs no bar.
 */
export function ChangesSelectionBar({
  count,
  actions,
  onClear,
}: {
  count: number;
  actions: readonly FileAction[];
  onClear: () => void;
}) {
  const t = useT();
  return (
    <div className="mb-1 flex items-center gap-1 rounded-md bg-[var(--cf-accent-soft)] px-2 py-0.5">
      {/* A live region, so a screen reader hears the count change as files are picked. */}
      <span role="status" className="flex-1 truncate text-ui font-medium">
        {t("changes.selectedCount", { n: count })}
      </span>
      <RowActions actions={actions} dim={false} />
      <IconButton label="changes.clearSelection" icon={X} onClick={onClear} />
    </div>
  );
}
