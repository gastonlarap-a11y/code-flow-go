import { emptyKeyValue } from "../../types/api";
import type {
  ApiCollection,
  ApiFolder,
  ApiResponse,
  ConsoleLine,
  KeyValue,
  ResolvedRequest,
  TestResult,
} from "../../types/api";

// The request editor's pure half: keeping the URL and its tables in step, naming where a request
// lives, and shaping the responses it records. `components/api/RequestBuilder.tsx` is the half that
// owns the draft and calls these from the handler that made each edit.

/** How much of a body the history snapshot keeps. */
const HISTORY_BODY_LIMIT = 200_000;

/** A local id for a row, a cookie, a history entry or a send — unique within this session. */
export function newId(prefix: string): string {
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

// ---------------------------------------------------------------------------
// URL ↔ table
// ---------------------------------------------------------------------------

function splitUrl(url: string): { base: string; query: string; fragment: string } {
  const hashAt = url.indexOf("#");
  const fragment = hashAt < 0 ? "" : url.slice(hashAt);
  const head = hashAt < 0 ? url : url.slice(0, hashAt);
  const queryAt = head.indexOf("?");
  return {
    base: queryAt < 0 ? head : head.slice(0, queryAt),
    query: queryAt < 0 ? "" : head.slice(queryAt + 1),
    fragment,
  };
}

/** Left exactly as typed — `resolveRequest` is what decides whether to percent-encode, per the
 *  request's `encodeUrl` setting, and decoding here would mean doing it twice. */
function parseQuery(query: string): [string, string][] {
  if (query === "") return [];
  return query
    .split("&")
    .filter((piece) => piece !== "")
    .map((piece): [string, string] => {
      const eq = piece.indexOf("=");
      return eq < 0 ? [piece, ""] : [piece.slice(0, eq), piece.slice(eq + 1)];
    });
}

/**
 * Rebuilds the params table from the query string the user just typed.
 *
 * Enabled rows are matched to query pairs by position, so editing a key in the URL keeps that
 * row's description and id instead of replacing it with a stranger. Disabled rows have no
 * counterpart in the URL at all and are put back at the index they held, so unchecking a row
 * doesn't make it leap to the bottom of the table on the next keystroke.
 */
export function syncParamsFromUrl(url: string, existing: KeyValue[]): KeyValue[] {
  const pairs = parseQuery(splitUrl(url).query);
  const held = existing
    .map((row, index) => ({ row, index }))
    .filter((entry) => !entry.row.enabled);
  const pool = existing.filter((row) => row.enabled);
  const rows = pairs.map(([key, value], index) => {
    const previous = pool[index];
    return previous
      ? { ...previous, key, value }
      : { ...emptyKeyValue(newId("kv")), key, value };
  });
  for (const { row, index } of held) rows.splice(Math.min(index, rows.length), 0, row);
  return rows;
}

/** The URL with its query string rewritten from the enabled, named rows; the fragment is kept. */
export function applyParamsToUrl(url: string, rows: KeyValue[]): string {
  const { base, fragment } = splitUrl(url);
  const query = rows
    .filter((row) => row.enabled && row.key !== "")
    .map((row) => `${row.key}=${row.value}`)
    .join("&");
  return query === "" ? base + fragment : `${base}?${query}${fragment}`;
}

/** The same pattern and the same region `send.ts` substitutes over, so the table lists exactly
 *  what will be replaced — and `:8080` never matches, because a name can't start with a digit. */
const PATH_VAR = /:([A-Za-z_][A-Za-z0-9_-]*)/g;

/** One row per distinct `:name` in the URL, in order, keeping the value of a row already there. */
export function syncPathVarsFromUrl(url: string, existing: KeyValue[]): KeyValue[] {
  const schemeEnd = url.indexOf("://");
  const tail = schemeEnd < 0 ? url : url.slice(schemeEnd + 3);
  const names: string[] = [];
  for (const match of tail.matchAll(PATH_VAR)) {
    const name = match[1];
    if (name !== undefined && !names.includes(name)) names.push(name);
  }
  if (names.length === 0 && existing.length === 0) return existing;
  return names.map((name) => {
    const previous = existing.find((row) => row.key === name);
    return previous ?? { ...emptyKeyValue(newId("kv")), key: name };
  });
}

// ---------------------------------------------------------------------------
// Tree lookups
// ---------------------------------------------------------------------------

/** Collection, then each folder down to the request's own — the trail shown above the URL bar. */
export function breadcrumbFor(
  collections: ApiCollection[],
  folders: ApiFolder[],
  collectionId: string | null,
  folderId: string | null,
): string[] {
  const parts: string[] = [];
  const seen = new Set<string>();
  let current = folderId;
  while (current !== null && !seen.has(current)) {
    seen.add(current);
    const folder = folders.find((item) => item.id === current);
    if (!folder) break;
    parts.unshift(folder.name);
    current = folder.parent_id;
  }
  const collection = collections.find((item) => item.id === collectionId);
  if (collection) parts.unshift(collection.name);
  return parts;
}

/** Every folder of one collection, flattened with a `parent / child` label. */
export function folderOptions(folders: ApiFolder[], collectionId: string): { value: string; label: string }[] {
  const out: { value: string; label: string }[] = [];
  const walk = (parent: string | null, prefix: string) => {
    const children = folders
      .filter((folder) => folder.collection_id === collectionId && folder.parent_id === parent)
      .sort((a, b) => a.sort_order - b.sort_order);
    for (const folder of children) {
      const label = prefix + folder.name;
      out.push({ value: folder.id, label });
      walk(folder.id, `${label} / `);
    }
  };
  walk(null, "");
  return out;
}

// ---------------------------------------------------------------------------
// Responses
// ---------------------------------------------------------------------------

/** The response recorded for a send that never got one: status 0, the message as its error. */
export function failureResponse(
  message: string,
  request: ResolvedRequest | null,
  durationMs: number,
  tests: TestResult[],
  consoleLines: ConsoleLine[],
): ApiResponse {
  return {
    status: 0,
    status_text: "",
    http_version: "",
    headers: [],
    body_text: "",
    body_base64: null,
    size_bytes: 0,
    duration_ms: durationMs,
    timings: {
      dns_ms: -1,
      connect_ms: -1,
      tls_ms: -1,
      first_byte_ms: -1,
      download_ms: -1,
      total_ms: durationMs,
    },
    redirects: [],
    set_cookies: [],
    sent: {
      method: request?.method ?? "",
      url: request?.url ?? "",
      headers: request?.headers ?? [],
      body_preview: "",
    },
    tests,
    consoleLines,
    visualizer: null,
    error: message,
  };
}

/** History exists to replay a request, not to archive its payload — a 50 MB body in every
 *  snapshot would turn `codeflow.db` into a log file. */
export function forHistory(response: ApiResponse): ApiResponse {
  return {
    ...response,
    body_text: response.body_text.slice(0, HISTORY_BODY_LIMIT),
    body_base64: null,
  };
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** The file name "Save response" suggests: the URL's last path segment, else a generic one. */
export function downloadNameFor(url: string): string {
  try {
    const last = new URL(url).pathname.split("/").filter(Boolean).pop();
    if (last) return last;
  } catch {
    // A URL still holding unresolved variables doesn't parse; the generic name is the point.
  }
  return "response.txt";
}
