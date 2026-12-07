import { buildFileTree, type FileTreeNode } from "./buildFileTree";
import type { FileDiffInfo } from "../types/domain";

/** The path a changed file is known by: where it is now, or where it was when it is gone. */
export const changedPath = (file: FileDiffInfo): string => file.new_path ?? file.old_path ?? "";

/** A diff's files as the folder tree the Changes tab draws (`buildFileTree`). */
export function changedTree(files: readonly FileDiffInfo[]): FileTreeNode[] {
  return buildFileTree(files.map((file) => ({ path: changedPath(file), status: file.status })));
}

/** The paths of a tree's files in the order they are drawn, folders before files at each level. */
export function filesInOrder(tree: readonly FileTreeNode[]): string[] {
  return tree.flatMap((node) => (node.type === "file" ? [node.entry.path] : filesInOrder(node.children)));
}

/**
 * The file whose diff is shown: the one picked while the diff still has it, else the first one
 * drawn. A diff read again after the agent went on may have lost the file that was open.
 */
export function shownFile(files: readonly FileDiffInfo[], tree: readonly FileTreeNode[], picked: string | null): FileDiffInfo | null {
  const byPath = (path: string | undefined) => (path === undefined ? undefined : files.find((file) => changedPath(file) === path));
  return byPath(picked ?? undefined) ?? byPath(filesInOrder(tree)[0]) ?? null;
}

/** Lines added and removed across a file's hunks. */
export function lineCounts(file: FileDiffInfo): { added: number; removed: number } {
  let added = 0;
  let removed = 0;
  for (const hunk of file.hunks) {
    for (const line of hunk.lines) {
      if (line.origin === "+") added += 1;
      else if (line.origin === "-") removed += 1;
    }
  }
  return { added, removed };
}
