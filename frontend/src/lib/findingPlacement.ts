import type { FileDiffInfo } from "../types/domain";
import type { AnalysisFinding } from "./parseAnalysis";

/** Where a review's findings go in the diff it judged (REVIEW-049). */
export interface FindingPlacement {
  /** `file → new-side line → the findings written under that line`. */
  inline: Map<string, Map<number, AnalysisFinding[]>>;
  /** Findings in a file the diff shows, on lines it does not: listed under the file's header. */
  offscreen: Map<string, AnalysisFinding[]>;
  /** Findings with no location, or in a file the diff does not include. */
  elsewhere: AnalysisFinding[];
}

/** The path a diff file is known by: its new side, or the old one for a deletion. */
export function diffFilePath(file: FileDiffInfo): string {
  return file.new_path ?? file.old_path ?? "";
}

/**
 * Puts each finding under the last line of its range that the diff shows.
 *
 * The last line and not the first, so the note reads after the code it is about, the way a review
 * comment does. A range the diff shows only part of still gets its note, on the nearest shown line
 * inside it; a range it shows none of is not moved somewhere it does not belong — it is listed
 * under the file instead, with its line numbers.
 */
export function placeFindings(files: FileDiffInfo[], findings: AnalysisFinding[]): FindingPlacement {
  const shown = new Map<string, Set<number>>();
  for (const file of files) {
    const lines = new Set<number>();
    for (const hunk of file.hunks) {
      for (const line of hunk.lines) {
        if (line.new_lineno !== null) lines.add(line.new_lineno);
      }
    }
    shown.set(diffFilePath(file), lines);
  }

  const placement: FindingPlacement = { inline: new Map(), offscreen: new Map(), elsewhere: [] };
  for (const finding of findings) {
    const lines = finding.location ? shown.get(finding.location.file) : undefined;
    if (!finding.location || !lines) {
      placement.elsewhere.push(finding);
      continue;
    }
    const { file, startLine, endLine } = finding.location;

    let anchor: number | null = null;
    for (let line = endLine; line >= startLine; line--) {
      if (lines.has(line)) {
        anchor = line;
        break;
      }
    }
    if (anchor === null) {
      placement.offscreen.set(file, [...(placement.offscreen.get(file) ?? []), finding]);
      continue;
    }
    const byLine = placement.inline.get(file) ?? new Map<number, AnalysisFinding[]>();
    byLine.set(anchor, [...(byLine.get(anchor) ?? []), finding]);
    placement.inline.set(file, byLine);
  }
  return placement;
}
