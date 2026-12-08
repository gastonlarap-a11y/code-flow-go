import { useEffect } from "react";
import { GitPullRequest } from "lucide-react";
import { usePrStore } from "../../state/prStore";
import { useUiStore } from "../../state/uiStore";
import { useT } from "../../state/languageStore";
import { SkeletonRows } from "../common/Skeleton";
import { isLinkedToHost, reviewablePrs } from "./reviewablePrs";
import type { Project, PullRequestSummary } from "../../types/domain";

// A stable reference for "not loaded yet": a fresh `[]` from the selector reads as a change on
// every render and loops.
const NONE: PullRequestSummary[] = [];

/**
 * The repository's pull requests still open for review, above its saved reviews.
 *
 * The same list the repository column keeps in a section that starts folded, brought to where a
 * review starts: picking one is what the AI panel's PR tab waits for. The list is read from
 * `prStore`, so both places show the same PRs and refreshing one refreshes the other.
 */
export function OpenPullRequests({ project }: { project: Project }) {
  const t = useT();
  const linked = isLinkedToHost(project);
  const prs = usePrStore((s) => s.prsByProject[project.id] ?? NONE);
  const loaded = usePrStore((s) => project.id in s.prsByProject);
  const loading = usePrStore((s) => s.loadingProjectId === project.id);
  const loadError = usePrStore((s) => s.loadErrorByProject[project.id]);
  const selectedPr = usePrStore((s) => s.selectedPr);
  const selectPr = usePrStore((s) => s.selectPr);
  const loadPullRequests = usePrStore((s) => s.loadPullRequests);
  const openAiPanel = useUiStore((s) => s.openAiPanel);

  // Loaded once per repository if the column has not already done it.
  useEffect(() => {
    if (linked && !loaded && !usePrStore.getState().loadingProjectId) void loadPullRequests(project.id);
  }, [linked, loaded, loadPullRequests, project.id]);

  const open = reviewablePrs(prs);

  return (
    <section className="mb-6">
      <h3 className="mb-2 text-badge font-semibold uppercase text-[var(--cf-text-muted)]">
        {t("review.openPrs")}
        {loaded && ` (${open.length})`}
      </h3>
      {!linked ? (
        <p className="text-ui text-[var(--cf-text-muted)]">{t("review.notLinked")}</p>
      ) : loading && !loaded ? (
        <SkeletonRows count={2} />
      ) : loadError ? (
        <p className="text-ui text-[var(--cf-danger)]">{loadError}</p>
      ) : open.length === 0 ? (
        <p className="text-ui text-[var(--cf-text-muted)]">{t("review.noOpenPrs")}</p>
      ) : (
        <ul className="space-y-1">
          {open.map((pr) => (
            <li key={pr.id}>
              <button
                type="button"
                onClick={() => {
                  selectPr(pr);
                  openAiPanel();
                }}
                className={`cf-focusable flex w-full items-center gap-2 rounded-[var(--radius-control)] px-2 py-1.5 text-left text-ui ${
                  selectedPr?.id === pr.id
                    ? "bg-[var(--cf-accent-soft)] text-[var(--cf-accent)]"
                    : "hover:bg-overlay-hover"
                }`}
              >
                <GitPullRequest size={14} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
                <span className="min-w-0 flex-1 truncate">{pr.title}</span>
                <span className="shrink-0 text-badge text-[var(--cf-text-muted)]">
                  #{pr.id}
                  {pr.status === "draft" && ` · ${t("review.draft")}`}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
