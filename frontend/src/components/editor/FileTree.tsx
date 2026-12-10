import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { flattenFileTree } from "../../lib/fileTreeFlatten";
import {
  ChevronDown,
  ChevronRight,
  ChevronsDownUp,
  FilePlus,
  Folder,
  FolderPlus,
  RefreshCw,
} from "lucide-react";
import { IconButton } from "../common/IconButton";
import { Tooltip } from "../common/Tooltip";
import { createDir, createFile, listDir, movePath, renamePath, trashPath } from "../../lib/ipc/commands";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { explorerMenuItems, type MenuTarget } from "./fileTreeMenu";
import { confirmAction } from "../../state/confirmStore";
import { SkeletonRows } from "../common/Skeleton";
import type { FileEntry } from "../../types/domain";
import { fileStatusColor, fileStatusLabelKey } from "../../lib/fileStatus";
import { fileIconFor } from "../../lib/fileIcon";
import { useRepoStore } from "../../state/repoStore";
import { DragGhost } from "../common/DragGhost";
import { VirtualizedTree } from "../common/VirtualizedTree";
import { useTreeVirtualizer } from "../../lib/useTreeVirtualizer";
import { treeIndent } from "../../lib/ui/treeIndent";
import { DRAG_THRESHOLD, setDragCursor } from "../../lib/pointerDrag";
import { useRowHoverStore } from "../../state/rowHoverStore";
import { canDropInto, useTreeDragStore, type TreeDrag } from "../../state/treeDragStore";
import { pushErrorToast } from "../../state/toastStore";
import { useT } from "../../state/languageStore";

/** Repo-relative path of the directory holding `path` ("" for a top-level entry). */
function parentDir(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? "" : path.slice(0, i);
}

type DraftKind = "file" | "dir";

/** An in-progress "new file"/"new folder" entry: the inline input VS Code shows inside the
 * target directory, rather than a modal. */
interface Draft {
  parent: string;
  kind: DraftKind;
}

function DraftRow({
  kind,
  depth,
  onSubmit,
  onCancel,
}: {
  kind: DraftKind;
  depth: number;
  onSubmit: (name: string) => void;
  onCancel: () => void;
}) {
  const t = useT();
  const [name, setName] = useState("");
  const { Icon: FileIcon, color } = fileIconFor(name || "file.txt");

  return (
    <div
      style={{ paddingLeft: treeIndent(depth) }}
      className="flex items-center gap-1.5 py-0.5 pr-2 text-body"
    >
      <span className="w-3 shrink-0" />
      {kind === "dir" ? (
        <Folder size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
      ) : (
        <FileIcon size={13} className="shrink-0" style={{ color }} />
      )}
      <input
        autoFocus
        value={name}
        placeholder={t(kind === "dir" ? "editor.newFolderPlaceholder" : "editor.newFilePlaceholder")}
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onSubmit(name);
          } else if (e.key === "Escape") {
            e.preventDefault();
            onCancel();
          }
        }}
        // Clicking away abandons the entry rather than committing it — a half-typed name
        // losing focus shouldn't leave a stray file behind.
        onBlur={onCancel}
        className="min-w-0 flex-1 rounded-sm border border-[var(--cf-accent)] bg-[var(--cf-bg)] px-1 py-0 text-body text-[var(--cf-text)] outline-none"
      />
    </div>
  );
}

/** A row being renamed in place (FILE-020): the name preselected up to its extension, as VS Code does. */
function RenameRow({
  entry,
  depth,
  onSubmit,
  onCancel,
}: {
  entry: FileEntry;
  depth: number;
  onSubmit: (name: string) => void;
  onCancel: () => void;
}) {
  const t = useT();
  const [name, setName] = useState(entry.name);
  const { Icon: FileIcon, color } = fileIconFor(name || entry.name);
  return (
    <div style={{ paddingLeft: treeIndent(depth) }} className="flex items-center gap-1.5 py-0.5 pr-2 text-body">
      <span className="w-3 shrink-0" />
      {entry.is_dir ? (
        <Folder size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
      ) : (
        <FileIcon size={13} className="shrink-0" style={{ color }} />
      )}
      <input
        autoFocus
        value={name}
        aria-label={t("editor.renamePlaceholder")}
        placeholder={t("editor.renamePlaceholder")}
        onFocus={(e) => {
          const dot = entry.is_dir ? -1 : entry.name.lastIndexOf(".");
          e.currentTarget.setSelectionRange(0, dot > 0 ? dot : entry.name.length);
        }}
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onSubmit(name);
          } else if (e.key === "Escape") {
            e.preventDefault();
            onCancel();
          }
        }}
        // As with a new entry, clicking away abandons the rename rather than committing it.
        onBlur={onCancel}
        className="min-w-0 flex-1 rounded-sm border border-[var(--cf-accent)] bg-[var(--cf-bg)] px-1 py-0 text-body text-[var(--cf-text)] outline-none"
      />
    </div>
  );
}

function TreeNode({
  entry,
  depth,
  selectedPath,
  focusedDir,
  expanded,
  onToggleDir,
  onSelectFile,
  onOpenFile,
  onBeginDrag,
  suppressClick,
  changedPaths,
  onMenu,
}: {
  entry: FileEntry;
  depth: number;
  selectedPath: string | null;
  /** The clicked directory, when the last click landed on one — null while a file holds the
   * selection, so only ever one row reads as selected. */
  focusedDir: string | null;
  expanded: Set<string>;
  onToggleDir: (path: string) => void;
  onSelectFile: (path: string) => void;
  onOpenFile?: ((path: string) => void) | undefined;
  /** Arms a possible move — the row only becomes a drag once the pointer travels far enough. */
  onBeginDrag: (e: React.PointerEvent<HTMLElement>, entry: FileEntry) => void;
  /** True once, right after a drag, so the trailing click doesn't also select the row. */
  suppressClick: () => boolean;
  changedPaths: Map<string, string>;
  /** Opens the explorer's menu on this row, at a point on screen (FILE-020..022). */
  onMenu: (entry: FileEntry, x: number, y: number) => void;
}) {
  const t = useT();
  const isExpanded = entry.is_dir && expanded.has(entry.path);

  const drag = useTreeDragStore((s) => s.drag);
  const overDir = useTreeDragStore((s) => s.overDir);
  const isDragging = drag?.path === entry.path;
  const isDropTarget = entry.is_dir && overDir === entry.path;
  // Only this row and the one being left re-render when the pointer moves between them, which is
  // what makes tracking hover in state affordable on a tree this size.
  const hoverKey = `tree:${entry.path}`;
  const isHovered = useRowHoverStore((s) => s.key === hoverKey);

  const isSelected = entry.is_dir ? focusedDir === entry.path : selectedPath === entry.path;
  const ownStatus = changedPaths.get(entry.path);
  // A directory doesn't have its own git status, but VS Code-style explorers still color
  // it when something inside changed — cheap to check since we already have every
  // changed path in hand, no need to have fetched this directory's children yet.
  const hasChangedDescendant =
    entry.is_dir && !ownStatus && [...changedPaths.keys()].some((p) => p.startsWith(`${entry.path}/`));
  const status = ownStatus ?? (hasChangedDescendant ? "modified" : undefined);
  const color = status ? fileStatusColor(status) : undefined;
  const { Icon: FileIcon, color: iconColor } = fileIconFor(entry.path);

  return (
    <button
        data-cf-treepath={entry.path}
        data-cf-treedir={entry.is_dir ? "1" : "0"}
        onPointerDown={(e) => onBeginDrag(e, entry)}
        onPointerEnter={() => useRowHoverStore.getState().enter(hoverKey)}
        onPointerLeave={() => useRowHoverStore.getState().leave(hoverKey)}
        // See the same call in `EditorTabs`: stops the press from starting a text selection,
        // while leaving click and double-click intact.
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => {
          // A drag ends with a click on the row it started from; the tree must not also treat
          // that as a selection.
          if (suppressClick()) return;
          if (entry.is_dir) onToggleDir(entry.path);
          else onSelectFile(entry.path);
        }}
        onDoubleClick={() => !entry.is_dir && onOpenFile?.(entry.path)}
        onContextMenu={(e) => {
          e.preventDefault();
          e.stopPropagation();
          onMenu(entry, e.clientX, e.clientY);
        }}
        // The keyboard's way to the same menu: the Menu key, or Shift+F10.
        onKeyDown={(e) => {
          if (e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
            e.preventDefault();
            const rect = e.currentTarget.getBoundingClientRect();
            onMenu(entry, rect.left + 24, rect.bottom);
          }
        }}
        style={{ paddingLeft: treeIndent(depth) }}
        // Height is declared, not a by-product of `py-0.5` around the text — that is what makes the
        // density preference possible and the virtualizer's estimate exact.
        className={`flex h-[var(--cf-row-height)] w-full items-center gap-1.5 truncate rounded-md pr-2 text-left text-body ${
          isSelected
            ? "bg-[var(--cf-accent-soft)] text-[var(--cf-accent)]"
            : // Nothing but the drop target is highlighted while a drag is in flight.
              isHovered && !drag
              ? "cf-row-hover"
              : ""
        } ${isSelected ? "" : color ? "" : "text-[var(--cf-text-muted)]"} ${
          isDropTarget ? "ring-1 ring-inset ring-[var(--cf-accent)]" : ""
        } ${isDragging ? "opacity-40" : ""}`}
      >
        {entry.is_dir ? (
          <>
            {isExpanded ? (
              <ChevronDown size={12} className="shrink-0" />
            ) : (
              <ChevronRight size={12} className="shrink-0" />
            )}
            <Folder size={13} className="shrink-0" style={!isSelected && color ? { color } : undefined} />
          </>
        ) : (
          <>
            <span className="w-3 shrink-0" />
            {/* Git status wins over the language color: a modified file has to read as
                modified first, the same way it does in the Changes tab. */}
            <FileIcon size={13} className="shrink-0" style={{ color: isSelected ? undefined : (color ?? iconColor) }} />
          </>
        )}
        <span className="truncate" style={!isSelected && color ? { color } : undefined}>
          {entry.name}
        </span>
      {ownStatus && (
        <Tooltip label={t(fileStatusLabelKey(ownStatus))}>
          <span className="ml-auto shrink-0 text-badge font-bold uppercase" style={{ color }}>
            {ownStatus[0]}
          </span>
        </Tooltip>
      )}
    </button>
  );
}

export function FileTree({
  repoPath,
  selectedPath,
  onSelectFile,
  onOpenFile,
  onPathMoved,
  onPathDeleted,
  changedPaths,
}: {
  repoPath: string;
  selectedPath: string | null;
  /** Single click — opens the file as a reusable preview tab. */
  onSelectFile: (path: string) => void;
  /** Double click — opens the file for good, pinning its tab. */
  onOpenFile?: (path: string) => void;
  /** A file or folder was moved by dragging. The editor uses this to re-point any tab that was
   * showing it, instead of leaving a tab aimed at a path that no longer exists. */
  onPathMoved?: (from: string, to: string) => void;
  /** A file or folder went to the trash from the menu: the editor closes what it had open of it. */
  onPathDeleted?: (path: string) => void;
  changedPaths: Map<string, string>;
}) {
  const t = useT();
  // Expansion and the listing cache both live here rather than in each node, so "collapse
  // all" and "refresh" can act on the whole tree at once. "" keys the repo root.
  const [childrenByDir, setChildrenByDir] = useState<Map<string, FileEntry[]>>(new Map());
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  // The clicked row, which is what decides where a new file/folder lands, mirroring VS Code:
  // inside the clicked directory, or alongside the clicked file, or at the root.
  const [focus, setFocus] = useState<{ path: string; isDir: boolean }>({ path: "", isDir: true });
  const [draft, setDraft] = useState<Draft | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [renaming, setRenaming] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const childrenRef = useRef(childrenByDir);
  // Listings are async, so a switch to another project can land while one is in flight —
  // every write compares against this before touching state.
  const activeRepoRef = useRef(repoPath);

  useEffect(() => {
    childrenRef.current = childrenByDir;
  }, [childrenByDir]);

  const loadDir = useCallback(
    async (path: string) => {
      const entries = await listDir(repoPath, path || undefined);
      if (activeRepoRef.current !== repoPath) return;
      setChildrenByDir((prev) => new Map(prev).set(path, entries));
    },
    [repoPath],
  );

  useEffect(() => {
    activeRepoRef.current = repoPath;
    let cancelled = false;
    setChildrenByDir(new Map());
    setExpanded(new Set());
    setFocus({ path: "", isDir: true });
    setDraft(null);
    setMenu(null);
    setRenaming(null);
    void listDir(repoPath).then(
      (entries) => {
        if (!cancelled) setChildrenByDir(new Map([["", entries]]));
      },
      (error: unknown) => {
        // Reported rather than dropped. A rejected first listing left the tree on its skeleton for
        // as long as the panel stayed open, with nothing anywhere saying the repository could not
        // be read — and the most likely reason is a permission the user has not granted yet.
        if (!cancelled) pushErrorToast(String(error));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [repoPath]);

  const toggleDir = useCallback(
    (path: string) => {
      setFocus({ path, isDir: true });

      // The decision is taken here, not inside the updater. A `setState` updater has to be pure —
      // React may call it more than once for one update — and the `loadDir` that used to live
      // inside this one listed the directory twice per click under Strict Mode.
      const isExpanding = !expanded.has(path);

      setExpanded((prev) => {
        const next = new Set(prev);
        if (isExpanding) next.add(path);
        else next.delete(path);
        return next;
      });

      if (isExpanding) {
        // Always re-list on expand: any cached entries render immediately (so collapsing
        // and reopening a folder doesn't flash empty) and get replaced once the fresh
        // listing lands, which is what keeps the tree honest without hitting Refresh.
        void loadDir(path);
      }
    },
    [expanded, loadDir],
  );

  const refresh = useCallback(async () => {
    setRefreshing(true);
    try {
      const dirs = ["", ...expanded];
      const results = await Promise.all(
        dirs.map((dir) =>
          listDir(repoPath, dir || undefined).then(
            (entries) => [dir, entries] as [string, FileEntry[]],
            // A directory that disappeared since it was expanded simply drops out of both
            // the cache and the expanded set instead of failing the whole refresh.
            () => null,
          ),
        ),
      );
      if (activeRepoRef.current !== repoPath) return;
      const loaded = results.filter((r): r is [string, FileEntry[]] => r !== null);

      // The root is not one of the directories that may quietly drop out. A subdirectory that
      // disappeared since it was expanded is ordinary and its `null` is meant; the root failing
      // means the listing itself did, and replacing the cache with what survived would blank the
      // whole tree with nothing said. Keeping what is on screen is the honest answer.
      if (!loaded.some(([dir]) => dir === "")) {
        pushErrorToast(t("editor.refreshFailed"));
        return;
      }

      setChildrenByDir(new Map(loaded));
      setExpanded(new Set(loaded.map(([dir]) => dir).filter((dir) => dir !== "")));
    } finally {
      setRefreshing(false);
    }
  }, [repoPath, expanded, t]);

  const collapseAll = useCallback(() => {
    setExpanded(new Set());
    setDraft((prev) => (prev && prev.parent !== "" ? null : prev));
  }, []);

  const startDraft = useCallback(
    (kind: DraftKind) => {
      const parent = focus.isDir ? focus.path : parentDir(focus.path);
      if (parent) {
        setExpanded((prev) => new Set(prev).add(parent));
        if (!childrenRef.current.has(parent)) void loadDir(parent);
      }
      setDraft({ parent, kind });
    },
    [focus, loadDir],
  );

  const submitDraft = useCallback(
    async (name: string) => {
      if (!draft) return;
      const trimmed = name.trim();
      if (!trimmed) {
        setDraft(null);
        return;
      }
      const relPath = draft.parent ? `${draft.parent}/${trimmed}` : trimmed;
      try {
        if (draft.kind === "dir") await createDir(repoPath, relPath);
        else await createFile(repoPath, relPath);
      } catch (e) {
        // The input stays open on failure (name taken, illegal characters) so the name can
        // be corrected without starting over.
        pushErrorToast(String(e));
        return;
      }
      setDraft(null);
      await loadDir(draft.parent);
      // A new file is untracked, and the Changes tab / tree indicators read git status from
      // repoStore — refresh it here rather than waiting on the fs watcher's debounce.
      void useRepoStore.getState().refreshStatus();
      if (draft.kind === "file") onOpenFile?.(relPath);
    },
    [draft, repoPath, loadDir, onOpenFile],
  );

  const cancelDraft = useCallback(() => setDraft(null), []);

  /** A new entry inside `parent`, from the menu: the same inline row the header's buttons start. */
  const startDraftIn = useCallback(
    (parent: string, kind: DraftKind) => {
      setFocus({ path: parent, isDir: true });
      if (parent) {
        setExpanded((prev) => new Set(prev).add(parent));
        if (!childrenRef.current.has(parent)) void loadDir(parent);
      }
      setDraft({ parent, kind });
    },
    [loadDir],
  );

  /**
   * After a folder is renamed or trashed, what the tree remembered under its old path — open
   * folders and their listings — is moved along (`to`) or dropped (`to` null).
   */
  const forgetUnder = useCallback((from: string, to: string | null) => {
    const remap = (p: string) => (p === from || p.startsWith(`${from}/`) ? (to === null ? null : to + p.slice(from.length)) : p);
    setExpanded((prev) => new Set([...prev].map(remap).filter((p): p is string => p !== null)));
    setChildrenByDir((prev) => {
      const next = new Map<string, FileEntry[]>();
      for (const [dir, entries] of prev) {
        const moved = remap(dir);
        if (moved !== null) next.set(moved, entries);
      }
      return next;
    });
  }, []);

  const submitRename = useCallback(
    async (from: string, name: string) => {
      const trimmed = name.trim();
      const oldName = from.split("/").pop() ?? from;
      if (!trimmed || trimmed === oldName) {
        setRenaming(null);
        return;
      }
      try {
        const to = await renamePath(repoPath, from, trimmed);
        if (activeRepoRef.current !== repoPath) return;
        setRenaming(null);
        forgetUnder(from, to);
        await loadDir(parentDir(from));
        void useRepoStore.getState().refreshStatus();
        setFocus((prev) => (prev.path === from ? { ...prev, path: to } : prev));
        onPathMoved?.(from, to);
      } catch (e) {
        // The field stays open, as a new entry's does, so the name can be corrected.
        pushErrorToast(String(e));
      }
    },
    [repoPath, loadDir, forgetUnder, onPathMoved],
  );

  const trashEntry = useCallback(
    async (target: MenuTarget) => {
      const name = target.path.split("/").pop() ?? target.path;
      const ok = await confirmAction(
        t(target.isDir ? "editor.trashConfirmDir" : "editor.trashConfirm", { name }),
        true,
        t("editor.trashConfirmLabel"),
      );
      if (!ok) return;
      try {
        await trashPath(repoPath, target.path);
      } catch (e) {
        pushErrorToast(String(e));
        return;
      }
      if (activeRepoRef.current !== repoPath) return;
      forgetUnder(target.path, null);
      setFocus((prev) => (prev.path === target.path || prev.path.startsWith(`${target.path}/`) ? { path: "", isDir: true } : prev));
      await loadDir(parentDir(target.path));
      void useRepoStore.getState().refreshStatus();
      onPathDeleted?.(target.path);
    },
    [repoPath, t, loadDir, forgetUnder, onPathDeleted],
  );

  /** Opens the explorer's menu on an entry, or on the repository for the tree's empty space. Its
   * items are built here, when it opens, from what the tree can do at that moment. */
  const showMenu = useCallback(
    (target: MenuTarget, x: number, y: number) => {
      setFocus({ path: target.path, isDir: target.isDir });
      setMenu({
        x,
        y,
        items: explorerMenuItems(target, repoPath, t, {
          open: (path) => onOpenFile?.(path),
          newEntry: startDraftIn,
          rename: setRenaming,
          trash: (picked) => void trashEntry(picked),
        }),
      });
    },
    [repoPath, t, onOpenFile, startDraftIn, trashEntry],
  );
  const openMenu = useCallback(
    (entry: FileEntry, x: number, y: number) => showMenu({ path: entry.path, isDir: entry.is_dir }, x, y),
    [showMenu],
  );

  const handleSelectFile = useCallback(
    (path: string) => {
      setFocus({ path, isDir: false });
      onSelectFile(path);
    },
    [onSelectFile],
  );

  /**
   * Moving a file or folder by dragging it onto another folder.
   *
   * Pointer-driven rather than HTML5 drag-and-drop for the same reason the tab strip is: the shell's
   * native drag handler on the webview intercepts those events before the page sees them. The
   * pointer is hit-tested against the rows' `data-cf-treepath` markers on every move, which is
   * also what lets a *file* row stand in for its parent folder — dropping "next to" something is
   * how people aim.
   */
  const suppressClickRef = useRef(false);
  const ghostRef = useRef<HTMLDivElement | null>(null);
  const treeDrag = useTreeDragStore((s) => s.drag);
  const treeOverDir = useTreeDragStore((s) => s.overDir);
  const treeOrigin = useTreeDragStore((s) => s.origin);

  const applyMove = useCallback(
    async (from: string, destDir: string) => {
      const fromParent = parentDir(from);
      try {
        const to = await movePath(repoPath, from, destDir);
        if (activeRepoRef.current !== repoPath) return;
        // Both ends changed; the destination may not have been listed yet, in which case this
        // primes it for when it's expanded.
        await Promise.all([loadDir(fromParent), loadDir(destDir)]);
        void useRepoStore.getState().refreshStatus();
        onPathMoved?.(from, to);
      } catch (e) {
        pushErrorToast(String(e));
      }
    },
    [repoPath, loadDir, onPathMoved],
  );
  const applyMoveRef = useLatestRef(applyMove);

  const beginDrag = useCallback((e: React.PointerEvent<HTMLElement>, entry: FileEntry) => {
    if (e.button !== 0) return;
    const from = { x: e.clientX, y: e.clientY };
    const dragged: TreeDrag = { path: entry.path, isDir: entry.is_dir };
    let started = false;

    /** The folder under the pointer: a folder row itself, a file row's parent, or the root when
     * the pointer is over the tree's empty space. `null` where the move isn't allowed. */
    const dirAt = (x: number, y: number): string | null => {
      const el = document.elementFromPoint(x, y);
      if (!el) return null;
      const row = el.closest<HTMLElement>("[data-cf-treepath]");
      let dir: string | null = null;
      if (row?.dataset.cfTreepath !== undefined) {
        dir = row.dataset.cfTreedir === "1" ? row.dataset.cfTreepath : parentDir(row.dataset.cfTreepath);
      } else if (el.closest("[data-cf-treeroot]")) {
        dir = "";
      }
      return dir !== null && canDropInto(dragged, dir) ? dir : null;
    };

    const onMove = (ev: PointerEvent) => {
      if (!started) {
        if (Math.hypot(ev.clientX - from.x, ev.clientY - from.y) < DRAG_THRESHOLD) return;
        started = true;
        suppressClickRef.current = true;
        setDragCursor(true);
        useTreeDragStore.getState().start(dragged, ev.clientX, ev.clientY);
      }
      if (ghostRef.current) {
        ghostRef.current.style.transform = `translate(${ev.clientX + 12}px, ${ev.clientY + 12}px)`;
      }
      useTreeDragStore.getState().hover(dirAt(ev.clientX, ev.clientY));
    };

    const onUp = (ev: PointerEvent) => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      if (!started) return;
      const dest = dirAt(ev.clientX, ev.clientY);
      setDragCursor(false);
      useTreeDragStore.getState().end();
      if (dest !== null) void applyMoveRef.current(dragged.path, dest);
    };

    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  }, [applyMoveRef]);

  const takeSuppressedClick = useCallback(() => {
    if (!suppressClickRef.current) return false;
    suppressClickRef.current = false;
    return true;
  }, []);

  const rootEntries = childrenByDir.get("") ?? null;

  // The recursive tree, flattened to the rows currently visible — what the virtualizer windows.
  const rows = useMemo(
    () => flattenFileTree(childrenByDir, expanded, draft?.parent ?? null),
    [childrenByDir, expanded, draft],
  );
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const virtualizer = useTreeVirtualizer(rows, scrollRef);

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex shrink-0 items-center gap-0.5 border-b border-[var(--cf-border)] px-2 py-1">
        <span className="mr-auto truncate text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">
          {t("editor.explorer")}
        </span>
        <IconButton label="editor.newFile" icon={FilePlus} onClick={() => startDraft("file")} />
        <IconButton label="editor.newFolder" icon={FolderPlus} onClick={() => startDraft("dir")} />
        <IconButton
          label="editor.refreshExplorer"
          icon={RefreshCw}
          pending={refreshing}
          onClick={() => void refresh()}
        />
        <IconButton label="editor.collapseAll" icon={ChevronsDownUp} onClick={collapseAll} />
      </div>
      <VirtualizedTree
        rows={rows}
        virtualizer={virtualizer}
        scrollRef={scrollRef}
        data-cf-treeroot=""
        // Clicking empty space below the tree targets the repo root, so a new file created
        // right after lands at the top level instead of inside a previously clicked folder.
        // With the rows absolutely positioned, any click that isn't on a row lands on one of
        // the two containers — both mean "the root".
        onClick={(e) => {
          const target = e.target as HTMLElement;
          if (e.target === e.currentTarget || target.dataset.cfTreesizer !== undefined) {
            setFocus({ path: "", isDir: true });
          }
        }}
        // Dropping on that same empty space moves to the repo root.
        className={treeOverDir === "" ? "ring-1 ring-inset ring-[var(--cf-accent)]" : ""}
        sizerProps={{ "data-cf-treesizer": "" }}
        // Right-clicking the empty space is the repository's own menu.
        onContextMenu={(e) => {
          e.preventDefault();
          showMenu({ path: "", isDir: true }, e.clientX, e.clientY);
        }}
        renderRow={(row) =>
          row.kind === "entry" && renaming === row.entry.path ? (
            <RenameRow
              entry={row.entry}
              depth={row.depth}
              onSubmit={(name) => void submitRename(row.entry.path, name)}
              onCancel={() => setRenaming(null)}
            />
          ) : row.kind === "draft" && draft ? (
            <DraftRow kind={draft.kind} depth={row.depth} onSubmit={submitDraft} onCancel={cancelDraft} />
          ) : row.kind === "empty" ? (
            <p
              style={{ paddingLeft: treeIndent(row.depth) }}
              className="text-badge text-[var(--cf-text-muted)]"
            >
              {t("editor.empty")}
            </p>
          ) : row.kind === "entry" ? (
            <TreeNode
              entry={row.entry}
              depth={row.depth}
              selectedPath={selectedPath}
              focusedDir={focus.isDir ? focus.path : null}
              expanded={expanded}
              onToggleDir={toggleDir}
              onSelectFile={handleSelectFile}
              onOpenFile={onOpenFile}
              onBeginDrag={beginDrag}
              suppressClick={takeSuppressedClick}
              changedPaths={changedPaths}
              onMenu={openMenu}
            />
          ) : null
        }
      >
        {/* Only while the first listing is in flight: `undefined` hands rendering back to the rows. */}
        {rootEntries ? undefined : <SkeletonRows count={10} className="cf-fade-in" />}
      </VirtualizedTree>

      {menu && (
        <ContextMenu x={menu.x} y={menu.y} onClose={() => setMenu(null)} items={menu.items} />
      )}

      {treeDrag && treeOrigin && (
        <DragGhost
          ghostRef={ghostRef}
          x={treeOrigin.x}
          y={treeOrigin.y}
          label={treeDrag.path.split("/").pop() ?? treeDrag.path}
        />
      )}
    </div>
  );
}
