import { useEffect, useState } from "react";
import { FolderOpen, GitMerge, Trash2 } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { getStatus, mergeBranch, openInVsCode, worktreeList, worktreeRemove } from "../../lib/ipc/commands";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { confirmAction } from "../../state/confirmStore";
import { useToastStore } from "../../state/toastStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import type { RepoStatusInfo, Worktree } from "../../types/domain";

type Load = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; worktree: Worktree | null; status: RepoStatusInfo | null };

/**
 * An agent's worktree: what it did, and the two ways out — merge its branch into the repository's
 * current branch (GIT-052, the ordinary `merge_branch`), or throw it away.
 */
export function WorktreeDialog({ session, onClose }: { session: AgentSession; onClose: () => void }) {
  const t = useT();
  const worktree = session.worktree;
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!worktree) return;
    let alive = true;
    void (async () => {
      try {
        const [all, status] = await Promise.all([
          worktreeList(worktree.repoPath),
          getStatus(worktree.path).catch(() => null),
        ]);
        if (alive) setLoad({ kind: "ready", worktree: all.find((w) => w.branch === worktree.branch) ?? null, status });
      } catch (e) {
        if (alive) setLoad({ kind: "error", message: String(e) });
      }
    })();
    return () => {
      alive = false;
    };
  }, [worktree]);

  if (!worktree) return null;
  const info = load.kind === "ready" ? load.worktree : null;
  const changedFiles =
    load.kind === "ready" && load.status
      ? [...load.status.staged, ...load.status.unstaged, ...load.status.untracked].map((f) => f.path)
      : [];

  const merge = async () => {
    const ok = await confirmAction(
      info && info.changed > 0
        ? t("agents.mergeConfirmDirty", { branch: worktree.branch, n: info.changed })
        : t("agents.mergeConfirm", { branch: worktree.branch }),
      false,
      t("agents.merge"),
    );
    if (!ok) return;
    setBusy(true);
    try {
      const outcome = await mergeBranch(worktree.repoPath, worktree.branch);
      if (outcome.status === "conflicts") {
        // The repository is mid-merge now; the conflict panel lives in Changes, on that project.
        useToastStore.getState().pushToast(t("agents.mergeConflicts", { n: outcome.conflicts.length }), "info");
        const project = useWorkspaceStore
          .getState()
          .activeProject();
        if (project?.local_path === worktree.repoPath) useUiStore.getState().setActiveView("changes");
      } else {
        useToastStore.getState().pushToast(t("agents.merged", { branch: worktree.branch }), "success");
      }
      onClose();
    } catch (e) {
      useToastStore.getState().pushToast(String(e), "error");
    } finally {
      setBusy(false);
    }
  };

  const discard = async () => {
    if (!(await confirmAction(t("agents.discardConfirm", { branch: worktree.branch })))) return;
    setBusy(true);
    try {
      await useAgentsStore.getState().stop(session.key);
      try {
        await worktreeRemove(worktree.repoPath, worktree.path, { force: false, deleteBranch: true });
      } catch (e) {
        // git refused: uncommitted work. Said plainly, then asked again.
        if (!(await confirmAction(t("agents.discardForce", { reason: String(e) })))) return;
        await worktreeRemove(worktree.repoPath, worktree.path, { force: true, deleteBranch: true });
      }
      await useAgentsStore.getState().remove(session.key);
      onClose();
    } catch (e) {
      useToastStore.getState().pushToast(String(e), "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      titleText={worktree.branch}
      subtitle={worktree.path}
      icon={GitMerge}
      size="lg"
      scroll
      onClose={onClose}
      dismissible={!busy}
      footer={
        <>
          <Button icon={Trash2} variant="danger" disabled={busy} onClick={() => void discard()}>
            {t("agents.discardWorktree")}
          </Button>
          <Button icon={FolderOpen} disabled={busy} onClick={() => void openInVsCode(worktree.path).catch(() => {})}>
            {t("sidebar.openInVsCode")}
          </Button>
          <Button icon={GitMerge} variant="primary" pending={busy} disabled={!info || info.ahead === 0} onClick={() => void merge()}>
            {t("agents.merge")}
          </Button>
        </>
      }
    >
      {load.kind === "loading" && <p className="text-ui text-[var(--cf-text-muted)]">{t("agents.loading")}</p>}
      {load.kind === "error" && (
        <p role="alert" className="text-ui text-[var(--cf-danger)]">
          {load.message}
        </p>
      )}
      {load.kind === "ready" && !info && <p className="text-ui text-[var(--cf-text-muted)]">{t("agents.worktreeGone")}</p>}
      {info && (
        <div className="flex flex-col gap-3 text-ui">
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            <dt className="text-[var(--cf-text-muted)]">{t("agents.ahead")}</dt>
            <dd className="tabular-nums">{info.ahead}</dd>
            <dt className="text-[var(--cf-text-muted)]">{t("agents.behind")}</dt>
            <dd className="tabular-nums">{info.behind}</dd>
            <dt className="text-[var(--cf-text-muted)]">{t("agents.uncommitted")}</dt>
            <dd className="tabular-nums">{info.changed}</dd>
          </dl>
          {info.ahead === 0 && <p className="text-[var(--cf-text-muted)]">{t("agents.nothingToMerge")}</p>}
          {changedFiles.length > 0 && (
            <ul className="max-h-60 overflow-auto rounded-md border border-[var(--cf-border)] p-2 font-mono text-badge">
              {changedFiles.map((path) => (
                <li key={path} className="truncate">
                  {path}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </Modal>
  );
}
