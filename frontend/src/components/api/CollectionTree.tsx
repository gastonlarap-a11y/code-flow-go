import { useMemo, useRef, useState } from "react";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { Boxes, Copy, FilePlus, FolderPlus, Pencil, Play, Share2, Trash2 } from "lucide-react";
import { EmptyState } from "../common/EmptyState";
import { DragGhost } from "../common/DragGhost";
import { VirtualizedTree } from "../common/VirtualizedTree";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { DraftRow, TreeRow } from "./CollectionTreeRows";
import { useTreeVirtualizer } from "../../lib/useTreeVirtualizer";
import { treeIndent } from "../../lib/ui/treeIndent";
import {
  containerKey,
  groupTree,
  storeIndex,
  type ApiNodeKind,
  type Draft,
  type NodeRef,
} from "../../lib/api/collectionTree";
import { flattenCollectionTree, type CollectionTreeRow } from "../../lib/collectionTreeFlatten";
import { DRAG_THRESHOLD, setDragCursor } from "../../lib/pointerDrag";
import { canDrop, useApiDragStore, type ApiDrag, type ApiDropZone } from "../../state/apiDragStore";
import { useApiTabsStore } from "../../state/apiTabsStore";
import { useApiTreeStore } from "../../state/apiTreeStore";
import { useApiModalStore } from "../../state/apiModalStore";
import { confirmAction } from "../../state/confirmStore";
import { useT } from "../../state/languageStore";
import { defaultRequestSpec } from "../../types/api";

/** How much of a folder row's height, top and bottom, aims *between* rows rather than into it.
 * Small enough that the middle — "into this folder" — is what you hit without trying. */
const EDGE_FRACTION = 0.28;

/** How long the pointer has to rest on a collapsed container before it springs open. Without it a
 * deep move is impossible: you can't drop into a folder you can't see the inside of. */
const SPRING_LOAD_MS = 600;

/**
 * The API sidebar's collection tree: expansion, renaming, inline drafts, drag-to-move and the
 * context menu. The rows it draws are in `CollectionTreeRows.tsx`; the grouping it walks is
 * `lib/api/collectionTree.ts`.
 */

export function CollectionTree() {
  const t = useT();
  const collections = useApiTreeStore((s) => s.collections);
  const folders = useApiTreeStore((s) => s.folders);
  const requests = useApiTreeStore((s) => s.requests);

  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [renaming, setRenaming] = useState<NodeRef | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; node: NodeRef } | null>(null);
  const openModal = useApiModalStore((s) => s.openApiModal);

  const drag = useApiDragStore((s) => s.drag);
  const over = useApiDragStore((s) => s.over);
  const origin = useApiDragStore((s) => s.origin);

  const grouped = useMemo(() => groupTree(folders, requests), [folders, requests]);

  // The recursive tree, flattened to the rows currently visible — what the virtualizer windows.
  const rows = useMemo(
    () =>
      flattenCollectionTree({ collections, folders, requests, expanded, draft, dragging: drag !== null }),
    [collections, folders, requests, expanded, draft, drag],
  );
  const rowIndexById = useMemo(() => new Map(rows.map((row, index) => [row.id, index])), [rows]);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const virtualizer = useTreeVirtualizer(rows, scrollRef);

  // The drag's hit-test runs on every pointer move and needs the same grouping the render used;
  // a ref keeps it reading the current one without rebuilding the maps per move.
  const groupedRef = useLatestRef(grouped);
  const suppressClickRef = useRef(false);
  const renamingRef = useLatestRef<NodeRef | null>(renaming);
  const ghostRef = useRef<HTMLDivElement | null>(null);

  const childFolders = (collectionId: string, parentId: string | null) =>
    grouped.folders.get(containerKey(collectionId, parentId)) ?? [];
  const childRequests = (collectionId: string, parentId: string | null) =>
    grouped.requests.get(containerKey(collectionId, parentId)) ?? [];

  const toggle = (id: string) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const expand = (id: string) =>
    setExpanded((prev) => (prev.has(id) ? prev : new Set(prev).add(id)));

  // ---------- mutations ----------

  const startDraft = (kind: "folder" | "request", collectionId: string, parentId: string | null) => {
    expand(parentId ?? collectionId);
    setDraft({ kind, collectionId, parentId });
  };

  const submitDraft = async (name: string) => {
    if (!draft) return;
    const trimmed = name.trim();
    setDraft(null);
    const state = useApiTreeStore.getState();
    if (draft.kind === "folder") {
      await state.createFolder(draft.collectionId, draft.parentId, trimmed || t("api.untitledFolder"));
      return;
    }
    const created = await state.createRequest(
      draft.collectionId,
      draft.parentId,
      trimmed || t("api.untitledRequest"),
      defaultRequestSpec(),
    );
    // A request you just named is a request you want to edit, so it opens straight away.
    if (created) useApiTabsStore.getState().openRequest(created.id);
  };

  const commitRename = async (node: NodeRef, name: string) => {
    setRenaming(null);
    const trimmed = name.trim();
    if (!trimmed || trimmed === node.name) return;
    const state = useApiTreeStore.getState();
    if (node.kind === "collection") {
      const collection = state.collections.find((c) => c.id === node.id);
      if (collection) await state.updateCollection({ ...collection, name: trimmed });
    } else if (node.kind === "folder") {
      const folder = state.folders.find((f) => f.id === node.id);
      if (folder) await state.updateFolder({ ...folder, name: trimmed });
    } else {
      const request = state.requests.find((r) => r.id === node.id);
      if (request) await state.updateRequest({ ...request, name: trimmed });
    }
  };

  const remove = async (node: NodeRef) => {
    const message =
      node.kind === "collection"
        ? t("api.deleteCollectionConfirm", { name: node.name })
        : node.kind === "folder"
          ? t("api.deleteFolderConfirm", { name: node.name })
          : t("api.deleteRequestConfirm", { name: node.name });
    if (!(await confirmAction(message, true, t("api.delete")))) return;
    const state = useApiTreeStore.getState();
    if (node.kind === "collection") await state.deleteCollection(node.id);
    else if (node.kind === "folder") await state.deleteFolder(node.id);
    else await state.deleteRequest(node.id);
  };

  const menuItems = (node: NodeRef): MenuItem[] => {
    const items: MenuItem[] = [];
    if (node.kind !== "request") {
      const parentId = node.kind === "collection" ? null : node.id;
      items.push({
        label: t("api.newRequest"),
        icon: FilePlus,
        onClick: () => startDraft("request", node.collectionId, parentId),
      });
      items.push({
        label: t("api.newFolder"),
        icon: FolderPlus,
        onClick: () => startDraft("folder", node.collectionId, parentId),
      });
      items.push({
        label: t("api.runner.run"),
        icon: Play,
        separated: true,
        onClick: () => openModal({ kind: "runner", collectionId: node.collectionId, folderId: parentId }),
      });
    }
    if (node.kind === "collection") {
      items.push({
        label: t("api.export.title"),
        icon: Share2,
        onClick: () => openModal({ kind: "export", collectionId: node.id }),
      });
    }
    items.push({
      label: t("api.rename"),
      icon: Pencil,
      separated: node.kind !== "request",
      onClick: () => setRenaming(node),
    });
    if (node.kind !== "folder") {
      items.push({
        label: t("api.duplicate"),
        icon: Copy,
        onClick: () =>
          node.kind === "collection"
            ? void useApiTreeStore.getState().duplicateCollection(node.id)
            : void useApiTreeStore.getState().duplicateRequest(node.id),
      });
    }
    items.push({ label: t("api.delete"), icon: Trash2, danger: true, separated: true, onClick: () => void remove(node) });
    return items;
  };

  // ---------- drag ----------

  /**
   * Where a drop at (x, y) would land, or `null` when it can't land there.
   *
   * The pointer is hit-tested against the rows' `data-cf-api*` markers rather than tracked with
   * per-row handlers, which is what lets a row stand in for a slot beside it: the top and bottom
   * slivers of a folder aim at the gaps around it, the middle aims inside, and a request — which
   * can't contain anything — splits cleanly in half.
   */
  const zoneAt = (x: number, y: number, dragged: ApiDrag): ApiDropZone | null => {
    const element = document.elementFromPoint(x, y);
    const row = element?.closest<HTMLElement>("[data-cf-apirow]") ?? null;
    const kind = row?.dataset.cfApikind as ApiNodeKind | undefined;
    const id = row?.dataset.cfApirow;
    if (!row || !kind || !id) return null;

    const list = (collectionId: string, parentId: string | null) =>
      dragged.kind === "folder"
        ? (groupedRef.current.folders.get(containerKey(collectionId, parentId)) ?? [])
        : (groupedRef.current.requests.get(containerKey(collectionId, parentId)) ?? []);

    const into = (collectionId: string, parentId: string | null): ApiDropZone => {
      const siblings = list(collectionId, parentId);
      const at = siblings.findIndex((n) => n.id === dragged.id);
      return { collectionId, parentId, index: storeIndex(siblings.length, at), mode: "into" };
    };

    const between = (
      collectionId: string,
      parentId: string | null,
      rowKind: "folder" | "request",
      rowId: string,
      side: "before" | "after",
    ): ApiDropZone => {
      const siblings = list(collectionId, parentId);
      const at = siblings.findIndex((n) => n.id === dragged.id);
      let gap: number;
      if (rowKind === dragged.kind) {
        const index = siblings.findIndex((n) => n.id === rowId);
        gap = index < 0 ? siblings.length : side === "before" ? index : index + 1;
      } else {
        // Folders always render above requests inside a container, so a gap in the *other* list
        // resolves to this one's near edge. The indicator then redraws where the node really
        // lands, rather than lying about the slot the pointer happens to be in.
        gap = dragged.kind === "folder" ? siblings.length : 0;
      }
      return { collectionId, parentId, index: storeIndex(gap, at), mode: "between" };
    };

    const collectionId = kind === "collection" ? id : (row.dataset.cfApicol ?? "");
    const parentId = row.dataset.cfApiparent ? row.dataset.cfApiparent : null;
    const rect = row.getBoundingClientRect();
    const fraction = rect.height > 0 ? (y - rect.top) / rect.height : 0.5;

    let zone: ApiDropZone;
    if (kind === "collection") {
      zone = into(id, null);
    } else if (kind === "folder") {
      if (fraction < EDGE_FRACTION) zone = between(collectionId, parentId, "folder", id, "before");
      else if (fraction > 1 - EDGE_FRACTION) zone = between(collectionId, parentId, "folder", id, "after");
      else zone = into(collectionId, id);
    } else {
      zone = between(collectionId, parentId, "request", id, fraction < 0.5 ? "before" : "after");
    }
    return canDrop(dragged, zone, useApiTreeStore.getState().folders) ? zone : null;
  };

  const isCurrentSlot = (dragged: ApiDrag, zone: ApiDropZone): boolean => {
    const siblings =
      dragged.kind === "folder"
        ? (groupedRef.current.folders.get(containerKey(zone.collectionId, zone.parentId)) ?? [])
        : (groupedRef.current.requests.get(containerKey(zone.collectionId, zone.parentId)) ?? []);
    const at = siblings.findIndex((n) => n.id === dragged.id);
    return at >= 0 && at === zone.index;
  };

  const beginDrag = (e: React.PointerEvent<HTMLElement>, node: NodeRef) => {
    if (e.button !== 0 || node.kind === "collection" || renamingRef.current) return;
    const from = { x: e.clientX, y: e.clientY };
    const dragged: ApiDrag = {
      kind: node.kind === "folder" ? "folder" : "request",
      id: node.id,
      collectionId: node.collectionId,
      name: node.name,
    };
    let started = false;
    let spring: { id: string; timer: number } | null = null;

    /** Rests the pointer on a container long enough and it opens — otherwise a folder that starts
     * collapsed can never be dropped into. */
    const armSpring = (id: string | null) => {
      if (spring?.id === id) return;
      if (spring) clearTimeout(spring.timer);
      spring = null;
      if (id === null) return;
      spring = { id, timer: window.setTimeout(() => expand(id), SPRING_LOAD_MS) };
    };

    const onMove = (ev: PointerEvent) => {
      if (!started) {
        if (Math.hypot(ev.clientX - from.x, ev.clientY - from.y) < DRAG_THRESHOLD) return;
        started = true;
        suppressClickRef.current = true;
        setDragCursor(true);
        useApiDragStore.getState().start(dragged, ev.clientX, ev.clientY);
      }
      if (ghostRef.current) {
        ghostRef.current.style.transform = `translate(${ev.clientX + 12}px, ${ev.clientY + 12}px)`;
      }
      const zone = zoneAt(ev.clientX, ev.clientY, dragged);
      useApiDragStore.getState().hover(zone);
      armSpring(zone?.mode === "into" ? (zone.parentId ?? zone.collectionId) : null);
    };

    const onUp = (ev: PointerEvent) => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      armSpring(null);
      if (!started) return;
      const zone = zoneAt(ev.clientX, ev.clientY, dragged);
      setDragCursor(false);
      useApiDragStore.getState().end();
      // Dropped on nothing droppable, or back where it started: the tree stays as it was rather
      // than paying a round trip to renumber a list into the order it already had.
      if (zone && !isCurrentSlot(dragged, zone)) {
        void useApiTreeStore.getState().moveNode(dragged.kind, dragged.id, zone.collectionId, zone.parentId, zone.index);
      }
    };

    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  };

  const takeSuppressedClick = () => {
    if (!suppressClickRef.current) return false;
    suppressClickRef.current = false;
    return true;
  };

  // ---------- render ----------

  const renderRow = (row: CollectionTreeRow) => {
    switch (row.kind) {
      case "collection": {
        const node: NodeRef = {
          kind: "collection",
          id: row.collection.id,
          collectionId: row.collection.id,
          parentId: null,
          name: row.collection.name,
        };
        return (
          <TreeRow
            node={node}
            depth={0}
            expanded={expanded.has(row.collection.id)}
            renaming={renaming?.id === row.collection.id}
            dragging={false}
            dropInto={over?.mode === "into" && over.parentId === null && over.collectionId === row.collection.id}
            onActivate={() => toggle(row.collection.id)}
            onMenu={(x, y) => setMenu({ x, y, node })}
            onQuickAdd={() => startDraft("request", row.collection.id, null)}
            onRename={(name) => void commitRename(node, name)}
            onCancelRename={() => setRenaming(null)}
            suppressClick={takeSuppressedClick}
          />
        );
      }
      case "folder": {
        const node: NodeRef = {
          kind: "folder",
          id: row.folder.id,
          collectionId: row.folder.collection_id,
          parentId: row.folder.parent_id,
          name: row.folder.name,
        };
        return (
          <TreeRow
            node={node}
            depth={row.depth}
            expanded={expanded.has(row.folder.id)}
            renaming={renaming?.id === row.folder.id}
            dragging={drag?.id === row.folder.id}
            dropInto={over?.mode === "into" && over.parentId === row.folder.id}
            onActivate={() => toggle(row.folder.id)}
            onMenu={(x, y) => setMenu({ x, y, node })}
            onQuickAdd={() => startDraft("request", row.folder.collection_id, row.folder.id)}
            onBeginDrag={(e) => beginDrag(e, node)}
            onRename={(name) => void commitRename(node, name)}
            onCancelRename={() => setRenaming(null)}
            suppressClick={takeSuppressedClick}
          />
        );
      }
      case "request": {
        const node: NodeRef = {
          kind: "request",
          id: row.request.id,
          collectionId: row.request.collection_id,
          parentId: row.request.folder_id,
          name: row.request.name,
        };
        return (
          <TreeRow
            node={node}
            depth={row.depth}
            protocol={row.request.protocol}
            method={row.request.method}
            renaming={renaming?.id === row.request.id}
            dragging={drag?.id === row.request.id}
            dropInto={false}
            onActivate={() => useApiTabsStore.getState().openRequest(row.request.id)}
            onMenu={(x, y) => setMenu({ x, y, node })}
            onBeginDrag={(e) => beginDrag(e, node)}
            onRename={(name) => void commitRename(node, name)}
            onCancelRename={() => setRenaming(null)}
            suppressClick={takeSuppressedClick}
          />
        );
      }
      case "draft":
        return (
          <DraftRow
            kind={row.draft.kind}
            depth={row.depth}
            onSubmit={(name) => void submitDraft(name)}
            onCancel={() => setDraft(null)}
          />
        );
      case "empty":
        // Only a collection announces that it's empty; an empty folder just shows nothing, the
        // way every file explorer does.
        return (
          <p
            style={{ paddingLeft: treeIndent(row.depth) }}
            className="py-0.5 text-badge text-[var(--cf-text-muted)]"
          >
            {t("api.noRequests")}
          </p>
        );
    }
  };

  /**
   * Where the insertion line sits — a pixel offset into the virtualized canvas — or null when
   * the pointer isn't aiming at a between-gap. The matching logic is the old in-flow
   * `dropLine`'s, inverted: recover the rendered gap the store index points at (skipping the
   * collapsed duplicate beside the dragged row), then anchor it to the flat row that used to
   * follow it in flow — or to the bottom of the container's last row for a trailing gap.
   */
  const dropLinePosition = (): { top: number; depth: number } | null => {
    if (!drag || !over || over.mode !== "between") return null;
    const siblings =
      drag.kind === "folder"
        ? childFolders(over.collectionId, over.parentId)
        : childRequests(over.collectionId, over.parentId);
    const at = siblings.findIndex((n) => n.id === drag.id);
    let gap = -1;
    for (let g = 0; g <= siblings.length; g++) {
      // The gaps either side of the dragged row are the same slot; drawing the lower one would
      // put two lines on screen for one destination.
      if (at >= 0 && g === at + 1) continue;
      if (storeIndex(g, at) === over.index) {
        gap = g;
        break;
      }
    }
    if (gap < 0) return null;

    const measurements = virtualizer.measurementsCache;
    const startOf = (id: string): number | null => {
      const index = rowIndexById.get(id);
      return index === undefined ? null : (measurements[index]?.start ?? null);
    };

    // The container header row: the collection itself, or the folder the gap lives in.
    const headerId = over.parentId ?? over.collectionId;
    const headerIndex = rowIndexById.get(headerId);
    if (headerIndex === undefined) return null;
    const headerRow = rows[headerIndex];
    if (!headerRow) return null;
    const depth = headerRow.depth + 1;

    if (gap < siblings.length) {
      const top = startOf(siblings[gap]!.id);
      return top === null ? null : { top, depth };
    }
    // Trailing folder gap: folders render above requests, so it sits where the requests begin.
    if (drag.kind === "folder") {
      const firstRequest = childRequests(over.collectionId, over.parentId)[0];
      if (firstRequest) {
        const top = startOf(firstRequest.id);
        return top === null ? null : { top, depth };
      }
    }
    // Nothing follows inside the container: the line sits under its last visible row.
    let last = headerIndex;
    while (last + 1 < rows.length && rows[last + 1]!.depth > headerRow.depth) last += 1;
    const end = measurements[last]?.end;
    return end === undefined ? null : { top: end, depth };
  };

  const line = dropLinePosition();

  return (
    <div className="flex h-full min-h-0 flex-col">
      <VirtualizedTree
        rows={rows}
        virtualizer={virtualizer}
        scrollRef={scrollRef}
        role="tree"
        renderRow={(row) => renderRow(row)}
        overlay={
          line && (
            <div
              style={{ top: line.top - 1, left: treeIndent(line.depth) }}
              className="pointer-events-none absolute right-2 z-10 h-[2px] rounded-full bg-[var(--cf-accent)]"
            />
          )
        }
      >
        {/* Nothing to window at all — a different state from "this container is empty", which is a
            row inside the tree. `undefined` hands rendering back to the rows. */}
        {collections.length === 0 ? <EmptyState icon={Boxes} title={t("api.noCollections")} /> : undefined}
      </VirtualizedTree>

      {menu && (
        <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.node)} onClose={() => setMenu(null)} />
      )}

      {drag && origin && (
        <DragGhost
          ghostRef={ghostRef}
          x={origin.x}
          y={origin.y}
          label={drag.name || t("api.untitledRequest")}
        />
      )}
    </div>
  );
}
