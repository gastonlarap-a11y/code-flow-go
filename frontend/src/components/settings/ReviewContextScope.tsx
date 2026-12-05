import { Select } from "../common/Select";
import { useT } from "../../state/languageStore";
import type { Project, ReviewContext } from "../../types/domain";

/**
 * Which reviews a context briefs (REVIEW-057): every one of the workspace, or one project's alone —
 * so that one repository's documents do not brief the review of another beside it.
 */
export function ReviewContextScope({
  context,
  projects,
  onChange,
}: {
  context: ReviewContext;
  /** The workspace's projects, as the sidebar lists them. */
  projects: readonly Project[];
  onChange: (scope: Pick<ReviewContext, "project_id">) => void;
}) {
  const t = useT();
  const known = projects.some((p) => p.id === context.project_id);
  const options = [
    { value: "", label: t("settings.contextScopeWorkspace") },
    ...projects.map((p) => ({ value: p.id, label: t("settings.contextScopeProject", { name: p.name }) })),
    // A context whose project moved to another workspace briefs nothing until the person picks again.
    ...(context.project_id && !known ? [{ value: context.project_id, label: t("settings.contextScopeGone") }] : []),
  ];

  return (
    <label className="mb-2 flex flex-col gap-1 text-body text-[var(--cf-text-muted)]">
      {t("settings.contextScope")}
      <Select
        value={context.project_id}
        onChange={(project_id) => onChange({ project_id })}
        ariaLabel={t("settings.contextScope")}
        options={options}
      />
      {context.project_id && <span className="text-caption">{t("settings.contextScopeHint")}</span>}
    </label>
  );
}
