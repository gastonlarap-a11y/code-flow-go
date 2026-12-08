import { useState } from "react";
import { CircleDot, GitBranch, GitMerge, Loader2, Plus, Trash2, Unlink } from "lucide-react";
import { useRepoStore } from "../../../state/repoStore";
import { useUiStore } from "../../../state/uiStore";
import type { Project } from "../../../types/domain";
import { CollapsibleSection } from "../../common/CollapsibleSection";
import { SkeletonRows } from "../../common/Skeleton";
import { IconButton } from "../../common/IconButton";
import { RowActions } from "../../common/RowActions";
import { confirmAction } from "../../../state/confirmStore";
import { useT } from "../../../state/languageStore";
import {
  RemoteBranchesSection,
  RemoteUrlSection,
  StashesSection,
  UnpushedCommitsSection,
  CreateBranchForm,
} from "./GitSection";
import { PullRequestsSection } from "./PullRequestsSection";

/**
 * Everything the open project expands into: its branches, remote, stashes, unpushed commits and
 * pull requests.
 *
 * This was the block under the active row of `ProjectRow`, shown only once that row was expanded.
 * The list of projects moved to the navigation column so it is on screen in every view
 * (UX-REDESIGN IV.8), and what a project holds stayed here, in the context panel of the views that
 * read it.
 */
export function RepoDetails({ project }: { project: Project }) {
  const branches = useRepoStore((s) => s.branches);
  const checkoutBranch = useRepoStore((s) => s.checkoutBranch);
  const checkoutDetached = useRepoStore((s) => s.checkoutDetached);
  const deleteBranch = useRepoStore((s) => s.deleteBranch);
  const mergeBranch = useRepoStore((s) => s.mergeBranch);
  const checkingOutBranch = useRepoStore((s) => s.checkingOutBranch);
  const projectLoading = useRepoStore((s) => s.projectLoading);
  const repoPath = useRepoStore((s) => s.repoPath);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const t = useT();
  const [showCreateBranch, setShowCreateBranch] = useState(false);

  /**
   * Whether this project's git state is still on its way.
   *
   * Derived from the repo the store is actually pointing at, not from `projectLoading` alone. That
   * flag is set by an effect, so on the first render after a switch it still reads `false` from the
   * *previous* project: the sections below would mount against stale data, unmount a frame later
   * when the flag caught up, and mount a third time when loading finished — remounting
   * `PullRequestsSection`, and re-running its host detection, twice per switch. Comparing the paths
   * is true from the very first render.
   */
  const loading = projectLoading || repoPath !== project.local_path;
  if (loading) return <SkeletonRows count={5} className="p-0" />;

  const localBranches = branches.filter((b) => !b.is_remote);

  return (
    <div className="space-y-3">
      <CollapsibleSection
        icon={GitBranch}
        title={t("sidebar.localBranches")}
        // Open from the start: with the project list gone from above it, a panel of six closed
        // headings would open on nothing, and the branches are what it is opened for.
        defaultOpen
        action={
          <IconButton
            label="sidebar.newBranch"
            icon={Plus}
            onClick={() => setShowCreateBranch((v) => !v)}
            active={showCreateBranch}
          />
        }
      >
        {showCreateBranch && <CreateBranchForm branches={branches} onDone={() => setShowCreateBranch(false)} />}
        <div className="space-y-0.5">
          {localBranches.map((b) => {
            const isCheckingOut = checkingOutBranch === b.name;
            return (
              <div key={b.name} className="group flex items-center">
                <button
                  onClick={() => checkoutBranch(b.name)}
                  disabled={checkingOutBranch !== null}
                  className={`flex flex-1 min-w-0 items-center gap-1.5 truncate rounded-md px-1.5 py-0.5 text-left text-body disabled:cursor-wait ${
                    b.is_head
                      ? "font-semibold text-[var(--cf-accent)]"
                      : "text-[var(--cf-text-muted)] hover:bg-overlay-hover"
                  }`}
                >
                  {isCheckingOut ? (
                    <Loader2 size={10} className="shrink-0 animate-spin" />
                  ) : (
                    <CircleDot size={10} className={`shrink-0 ${b.is_head ? "opacity-100" : "opacity-30"}`} />
                  )}
                  <span className="flex-1 min-w-0 truncate">{b.name}</span>
                  {(b.ahead > 0 || b.behind > 0) && (
                    <span className="shrink-0 text-badge text-[var(--cf-text-muted)]">
                      {b.ahead > 0 && `↑${b.ahead}`}
                      {b.behind > 0 && `↓${b.behind}`}
                    </span>
                  )}
                </button>
                <RowActions
                  className="ml-1 shrink-0"
                  actions={[
                    {
                      id: "detached",
                      labelKey: "sidebar.checkoutDetached",
                      icon: Unlink,
                      disabled: checkingOutBranch !== null,
                      onSelect: () => checkoutDetached(b.name),
                    },
                    // The current branch cannot be merged into itself, and deleting it is not
                    // a thing git will do — so those two are absent rather than disabled.
                    ...(b.is_head
                      ? []
                      : [
                          {
                            id: "merge",
                            labelKey: "sidebar.mergeIntoCurrent" as const,
                            icon: GitMerge,
                            disabled: checkingOutBranch !== null,
                            onSelect: () => {
                              void mergeBranch(b.name).then((outcome) => {
                                if (outcome?.status === "conflicts") setActiveView("changes");
                              });
                            },
                          },
                          {
                            id: "delete",
                            labelKey: "sidebar.deleteBranch" as const,
                            icon: Trash2,
                            danger: true,
                            onSelect: () => {
                              void confirmAction(t("sidebar.deleteBranchConfirm", { name: b.name })).then(
                                (ok) => ok && void deleteBranch(b.name, false),
                              );
                            },
                          },
                        ]),
                  ]}
                />
              </div>
            );
          })}
          {localBranches.length === 0 && (
            <p className="px-1.5 text-ui text-[var(--cf-text-muted)]">{t("sidebar.noBranches")}</p>
          )}
        </div>
      </CollapsibleSection>

      <RemoteBranchesSection branches={branches} />

      <RemoteUrlSection />

      <StashesSection />

      <UnpushedCommitsSection />

      <PullRequestsSection project={project} />
    </div>
  );
}
