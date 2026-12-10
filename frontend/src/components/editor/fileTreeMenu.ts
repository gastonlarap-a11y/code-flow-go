import {
  AppWindow,
  ClipboardCopy,
  Code2,
  FilePlus,
  FileText,
  FolderOpen,
  FolderPlus,
  Pencil,
  SquareTerminal,
  Trash2,
} from "lucide-react";
import type { MenuItem } from "../common/ContextMenu";
import type { TranslationKey } from "../../lib/i18n/translations";
import { openInDefaultApp, openInVsCode, revealPath } from "../../lib/ipc/commands";
import { copyText } from "../../lib/ui/useCopy";
import { pushErrorToast } from "../../state/toastStore";
import { useTerminalStore } from "../../state/terminalStore";
import { useWorkspaceStore } from "../../state/workspaceStore";

/** What the explorer's menu was opened on: an entry, or the tree's empty space (the repository). */
export interface MenuTarget {
  path: string;
  isDir: boolean;
}

/** The explorer's own steps, which change the tree and so stay with it. */
export interface TreeMenuActions {
  open: (path: string) => void;
  newEntry: (parent: string, kind: "file" | "dir") => void;
  rename: (path: string) => void;
  trash: (target: MenuTarget) => void;
}

/** Repo-relative path of the directory holding `path` ("" for a top-level entry). */
export function parentOf(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? "" : path.slice(0, i);
}

/** An entry's absolute path, written with the repository's own separator. */
export function absolutePath(repoPath: string, relPath: string): string {
  if (!relPath) return repoPath;
  const sep = repoPath.includes("\\") && !repoPath.includes("/") ? "\\" : "/";
  const base = repoPath.endsWith(sep) ? repoPath.slice(0, -sep.length) : repoPath;
  return `${base}${sep}${relPath.split("/").join(sep)}`;
}

const failed = (e: unknown) => pushErrorToast(String(e));

/**
 * The explorer's context menu (FILE-020..022): what a file, a folder or the repository itself can
 * be asked for. A new entry lands inside a folder and beside a file, as the header's buttons do.
 */
export function explorerMenuItems(
  target: MenuTarget,
  repoPath: string,
  t: (key: TranslationKey) => string,
  actions: TreeMenuActions,
): MenuItem[] {
  const root = target.path === "";
  const folder = target.isDir ? target.path : parentOf(target.path);
  const absolute = absolutePath(repoPath, target.path);
  const openTerminalIn = (cwd: string) => {
    const projectId = useWorkspaceStore.getState().activeProject()?.id;
    if (!projectId) return;
    void useTerminalStore.getState().openNew(projectId, cwd).catch(failed);
  };

  const items: MenuItem[] = [];
  if (!target.isDir) {
    items.push(
      { label: t("editor.menu.open"), icon: FileText, onClick: () => actions.open(target.path) },
      { label: t("editor.menu.openDefault"), icon: AppWindow, onClick: () => void openInDefaultApp(repoPath, target.path).catch(failed) },
    );
  }
  items.push(
    { label: t("editor.newFile"), icon: FilePlus, onClick: () => actions.newEntry(folder, "file"), separated: items.length > 0 },
    { label: t("editor.newFolder"), icon: FolderPlus, onClick: () => actions.newEntry(folder, "dir") },
    { label: t("editor.menu.reveal"), icon: FolderOpen, onClick: () => void revealPath(repoPath, target.path).catch(failed), separated: true },
    { label: t("editor.menu.terminal"), icon: SquareTerminal, onClick: () => openTerminalIn(absolutePath(repoPath, folder)) },
    { label: t("editor.menu.vscode"), icon: Code2, onClick: () => void openInVsCode(absolute).catch(failed) },
    { label: t("editor.menu.copyPath"), icon: ClipboardCopy, onClick: () => void copyText(absolute).catch(failed), separated: true },
  );
  if (!root) {
    items.push(
      { label: t("editor.menu.copyRelativePath"), icon: ClipboardCopy, onClick: () => void copyText(target.path).catch(failed) },
      { label: t("editor.menu.rename"), icon: Pencil, onClick: () => actions.rename(target.path), separated: true },
      { label: t("editor.menu.trash"), icon: Trash2, onClick: () => actions.trash(target), danger: true },
    );
  }
  return items;
}
