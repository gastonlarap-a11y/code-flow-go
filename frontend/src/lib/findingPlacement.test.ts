import { describe, expect, it } from "vitest";
import { placeFindings } from "./findingPlacement";
import type { AnalysisFinding } from "./parseAnalysis";
import type { FileDiffInfo } from "../types/domain";

/** A file whose diff shows new-side lines 10–14, with one removed line in between. */
const file: FileDiffInfo = {
  old_path: "src/price.ts",
  new_path: "src/price.ts",
  status: "modified",
  hunks: [
    {
      header: "@@ -10,4 +10,5 @@",
      lines: [
        { origin: " ", content: "a", old_lineno: 10, new_lineno: 10 },
        { origin: "-", content: "b", old_lineno: 11, new_lineno: null },
        { origin: "+", content: "c", old_lineno: null, new_lineno: 11 },
        { origin: "+", content: "d", old_lineno: null, new_lineno: 12 },
        { origin: " ", content: "e", old_lineno: 12, new_lineno: 13 },
        { origin: " ", content: "f", old_lineno: 13, new_lineno: 14 },
      ],
    },
  ],
};

function finding(id: string, location: AnalysisFinding["location"]): AnalysisFinding {
  return {
    id,
    severity: "warning",
    severityLabel: "Mayor",
    type: "Bug",
    category: "off-by-one",
    subtitle: "t",
    location,
    why: "",
    suggestion: "",
    exampleLang: "",
    exampleCode: "",
    confidence: 90,
  };
}

const at = (startLine: number, endLine = startLine) => ({ file: "src/price.ts", startLine, endLine });

// REVIEW-049
describe("placing findings in the diff a review judged", () => {
  it("writes a finding under the last line of its range", () => {
    const placed = placeFindings([file], [finding("F-001", at(11, 12)), finding("F-002", at(12))]);

    expect(placed.inline.get("src/price.ts")?.get(12)?.map((f) => f.id)).toEqual(["F-001", "F-002"]);
    expect(placed.offscreen.size).toBe(0);
    expect(placed.elsewhere).toEqual([]);
  });

  it("uses the nearest shown line of a range the diff shows only part of", () => {
    const placed = placeFindings([file], [finding("F-001", at(13, 40))]);

    expect([...(placed.inline.get("src/price.ts")?.keys() ?? [])]).toEqual([14]);
  });

  it("lists under its file a finding on lines the diff does not show, instead of moving it", () => {
    const placed = placeFindings([file], [finding("F-001", at(80, 82))]);

    expect(placed.inline.size).toBe(0);
    expect(placed.offscreen.get("src/price.ts")?.map((f) => f.id)).toEqual(["F-001"]);
  });

  it("sets apart a finding with no location or in a file the diff does not include", () => {
    const placed = placeFindings(
      [file],
      [finding("F-001", null), finding("F-002", { file: "src/other.ts", startLine: 1, endLine: 1 })],
    );

    expect(placed.elsewhere.map((f) => f.id)).toEqual(["F-001", "F-002"]);
  });

  it("knows a deleted file by its old path", () => {
    const deleted: FileDiffInfo = { ...file, new_path: null, status: "deleted", hunks: [] };

    const placed = placeFindings([deleted], [finding("F-001", at(3))]);

    expect(placed.offscreen.get("src/price.ts")?.map((f) => f.id)).toEqual(["F-001"]);
  });
});
