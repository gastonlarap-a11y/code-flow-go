import { Check, Code2, Folder, FolderInput, FolderOpen, RefreshCw } from "lucide-react";
import { FETCH_ON_OPEN_CHOICES } from "../../../lib/lastFetch";
import { useWorkspaceStore } from "../../../state/workspaceStore";
import { useUiStore } from "../../../state/uiStore";
import { projectAttentionCount, useAgentsStore } from "../../../state/agentsStore";
import { revealInFileManager, openInVsCode } from "../../../lib/ipc/commands";
import type { Project } from "../../../types/domain";
import { RowActions } from "../../common/RowActions";
import { Tooltip } from "../../common/Tooltip";
import { pushErrorToast } from "../../../state/toastStore";
import { useT } from "../../../state/languageStore";
import { NAV_BADGE, badgeText } from "../navGroups";

/**
 * One repository in the navigation column: pick it, and everything that follows a project follows
 * this one.
 *
 * It used to be a row of the context panel that also expanded into the project's branches, stashes
 * and pull requests. The list is in the navigation column now, on screen in every view
 * (UX-REDESIGN IV.8), so the row is only the choice; what a project holds is `RepoDetails`.
 */
export function ProjectRow({ project }: { project: Project }) {
  const isActive = useWorkspaceStore((s) => s.activeProjectId === project.id);
  const setActiveProject = useWorkspaceStore((s) => s.setActiveProject);
  const workspaces = useWorkspaceStore((s) => s.workspaces);
  const moveProject = useWorkspaceStore((s) => s.moveProject);
  const setProjectFetchOnOpen = useWorkspaceStore((s) => s.setProjectFetchOnOpen);
  const waiting = useAgentsStore((s) => projectAttentionCount(s, project.id));
  const t = useT();

  /**
   * Picking a repository changes what the app follows and leaves the view alone: the point of the
   * list being always on screen is switching repository from the agents view, or the diagram,
   * without being taken somewhere else. Home is the exception — it is the screen for choosing a
   * repository, so choosing one there opens it, which is what Home's own cards do.
   */
  const select = () => {
    setActiveProject(project.id);
    const ui = useUiStore.getState();
    if (ui.activeView === "home") ui.setActiveView("graph");
  };

  const otherWorkspaces = workspaces.filter((w) => w.id !== project.workspace_id);
  const report = (err: unknown) => pushErrorToast(String(err));

  return (
    <div
      className={`group flex items-center gap-0.5 rounded-md pr-1 text-body ${
        isActive
          ? "bg-[var(--cf-accent-soft)] text-[var(--cf-text)]"
          : "text-[var(--cf-text-muted)] hover:bg-overlay-hover hover:text-[var(--cf-text)]"
      }`}
    >
      {/* The full path is the tooltip: the name alone does not tell two checkouts of one repository
          apart, and a long name is cut by the column's width. */}
      <Tooltip label={project.local_path} placement="right">
        <button
          type="button"
          onClick={select}
          aria-current={isActive ? "true" : undefined}
          // The count goes in the accessible name rather than only in the chip, as on the modules.
          aria-label={
            waiting > 0 ? t("nav.projectWaiting", { project: project.name, count: waiting }) : project.name
          }
          className="cf-focusable flex h-7 min-w-0 flex-1 items-center gap-2 rounded-md px-2 text-left"
        >
          {/* The colour is the glyph's, not a fill behind it — the same ink the status bar's pill
              uses, measured at 4.5:1 by `accentStore.test.ts`. */}
          <Folder size={16} className="shrink-0" style={{ color: project.color }} aria-hidden />
          <span aria-hidden className="min-w-0 flex-1 truncate font-medium">
            {project.name}
          </span>
          {waiting > 0 && (
            <span aria-hidden className={NAV_BADGE}>
              {badgeText(waiting)}
            </span>
          )}
        </button>
      </Tooltip>
      {/* Everything the row can do besides being picked, in the one place that is always there. */}
      <RowActions
        className="shrink-0"
        actions={[
          {
            id: "reveal",
            labelKey: "sidebar.revealInFileManager",
            icon: FolderOpen,
            onSelect: () => void revealInFileManager(project.local_path).catch(report),
          },
          {
            id: "vscode",
            labelKey: "sidebar.openInVsCode",
            icon: Code2,
            onSelect: () => void openInVsCode(project.local_path).catch(report),
          },
          ...otherWorkspaces.map((ws) => ({
            id: `move-${ws.id}`,
            labelKey: "sidebar.moveToNamedWorkspace" as const,
            labelParams: { name: ws.name },
            icon: FolderInput,
            onSelect: () => void moveProject(project.id, project.workspace_id, ws.id).catch(report),
          })),
          // The project's own answer to "fetch when I am opened?" (GIT-056): the three choices,
          // the one in force marked and not selectable again.
          ...FETCH_ON_OPEN_CHOICES.map(({ mode, labelKey }) => {
            const current = (project.fetch_on_open ?? null) === mode;
            return {
              id: `fetch-on-open-${mode ?? "default"}`,
              labelKey: current ? ("sidebar.fetchOnOpenCurrent" as const) : ("sidebar.fetchOnOpenChoice" as const),
              labelParams: { choice: t(labelKey) },
              icon: current ? Check : RefreshCw,
              disabled: current,
              onSelect: () => void setProjectFetchOnOpen(project.id, project.workspace_id, mode).catch(report),
            };
          }),
        ]}
      />
    </div>
  );
}
