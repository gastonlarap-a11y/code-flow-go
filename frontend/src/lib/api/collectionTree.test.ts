import { describe, expect, test } from "vitest";
import { containerKey, groupTree, storeIndex } from "./collectionTree";
import type { ApiFolder, ApiRequestRow } from "../../types/api";

describe("groupTree", () => {
  // Only the fields the grouping reads.
  const folder = (id: string, parent: string | null, order: number) =>
    ({ id, collection_id: "c", parent_id: parent, sort_order: order }) as ApiFolder;
  const request = (id: string, folderId: string | null, order: number) =>
    ({ id, collection_id: "c", folder_id: folderId, sort_order: order }) as ApiRequestRow;

  test("files each node under its container, in sort order", () => {
    const grouped = groupTree(
      [folder("f2", null, 2), folder("f1", null, 1), folder("inner", "f1", 0)],
      [request("r2", null, 2), request("r1", null, 1), request("deep", "inner", 0)],
    );

    expect(grouped.folders.get(containerKey("c", null))?.map((f) => f.id)).toEqual(["f1", "f2"]);
    expect(grouped.folders.get(containerKey("c", "f1"))?.map((f) => f.id)).toEqual(["inner"]);
    expect(grouped.requests.get(containerKey("c", null))?.map((r) => r.id)).toEqual(["r1", "r2"]);
    expect(grouped.requests.get(containerKey("c", "inner"))?.map((r) => r.id)).toEqual(["deep"]);
  });

  test("no two (collection, parent) pairs share a key", () => {
    expect(containerKey("a", "b")).not.toBe(containerKey("ab", null));
    expect(containerKey("a", "bc")).not.toBe(containerKey("ab", "c"));
  });
});

describe("storeIndex", () => {
  test("gaps after the dragged row shift down by one; gaps before it stay", () => {
    expect(storeIndex(1, 3)).toBe(1);
    expect(storeIndex(5, 3)).toBe(4);
  });

  test("both gaps around the dragged row land on its own slot", () => {
    expect(storeIndex(3, 3)).toBe(3);
    expect(storeIndex(4, 3)).toBe(3);
  });

  test("a row from another container (not in this list) maps straight through", () => {
    expect(storeIndex(5, -1)).toBe(5);
  });
});
