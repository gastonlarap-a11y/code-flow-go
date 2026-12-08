import { Folder, type LucideIcon } from "lucide-react";
import { useUiStore } from "../../state/uiStore";
import { useRepoStore } from "../../state/repoStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { availableInGroup, type NavGroup, type RegisteredModule } from "../../lib/modules";
import { navBadges } from "../../lib/ui/navBadges";
import { useScrollFades } from "../../lib/ui/scrollFades";
import { uncommittedCount } from "../../lib/fileStatus";
import { CARD } from "../common/panelChrome";
import { Tooltip } from "../common/Tooltip";
import { ActivePill } from "../common/ActivePill";
import { GROUP_COLORS, GROUP_LABELS, NAV_BADGE, badgeText } from "./navGroups";

/** The groups whose modules follow the selected project — everything in this row. The tools follow
 * none and stay in the navigation column. */
const PROJECT_GROUPS: readonly NavGroup[] = ["code", "design"];

/** Its own id, never the column's: a pill shared across the two would fly between them. */
const PILL_ID = "cf-module-tabs-pill";

function ModuleTab({
  module,
  color,
  active,
  badge,
  onSelect,
}: {
  module: RegisteredModule;
  color: string;
  active: boolean;
  badge?: number | undefined;
  onSelect: () => void;
}) {
  const t = useT();
  const label = t(module.labelKey);
  const Icon: LucideIcon = module.icon;

  return (
    // The full name is the tooltip and the accessible name; the word in the tab is the short one,
    // which is what lets eight of them share one row.
    <Tooltip label={label} placement="bottom">
      <button
        type="button"
        onClick={onSelect}
        aria-current={active ? "page" : undefined}
        aria-label={badge === undefined ? label : t("nav.moduleWithBadge", { module: label, count: badge })}
        className="cf-focusable relative flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-ui font-medium text-[var(--cf-text-muted)] transition-colors hover:bg-overlay-hover hover:text-[var(--cf-text)] aria-[current=page]:text-[var(--cf-text)]"
      >
        {active && <ActivePill layoutId={PILL_ID} tint={color} />}
        <Icon size={16} className="relative shrink-0" style={{ color }} aria-hidden />
        {/* In a row too narrow for eight words, the tabs that are not open fall back to their icon
            (the tooltip names them) and the open one keeps its word. 760px: in the running app the
            eight measured 688px in English and 712px in Spanish with a one-digit badge, and a
            three-digit one adds its width. */}
        <span aria-hidden className={`relative whitespace-nowrap ${active ? "" : "@max-[760px]:hidden"}`}>
          {t(module.shortLabelKey)}
        </span>
        {badge !== undefined && (
          <span aria-hidden className={NAV_BADGE}>
            {badgeText(badge)}
          </span>
        )}
      </button>
    </Tooltip>
  );
}

/**
 * The open repository's sections, in a row above the view: its history and text (Code), and the
 * documents that describe it (Design).
 *
 * They were entries of the navigation rail. The rail's place went to the list of repositories
 * (UX-REDESIGN IV.8), and these moved here because they are the repository's: the column says which
 * one is open, this says where in it you are.
 *
 * Drawn in every view, with no tab marked while the view is not one of them — Home, the agents, the
 * API client — so going from a console to the changes of the repository it worked in is one click.
 * A navigation of buttons rather than a `tablist`: a tablist always has a selected tab.
 */
export function ModuleTabs() {
  const t = useT();
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const openCommandPalette = useUiStore((s) => s.openCommandPalette);
  const project = useWorkspaceStore((s) => s.activeProject());
  const uncommitted = useRepoStore((s) => uncommittedCount(s.status));
  // A plain folder is a supported project (GIT-039), and the history views have nothing to show in
  // one, so they leave the row rather than sitting there disabled.
  const isGitRepo = useRepoStore((s) => s.isGitRepo);
  const fadeRef = useScrollFades();

  // Nothing to list the sections of. The view under it says there is no project open.
  if (!project) return null;

  const badges = navBadges({ uncommittedChanges: uncommitted, openPrs: 0 });
  const follows = t("nav.groupFollows", { project: project.name });

  return (
    <nav
      aria-label={t("nav.projectSections", { project: project.name })}
      className={`@container flex h-10 shrink-0 items-center overflow-hidden px-1.5 ${CARD}`}
    >
      {/* Whose sections these are. The column says it too, but not once it is folded to its icons,
          and this is where the eye already is. A click lists the workspace's other repositories. */}
      <Tooltip label={project.local_path} placement="bottom">
        <button
          type="button"
          onClick={() => openCommandPalette("projects")}
          aria-label={t("nav.switchProject", { project: project.name })}
          className="cf-focusable mr-1.5 flex h-7 max-w-44 shrink-0 items-center gap-1.5 rounded-md border-r border-[var(--cf-border)] pl-1.5 pr-2.5 text-ui font-semibold text-[var(--cf-text)] hover:bg-overlay-hover"
        >
          <Folder size={14} className="shrink-0" style={{ color: project.color }} aria-hidden />
          <span aria-hidden className="truncate @max-[760px]:hidden">
            {project.name}
          </span>
        </button>
      </Tooltip>
      {/* The scroller sits inside the card so its edge fades do not fade the card's own border. */}
      <div ref={fadeRef} className="cf-scroll-fades flex h-full min-w-0 flex-1 items-center overflow-x-auto overflow-y-hidden">
        {PROJECT_GROUPS.map((group) => (
          <div
            key={group}
            role="group"
            // The followed project is part of the group's name, as it was on the rail.
            aria-label={`${t(GROUP_LABELS[group])} — ${follows}`}
            className="flex shrink-0 items-center gap-0.5 border-[var(--cf-border)] [&:not(:first-child)]:ml-1.5 [&:not(:first-child)]:border-l [&:not(:first-child)]:pl-1.5"
          >
            {availableInGroup(group, isGitRepo).map((module) => (
              <ModuleTab
                key={module.id}
                module={module}
                color={GROUP_COLORS[group]}
                active={activeView === module.id}
                badge={badges[module.id]}
                onSelect={() => setActiveView(module.id)}
              />
            ))}
          </div>
        ))}
      </div>
    </nav>
  );
}
