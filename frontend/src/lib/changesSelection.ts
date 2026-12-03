import type { FileStatusEntry } from "../types/domain";
import type { FileTreeDir, FileTreeNode } from "./buildFileTree";

// The Changes panel's multi-selection and folder actions, kept pure so the rules are tested apart
// from the panel: what a click with which modifier selects, which files a folder stands for, and
// which real paths git is handed for them.

/** Which list a selection lives in. A selection never spans both: staging and unstaging at once is
 *  not an action anybody means. */
export type ChangesSection = "staged" | "unstaged";

export interface ChangesSelection {
  section: ChangesSection;
  /** Display paths, in the order they were picked. */
  paths: readonly string[];
  /** Where a Shift-click range starts from: the last plain or toggling click. */
  anchor: string;
  /** The file whose diff is shown — the last one clicked, or the last left after a toggle. */
  focus: string;
}

/** Shift extends a range; ⌘ on macOS (Ctrl elsewhere) adds or removes one file. */
export interface ClickModifiers {
  range: boolean;
  toggle: boolean;
}

/** The modifiers of a click, read the platform's way: ⌘ toggles on macOS, where Ctrl-click is a
 *  right-click; Ctrl toggles everywhere else. */
export function clickModifiers(
  event: { shiftKey: boolean; metaKey: boolean; ctrlKey: boolean },
  mac: boolean,
): ClickModifiers {
  return { range: event.shiftKey, toggle: mac ? event.metaKey : event.ctrlKey };
}

/** How `backend/git/status.go` writes a rename for display. */
const RENAME_ARROW = " → ";

/**
 * The real paths behind one row: a rename's display string "old → new" is both sides, because
 * staging only the new name records an add and leaves the old one as a deletion.
 */
export function pathspecsOf(displayPath: string): string[] {
  const arrow = displayPath.indexOf(RENAME_ARROW);
  if (arrow < 0) return [displayPath];
  return [displayPath.slice(0, arrow), displayPath.slice(arrow + RENAME_ARROW.length)];
}

/** Every real path behind a set of rows, each once. */
export function pathspecsOfAll(displayPaths: readonly string[]): string[] {
  return [...new Set(displayPaths.flatMap(pathspecsOf))];
}

/** Every file a folder row stands for, at any depth. */
export function filesUnder(dir: FileTreeDir): FileStatusEntry[] {
  const files: FileStatusEntry[] = [];
  const walk = (nodes: readonly FileTreeNode[]) => {
    for (const node of nodes) {
      if (node.type === "file") files.push(node.entry);
      else walk(node.children);
    }
  };
  walk(dir.children);
  return files;
}

/**
 * The files in the order the tree shows them, skipping what a collapsed folder hides — the order a
 * Shift-click range runs in. A range that reached into a closed folder would select files the user
 * cannot see.
 */
export function visibleFileOrder(tree: readonly FileTreeNode[], collapsed: ReadonlySet<string>): string[] {
  const order: string[] = [];
  const walk = (nodes: readonly FileTreeNode[]) => {
    for (const node of nodes) {
      if (node.type === "file") order.push(node.entry.path);
      else if (!collapsed.has(node.path)) walk(node.children);
    }
  };
  walk(tree);
  return order;
}

/**
 * The selection after one click on `path` in `section`.
 *
 * A click in the other section starts over whatever the modifiers say. A range whose anchor has
 * scrolled out of `order` (staged meanwhile, or hidden in a folder) falls back to a plain click.
 */
export function nextSelection(
  current: ChangesSelection | null,
  section: ChangesSection,
  path: string,
  modifiers: ClickModifiers,
  order: readonly string[],
): ChangesSelection | null {
  const single: ChangesSelection = { section, paths: [path], anchor: path, focus: path };
  if (!current || current.section !== section) return single;

  if (modifiers.range) {
    const from = order.indexOf(current.anchor);
    const to = order.indexOf(path);
    if (from < 0 || to < 0) return single;
    const [start, end] = from <= to ? [from, to] : [to, from];
    return { section, paths: order.slice(start, end + 1), anchor: current.anchor, focus: path };
  }

  if (modifiers.toggle) {
    if (!current.paths.includes(path)) {
      return { section, paths: [...current.paths, path], anchor: path, focus: path };
    }
    const paths = current.paths.filter((p) => p !== path);
    const last = paths[paths.length - 1];
    if (last === undefined) return null;
    return { section, paths, anchor: last, focus: current.focus === path ? last : current.focus };
  }

  return single;
}

/**
 * The selection limited to the files its section still lists. Staging the selected files moves
 * them to the other list, and the selection goes with them rather than pointing at rows that are
 * gone. Derived on every render, never stored back: there is no frame where it is stale.
 */
export function prunedSelection(
  selection: ChangesSelection | null,
  listed: ReadonlySet<string>,
): ChangesSelection | null {
  if (!selection) return null;
  const paths = selection.paths.filter((p) => listed.has(p));
  if (paths.length === selection.paths.length) return selection;
  const last = paths[paths.length - 1];
  if (last === undefined) return null;
  return {
    ...selection,
    paths,
    anchor: paths.includes(selection.anchor) ? selection.anchor : last,
    focus: paths.includes(selection.focus) ? selection.focus : last,
  };
}
