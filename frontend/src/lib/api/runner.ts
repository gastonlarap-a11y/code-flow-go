import type { ApiFolder, ApiProtocol, ApiRequestRow } from "../../types/api";

// The collection runner's pure half: which requests a run covers, in what order, and the data
// file that feeds its iterations. `components/api/RunnerModal.tsx` is the half that sends them.

/** A socket or gRPC request has no meaning in a batch run — there is nothing to assert on. */
const RUNNABLE: readonly ApiProtocol[] = ["http", "graphql"];

/**
 * Requests directly under a node come before its subfolders' contents. Folders and requests carry
 * independent `sort_order` sequences within the same parent, so there is no single truth to
 * interleave them by; this order at least keeps a collection's root-level setup requests (log in,
 * seed) ahead of everything nested, and the list is drag-reorderable regardless.
 */
export function flattenRequests(
  folders: ApiFolder[],
  requests: ApiRequestRow[],
  collectionId: string,
  rootFolderId: string | null,
): ApiRequestRow[] {
  const out: ApiRequestRow[] = [];
  const seen = new Set<string>();

  const visit = (parentId: string | null) => {
    out.push(
      ...requests
        .filter(
          (r) =>
            r.collection_id === collectionId &&
            r.folder_id === parentId &&
            RUNNABLE.includes(r.protocol),
        )
        .sort((a, b) => a.sort_order - b.sort_order),
    );
    for (const folder of folders
      .filter((f) => f.collection_id === collectionId && f.parent_id === parentId)
      .sort((a, b) => a.sort_order - b.sort_order)) {
      if (seen.has(folder.id)) continue;
      seen.add(folder.id);
      visit(folder.id);
    }
  };

  visit(rootFolderId);
  return out;
}

/** `previous` minus the ids no longer offered, then the new ones in tree order; the same array
 * when nothing changed, so an unrelated reload does not re-render the list. */
export function reconcileOrder(previous: string[], candidates: readonly { id: string }[]): string[] {
  const known = new Set(candidates.map((row) => row.id));
  const kept = previous.filter((id) => known.has(id));
  const added = candidates.filter((row) => !kept.includes(row.id)).map((row) => row.id);
  return added.length === 0 && kept.length === previous.length ? previous : [...kept, ...added];
}

// ---------------------------------------------------------------------------
// Data files
// ---------------------------------------------------------------------------

/** What the file picker offers for a data file. */
export const DATA_EXTENSIONS = ["csv", "json", "tsv", "txt"];

/**
 * RFC 4180 CSV: double quotes escape delimiters, `""` is a literal quote, and a quoted field may
 * span newlines. `split(",")` corrupts every export that contains an address or a JSON column, so
 * this walks the text one character at a time instead.
 */
export function parseCsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = "";
  let quoted = false;
  let i = 0;

  while (i < text.length) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i += 2;
          continue;
        }
        quoted = false;
        i += 1;
        continue;
      }
      // A CRLF inside a quoted field becomes a plain newline, so the value matches what a
      // spreadsheet shows rather than carrying a stray carriage return into the request.
      if (ch === "\r" && text[i + 1] === "\n") {
        i += 1;
        continue;
      }
      field += ch;
      i += 1;
      continue;
    }
    if (ch === '"') {
      quoted = true;
      i += 1;
      continue;
    }
    if (ch === ",") {
      row.push(field);
      field = "";
      i += 1;
      continue;
    }
    if (ch === "\r") {
      i += 1;
      continue;
    }
    if (ch === "\n") {
      row.push(field);
      rows.push(row);
      row = [];
      field = "";
      i += 1;
      continue;
    }
    field += ch;
    i += 1;
  }
  // A file that doesn't end in a newline still has one last field and one last row.
  if (field !== "" || row.length > 0) {
    row.push(field);
    rows.push(row);
  }
  return rows;
}

function jsonRows(parsed: unknown): Record<string, string>[] {
  const list = Array.isArray(parsed) ? parsed : [parsed];
  return list.map((entry) => {
    const row: Record<string, string> = {};
    if (entry !== null && typeof entry === "object") {
      for (const [key, value] of Object.entries(entry as Record<string, unknown>)) {
        row[key] =
          typeof value === "string"
            ? value
            : value === null || value === undefined
              ? ""
              : JSON.stringify(value);
      }
    }
    return row;
  });
}

function csvRows(text: string): Record<string, string>[] {
  const table = parseCsv(text);
  if (table.length === 0) return [];
  const headers = table[0]!.map((header) => header.trim());
  return table
    .slice(1)
    .filter((cells) => cells.some((cell) => cell.trim() !== ""))
    .map((cells) => {
      const row: Record<string, string> = {};
      headers.forEach((header, index) => {
        if (header) row[header] = cells[index] ?? "";
      });
      return row;
    });
}

/** One record per iteration, keyed by column (CSV) or property (JSON). Throws on malformed JSON;
 * the caller reports it. */
export function parseDataFile(text: string, path: string): Record<string, string>[] {
  const trimmed = text.trim();
  const looksJson = /\.json$/i.test(path) || trimmed.startsWith("[") || trimmed.startsWith("{");
  if (looksJson) return jsonRows(JSON.parse(trimmed));
  return csvRows(text);
}
