import type React from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { FileTypeIcon } from "../common/FileTypeIcon";
import type { ClickModifiers } from "../../lib/changesSelection";
import type { FileTreeDir, FileTreeNode } from "../../lib/buildFileTree";
import { TREE_INDENT } from "../../lib/ui/treeIndent";
import type { FileStatusEntry } from "../../types/domain";
import type { FileAction } from "./changesActions";
import { FileRow, RowActions } from "./FileRow";

/**
 * One Changes list as a folder tree. Each folder row carries the actions for every file under it
 * (GIT-040/041) — the reason the tree exists for staging rather than only for reading.
 *
 * Which folders are closed is the panel's state, not this component's: a Shift-click range runs in
 * the order the files are *shown*, and the panel computes that order.
 */
export function ChangesFileTree({
  tree,
  collapsed,
  onToggleDir,
  isSelected,
  onSelectEntry,
  buildActions,
  buildDirActions,
}: {
  tree: readonly FileTreeNode[];
  collapsed: ReadonlySet<string>;
  onToggleDir: (path: string) => void;
  isSelected: (entry: FileStatusEntry) => boolean;
  onSelectEntry: (entry: FileStatusEntry, modifiers: ClickModifiers) => void;
  buildActions: (entry: FileStatusEntry) => FileAction[];
  buildDirActions: (dir: FileTreeDir) => FileAction[];
}) {
  const renderNode = (node: FileTreeNode, depth: number): React.ReactNode => {
    if (node.type === "file") {
      return (
        <FileRow
          key={node.entry.path}
          entry={node.entry}
          selected={isSelected(node.entry)}
          onSelect={(modifiers) => onSelectEntry(node.entry, modifiers)}
          actions={buildActions(node.entry)}
          depth={depth}
          displayName={node.name}
        />
      );
    }
    const isCollapsed = collapsed.has(node.path);
    return (
      <div key={node.path}>
        <div
          style={{ paddingLeft: depth * TREE_INDENT }}
          className="group flex items-center gap-1 rounded-md px-2 text-ui text-[var(--cf-text-muted)] hover:bg-overlay-hover"
        >
          {/* The name is the open/close control; the actions beside it are their own buttons, and
              a button cannot hold another one. */}
          <button
            type="button"
            aria-expanded={!isCollapsed}
            onClick={() => onToggleDir(node.path)}
            className="flex min-w-0 flex-1 cursor-pointer select-none items-center gap-1.5 py-1 text-left"
          >
            {isCollapsed ? (
              <ChevronRight size={12} className="shrink-0" />
            ) : (
              <ChevronDown size={12} className="shrink-0" />
            )}
            <FileTypeIcon path={node.path} dir expanded={!isCollapsed} size={13} />
            <span className="truncate">{node.name}</span>
          </button>
          <RowActions actions={buildDirActions(node)} />
        </div>
        {!isCollapsed && node.children.map((child) => renderNode(child, depth + 1))}
      </div>
    );
  };

  return <>{tree.map((node) => renderNode(node, 0))}</>;
}
