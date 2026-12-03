import { PanelLeftClose, PanelLeftOpen, PanelRight, type LucideIcon } from "lucide-react";
import { useUiStore } from "../../state/uiStore";
import { useRepoStore } from "../../state/repoStore";
import { usePrStore } from "../../state/prStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { NAV_GROUPS, availableInGroup, type NavGroup, type RegisteredModule } from "../../lib/modules";
import { navBadges } from "../../lib/ui/navBadges";
import { uncommittedCount } from "../../lib/fileStatus";
import { CARD } from "../common/panelChrome";
import { IconButton } from "../common/IconButton";
import { ActivePill } from "../common/ActivePill";
import type { TranslationKey } from "../../lib/i18n/translations";

const RAIL_WIDTH = 48;
const EXPANDED_WIDTH = 208;

/** One id for the whole column: the pill has to slide between the groups, and motion only tweens
 * between nodes sharing a `layoutId`. */
const PILL_ID = "cf-nav-pill";

const GROUP_LABELS: Record<NavGroup, TranslationKey> = {
  code: "nav.groupCode",
  design: "nav.groupDesign",
  tools: "nav.groupTools",
};

/**
 * The groups whose heading names the selected project, because everything under them changes when
 * a different one is picked. Tools carries no such name — and no "global" either, which the API
 * client (per workspace) would make false.
 */
const FOLLOWS_PROJECT: ReadonlySet<NavGroup> = new Set(["code", "design"]);

function NavItem({
  module,
  active,
  badge,
  collapsed,
  disabled,
  onSelect,
}: {
  module: RegisteredModule;
  active: boolean;
  /** Explicitly `| undefined`: the repo runs with `exactOptionalPropertyTypes`, so an optional prop
   * a parent passes as `badges[id]` has to admit the miss. */
  badge?: number | undefined;
  collapsed: boolean;
  disabled: boolean;
  onSelect: () => void;
}) {
  const t = useT();
  const label = t(module.labelKey);
  const Icon: LucideIcon = module.icon;

  // Collapsed, the label *is* the tooltip, which is the whole reason the rail can drop it: the
  // accessible name comes from the same string either way.
  if (collapsed) {
    return (
      <div className="relative flex justify-center">
        {active && <ActivePill layoutId={PILL_ID} />}
        {/* Positioned, so it paints above the pill. An absolutely-positioned sibling always paints
            over a static one no matter which comes first in the DOM, and without this the pill
            covered the glyph outright: the active rail entry rendered as a solid accent block. */}
        <span className="relative flex">
          <IconButton
            label={module.labelKey}
            icon={Icon}
            active={active}
            disabled={disabled}
            onClick={onSelect}
          />
        </span>
        {badge !== undefined && (
          <span
            aria-hidden
            className="pointer-events-none absolute right-1 top-0.5 h-1.5 w-1.5 rounded-full bg-[var(--cf-accent)]"
          />
        )}
      </div>
    );
  }

  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onSelect}
      aria-current={active ? "page" : undefined}
      // The count goes in the accessible name rather than only in the pill: a badge nobody can
      // hear is decoration.
      aria-label={badge === undefined ? undefined : t("nav.moduleWithBadge", { module: label, count: badge })}
      className="cf-focusable relative flex h-8 w-full items-center gap-2 rounded-md px-2 text-ui font-medium text-[var(--cf-text)] transition-colors hover:bg-overlay-hover disabled:opacity-40 disabled:hover:bg-transparent"
    >
      {active && <ActivePill layoutId={PILL_ID} />}
      <span className="relative flex min-w-0 flex-1 items-center gap-2">
        <Icon size={14} className="shrink-0" aria-hidden />
        <span className="min-w-0 flex-1 truncate text-left">{label}</span>
        {badge !== undefined && (
          <span
            aria-hidden
            className="shrink-0 rounded-full bg-[var(--cf-accent-soft)] px-1.5 text-badge font-semibold tabular-nums text-[var(--cf-accent)]"
          >
            {badge}
          </span>
        )}
      </span>
    </button>
  );
}

/**
 * Where you can go, and nowhere else.
 *
 * v1's sidebar was a drawer holding workspaces, projects, branches, stashes and pull requests, and
 * the module switcher was a separate strip of tabs above the view. Phase 2 removed that strip on
 * the promise this would replace it, so until this file existed the app had no visible way to
 * change module at all — only `Mod+1..4` and the command bar. This is the promise being kept:
 * modules only, with the drawer's old contents moved one column right into `ContextPanel`.
 *
 * Grouped by what a module is for — Code, Design, Tools (`AppModule.group`) — rather than by the
 * scope it follows, which put the schema designer and the diagrams under "Repository" beside the
 * commit graph. The scope is still spelled out: the Code and Design headings name the project they
 * follow, so it reads at a glance why their contents change on a repo switch and Tools' do not.
 */
export function NavigationSidebar() {
  const t = useT();
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const collapsed = useUiStore((s) => s.navRailCollapsed);
  const toggleNavRail = useUiStore((s) => s.toggleNavRail);
  const contextPanelOpen = useUiStore((s) => s.contextPanelOpen);
  const toggleContextPanel = useUiStore((s) => s.toggleContextPanel);
  const project = useWorkspaceStore((s) => s.activeProject());

  // Every hook the badges need runs here, unconditionally and in a fixed order, so the `.map()`
  // below stays hook-free and rules-of-hooks holds no matter how the registry grows.
  const uncommitted = useRepoStore((s) => uncommittedCount(s.status));
  // Only what is already loaded, and counted the same way Home's card counts it — open *and* draft.
  // Nothing is fetched for the badge: the PR lists arrive when the repo context panel mounts, and a
  // sidebar that triggered a round trip per project would be paying for a number.
  const openPrs = usePrStore((s) =>
    Object.values(s.prsByProject)
      .flat()
      .filter((pr) => pr.status === "open" || pr.status === "draft").length,
  );
  const badges = navBadges({ uncommittedChanges: uncommitted, openPrs });

  // A plain folder is a supported project (GIT-039), and the history views have nothing to show in
  // one, so they leave the list rather than sitting there disabled.
  const isGitRepo = useRepoStore((s) => s.isGitRepo);

  // Home first and unheaded, then the three headings in their fixed order.
  const groups = [
    { group: null, modules: availableInGroup(null, isGitRepo) },
    ...NAV_GROUPS.map((group) => ({ group, modules: availableInGroup(group, isGitRepo) })),
  ];

  return (
    <nav
      aria-label={t("nav.title")}
      style={{ width: collapsed ? RAIL_WIDTH : EXPANDED_WIDTH }}
      className={`flex shrink-0 flex-col overflow-hidden ${CARD}`}
    >
      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {groups.map(({ group, modules }) => {
          const headingId = group === null ? undefined : `cf-nav-group-${group}`;
          const followed = group !== null && FOLLOWS_PROJECT.has(group) ? project : null;
          return (
            <div
              key={group ?? "home"}
              role={group === null ? undefined : "group"}
              aria-labelledby={collapsed ? undefined : headingId}
              aria-label={collapsed && group !== null ? t(GROUP_LABELS[group]) : undefined}
              // On the rail a heading would be three letters of "HERRAMIENTAS", so a rule between
              // runs of icons is what keeps the groups apart there.
              className={
                collapsed
                  ? "mb-2 border-[var(--cf-border)] pb-2 last:mb-0 last:pb-0 [&:not(:last-child)]:border-b"
                  : "mb-3 last:mb-0"
              }
            >
              {!collapsed && group !== null && (
                <h2
                  id={headingId}
                  className="mb-1 flex min-w-0 items-baseline gap-1 px-2 text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]"
                >
                  <span className="shrink-0">{t(GROUP_LABELS[group])}</span>
                  {followed && (
                    <>
                      <span aria-hidden className="min-w-0 truncate font-normal normal-case tracking-normal">
                        · {followed.name}
                      </span>
                      <span className="sr-only">{t("nav.groupFollows", { project: followed.name })}</span>
                    </>
                  )}
                </h2>
              )}
              <div className="space-y-0.5">
                {modules.map((module) => (
                  <NavItem
                    key={module.id}
                    module={module}
                    active={activeView === module.id}
                    badge={badges[module.id]}
                    collapsed={collapsed}
                    // Disabled rather than hidden, for the same reason the clone and add buttons are:
                    // a list that changes length as you open a repo moves the other entries under the
                    // pointer, and `ActivePill` needs the group's buttons to stay mounted to animate.
                    disabled={module.scope === "repo" && !project}
                    onSelect={() => setActiveView(module.id)}
                  />
                ))}
              </div>
            </div>
          );
        })}
      </div>

      {/* Both layout toggles live here, at the foot of the one column that never disappears. The
          context panel's own toggle *has* to be outside it — a button that hides a panel cannot sit
          in the panel it hides, or there is no way back. */}
      <div
        className={`flex shrink-0 items-center gap-0.5 border-t border-[var(--cf-border)] p-1.5 ${
          collapsed ? "flex-col" : "justify-end"
        }`}
      >
        <IconButton
          label="nav.contextPanel"
          icon={PanelRight}
          shortcut="panel.sidebar"
          active={contextPanelOpen}
          onClick={toggleContextPanel}
        />
        <IconButton
          label={collapsed ? "nav.expandRail" : "nav.collapseRail"}
          icon={collapsed ? PanelLeftOpen : PanelLeftClose}
          onClick={toggleNavRail}
        />
      </div>
    </nav>
  );
}
