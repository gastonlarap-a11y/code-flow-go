import type { Project, PullRequestSummary } from "../../types/domain";

/** Whether the repository is linked to a PR host, so its pull requests can be listed at all. */
export function isLinkedToHost(project: Project): boolean {
  return Boolean(project.github_repo || project.ado_repo_id);
}

/** The pull requests a review is for: open ones first, then drafts. */
export function reviewablePrs(prs: readonly PullRequestSummary[]): PullRequestSummary[] {
  return [...prs.filter((pr) => pr.status === "open"), ...prs.filter((pr) => pr.status === "draft")];
}
