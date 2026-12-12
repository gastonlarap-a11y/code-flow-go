import { useState } from "react";
import { ChevronsUpDown, GitBranchPlus, Layers, PanelLeftClose, PanelLeftOpen, Plus, Search, type LucideIcon } from "lucide-react";
import { useUiStore } from "../../state/uiStore";
import { usePrStore } from "../../state/prStore";
import { attentionCount, useAgentsStore } from "../../state/agentsStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useLayoutStore } from "../../state/layoutStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import { availableInGroup, type RegisteredModule } from "../../lib/modules";
import { navBadges } from "../../lib/ui/navBadges";
import { pickFolder } from "../../lib/ipc/commands";
import { CARD } from "../common/panelChrome";
import { ActivePill } from "../common/ActivePill";
import { IconButton } from "../common/IconButton";
import { ResizeHandle } from "../common/ResizeHandle";
import { Tooltip } from "../common/Tooltip";
import { CloneRepoModal } from "./CloneRepoModal";
import { ProjectRow } from "./sidebar/ProjectRow";
import { GROUP_COLORS, HOME_COLOR, NAV_BADGE, RAIL_DOT, badgeText } from "./navGroups";

/** Narrow enough to give the view its room, wide enough that a repository's name is still a name. */
const NAV_MIN = 168;
const NAV_MAX = 320;
/** Past this many repositories the list gets a filter: six fit a laptop's column without scrolling. */
const FILTER_FROM = 7;
/** The folded column: one 16px icon in a 28px row, with the padding either side. */
const NAV_RAIL = 52;

/** One id for the column: the pill slides between Home and the tools, and motion only tweens
 * between nodes sharing a `layoutId`. The repository's sections have their own (`ModuleTabs`). */
const PILL_ID = "cf-nav-pill";

const EYEBROW = "text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]";

function NavItem({
  module,
  color,
  active,
  badge,
  compact,
  onSelect,
}: {
  module: RegisteredModule;
  color: string;
  active: boolean;
  /** Explicitly `| undefined`: the repo runs with `exactOptionalPropertyTypes`, so an optional prop
   * a parent passes as `badges[id]` has to admit the miss. */
  badge?: number | undefined;
  /** The folded column: the icon alone, its name in a tooltip, its count as a dot. */
  compact: boolean;
  onSelect: () => void;
}) {
  const t = useT();
  const label = t(module.labelKey);
  const Icon: LucideIcon = module.icon;

  return (
    <Tooltip label={label} placement="right" disabled={!compact}>
      <button
        type="button"
        onClick={onSelect}
        aria-current={active ? "page" : undefined}
        // The count goes in the accessible name rather than only in the chip: a badge nobody can
        // hear is decoration.
        aria-label={badge === undefined ? label : t("nav.moduleWithBadge", { module: label, count: badge })}
        className={`cf-focusable relative flex h-7 w-full items-center gap-2 rounded-md text-left text-body text-[var(--cf-text-muted)] transition-colors hover:bg-overlay-hover hover:text-[var(--cf-text)] aria-[current=page]:text-[var(--cf-text)] ${compact ? "justify-center" : "px-2"}`}
      >
        {active && <ActivePill layoutId={PILL_ID} tint={color} />}
        {/* Positioned, so they paint above the pill: an absolutely-positioned sibling always paints
            over a static one no matter which comes first in the DOM. */}
        <Icon size={16} className="relative shrink-0" style={{ color }} aria-hidden />
        {!compact && (
          <span aria-hidden className="relative min-w-0 flex-1 truncate font-medium">
            {label}
          </span>
        )}
        {badge !== undefined &&
          (compact ? (
            <span aria-hidden className={RAIL_DOT} />
          ) : (
            <span aria-hidden className={NAV_BADGE}>
              {badgeText(badge)}
            </span>
          ))}
      </button>
    </Tooltip>
  );
}

/**
 * The column on the left: Home, the workspace's repositories, and the tools that follow none.
 *
 * It was a 72px rail of every module (UX-REDESIGN IV.7), with the repositories listed in the
 * context panel of four views — so switching repository from the agents view, the diagram or the
 * API client meant leaving it. The repositories are here now, on screen in every view, and the
 * sections of the open one moved to a row above the view (`ModuleTabs`, IV.8). What is left in the
 * column is what does not change with the repository: Home above the list, the tools below it.
 *
 * The tools are pinned to the bottom and the list scrolls by itself, so no entry moves when a
 * repository is added or the workspace changes.
 */
export function NavigationSidebar() {
  const t = useT();
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const openCommandPalette = useUiStore((s) => s.openCommandPalette);
  const activeWorkspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const workspace = useWorkspaceStore((s) => s.workspaces.find((w) => w.id === s.activeWorkspaceId));
  const projectsByWorkspace = useWorkspaceStore((s) => s.projectsByWorkspace);
  const addProject = useWorkspaceStore((s) => s.addProject);
  const navWidth = useLayoutStore((s) => s.sizes.navWidth);
  const setSize = useLayoutStore((s) => s.setSize);
  const commitSize = useLayoutStore((s) => s.commitSize);
  const compact = useLayoutStore((s) => s.navCollapsed);
  const setNavCollapsed = useLayoutStore((s) => s.setNavCollapsed);
  const [showCloneModal, setShowCloneModal] = useState(false);
  const [filter, setFilter] = useState("");

  // Only what is already loaded, and counted the same way Home's card counts it — open *and* draft.
  // Nothing is fetched for the badge: a column that triggered a round trip per project would be
  // paying for a number.
  const openPrs = usePrStore((s) =>
    Object.values(s.prsByProject)
      .flat()
      .filter((pr) => pr.status === "open" || pr.status === "draft").length,
  );
  const agentsWaiting = useAgentsStore(attentionCount);
  // The uncommitted count is the Changes tab's, which reads it for itself.
  const badges = navBadges({ uncommittedChanges: 0, openPrs, agentsWaiting });

  const projects = activeWorkspaceId ? (projectsByWorkspace[activeWorkspaceId] ?? []) : [];
  // The filter shows only where it helps and applies only where it shows: a folded column has no
  // field, and a list that shrank below the threshold must not stay filtered by a field now gone.
  const filterable = !compact && projects.length >= FILTER_FROM;
  const needle = filterable ? filter.trim().toLowerCase() : "";
  const listed = needle ? projects.filter((p) => p.name.toLowerCase().includes(needle)) : projects;

  // The guard is also the buttons' `disabled`: a handler that returns on its first line is
  // indistinguishable from a broken one, which is what it looked like when a failed workspace load
  // left the id null.
  const handleAddProject = async () => {
    if (!activeWorkspaceId) return;
    try {
      const folder = await pickFolder();
      if (folder === null) return;
      const name = folder.split(/[\\/]/).filter(Boolean).pop() ?? folder;
      await addProject({
        workspace_id: activeWorkspaceId,
        name,
        local_path: folder,
        remote_url: null,
        // No colour: `addProject` hands out the least-used one, so two repositories are told apart
        // without anyone opening Settings.
        icon: "git-branch",
        ado_org: null,
        ado_project: null,
        ado_repo_id: null,
        github_owner: null,
        github_repo: null,
        github_host: null,
      });
    } catch (e) {
      pushErrorToast(t("toast.addProjectFailed", { error: String(e) }));
    }
  };

  return (
    <>
      <nav
        aria-label={t("nav.title")}
        style={{ width: compact ? NAV_RAIL : navWidth }}
        className={`flex shrink-0 flex-col overflow-hidden ${CARD}`}
      >
        {/* `pb-2`, not the `p-1.5` it looks like it should be: the last item has always stood 2px
            above the edge, because each item's tooltip used to leave a hidden sibling behind it
            for `space-y-0.5` to space. The tooltip renders elsewhere now; the 2px stay. */}
        <div className="shrink-0 space-y-0.5 p-1.5 pb-2">
          {availableInGroup(null, null).map((module) => (
            <NavItem
              key={module.id}
              module={module}
              color={HOME_COLOR}
              active={activeView === module.id}
              badge={badges[module.id]}
              compact={compact}
              onSelect={() => setActiveView(module.id)}
            />
          ))}
        </div>

        <div
          role="group"
          aria-label={t("sidebar.projects")}
          className="flex min-h-0 flex-1 flex-col border-t border-[var(--cf-border)]"
        >
          {/* Folded, the list keeps its repositories and drops what is written about them: the
              eyebrow and the three actions, which are in the command bar and on Home. */}
          {!compact && (
            <div className="flex shrink-0 items-center justify-between py-1 pl-3.5 pr-1.5">
              {/* The heading names whose repositories these are, and switches to another
                  workspace's. Creating one stays in the status bar's menu, the one place for it. */}
              <button
                type="button"
                onClick={() => openCommandPalette("workspaces")}
                aria-label={t("nav.projectsOf", { workspace: workspace?.name ?? t("sidebar.projects") })}
                className={`cf-focusable flex min-w-0 items-center gap-1 rounded px-0.5 hover:text-[var(--cf-text)] ${EYEBROW}`}
              >
                <Layers
                  size={12}
                  className="shrink-0"
                  style={workspace ? { color: workspace.color } : undefined}
                  aria-hidden
                />
                <span className="truncate">{workspace?.name ?? t("sidebar.projects")}</span>
                <ChevronsUpDown size={11} className="shrink-0" aria-hidden />
              </button>
              <div className="flex shrink-0 items-center gap-0.5">
                {/* Both need a workspace to put the repository in. Disabled rather than silently
                    inert: a control that looks live and does nothing is the symptom that made a
                    backend failure read as a broken button. */}
                <IconButton
                  label="sidebar.cloneRepo"
                  icon={GitBranchPlus}
                  disabled={!activeWorkspaceId}
                  onClick={() => setShowCloneModal(true)}
                />
                <IconButton
                  label="sidebar.addProject"
                  icon={Plus}
                  disabled={!activeWorkspaceId}
                  onClick={handleAddProject}
                />
              </div>
            </div>
          )}
          <div
            className={`min-h-0 flex-1 space-y-0.5 overflow-y-auto overflow-x-hidden px-1.5 pb-1.5 ${compact ? "pt-1.5" : ""}`}
          >
            {filterable && (
              <label className="mb-1 flex h-7 items-center gap-1.5 rounded-md border border-[var(--cf-border)] px-2 text-[var(--cf-text-muted)] focus-within:border-[var(--cf-accent)]">
                <Search size={12} className="shrink-0" aria-hidden />
                <input
                  value={filter}
                  onChange={(event) => setFilter(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === "Escape") setFilter("");
                  }}
                  placeholder={t("nav.filterProjects")}
                  aria-label={t("nav.filterProjects")}
                  className="min-w-0 flex-1 bg-transparent text-ui text-[var(--cf-text)] outline-none"
                />
              </label>
            )}
            {listed.map((project) => (
              <ProjectRow key={project.id} project={project} compact={compact} />
            ))}
            {needle && listed.length === 0 && (
              <p className="px-2 py-1 text-ui text-[var(--cf-text-muted)]">{t("titlebar.noResults")}</p>
            )}
            {projects.length === 0 && !compact && (
              <p className="px-2 py-1 text-ui text-[var(--cf-text-muted)]">{t("sidebar.noProjects")}</p>
            )}
          </div>
        </div>

        <div
          role="group"
          aria-label={t("nav.groupTools")}
          // `pb-2` for the same 2px as the group above.
          className="shrink-0 space-y-0.5 border-t border-[var(--cf-border)] p-1.5 pb-2"
        >
          {!compact && (
            <div aria-hidden className={`px-2 py-1 ${EYEBROW}`}>
              {t("nav.groupTools")}
            </div>
          )}
          {/* None of them follows a repository, so none is disabled without one: the API client
              needs a workspace and says so itself, the other two need nothing. */}
          {availableInGroup("tools", null).map((module) => (
            <NavItem
              key={module.id}
              module={module}
              color={GROUP_COLORS.tools}
              active={activeView === module.id}
              badge={badges[module.id]}
              compact={compact}
              onSelect={() => setActiveView(module.id)}
            />
          ))}
        </div>
        <div
          className={`flex shrink-0 border-t border-[var(--cf-border)] p-1.5 ${compact ? "justify-center" : "justify-end"}`}
        >
          <IconButton
            label={compact ? "nav.expand" : "nav.collapse"}
            icon={compact ? PanelLeftOpen : PanelLeftClose}
            shortcut="panel.nav"
            onClick={() => setNavCollapsed(!compact)}
          />
        </div>
      </nav>
      {/* A folded column has one width, so there is nothing to drag. */}
      {!compact && (
        <ResizeHandle
          axis="x"
          value={navWidth}
          min={NAV_MIN}
          max={NAV_MAX}
          onChange={(w) => setSize("navWidth", w)}
          onCommit={(w) => commitSize("navWidth", w)}
        />
      )}
      {showCloneModal && activeWorkspaceId && (
        <CloneRepoModal workspaceId={activeWorkspaceId} onClose={() => setShowCloneModal(false)} />
      )}
    </>
  );
}
