import { useEffect, useState } from "react";
import { ArrowDown } from "lucide-react";
import { mergeBranch } from "../../lib/ipc/commands";
import { followBadge } from "../../lib/agents/worktreeFollow";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { confirmAction } from "../../state/confirmStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import { Tooltip } from "../common/Tooltip";

/** How many paths a tooltip names before it only counts them. */
const TIP_FILES = 6;

/**
 * Whether a console's worktree lacks what the branch it was made from gained since (AGT-041):
 * nothing while it is current; "↓N base" otherwise, which merges the base in when the agent's branch
 * has commits of its own — the one case nobody else may decide.
 */
export function WorktreeFollowBadge({ session }: { session: AgentSession }) {
  const t = useT();
  const sync = useAgentsStore((s) => s.worktreeSyncs[session.key]);
  const followBase = useAgentsStore((s) => s.followBase);
  const [merging, setMerging] = useState(false);

  // Looked at when the pane appears: the base may have moved while the view was closed.
  useEffect(() => {
    void followBase(session.key);
  }, [followBase, session.key]);

  const badge = followBadge(sync);
  if (!badge || !sync || !session.worktree) return null;

  const files =
    sync.files.length > TIP_FILES
      ? `${sync.files.slice(0, TIP_FILES).join(", ")} … (+${sync.files.length - TIP_FILES})`
      : sync.files.join(", ");
  const params = { base: sync.base, count: sync.behind, files };
  const tip =
    badge === "diverged"
      ? t("agents.followDivergedTip", params)
      : badge === "blocked"
        ? t("agents.followBlockedTip", params)
        : t("agents.followBehindTip", params);
  const label = t("agents.followBadge", { count: sync.behind, base: sync.base });
  const chip = "flex shrink-0 items-center gap-0.5 rounded px-1.5 text-badge text-[var(--cf-warning)]";

  if (badge !== "diverged") {
    return (
      <Tooltip label={tip}>
        {/* Focusable so the reason is reachable from the keyboard too. */}
        <span tabIndex={0} aria-label={tip} className={`cf-focusable ${chip}`}>
          <ArrowDown size={11} aria-hidden />
          {label}
        </span>
      </Tooltip>
    );
  }

  const worktree = session.worktree;
  const merge = async () => {
    const named = { target: sync.target, title: session.title };
    if (!(await confirmAction(t("agents.followMergeConfirm", named), false))) return;
    setMerging(true);
    try {
      const outcome = await mergeBranch(worktree.path, sync.target);
      if (outcome.status === "conflicts") {
        pushErrorToast(t("agents.followConflicts", { ...named, files: outcome.conflicts.join(", ") }));
      } else {
        useToastStore.getState().pushToast(t("agents.followMerged", named), "info");
      }
    } catch (error) {
      pushErrorToast(String(error));
    } finally {
      setMerging(false);
      void followBase(session.key, true);
    }
  };

  return (
    <Tooltip label={tip}>
      <button
        type="button"
        disabled={merging}
        aria-label={tip}
        onClick={() => void merge()}
        className={`cf-focusable hover:bg-overlay-hover disabled:opacity-50 ${chip}`}
      >
        <ArrowDown size={11} aria-hidden />
        {label}
      </button>
    </Tooltip>
  );
}
