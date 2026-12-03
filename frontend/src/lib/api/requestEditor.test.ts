import { describe, expect, test } from "vitest";
import {
  applyParamsToUrl,
  breadcrumbFor,
  downloadNameFor,
  folderOptions,
  forHistory,
  syncParamsFromUrl,
  syncPathVarsFromUrl,
} from "./requestEditor";
import { emptyKeyValue } from "../../types/api";
import type { ApiCollection, ApiFolder, ApiResponse, KeyValue } from "../../types/api";

const row = (id: string, key: string, value: string, enabled = true): KeyValue => ({
  ...emptyKeyValue(id),
  key,
  value,
  enabled,
});

describe("syncParamsFromUrl", () => {
  test("keeps each enabled row's id when its key is edited in the URL", () => {
    const rows = syncParamsFromUrl("https://x.io/a?page=2&size=10", [row("p", "pag", "2"), row("s", "size", "10")]);

    expect(rows.map((r) => [r.id, r.key, r.value])).toEqual([
      ["p", "page", "2"],
      ["s", "size", "10"],
    ]);
  });

  test("puts a disabled row back at the index it held", () => {
    const rows = syncParamsFromUrl("https://x.io?a=1&c=3", [row("a", "a", "1"), row("b", "b", "2", false), row("c", "c", "3")]);

    expect(rows.map((r) => r.id)).toEqual(["a", "b", "c"]);
  });

  test("leaves values exactly as typed, without decoding them", () => {
    expect(syncParamsFromUrl("https://x.io?q=a%20b&flag", [])[0]).toMatchObject({ key: "q", value: "a%20b" });
    expect(syncParamsFromUrl("https://x.io?q=a%20b&flag", [])[1]).toMatchObject({ key: "flag", value: "" });
  });
});

describe("applyParamsToUrl", () => {
  test("writes only the enabled, named rows, and keeps the fragment", () => {
    const url = applyParamsToUrl("https://x.io/a?old=1#top", [
      row("1", "a", "1"),
      row("2", "", "orphan"),
      row("3", "off", "x", false),
    ]);

    expect(url).toBe("https://x.io/a?a=1#top");
  });

  test("drops the `?` when no row is left", () => {
    expect(applyParamsToUrl("https://x.io/a?old=1", [])).toBe("https://x.io/a");
  });
});

describe("syncPathVarsFromUrl", () => {
  test("lists each `:name` once, keeping the value already typed for it", () => {
    const rows = syncPathVarsFromUrl("https://x.io/users/:id/posts/:postId/:id", [row("i", "id", "42")]);

    expect(rows.map((r) => [r.key, r.value])).toEqual([
      ["id", "42"],
      ["postId", ""],
    ]);
  });

  test("never reads a port as a variable", () => {
    expect(syncPathVarsFromUrl("http://localhost:8080/health", [])).toEqual([]);
  });
});

describe("tree lookups", () => {
  // Only the fields the walks read.
  const collections = [{ id: "c", name: "Shop" }] as ApiCollection[];
  const folders = [
    { id: "f1", collection_id: "c", parent_id: null, name: "Orders", sort_order: 1 },
    { id: "f0", collection_id: "c", parent_id: null, name: "Auth", sort_order: 0 },
    { id: "f2", collection_id: "c", parent_id: "f1", name: "Refunds", sort_order: 0 },
  ] as ApiFolder[];

  test("breadcrumbFor walks from the collection down to the request's folder", () => {
    expect(breadcrumbFor(collections, folders, "c", "f2")).toEqual(["Shop", "Orders", "Refunds"]);
  });

  test("folderOptions lists every folder depth-first, in sort order, with its path", () => {
    expect(folderOptions(folders, "c").map((o) => o.label)).toEqual(["Auth", "Orders", "Orders / Refunds"]);
  });
});

describe("responses", () => {
  test("forHistory trims the body and drops the binary copy", () => {
    const response = { body_text: "x".repeat(300_000), body_base64: "AAAA" } as ApiResponse; // only the two fields it touches
    const kept = forHistory(response);

    expect(kept.body_text.length).toBe(200_000);
    expect(kept.body_base64).toBeNull();
  });

  test("downloadNameFor takes the last path segment, or a generic name", () => {
    expect(downloadNameFor("https://x.io/files/report.pdf?v=2")).toBe("report.pdf");
    expect(downloadNameFor("{{base}}/files")).toBe("response.txt");
  });
});
