import { useState } from "react";
import { resolveFindingInWorktree, resolveFindingWithAi } from "../../lib/ipc/commands";
import { describeWorktreeFix } from "../../lib/worktreeFix";
import { isCancellation, newRunId, useAiRunStore } from "../../state/aiRunStore";
import { useRepoStore } from "../../state/repoStore";
import { useResolutionsStore } from "../../state/resolutionsStore";
import { confirmAction } from "../../state/confirmStore";
import { pushErrorToast } from "../../state/toastStore";
import { useT } from "../../state/languageStore";

/** Shared by `FindingCard` and `PrCommentCard` — applies a fix via Claude for whatever
 * instruction text `resolve()` is given. For a PR finding/comment (`prSourceBranch` set) while
 * the checkout is on another branch, the fix is made in a worktree of the PR's branch and ends as
 * a commit on a branch of its own (AI-062); on the PR's branch itself it edits the working tree,
 * as it does for an analysis of local changes.
 *
 * When `resolutionKey` is given the outcome is remembered in the persistent
 * [`useResolutionsStore`] keyed by it, so it survives unmounting the card (switching repos,
 * reopening the PR, restarting). Without a key it falls back to ephemeral local state.
 *
 * A file of its own so `FindingCard.tsx` exports only components, which is what lets Vite
 * hot-swap it in place. */
export function useResolveWithAi(
  projectId: string | undefined,
  prSourceBranch: string | undefined,
  resolutionKey?: string,
) {
  const t = useT();
  const [resolving, setResolving] = useState(false);
  const [runId, setRunId] = useState<string | null>(null);
  const [localResolution, setLocalResolution] = useState<string | null>(null);
  const persisted = useResolutionsStore((s) =>
    projectId && resolutionKey ? s.byProject[projectId]?.[resolutionKey]?.text ?? null : null,
  );
  const resolution = resolutionKey ? persisted : localResolution;

  const record = (text: string) => {
    if (projectId && resolutionKey) useResolutionsStore.getState().save(projectId, resolutionKey, text);
    else setLocalResolution(text);
  };
  const clearResolution = () => {
    if (projectId && resolutionKey) useResolutionsStore.getState().clear(projectId, resolutionKey);
    else setLocalResolution(null);
  };

  const resolve = async (promptText: string, label = "") => {
    if (!projectId) return;
    // The checkout is on another branch than the one the finding is about: the fix is made in a
    // worktree of that branch and the checkout is left exactly as it is (AI-062). This used to
    // move the checkout there, and refused outright when there was work in progress.
    const apart = prSourceBranch && useRepoStore.getState().status?.current_branch !== prSourceBranch ? prSourceBranch : null;
    if (apart && !(await confirmAction(t("finding.confirmWorktree", { branch: apart }), false))) return;

    // A fix writes to the working tree, so it's the run that most needs to be watchable and
    // stoppable — the id ties both to this particular fix.
    const id = newRunId("fix");
    setRunId(id);
    useAiRunStore.getState().start(id);
    setResolving(true);
    try {
      if (apart) {
        record(describeWorktreeFix(await resolveFindingInWorktree(projectId, promptText, apart, label, id), t));
      } else {
        record(await resolveFindingWithAi(projectId, promptText, id));
      }
    } catch (e) {
      // Stopping is a decision, not a failure — no error toast for it.
      if (!isCancellation(e)) pushErrorToast(String(e));
    } finally {
      useAiRunStore.getState().finish(id);
      setResolving(false);
    }
  };

  return { resolving, resolution, resolve, clearResolution, runId };
}
