/** What `normalizeDocumentPath` answers: either the path to create, or why it cannot be one. */
export type DocumentPathResult =
  | { ok: true; relPath: string }
  | { ok: false; reason: DocumentPathError };

/**
 * Why a typed name is not a usable document path.
 *
 * A discriminated reason rather than a message, so the caller renders it through `translations.ts`
 * in the user's own language instead of the store inventing English prose.
 */
export type DocumentPathError = "empty" | "escapes" | "absolute" | "invalidChar";

/** Rejected outright: the printable characters a Windows file name cannot hold. */
const INVALID_CHARACTERS = /[<>:"|?*]/;

/**
 * Control characters, checked by code point rather than folded into the pattern above.
 *
 * A control-character range inside a character class is exactly what ESLint's `no-control-regex`
 * flags, and that rule is right often enough to be worth not silencing — one in a pattern is
 * usually a mistake. Here it is deliberate, since no file name holds one, so it says so in code.
 */
function hasControlCharacter(value: string): boolean {
  // `Array.from` walks code points, which is the point: a surrogate half is not a control character.
  return Array.from(value).some((character) => {
    const code = character.codePointAt(0)!;
    return code < 0x20 || code === 0x7f;
  });
}

/**
 * Turns what the user typed into the project-relative path of a new document.
 *
 * Three things happen here, and all three are the reason this is not inline in the modal:
 * - `extension` is appended when it is missing, so "orders" and "orders.dbml" name one file. The
 *   extension is what the backend's walk matches on, so a document saved without it would be
 *   invisible the moment the picker reloaded.
 * - Separators are normalised to `/`, because this path is half of a layout key and the same
 *   document typed as `db\orders` and `db/orders` has to be one row.
 * - Anything that could leave the project folder is refused *here*, not only at the boundary.
 *   `create_file` guards its own path, but a refusal arriving from the backend reaches the user as
 *   a raw error string; this one reaches them as a labelled field.
 *
 * The extension is a parameter because two tools now create documents this way — the schema
 * designer's `.dbml` and the diagram editor's `.mmd`. It is compared in lower case, so
 * "Orders.DBML" is not given a second extension.
 */
export function normalizeDocumentPath(input: string, extension: string): DocumentPathResult {
  const trimmed = input.trim();
  if (trimmed.length === 0) return { ok: false, reason: "empty" };
  if (INVALID_CHARACTERS.test(trimmed) || hasControlCharacter(trimmed)) {
    return { ok: false, reason: "invalidChar" };
  }

  const slashed = trimmed.replace(/\\/g, "/");

  // A drive letter (`C:/…`) is caught by the invalid-character check above, which rejects `:`.
  if (slashed.startsWith("/")) return { ok: false, reason: "absolute" };

  const segments = slashed.split("/").filter((segment) => segment.length > 0);
  if (segments.length === 0) return { ok: false, reason: "empty" };
  if (segments.some((segment) => segment === "." || segment === "..")) {
    return { ok: false, reason: "escapes" };
  }

  const last = segments[segments.length - 1]!;
  const named = last.toLowerCase().endsWith(extension) ? last : `${last}${extension}`;
  // A name that is nothing but the extension (".dbml") names no document.
  if (named.toLowerCase() === extension) return { ok: false, reason: "empty" };

  return { ok: true, relPath: [...segments.slice(0, -1), named].join("/") };
}

/** The file name a document path ends in, for titles and tabs. */
export function documentName(relPath: string): string {
  return relPath.split("/").pop() ?? relPath;
}

/** The name without its extension, for a heading that should not shout ".mmd". */
export function documentTitle(relPath: string, extension: string): string {
  const name = documentName(relPath);
  return name.toLowerCase().endsWith(extension) ? name.slice(0, -extension.length) : name;
}

/** The folder a document sits in, or `null` when it sits in the project root. */
export function documentFolder(relPath: string): string | null {
  const cut = relPath.lastIndexOf("/");
  return cut === -1 ? null : relPath.slice(0, cut);
}

/** A folder and the documents in it, as the picker shows them. */
export interface DocumentFolder {
  /** `null` for the project root, which is shown without a heading. */
  folder: string | null;
  /** Full project-relative paths — the value the picker hands back when one is chosen. */
  paths: string[];
}

/**
 * Groups a flat list of document paths by the folder they are in.
 *
 * Folders are how these documents are organised: creating `procesos/alta-cliente` already makes the
 * folder and puts the file in it, and the walk that finds them already recurses. What was missing
 * was showing it — a picker listing `procesos/alta-cliente.mmd` beside `checkout.mmd` as two equal
 * strings is a folder nobody can see they have.
 *
 * The root goes first and unheaded, because a project with no folders must look exactly as it did.
 * Everything else keeps the order it arrived in, which is the backend's sort, so the list does not
 * reshuffle between loads. The whole folder path is the heading (`a/b`, not `b`): a nested folder
 * indented under its parent is a tree, and a tree is what the Editor module is for.
 */
export function groupByFolder(paths: readonly string[]): DocumentFolder[] {
  const root: string[] = [];
  const folders = new Map<string, string[]>();

  for (const path of paths) {
    const folder = documentFolder(path);
    if (folder === null) {
      root.push(path);
      continue;
    }
    const existing = folders.get(folder);
    if (existing === undefined) folders.set(folder, [path]);
    else existing.push(path);
  }

  const grouped: DocumentFolder[] = root.length > 0 ? [{ folder: null, paths: root }] : [];
  for (const [folder, inIt] of folders) grouped.push({ folder, paths: inIt });
  return grouped;
}

/**
 * The folders the picker never reads: the names the backend's walk prunes on its way down
 * (`DIAG-002`). A document made in one, or moved into one, is written and then never listed again
 * — so a destination that passes through one is refused before anything is written (`DIAG-021`).
 *
 * A copy of `prunedDirectories` in `backend/shared/docwalk/docwalk.go`, which is the list that
 * decides; `prune_internal_test.go` beside it fails when the two differ. Compared as written, the
 * way the walk compares them: `Build` is not `build`.
 */
export const UNLISTED_FOLDERS: readonly string[] = [
  ".git",
  "node_modules",
  "bin",
  "obj",
  "dist",
  "build",
  "out",
  "target",
  ".venv",
  "venv",
  "__pycache__",
  "vendor",
  ".next",
  ".nuxt",
  ".svelte-kit",
  ".gradle",
  ".idea",
  ".vs",
  "Pods",
  "DerivedData",
];

/** The first folder along a project-relative folder path that the picker never reads, or `null`. */
export function unlistedFolder(folder: string): string | null {
  return folder.split("/").find((segment) => UNLISTED_FOLDERS.includes(segment)) ?? null;
}

/** Why a folder cannot hold a document: a name's refusals, and a folder the picker never reads. */
export type FolderError = DocumentPathError | "unlisted";

/** What `normalizeFolder` answers: the folder to create a document in, or why it cannot be one. */
export type FolderResult = { ok: true; folder: string } | { ok: false; reason: FolderError };

/**
 * Turns what the user typed as a destination into a project-relative folder, `""` being the
 * project's root (DIAG-021).
 *
 * The same refusals as a document's name, for the same reason: a folder that leaves the project is
 * refused here, as a labelled field, before the backend refuses it as a raw error. A folder that
 * does not exist is not refused — creating the document creates it. One the picker never reads is:
 * nothing else would say why the document just made is nowhere to be found.
 */
export function normalizeFolder(input: string): FolderResult {
  const trimmed = input.trim();
  if (INVALID_CHARACTERS.test(trimmed) || hasControlCharacter(trimmed)) {
    return { ok: false, reason: "invalidChar" };
  }
  const slashed = trimmed.replace(/\\/g, "/");
  if (slashed.startsWith("/")) return { ok: false, reason: "absolute" };

  const segments = slashed.split("/").filter((segment) => segment.length > 0 && segment !== ".");
  if (segments.some((segment) => segment === "..")) return { ok: false, reason: "escapes" };
  const folder = segments.join("/");
  if (unlistedFolder(folder) !== null) return { ok: false, reason: "unlisted" };
  return { ok: true, folder };
}

/** A document's path from the folder it goes in and its name; the root is `""`. */
export function inFolder(folder: string, name: string): string {
  return folder === "" ? name : `${folder}/${name}`;
}

/**
 * The project-relative folder an absolute path is — what a native folder dialog answers — or
 * `null` when it is not inside the project. The project's own folder is `""`.
 *
 * Compared component-wise: `/repo-backup` starts with `/repo` as text and is another folder.
 * Separators are normalised first, since Windows answers `\` and the project's root may be stored
 * with either.
 */
export function relativeFolder(rootPath: string, absolute: string): string | null {
  const clean = (path: string) => path.replace(/\\/g, "/").replace(/\/+$/, "");
  const root = clean(rootPath);
  const target = clean(absolute);
  if (target === root) return "";
  return target.startsWith(`${root}/`) ? target.slice(root.length + 1) : null;
}

/**
 * The folders a destination field offers: the ones that already hold a document and any the caller
 * adds, each once, in alphabetical order. The root is not one of them — it is the empty field.
 */
export function knownFolders(paths: readonly string[], extra: readonly string[] = []): string[] {
  const folders = new Set<string>(extra.filter((folder) => folder !== ""));
  for (const path of paths) {
    const folder = documentFolder(path);
    if (folder !== null) folders.add(folder);
  }
  return [...folders].sort((a, b) => a.localeCompare(b));
}
