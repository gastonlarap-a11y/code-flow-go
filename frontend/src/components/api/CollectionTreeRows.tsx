import { Boxes, ChevronDown, ChevronRight, FilePlus, Folder, FolderOpen, MoreHorizontal, Plus } from "lucide-react";
import { IconButton } from "../common/IconButton";
import { Tooltip } from "../common/Tooltip";
import { MethodBadge } from "./MethodBadge";
import { treeIndent } from "../../lib/ui/treeIndent";
import type { NodeRef } from "../../lib/api/collectionTree";
import { useApiDragStore } from "../../state/apiDragStore";
import { useRowHoverStore } from "../../state/rowHoverStore";
import { useT } from "../../state/languageStore";
import type { ApiProtocol } from "../../types/api";

// The rows `CollectionTree` draws. They own no tree state — expansion, renaming, drag and the menu
// all live in the tree and arrive here as props and callbacks.

/** Dimmed, never hidden — `opacity-0` is what made these two actions undiscoverable. */
const ROW_ACTION = "opacity-55 group-hover:opacity-100 group-focus-within:opacity-100";

interface TreeRowProps {
  node: NodeRef;
  depth: number;
  /** Containers only; `undefined` on a request. */
  expanded?: boolean;
  protocol?: ApiProtocol;
  method?: string;
  renaming: boolean;
  dragging: boolean;
  /** The pointer is aiming *into* this container, as opposed to at a gap beside it. */
  dropInto: boolean;
  onActivate: () => void;
  onMenu: (x: number, y: number) => void;
  /** Containers only: the inline "+" that starts a new request without opening the menu. */
  onQuickAdd?: () => void;
  onBeginDrag?: (e: React.PointerEvent<HTMLElement>) => void;
  onRename: (name: string) => void;
  onCancelRename: () => void;
  /** True once, right after a drag, so the trailing click doesn't also open the request. */
  suppressClick: () => boolean;
}

export function TreeRow({
  node,
  depth,
  expanded,
  protocol,
  method,
  renaming,
  dragging,
  dropInto,
  onActivate,
  onMenu,
  onQuickAdd,
  onBeginDrag,
  onRename,
  onCancelRename,
  suppressClick,
}: TreeRowProps) {
  const t = useT();
  const hoverKey = `api:${node.id}`;
  // Only this row and the one being left re-render when the pointer moves between them, which is
  // what makes tracking hover in state affordable on a tree this size.
  const isHovered = useRowHoverStore((s) => s.key === hoverKey);
  const anyDrag = useApiDragStore((s) => s.drag !== null);
  const isContainer = node.kind !== "request";

  return (
    <Tooltip label={node.name}>
    <div
      data-cf-apirow={node.id}
      data-cf-apikind={node.kind}
      data-cf-apicol={node.collectionId}
      data-cf-apiparent={node.parentId ?? ""}
      role="treeitem"
      aria-expanded={isContainer ? expanded : undefined}
      // A div rather than a button because the row carries its own "…" button, and a button
      // inside a button is invalid — so focus and the Enter/Space activation come back by hand.
      tabIndex={renaming ? -1 : 0}
      onPointerDown={onBeginDrag}
      onPointerEnter={() => useRowHoverStore.getState().enter(hoverKey)}
      onPointerLeave={() => useRowHoverStore.getState().leave(hoverKey)}
      // Kills the browser's own press-and-sweep text selection without costing the `click` that
      // follows — preventing it on `pointerdown` would suppress that too.
      onMouseDown={(e) => e.preventDefault()}
      onClick={() => {
        if (suppressClick()) return;
        onActivate();
      }}
      onKeyDown={(e) => {
        if (renaming || e.target !== e.currentTarget) return;
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onActivate();
        }
      }}
      onContextMenu={(e) => {
        e.preventDefault();
        onMenu(e.clientX, e.clientY);
      }}
      style={{ paddingLeft: treeIndent(depth) }}
      className={`group flex h-[var(--cf-row-height)] cursor-pointer items-center gap-1.5 rounded-md pr-1 text-body ${
        // Nothing but the drop target lights up while a drag is in flight.
        isHovered && !anyDrag ? "cf-row-hover" : ""
      } ${
        dropInto ? "bg-[var(--cf-accent-soft)] ring-1 ring-inset ring-[var(--cf-accent)]" : ""
      } ${dragging ? "opacity-40" : ""}`}
    >
      {isContainer ? (
        <>
          {expanded ? (
            <ChevronDown size={12} className="shrink-0 text-[var(--cf-text-muted)]" />
          ) : (
            <ChevronRight size={12} className="shrink-0 text-[var(--cf-text-muted)]" />
          )}
          {node.kind === "collection" ? (
            <Boxes size={13} className="shrink-0 text-[var(--cf-accent)]" />
          ) : expanded ? (
            <FolderOpen size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
          ) : (
            <Folder size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
          )}
        </>
      ) : (
        <>
          <span className="w-3 shrink-0" />
          <MethodBadge protocol={protocol ?? "http"} method={method ?? "GET"} />
        </>
      )}

      {renaming ? (
        <input
          autoFocus
          defaultValue={node.name}
          // The row above swallows presses to stop text selection and to arm the drag; the input
          // has to opt out of both or it can never take focus or a caret.
          onPointerDown={(e) => e.stopPropagation()}
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              onRename(e.currentTarget.value);
            } else if (e.key === "Escape") {
              e.preventDefault();
              onCancelRename();
            }
          }}
          onBlur={onCancelRename}
          className="min-w-0 flex-1 rounded-sm border border-[var(--cf-accent)] bg-[var(--cf-bg)] px-1 py-0 text-body text-[var(--cf-text)] outline-none"
        />
      ) : (
        <span
          className={`min-w-0 flex-1 truncate ${
            node.kind === "request" ? "text-[var(--cf-text)]" : "font-medium text-[var(--cf-text)]"
          }`}
        >
          {node.name || t("api.untitledRequest")}
        </span>
      )}

      {/* Creating a request is the overwhelmingly common thing to do to a collection, and it was
          two clicks behind the menu. Sits left of the overflow, revealed on hover like it. */}
      {onQuickAdd && (
        <IconButton
          label="api.newRequest"
          icon={Plus}
          className={`shrink-0 ${ROW_ACTION}`}
          onPointerDown={(e: React.PointerEvent) => e.stopPropagation()}
          onClick={(e: React.MouseEvent) => {
            e.stopPropagation();
            onQuickAdd();
          }}
        />
      )}

      {/* Not `RowActions`: this opens the very menu the row's right-click opens, and a second,
          differently-built menu for the same list of actions is how the two drift apart.
          `ContextMenu` is the one menu, and it is the one that grew keyboard navigation. */}
      <IconButton
        label="api.moreActions"
        icon={MoreHorizontal}
        className={`shrink-0 ${ROW_ACTION}`}
        onPointerDown={(e: React.PointerEvent) => e.stopPropagation()}
        onClick={(e: React.MouseEvent<HTMLButtonElement>) => {
          e.stopPropagation();
          const rect = e.currentTarget.getBoundingClientRect();
          onMenu(rect.left, rect.bottom + 2);
        }}
      />
    </div>
    </Tooltip>
  );
}

export function DraftRow({
  kind,
  depth,
  onSubmit,
  onCancel,
}: {
  kind: "folder" | "request";
  depth: number;
  onSubmit: (name: string) => void;
  onCancel: () => void;
}) {
  const t = useT();
  return (
    <div
      style={{ paddingLeft: treeIndent(depth) }}
      className="flex h-[var(--cf-row-height)] items-center gap-1.5 pr-2 text-body"
    >
      <span className="w-3 shrink-0" />
      {kind === "folder" ? (
        <Folder size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
      ) : (
        <FilePlus size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
      )}
      <input
        autoFocus
        placeholder={t(kind === "folder" ? "api.untitledFolder" : "api.untitledRequest")}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onSubmit(e.currentTarget.value);
          } else if (e.key === "Escape") {
            e.preventDefault();
            onCancel();
          }
        }}
        // Clicking away abandons the entry rather than committing it — a half-typed name losing
        // focus shouldn't leave a stray request behind.
        onBlur={onCancel}
        className="min-w-0 flex-1 rounded-sm border border-[var(--cf-accent)] bg-[var(--cf-bg)] px-1 py-0 text-body text-[var(--cf-text)] outline-none"
      />
    </div>
  );
}
