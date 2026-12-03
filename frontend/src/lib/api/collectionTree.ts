import type { ApiFolder, ApiRequestRow } from "../../types/api";

// The API sidebar tree's model: what a node is, and the tree grouped by container. Pure, so
// `components/api/CollectionTree.tsx` and its rows share one definition and it can be tested alone.

export type ApiNodeKind = "collection" | "folder" | "request";

export interface NodeRef {
  kind: ApiNodeKind;
  id: string;
  collectionId: string;
  /** The container the node lives in — a folder's `parent_id`, a request's `folder_id`. */
  parentId: string | null;
  name: string;
}

/** An in-progress "new request"/"new folder": the inline input the explorer uses, not a modal. */
export interface Draft {
  kind: "folder" | "request";
  collectionId: string;
  parentId: string | null;
}

export interface GroupedTree {
  folders: Map<string, ApiFolder[]>;
  requests: Map<string, ApiRequestRow[]>;
}

/** `\0` can't appear in a uuid, so no pair of ids can collide into one key. */
export const containerKey = (collectionId: string, parentId: string | null) =>
  `${collectionId}\u0000${parentId ?? ""}`;

function pushInto<T>(map: Map<string, T[]>, key: string, value: T) {
  const existing = map.get(key);
  if (existing) existing.push(value);
  else map.set(key, [value]);
}

/** Every container's folders and requests, each list in `sort_order`. */
export function groupTree(folders: ApiFolder[], requests: ApiRequestRow[]): GroupedTree {
  const grouped: GroupedTree = { folders: new Map(), requests: new Map() };
  for (const folder of [...folders].sort((a, b) => a.sort_order - b.sort_order)) {
    pushInto(grouped.folders, containerKey(folder.collection_id, folder.parent_id), folder);
  }
  for (const request of [...requests].sort((a, b) => a.sort_order - b.sort_order)) {
    pushInto(grouped.requests, containerKey(request.collection_id, request.folder_id), request);
  }
  return grouped;
}

/**
 * A gap in the list as *rendered* → the index `moveNode` wants.
 *
 * The rendered list still contains the row being dragged; the backend renumbers the destination
 * with it already removed. Every gap past its current position therefore shifts down by one, and
 * both gaps around it collapse onto the same slot — which is exactly what makes a drag that goes
 * nowhere a no-op instead of an off-by-one.
 */
export function storeIndex(gap: number, draggedAt: number): number {
  return draggedAt >= 0 && gap > draggedAt ? gap - 1 : gap;
}
