import { describe, expect, test } from "vitest";
import { flattenRequests, parseCsv, parseDataFile, reconcileOrder } from "./runner";
import type { ApiFolder, ApiRequestRow } from "../../types/api";

describe("parseCsv", () => {
  test("keeps commas, quotes and newlines that sit inside a quoted field", () => {
    expect(parseCsv('a,b\n"1, Main St","say ""hi""\nthere"\n')).toEqual([
      ["a", "b"],
      ["1, Main St", 'say "hi"\nthere'],
    ]);
  });

  test("reads CRLF files, and a last row with no trailing newline", () => {
    expect(parseCsv("a,b\r\n1,2")).toEqual([
      ["a", "b"],
      ["1", "2"],
    ]);
  });
});

describe("parseDataFile", () => {
  test("turns CSV into one record per non-blank row, keyed by trimmed header", () => {
    expect(parseDataFile(" user , id\nann,1\n,\nbob,2\n", "data.csv")).toEqual([
      { user: "ann", id: "1" },
      { user: "bob", id: "2" },
    ]);
  });

  test("reads JSON by extension or by shape, stringifying non-string values", () => {
    expect(parseDataFile('[{"a":1,"b":null,"c":"x","d":{"e":true}}]', "rows.txt")).toEqual([
      { a: "1", b: "", c: "x", d: '{"e":true}' },
    ]);
    expect(parseDataFile('{"only":"one"}', "one.json")).toEqual([{ only: "one" }]);
  });

  test("throws on malformed JSON rather than running zero iterations", () => {
    expect(() => parseDataFile("[{", "bad.json")).toThrow();
  });
});

describe("reconcileOrder", () => {
  test("keeps the manual order, drops the gone and appends the new", () => {
    expect(reconcileOrder(["b", "a", "gone"], [{ id: "a" }, { id: "b" }, { id: "c" }])).toEqual(["b", "a", "c"]);
  });

  test("returns the same array when nothing changed", () => {
    const previous = ["a", "b"];
    expect(reconcileOrder(previous, [{ id: "b" }, { id: "a" }])).toBe(previous);
  });
});

describe("flattenRequests", () => {
  const folder = (id: string, parent: string | null, order: number) =>
    ({ id, collection_id: "c", parent_id: parent, sort_order: order }) as ApiFolder; // only the fields the walk reads
  const request = (id: string, folderId: string | null, order: number, protocol = "http") =>
    ({ id, collection_id: "c", folder_id: folderId, sort_order: order, protocol }) as ApiRequestRow; // same

  test("lists a node's own requests before its subfolders', and skips non-runnable protocols", () => {
    const rows = flattenRequests(
      [folder("f2", null, 2), folder("f1", null, 1)],
      [request("r-f2", "f2", 0), request("r-f1", "f1", 0), request("root", null, 5), request("ws", null, 0, "websocket")],
      "c",
      null,
    );
    expect(rows.map((r) => r.id)).toEqual(["root", "r-f1", "r-f2"]);
  });
});
