import { useEffect, useMemo, useRef, useState } from "react";
import {
  Clock,
  Code2,
  FileText,
  FolderTree,
  List,
  ListMinus,
  ListPlus,
  Minus,
  Plus,
  ShieldCheck,
  Sparkles,
  Ticket as TicketIcon,
  Trash2,
} from "lucide-react";
import { useRepoStore } from "../../state/repoStore";
import { useLayoutStore } from "../../state/layoutStore";
import { DiffView } from "./DiffView";
import { EmptyState } from "../common/EmptyState";
import { SkeletonRows } from "../common/Skeleton";
import { ResizeHandle } from "../common/ResizeHandle";
import { generateCommitMessage, scanStagedSecrets } from "../../lib/ipc/commands";
import { diffToText } from "../../lib/diffText";
import { parseClaudeError, type ClaudeErrorInfo } from "../../lib/claudeError";
import { confirmAction } from "../../state/confirmStore";
import { buildFileTree, type FileTreeDir } from "../../lib/buildFileTree";
import {
  filesUnder,
  nextSelection,
  pathspecsOf,
  pathspecsOfAll,
  prunedSelection,
  visibleFileOrder,
  type ChangesSection,
  type ChangesSelection,
  type ClickModifiers,
} from "../../lib/changesSelection";
import { useT } from "../../state/languageStore";
import { ConflictsBanner } from "./ConflictsBanner";
import { SecretScanModal } from "./SecretScanModal";
import { Modal } from "../common/Modal";
import { useUiStore } from "../../state/uiStore";
import { useAiPanelStore } from "../../state/aiPanelStore";
import { useTicketStore } from "../../state/ticketStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { IconButton } from "../common/IconButton";
import { Button } from "../common/Button";
import { CARD } from "../common/panelChrome";
import { usePreferencesStore } from "../../state/preferencesStore";
import type { FileDiffInfo, FileStatusEntry, SecretHit } from "../../types/domain";
import type { FileAction } from "./changesActions";
import { FileRow } from "./FileRow";
import { ChangesFileTree } from "./ChangesFileTree";
import { ChangesSelectionBar } from "./ChangesSelectionBar";
import { UnpushedCommitsSection } from "./UnpushedCommitsSection";

const LIST_MIN = 220;
const LIST_MAX = 520;

type PendingKind = "stage" | "unstage" | "discard" | "all";

/** The pending key of the selection bar's actions; folders use `dir:<section>:<path>`. */
const SELECTION_KEY = "__selection__";

/** 1-based line of the first change in a file's diff, so opening it in the editor lands on the
 * change instead of at the top of the file. A deleted line has no counterpart on the new side —
 * fall back to the first line the hunk does map, and to the file top when it maps none. */
function firstChangedLine(files: FileDiffInfo[]): number | undefined {
  for (const file of files) {
    for (const hunk of file.hunks) {
      const changed = hunk.lines.find((l) => l.origin !== " " && l.new_lineno !== null);
      if (changed?.new_lineno) return changed.new_lineno;
      const anchor = hunk.lines.find((l) => l.new_lineno !== null);
      if (anchor?.new_lineno) return anchor.new_lineno;
    }
  }
  return undefined;
}

const NO_ENTRIES: FileStatusEntry[] = [];

export function ChangesPanel() {
  const repoPath = useRepoStore((s) => s.repoPath);
  const status = useRepoStore((s) => s.status);
  const workingDiff = useRepoStore((s) => s.workingDiff);
  const stagedDiff = useRepoStore((s) => s.stagedDiff);
  const stageFile = useRepoStore((s) => s.stageFile);
  const unstageFile = useRepoStore((s) => s.unstageFile);
  const stageAll = useRepoStore((s) => s.stageAll);
  const unstageAll = useRepoStore((s) => s.unstageAll);
  const discardFile = useRepoStore((s) => s.discardFile);
  const discardAll = useRepoStore((s) => s.discardAll);
  const stagePaths = useRepoStore((s) => s.stagePaths);
  const unstagePaths = useRepoStore((s) => s.unstagePaths);
  const discardPaths = useRepoStore((s) => s.discardPaths);
  const commitChanges = useRepoStore((s) => s.commitChanges);
  const busy = useRepoStore((s) => s.busy);
  const merging = useRepoStore((s) => s.merging);
  const conflicts = useRepoStore((s) => s.conflicts);
  const checkingOutBranch = useRepoStore((s) => s.checkingOutBranch);
  const projectLoading = useRepoStore((s) => s.projectLoading);
  const listWidth = useLayoutStore((s) => s.sizes.changesListWidth);
  const setSize = useLayoutStore((s) => s.setSize);
  const commitSize = useLayoutStore((s) => s.commitSize);

  // Persisted, not local: this panel remounts on every view change, and a choice made on purpose
  // used to last until the next click elsewhere.
  const viewMode = usePreferencesStore((s) => s.changesViewMode);
  const setViewMode = usePreferencesStore((s) => s.setChangesViewMode);
  const openAiPanel = useUiStore((s) => s.openAiPanel);
  const openInEditor = useUiStore((s) => s.openInEditor);
  const [message, setMessage] = useState("");
  const [aiBusy, setAiBusy] = useState(false);
  const [aiError, setAiError] = useState<ClaudeErrorInfo | null>(null);
  const [scanning, setScanning] = useState(false);
  const [secretHits, setSecretHits] = useState<SecretHit[] | null>(null);
  const secretScanEnabled = usePreferencesStore((s) => s.secretScanEnabled);

  // The ticket gate. `linked` is loaded here rather than read from wherever the work-items module
  // left it: this panel is reachable without ever opening that module.
  const project = useWorkspaceStore((s) => s.activeProject());
  const branch = status?.current_branch ?? "";
  const linkedTicket = useTicketStore((s) => s.linked);
  const [ticketGateOpen, setTicketGateOpen] = useState(false);
  const ticketOfferedFor = useRef<string | null>(null);
  const projectId = project?.id ?? null;

  useEffect(() => {
    if (projectId && branch) void useTicketStore.getState().loadBranchReview(projectId, branch);
  }, [projectId, branch]);

  const [pending, setPending] = useState<{ path: string; kind: PendingKind } | null>(null);
  const t = useT();

  // Feedback for the row action buttons is otherwise invisible until refreshStatus() comes
  // back (stage/unstage/discard all trigger a full status+diff refresh) — set the pending
  // state synchronously on click so the button shows a spinner immediately, and block the
  // other git-mutating buttons meanwhile so two of them can never race the same index.
  const runAction = async (path: string, kind: PendingKind, fn: () => Promise<void>) => {
    setPending({ path, kind });
    try {
      await fn();
    } finally {
      setPending(null);
    }
  };

  const stagedEntries = status?.staged ?? NO_ENTRIES;
  const unstagedAndUntracked = useMemo(
    () => [...(status?.unstaged ?? []), ...(status?.untracked ?? [])],
    [status],
  );
  const entriesOf = (section: ChangesSection) => (section === "staged" ? stagedEntries : unstagedAndUntracked);

  const stagedTree = useMemo(() => buildFileTree(stagedEntries), [stagedEntries]);
  const unstagedTree = useMemo(() => buildFileTree(unstagedAndUntracked), [unstagedAndUntracked]);
  const treeOf = (section: ChangesSection) => (section === "staged" ? stagedTree : unstagedTree);

  // Closed folders per list. Held here rather than in the tree: a Shift-click range runs in the
  // order the files are shown, and only the panel sees both the tree and the clicks.
  const [collapsed, setCollapsed] = useState<Record<ChangesSection, ReadonlySet<string>>>({
    staged: new Set(),
    unstaged: new Set(),
  });
  const toggleDir = (section: ChangesSection, path: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev[section]);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return { ...prev, [section]: next };
    });

  // The selection as picked, and as it stands: files that left their list (staged, discarded,
  // committed) leave it on the next render, with no effect writing it back.
  const [picked, setPicked] = useState<ChangesSelection | null>(null);
  const selection = useMemo(() => {
    if (!picked) return null;
    const listed = new Set((picked.section === "staged" ? stagedEntries : unstagedAndUntracked).map((e) => e.path));
    return prunedSelection(picked, listed);
  }, [picked, stagedEntries, unstagedAndUntracked]);

  const isSelected = (section: ChangesSection, path: string) =>
    selection?.section === section && selection.paths.includes(path);

  const selectEntry = (section: ChangesSection, path: string, modifiers: ClickModifiers) => {
    const order =
      viewMode === "tree"
        ? visibleFileOrder(treeOf(section), collapsed[section])
        : entriesOf(section).map((e) => e.path);
    setPicked(nextSelection(selection, section, path, modifiers, order));
  };

  const selectedDiff = useMemo(() => {
    if (!selection) return [];
    const pool = selection.section === "staged" ? stagedDiff : workingDiff;
    // A rename's row is "old → new", the diff's key is the new side.
    const wanted = new Set(pathspecsOf(selection.focus));
    return pool.filter((f) => wanted.has(f.new_path ?? f.old_path ?? ""));
  }, [selection, stagedDiff, workingDiff]);

  // Open the file in the app's own Editor tab (at the first changed line) instead of handing it
  // to the OS default app — the point is to inspect the change in place, not to leave the app.
  const openFile = (displayPath: string, staged: boolean) => {
    // A rename opens its new name — the old one is gone from disk.
    const relPath = pathspecsOf(displayPath).at(-1) ?? displayPath;
    const pool = staged ? stagedDiff : workingDiff;
    const files = pool.filter((f) => (f.new_path ?? f.old_path) === relPath);
    openInEditor(relPath, firstChangedLine(files));
  };

  if (!status) {
    // Both ways the state is empty *while a repository exists* — a checkout clears the working tree
    // because it belongs to the branch being left, and switching project clears everything before
    // reloading it. Either way there is a repository, it is just mid-switch, and saying "no
    // repository" is worse than the flicker it replaced. `checkingOutBranch` covered the first case
    // only, which is why every project switch flashed this empty state on its way through.
    return checkingOutBranch || projectLoading ? (
      <SkeletonRows count={8} className="cf-fade-in" />
    ) : (
      <EmptyState icon={FileText} title={t("changes.noRepo")} />
    );
  }

  /** The state every other button takes while `key`'s action runs. */
  const pendingFor = (key: string, kind: PendingKind) => ({
    pending: pending?.path === key && pending.kind === kind,
    disabled: pending !== null && pending.path !== key,
  });

  /**
   * One row's stage and unstage. A rename's row is "old → new" for display, which is no path git
   * knows — sent as-is, `git reset` failed on it. Its two real paths go through the list commands
   * together, so unstaging puts back the deletion and the addition as one move undone.
   */
  const unstageRow = (displayPath: string) => {
    const paths = pathspecsOf(displayPath);
    return paths.length > 1 ? unstagePaths(paths) : unstageFile(displayPath);
  };
  const stageRow = (displayPath: string) => {
    const paths = pathspecsOf(displayPath);
    return paths.length > 1 ? stagePaths(paths) : stageFile(displayPath);
  };
  /** An unstaged rename (moved outside git, `git add -N`) is undone through the list command,
   *  which knows to restore the old name and drop the new one (GIT-041). */
  const discardRow = (displayPath: string) => {
    const paths = pathspecsOf(displayPath);
    return paths.length > 1 ? discardPaths(paths) : discardFile(displayPath);
  };

  const buildStagedActions = (entry: FileStatusEntry): FileAction[] => [
    { icon: Code2, labelKey: "changes.openInEditor", onClick: () => openFile(entry.path, true) },
    {
      icon: Minus,
      labelKey: "changes.unstage",
      onClick: () => void runAction(entry.path, "unstage", () => unstageRow(entry.path)),
      ...pendingFor(entry.path, "unstage"),
    },
  ];

  const buildUnstagedActions = (entry: FileStatusEntry): FileAction[] => [
    { icon: Code2, labelKey: "changes.openInEditor", onClick: () => openFile(entry.path, false) },
    {
      icon: Plus,
      labelKey: "changes.stage",
      onClick: () => void runAction(entry.path, "stage", () => stageRow(entry.path)),
      ...pendingFor(entry.path, "stage"),
    },
    {
      // A trash can, not a circular arrow: discarding throws the change away (and deletes the
      // file outright when it's untracked) — the arrow reads as "reload/restart" and undersells it.
      icon: Trash2,
      labelKey: "changes.discardChanges",
      danger: true,
      onClick: async () => {
        if (await confirmAction(t("changes.discardConfirm", { path: entry.path }))) {
          void runAction(entry.path, "discard", () => discardRow(entry.path));
        }
      },
      ...pendingFor(entry.path, "discard"),
    },
  ];

  /**
   * The actions for a set of rows at once — a folder's files, or the selection. Unstaged rows can
   * also be discarded, which always asks first and says how many files: for an untracked file it
   * is a deletion, and there is no undo.
   */
  const buildBulkActions = (
    section: ChangesSection,
    key: string,
    displayPaths: readonly string[],
    labels: { stage: FileAction["labelKey"]; unstage: FileAction["labelKey"]; discard: FileAction["labelKey"] },
    confirmText: string,
  ): FileAction[] => {
    const paths = pathspecsOfAll(displayPaths);
    const labelParams = { n: displayPaths.length };
    if (section === "staged") {
      return [
        {
          icon: Minus,
          labelKey: labels.unstage,
          labelParams,
          onClick: () => void runAction(key, "unstage", () => unstagePaths(paths)),
          ...pendingFor(key, "unstage"),
        },
      ];
    }
    return [
      {
        icon: Plus,
        labelKey: labels.stage,
        labelParams,
        onClick: () => void runAction(key, "stage", () => stagePaths(paths)),
        ...pendingFor(key, "stage"),
      },
      {
        icon: Trash2,
        labelKey: labels.discard,
        labelParams,
        danger: true,
        onClick: async () => {
          if (await confirmAction(confirmText, true, t(labels.discard, labelParams))) {
            void runAction(key, "discard", () => discardPaths(paths));
          }
        },
        ...pendingFor(key, "discard"),
      },
    ];
  };

  const buildDirActions = (section: ChangesSection) => (dir: FileTreeDir) => {
    const files = filesUnder(dir).map((e) => e.path);
    return buildBulkActions(
      section,
      `dir:${section}:${dir.path}`,
      files,
      { stage: "changes.stageFolder", unstage: "changes.unstageFolder", discard: "changes.discardFolder" },
      t("changes.discardFolderConfirm", { n: files.length, path: dir.path }),
    );
  };

  const selectionBar = (section: ChangesSection) =>
    selection?.section === section && selection.paths.length > 1 ? (
      <ChangesSelectionBar
        count={selection.paths.length}
        actions={buildBulkActions(
          section,
          SELECTION_KEY,
          selection.paths,
          { stage: "changes.stageSelected", unstage: "changes.unstageSelected", discard: "changes.discardSelected" },
          t("changes.discardSelectedConfirm", { n: selection.paths.length }),
        )}
        onClear={() => setPicked(null)}
      />
    ) : null;

  const renderList = (section: ChangesSection, buildActions: (entry: FileStatusEntry) => FileAction[]) =>
    viewMode === "tree" ? (
      <ChangesFileTree
        tree={treeOf(section)}
        collapsed={collapsed[section]}
        onToggleDir={(path) => toggleDir(section, path)}
        isSelected={(entry) => isSelected(section, entry.path)}
        onSelectEntry={(entry, modifiers) => selectEntry(section, entry.path, modifiers)}
        buildActions={buildActions}
        buildDirActions={buildDirActions(section)}
      />
    ) : (
      entriesOf(section).map((entry) => (
        <FileRow
          key={entry.path}
          entry={entry}
          selected={isSelected(section, entry.path)}
          onSelect={(modifiers) => selectEntry(section, entry.path, modifiers)}
          actions={buildActions(entry)}
        />
      ))
    );

  const generateWithAi = async () => {
    setAiError(null);
    setAiBusy(true);
    try {
      const text = await generateCommitMessage(diffToText(stagedDiff));
      setMessage(text);
    } catch (e) {
      setAiError(parseClaudeError(String(e)));
    } finally {
      setAiBusy(false);
    }
  };

  const performCommit = async () => {
    await commitChanges(message.trim());
    setMessage("");
  };

  // Commit entry point: run the pre-commit secret scan first (when enabled). If it finds
  // credential-looking content, hold the commit and surface the SecretScanModal instead. A scan
  // that itself errors must not block committing — fall through to the commit in that case.
  const handleCommit = async () => {
    if (secretScanEnabled && repoPath) {
      setScanning(true);
      try {
        const hits = await scanStagedSecrets(repoPath);
        if (hits.length > 0) {
          setSecretHits(hits);
          return;
        }
      } catch {
        // scan failed — don't stand in the way of the commit
      } finally {
        setScanning(false);
      }
    }

    // The second gate, and a softer one than the first: a branch with a ticket gets one offer to
    // review the work against its acceptance criteria before it is committed. Offered once per
    // branch — the point is to be there at the moment it is still cheap to act on, not to stand
    // between the user and every commit. Whichever way they answer, the commit is theirs.
    if (linkedTicket && branch && ticketOfferedFor.current !== branch) {
      ticketOfferedFor.current = branch;
      setTicketGateOpen(true);
      return;
    }

    await performCommit();
  };

  return (
    <div className="flex h-full min-h-0 flex-col">
      {/* Not only while merging: a stash that conflicts marks the index without a `MERGE_HEAD`,
          and those conflicts need the same resolution UI. */}
      {(merging || conflicts.length > 0) && <ConflictsBanner />}
      <div className="relative flex min-h-0 flex-1 gap-1.5">
      <div
        style={{ width: listWidth }}
        className={`flex shrink-0 flex-col overflow-hidden ${CARD}`}
      >
        <div className="flex items-center justify-between border-b border-[var(--cf-border)] px-3 py-2">
          <span className="text-ui font-semibold text-[var(--cf-text-muted)]">{t("changes.changes")}</span>
          <div className="flex items-center gap-0.5 rounded-md border border-[var(--cf-border)] p-0.5">
            <IconButton
              label="changes.listView"
              icon={List}
              active={viewMode === "list"}
              onClick={() => setViewMode("list")}
              className={viewMode === "list" ? "bg-[var(--cf-accent-soft)]" : ""}
            />
            <IconButton
              label="changes.treeView"
              icon={FolderTree}
              active={viewMode === "tree"}
              onClick={() => setViewMode("tree")}
              className={viewMode === "tree" ? "bg-[var(--cf-accent-soft)]" : ""}
            />
          </div>
        </div>

        <div className="flex-1 overflow-auto p-2">
          <UnpushedCommitsSection />

          <div className="mb-3">
            <div className="mb-1 flex items-center justify-between px-1">
              <span className="text-badge font-semibold uppercase text-[var(--cf-text-muted)]">
                {t("changes.staged")} ({status.staged.length})
              </span>
              {status.staged.length > 0 && (
                <IconButton
                  label="changes.unstageAll"
                  icon={ListMinus}
                  {...pendingFor("__unstage_all__", "all")}
                  onClick={() => runAction("__unstage_all__", "all", () => unstageAll())}
                />
              )}
            </div>
            {selectionBar("staged")}
            {renderList("staged", buildStagedActions)}
          </div>

          <div>
            <div className="mb-1 flex items-center justify-between px-1">
              <span className="text-badge font-semibold uppercase text-[var(--cf-text-muted)]">
                {t("changes.changes")} ({unstagedAndUntracked.length})
              </span>
              <div className="flex items-center gap-1">
                {unstagedAndUntracked.length > 0 && (
                  <IconButton
                    label="analyze.button"
                    icon={ShieldCheck}
                    onClick={() => {
                      // This button sits above the uncommitted files and means them: it says which
                      // combination it wants rather than inheriting whatever the panel was last
                      // left on.
                      useAiPanelStore.getState().showAnalyze({ scope: "working", withTicket: false });
                      openAiPanel();
                    }}
                  />
                )}
                {unstagedAndUntracked.length > 0 && (
                  <IconButton
                    label="changes.discardAll"
                    icon={Trash2}
                    variant="danger"
                    {...pendingFor("__discard_all__", "all")}
                    onClick={() => {
                      void confirmAction(
                        t("changes.discardAllConfirm", { n: unstagedAndUntracked.length }),
                        true,
                        t("changes.discardAll"),
                      ).then((ok) => {
                        if (!ok) return;
                        void runAction("__discard_all__", "all", () => discardAll());
                      });
                    }}
                  />
                )}
                {unstagedAndUntracked.length > 0 && (
                  <IconButton
                    label="changes.stageAll"
                    icon={ListPlus}
                    {...pendingFor("__stage_all__", "all")}
                    onClick={() => runAction("__stage_all__", "all", () => stageAll())}
                  />
                )}
              </div>
            </div>
            {selectionBar("unstaged")}
            {renderList("unstaged", buildUnstagedActions)}
          </div>
        </div>

        <div className="border-t border-[var(--cf-border)] p-2">
          <div className="relative">
            <textarea
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              placeholder={t("changes.commitMessage")}
              rows={3}
              disabled={aiBusy}
              className="w-full resize-none rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1.5 pr-9 text-body outline-none focus:border-[var(--cf-accent)] disabled:opacity-50"
            />
            {/* The label carries the reason it is disabled — with nothing staged there is no diff to
                write a message from, and a dead sparkle explains none of that. */}
            <IconButton
              label={status.staged.length === 0 ? "changes.stageFirst" : "changes.generateWithAi"}
              icon={Sparkles}
              pending={aiBusy}
              disabled={status.staged.length === 0}
              onClick={generateWithAi}
              className="absolute right-1.5 top-1.5 !text-[var(--cf-accent)]"
            />
          </div>
          {aiError &&
            (aiError.isQuotaExceeded ? (
              <div className="mt-1.5 flex items-start gap-2 rounded-md bg-[color-mix(in_oklab,var(--cf-warning)_14%,transparent)] px-2 py-1.5 text-badge text-[var(--cf-text)]">
                <Clock size={13} className="mt-0.5 shrink-0 text-[var(--cf-warning)]" />
                <span>
                  {t("changes.quotaMessage")}{" "}
                  {aiError.resetHint ? t("changes.quotaRetry", { hint: aiError.resetHint }) : t("changes.quotaRetryLater")}
                </span>
              </div>
            ) : (
              <p className="mt-1 text-badge text-[var(--cf-danger)]">{aiError.message}</p>
            ))}
          <Button
            variant="primary"
            pending={scanning}
            disabled={busy || aiBusy || !message.trim() || status.staged.length === 0}
            onClick={handleCommit}
            className="mt-2 w-full"
          >
            {scanning ? t("secrets.scanning") : t("changes.commit")}
            {!scanning && status.staged.length > 0 ? ` (${status.staged.length})` : ""}
          </Button>
        </div>
      </div>

      <ResizeHandle
        axis="x"
        value={listWidth}
        min={LIST_MIN}
        max={LIST_MAX}
        onChange={(w) => setSize("changesListWidth", w)}
        onCommit={(w) => commitSize("changesListWidth", w)}
      />

      <div className={`min-h-0 flex-1 overflow-hidden ${CARD}`}>
        {selection ? (
          <DiffView files={selectedDiff} />
        ) : (
          <EmptyState icon={FileText} title={t("changes.selectFile")} subtitle={t("changes.selectFileHint")} />
        )}
      </div>
      </div>
      {secretHits && (
        <SecretScanModal
          hits={secretHits}
          onCancel={() => setSecretHits(null)}
          onCommitAnyway={async () => {
            setSecretHits(null);
            await performCommit();
          }}
        />
      )}
      {ticketGateOpen && linkedTicket && (
        <Modal
          title="ticketReview.gateTitle"
          icon={TicketIcon}
          size="sm"
          onClose={() => setTicketGateOpen(false)}
          footer={
            <div className="flex justify-end gap-2">
              {/* Committing is never the dangerous choice here — a review that says nothing is
                  wrong is the common case, and the gate exists to offer, not to withhold. */}
              <Button
                variant="ghost"
                onClick={async () => {
                  setTicketGateOpen(false);
                  await performCommit();
                }}
              >
                {t("ticketReview.gateSkip")}
              </Button>
              <Button
                variant="primary"
                autoFocus
                onClick={() => {
                  setTicketGateOpen(false);
                  openAiPanel();
                  // The gate offered to review against the ticket, so the panel arrives with the
                  // ticket on and the whole branch in scope — judging only the uncommitted half
                  // against acceptance criteria reports met criteria as unmet.
                  useAiPanelStore.getState().showAnalyze({ scope: "branch", withTicket: true });
                }}
              >
                {t("ticketReview.gateRun")}
              </Button>
            </div>
          }
        >
          <p className="text-body">
            <span className="text-[var(--cf-text-muted)]">{linkedTicket.external_id}</span> ·{" "}
            {linkedTicket.title}
          </p>
          <p className="mt-2 text-ui text-[var(--cf-text-muted)]">{t("ticketReview.gateBody")}</p>
        </Modal>
      )}
    </div>
  );
}
