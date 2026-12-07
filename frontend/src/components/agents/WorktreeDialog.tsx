import { useEffect, useState } from "react";
import { ArrowDownToLine, FolderOpen, GitMerge, GitPullRequest, Trash2 } from "lucide-react";
import { CreatePrModal } from "../layout/CreatePrModal";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Select } from "../common/Select";
import { ChangedFilesBrowser } from "../git/ChangedFilesBrowser";
import type { DiffNotes } from "../git/DiffView";
import { WorkCheckPanel } from "./WorkCheckPanel";
import { WorkReviewPanel } from "./WorkReviewPanel";
import { TurnsPanel } from "./TurnsPanel";
import { LineCommentNote } from "./LineCommentNote";
import { Checkbox } from "../common/Checkbox";
import { commentAt, FLAG_LABEL, flagsAt, withComment, type LineComment } from "../../lib/agents/workCheck";
import { getStatus, gitPush, listBranches, openInVsCode, worktreeDiff, worktreeLand, worktreeList, worktreeMerge, worktreeRemove } from "../../lib/ipc/commands";
import { branchChoices, checkoutOf, cleanupAfterMerge, defaultMergeTarget, holdsWork, mergeChoices, type BranchChoices } from "../../lib/agents/branches";
import { reportLanding } from "../../lib/agents/worktreeEnd";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { confirmAction } from "../../state/confirmStore";
import { useToastStore } from "../../state/toastStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import type { AnalysisFinding, ParsedAnalysis } from "../../lib/parseAnalysis";
import type { AgentWorkReport, FileDiffInfo, RepoStatusInfo, Worktree } from "../../types/domain";

/** One array for "no review yet", so the panel below is not handed a new one on every render. */
const NO_FINDINGS: readonly AnalysisFinding[] = [];

type Load =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | {
      kind: "ready";
      worktree: Worktree | null;
      status: RepoStatusInfo | null;
      choices: BranchChoices;
      /** Where the chosen target is checked out — where bringing the work in leaves it (GIT-057); null when nowhere. */
      checkout: string | null;
      /** What merging into the chosen target would bring in (GIT-054); the error when it failed. */
      diff: FileDiffInfo[] | string;
    };

/**
 * An agent's worktree: what it did, and the ways out. The first is to bring its work into a branch
 * the user picks, as uncommitted changes there (GIT-057) — nothing is committed for them, and the
 * worktree and its branch go. A merge commit (GIT-053) and a draft pull request stay beside it, and
 * so does throwing it away.
 */
export function WorktreeDialog({
  session,
  closing = false,
  onClose,
}: {
  session: AgentSession;
  /** Opened by closing the console, whose worktree holds work to decide on first (AGT-038). */
  closing?: boolean;
  onClose: () => void;
}) {
  const t = useT();
  const worktree = session.worktree;
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [busy, setBusy] = useState(false);
  // Null until the user picks; the offered default is derived from the loaded branches.
  const [picked, setPicked] = useState<string | null>(null);
  // What the last check found, with the target it was made against: a check against another
  // branch says nothing about this one.
  const [report, setReport] = useState<{ target: string; found: AgentWorkReport } | null>(null);
  // What the person wrote on lines of the diff, to send back with the note (AGT-024). They live as
  // long as the dialog: they are a message being written, not a record.
  // What the AI's review found (AGT-025), kept with its target for the same reason as the check.
  const [review, setReview] = useState<{ target: string; found: ParsedAnalysis } | null>(null);
  const [delivering, setDelivering] = useState(false);
  // Whether a merge that settles removes the worktree and its branch (AGT-032).
  const [cleanup, setCleanup] = useState(true);
  // Bumped when files of the worktree were written from here (AGT-027), to read it again.
  const [reloads, setReloads] = useState(0);
  // A pull request is opened on a project's host: a console launched outside any project has none.
  const project = useWorkspaceStore((s) =>
    session.projectId ? (Object.values(s.projectsByWorkspace).flat().find((p) => p.id === session.projectId) ?? null) : null,
  );
  const [comments, setComments] = useState<LineComment[]>([]);
  const [commenting, setCommenting] = useState(false);
  const [editing, setEditing] = useState<{ path: string; line: number } | null>(null);

  const target = load.kind === "ready" ? (picked ?? defaultMergeTarget(worktree?.base ?? null, load.choices)) : null;
  const reviewed = review && review.target === target ? review.found : null;

  useEffect(() => {
    if (!worktree) return;
    let alive = true;
    void (async () => {
      try {
        const branches = mergeChoices(branchChoices(await listBranches(worktree.repoPath)), worktree.branch);
        const against = picked ?? defaultMergeTarget(worktree.base, branches) ?? undefined;
        const [all, status, diff] = await Promise.all([
          worktreeList(worktree.repoPath, against),
          getStatus(worktree.path).catch(() => null),
          // A diff that fails costs the preview, not the merge: said in its place, below.
          against ? worktreeDiff(worktree.repoPath, worktree.branch, against).catch((e: unknown) => String(e)) : [],
        ]);
        if (alive) {
          setLoad({
            kind: "ready",
            worktree: all.find((w) => w.branch === worktree.branch) ?? null,
            status,
            choices: branches,
            checkout: checkoutOf(all, against ?? null)?.path ?? null,
            diff,
          });
        }
      } catch (e) {
        if (alive) setLoad({ kind: "error", message: String(e) });
      }
    })();
    return () => {
      alive = false;
    };
  }, [worktree, picked, reloads]);

  if (!worktree) return null;
  const info = load.kind === "ready" ? load.worktree : null;
  // The flags of the last check, written under the lines they are about (AGT-023). Only when there
  // is one to write: a diff that carries notes can only be read unified.
  const checked = report?.target === target ? report.found : null;
  const hasLineFlags = !!checked?.flags.some((flag) => flag.line > 0);
  // And the person's own comments, written the same way (AGT-024). While commenting, each line
  // number is the button that opens one.
  const diffNotes: DiffNotes | undefined =
    hasLineFlags || commenting || comments.length > 0
      ? {
          line: (path, newLine) => {
            const flags = flagsAt(checked, path, newLine);
            const comment = commentAt(comments, path, newLine);
            const isEditing = editing?.path === path && editing.line === newLine;
            if (flags.length === 0 && !comment && !isEditing) return null;
            return (
              <>
                {flags.length > 0 && (
                  <p className="px-3 py-1 font-sans text-badge text-[var(--cf-warning)]">
                    {flags.map((flag) => t(FLAG_LABEL[flag.kind])).join(" · ")}
                  </p>
                )}
                {(comment || isEditing) && (
                  <LineCommentNote
                    // A new key per face, so the field starts from the comment as it now is.
                    key={isEditing ? "edit" : "read"}
                    text={comment?.text ?? ""}
                    editing={isEditing}
                    onEdit={() => setEditing({ path, line: newLine })}
                    onSave={(text) => {
                      setComments((all) => withComment(all, { path, line: newLine, text }));
                      setEditing(null);
                    }}
                  />
                )}
              </>
            );
          },
          ...(commenting
            ? { pick: { label: t("agents.comment.onLine"), onPick: (path: string, line: number) => setEditing({ path, line }) } }
            : {}),
        }
      : undefined;
  const choices = load.kind === "ready" ? load.choices : null;
  const intoCheckedOut = !!target && target === choices?.current;
  const checkout = load.kind === "ready" ? load.checkout : null;
  const changedFiles =
    load.kind === "ready" && load.status
      ? [...load.status.staged, ...load.status.unstaged, ...load.status.untracked].map((f) => f.path)
      : [];

  const merge = async () => {
    if (!target) return;
    const ok = await confirmAction(
      info && info.changed > 0
        ? t("agents.mergeConfirmDirty", { branch: worktree.branch, target, n: info.changed })
        : t("agents.mergeConfirm", { branch: worktree.branch, target }),
      false,
      t("agents.merge"),
    );
    if (!ok) return;
    setBusy(true);
    try {
      const outcome = await worktreeMerge(worktree.repoPath, worktree.branch, target);
      if (outcome.status === "conflicts" && intoCheckedOut) {
        // The repository is mid-merge now; the conflict panel lives in Changes, on that project.
        useToastStore.getState().pushToast(t("agents.mergeConflicts", { n: outcome.conflicts.length }), "info");
        const project = useWorkspaceStore.getState().activeProject();
        if (project?.local_path === worktree.repoPath) useUiStore.getState().setActiveView("changes");
      } else if (outcome.status === "conflicts") {
        // Nothing was written: the conflicts are resolved where the target is checked out.
        useToastStore.getState().pushToast(t("agents.mergeConflictsElsewhere", { n: outcome.conflicts.length, target }), "info");
        return;
      } else {
        useToastStore.getState().pushToast(t("agents.merged", { branch: worktree.branch, target }), "success");
      }
      // The work is in the target now: what it was done in goes with it, when asked (AGT-032).
      const after = cleanupAfterMerge(cleanup, outcome.status, info?.changed ?? 0);
      if (after === "keep_uncommitted") {
        useToastStore.getState().pushToast(t("agents.mergeKeptUncommitted", { n: info?.changed ?? 0 }), "info");
      } else if (after === "remove") {
        await useAgentsStore.getState().stop(session.key);
        await worktreeRemove(worktree.repoPath, worktree.path, { force: false, deleteBranch: true });
        await useAgentsStore.getState().remove(session.key);
        // A task whose console this was is finished: its work is merged and its console is gone.
        const tasks = useAgentTasksStore.getState();
        const task = tasks.tasks.find((held) => held.console_key === session.key);
        if (task) await tasks.save({ ...task, status: "done", console_key: "" });
      }
      onClose();
    } catch (e) {
      useToastStore.getState().pushToast(String(e), "error");
    } finally {
      setBusy(false);
    }
  };

  // The way out offered first (GIT-057): the work arrives where the target is checked out as
  // uncommitted changes, and the worktree, its branch and this console go.
  const land = async () => {
    if (!target) return;
    if (!(await confirmAction(t("agents.landConfirm", { branch: worktree.branch, target }), false, t("agents.land")))) return;
    setBusy(true);
    try {
      // Stopped first: what is brought in is the worktree as it stands, not as an agent is still writing it.
      await useAgentsStore.getState().stop(session.key);
      const outcome = await worktreeLand(worktree.repoPath, worktree.path, target);
      reportLanding(outcome, worktree.branch);
      // A worktree git would not remove keeps its console, which is where it is discarded from.
      if (outcome.removed) await useAgentsStore.getState().remove(session.key);
      // A task whose console this was is finished: its work is in the person's branch.
      const tasks = useAgentTasksStore.getState();
      const task = tasks.tasks.find((held) => held.console_key === session.key);
      if (task) await tasks.save({ ...task, status: "done", console_key: outcome.removed ? "" : task.console_key });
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

  // The third way out (AGT-026): neither merged here nor thrown away, but offered for review on the
  // project's host. Only what is committed travels, so anything that is not is said first.
  const deliver = async () => {
    if (info && info.changed > 0 && !(await confirmAction(t("agents.draftPrUncommitted", { n: info.changed }), false, t("agents.draftPr")))) {
      return;
    }
    setDelivering(true);
  };

  if (delivering && project && target) {
    return (
      <CreatePrModal
        project={project}
        delivery={{ source: worktree.branch, target, push: () => gitPush(worktree.path, true) }}
        // Back to the worktree: cancelling the pull request is not closing what was being looked at.
        onClose={() => setDelivering(false)}
        // The worktree stays: its branch is the pull request's, and the agent may be sent back to it.
        onCreated={onClose}
      />
    );
  }

  return (
    <Modal
      titleText={worktree.branch}
      subtitle={worktree.path}
      icon={GitMerge}
      size="3xl"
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
          {project && (
            <Button icon={GitPullRequest} disabled={busy || !info || !target || info.ahead === 0} onClick={() => void deliver()}>
              {t("agents.draftPr")}
            </Button>
          )}
          <Button icon={GitMerge} disabled={busy || !info || !target || info.ahead === 0} onClick={() => void merge()}>
            {t("agents.mergeCommit")}
          </Button>
          <Button
            icon={ArrowDownToLine}
            variant="primary"
            pending={busy}
            disabled={!info || !target || !checkout || !holdsWork(info)}
            onClick={() => void land()}
          >
            {t("agents.land")}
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
      {info && choices && target && (
        <div className="flex flex-col gap-3 text-ui">
          {closing && (
            <p role="status" className="rounded-md border border-[var(--cf-warning)] p-2 text-[var(--cf-text)]">
              {t("agents.closeHoldsWork")}
            </p>
          )}
          <label className="flex flex-col gap-1 text-[var(--cf-text-muted)]">
            {t("agents.mergeTarget")}
            <Select
              value={target}
              onChange={setPicked}
              ariaLabel={t("agents.mergeTarget")}
              disabled={busy}
              options={choices.local.map((b) => ({ value: b, label: b === choices.current ? t("agents.branchCurrent", { branch: b }) : b }))}
            />
            {/* Where bringing it in leaves the work, or why it cannot. */}
            {checkout ? (
              <span className="text-badge">
                {t("agents.landHint", { target })}
                {!intoCheckedOut && ` ${t("agents.landElsewhere", { target, path: checkout })}`}
              </span>
            ) : (
              <span className="text-badge text-[var(--cf-warning)]">{t("agents.landNoCheckout", { target })}</span>
            )}
          </label>
          {/* Only what a merge commit does afterwards: bringing the work in always removes them. */}
          <label className="flex items-center gap-2 text-[var(--cf-text)]">
            <Checkbox checked={cleanup} onChange={setCleanup} disabled={busy} />
            {t("agents.mergeCleanup")}
          </label>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            <dt className="text-[var(--cf-text-muted)]">{t("agents.ahead", { target })}</dt>
            <dd className="tabular-nums">{info.ahead}</dd>
            <dt className="text-[var(--cf-text-muted)]">{t("agents.behind", { target })}</dt>
            <dd className="tabular-nums">{info.behind}</dd>
            <dt className="text-[var(--cf-text-muted)]">{t("agents.uncommitted")}</dt>
            <dd className="tabular-nums">{info.changed}</dd>
          </dl>
          {info.ahead === 0 && <p className="text-[var(--cf-text-muted)]">{t("agents.nothingToMerge", { target })}</p>}
          <TurnsPanel path={worktree.path} onRestored={() => setReloads((n) => n + 1)} />
          <WorkReviewPanel
            session={session}
            target={target}
            review={reviewed}
            onReview={(found) => setReview(found ? { target, found } : null)}
          />
          <WorkCheckPanel
            session={session}
            target={target}
            report={report?.target === target ? report.found : null}
            onReport={(found) => setReport(found ? { target, found } : null)}
            comments={comments}
            reviewFindings={reviewed?.findings ?? NO_FINDINGS}
            onSent={() => {
              useToastStore.getState().pushToast(t("agents.check.sent"), "success");
              onClose();
            }}
          />
          {load.kind === "ready" && info.ahead > 0 && (
            <section className="flex flex-col gap-1">
              <div className="flex items-center gap-2">
                <h3 className="flex-1 text-[var(--cf-text-muted)]">{t("agents.diffTitle")}</h3>
                {typeof load.diff !== "string" && load.diff.length > 0 && (
                  <label className="flex items-center gap-2 text-[var(--cf-text)]">
                    <Checkbox checked={commenting} onChange={setCommenting} />
                    {t("agents.comment.mode")}
                  </label>
                )}
              </div>
              {commenting && <p className="text-badge text-[var(--cf-text-muted)]">{t("agents.comment.hint")}</p>}
              {typeof load.diff === "string" ? (
                <p role="alert" className="text-[var(--cf-danger)]">
                  {load.diff}
                </p>
              ) : load.diff.length === 0 ? (
                <p className="text-[var(--cf-text-muted)]">{t("agents.diffEmpty", { target })}</p>
              ) : (
                <div className="h-[28rem] overflow-hidden rounded-md border border-[var(--cf-border)]">
                  <ChangedFilesBrowser files={load.diff} notes={diffNotes} />
                </div>
              )}
            </section>
          )}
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
