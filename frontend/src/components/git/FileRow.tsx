import type React from "react";
import { fileStatusLabelKey } from "../../lib/fileStatus";
import { clickModifiers, type ClickModifiers } from "../../lib/changesSelection";
import { isMac } from "../../lib/platform";
import { TREE_INDENT } from "../../lib/ui/treeIndent";
import { useT } from "../../state/languageStore";
import type { FileStatusEntry } from "../../types/domain";
import { IconButton } from "../common/IconButton";
import { Tooltip } from "../common/Tooltip";
import type { FileAction } from "./changesActions";

/** The row buttons, dimmed until the row is hovered or focused — never hidden. Staging a file was
 *  invisible until the pointer happened to rest on its exact row, which is no affordance at all
 *  for a keyboard or a touch user. */
export function RowActions({ actions, dim = true }: { actions: readonly FileAction[]; dim?: boolean }) {
  return (
    <span
      className={`flex shrink-0 items-center gap-0.5 ${
        dim ? "opacity-55 group-hover:opacity-100 group-focus-within:opacity-100" : ""
      }`}
    >
      {actions.map((action) => (
        <IconButton
          key={action.labelKey}
          label={action.labelKey}
          {...(action.labelParams ? { labelParams: action.labelParams } : {})}
          icon={action.icon}
          pending={action.pending ?? false}
          disabled={action.disabled}
          variant={action.danger ? "danger" : "ghost"}
          onClick={(e: React.MouseEvent) => {
            e.stopPropagation();
            action.onClick();
          }}
        />
      ))}
    </span>
  );
}

/** One changed file. A click selects it; Shift and ⌘/Ctrl extend the selection (`nextSelection`). */
export function FileRow({
  entry,
  selected,
  onSelect,
  actions,
  depth = 0,
  displayName,
}: {
  entry: FileStatusEntry;
  selected: boolean;
  onSelect: (modifiers: ClickModifiers) => void;
  actions: FileAction[];
  /** Tree mode nests files under their directory, so indent by depth instead of showing
   * the full path — and show just the filename, since the path is implied by the nesting. */
  depth?: number;
  displayName?: string;
}) {
  const t = useT();
  return (
    <div
      onClick={(e) => onSelect(clickModifiers(e, isMac()))}
      data-selected={selected || undefined}
      // `TREE_INDENT`, not a literal 14: the step is shared with the two other trees. The row's
      // own `px-2` stays the base — `treeIndent` adds a gutter this panel already has.
      style={depth ? { paddingLeft: depth * TREE_INDENT } : undefined}
      // `select-none`: Shift-click picks a range of files, and without it the browser also paints
      // a text selection across every row in between.
      className={`group flex cursor-pointer select-none items-center gap-2 rounded-md px-2 py-1 text-body ${
        selected ? "bg-[var(--cf-accent-soft)]" : "hover:bg-overlay-hover"
      }`}
    >
      {/* The status letter is the one thing on this row that needs decoding, so its meaning is a
          tooltip rather than an OS `title` nobody sees on a keyboard. */}
      <Tooltip label={t(fileStatusLabelKey(entry.status))}>
        <span className="w-4 shrink-0 text-center text-badge uppercase text-[var(--cf-text-muted)]">
          {entry.status[0]}
        </span>
      </Tooltip>
      <span className="flex-1 min-w-0 truncate font-mono text-ui">{displayName ?? entry.path}</span>
      <RowActions actions={actions} />
    </div>
  );
}
