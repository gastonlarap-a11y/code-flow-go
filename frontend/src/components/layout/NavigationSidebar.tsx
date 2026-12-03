import type { LucideIcon } from "lucide-react";
import { useUiStore } from "../../state/uiStore";
import { useRepoStore } from "../../state/repoStore";
import { usePrStore } from "../../state/prStore";
import { attentionCount, useAgentsStore } from "../../state/agentsStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";
import { NAV_GROUPS, availableInGroup, type NavGroup, type RegisteredModule } from "../../lib/modules";
import { navBadges } from "../../lib/ui/navBadges";
import { uncommittedCount } from "../../lib/fileStatus";
import { CARD } from "../common/panelChrome";
import { Tooltip } from "../common/Tooltip";
import { ActivePill } from "../common/ActivePill";
import type { TranslationKey } from "../../lib/i18n/translations";

/** Wide enough for one short word under each icon in either language (`shortLabelKey`). */
const RAIL_WIDTH = 72;

/** One id for the whole column: the pill has to slide between the groups, and motion only tweens
 * between nodes sharing a `layoutId`. */
const PILL_ID = "cf-nav-pill";

const GROUP_LABELS: Record<NavGroup, TranslationKey> = {
  code: "nav.groupCode",
  design: "nav.groupDesign",
  tools: "nav.groupTools",
};

/**
 * Each group's colour, from `index.css` — the icons and the active pill wear it, so the three kinds
 * of place read apart before a single label is read. Home belongs to none and takes the accent.
 */
const GROUP_COLORS: Record<NavGroup, string> = {
  code: "var(--cf-group-code)",
  design: "var(--cf-group-design)",
  tools: "var(--cf-group-tools)",
};
const HOME_COLOR = "var(--cf-accent)";

/**
 * The groups whose modules follow the selected project, because everything under them changes when
 * a different one is picked. Tools carries no such note — and no "global" either, which the API
 * client (per workspace) would make false.
 */
const FOLLOWS_PROJECT: ReadonlySet<NavGroup> = new Set(["code", "design"]);

function NavItem({
  module,
  color,
  active,
  badge,
  disabled,
  onSelect,
}: {
  module: RegisteredModule;
  color: string;
  active: boolean;
  /** Explicitly `| undefined`: the repo runs with `exactOptionalPropertyTypes`, so an optional prop
   * a parent passes as `badges[id]` has to admit the miss. */
  badge?: number | undefined;
  disabled: boolean;
  onSelect: () => void;
}) {
  const t = useT();
  const label = t(module.labelKey);
  const Icon: LucideIcon = module.icon;

  return (
    // The full name is the tooltip and the accessible name; the word under the icon is the short
    // one, which is what lets the rail stay narrow without becoming a row of glyphs to memorise.
    <Tooltip label={label} placement="right">
      <button
        type="button"
        disabled={disabled}
        onClick={onSelect}
        aria-current={active ? "page" : undefined}
        // The count goes in the accessible name rather than only in the chip: a badge nobody can
        // hear is decoration.
        aria-label={badge === undefined ? label : t("nav.moduleWithBadge", { module: label, count: badge })}
        className="cf-focusable relative flex w-full flex-col items-center gap-0.5 rounded-md px-0.5 py-1.5 text-[var(--cf-text-muted)] transition-colors hover:bg-overlay-hover hover:text-[var(--cf-text)] disabled:opacity-40 disabled:hover:bg-transparent aria-[current=page]:text-[var(--cf-text)]"
      >
        {active && <ActivePill layoutId={PILL_ID} tint={color} />}
        {/* Positioned, so it paints above the pill: an absolutely-positioned sibling always paints
            over a static one no matter which comes first in the DOM. */}
        <span className="relative flex">
          <Icon size={18} style={{ color }} aria-hidden />
          {badge !== undefined && (
            <span
              aria-hidden
              className="absolute -right-2.5 -top-1.5 min-w-4 rounded-full bg-[var(--cf-accent-solid)] px-1 text-center text-badge font-semibold leading-4 tabular-nums text-[var(--cf-accent-on-solid)]"
            >
              {badge > 99 ? "99+" : badge}
            </span>
          )}
        </span>
        <span aria-hidden className="relative w-full truncate text-center text-badge font-medium">
          {t(module.shortLabelKey)}
        </span>
      </button>
    </Tooltip>
  );
}

/**
 * Where you can go, and nowhere else: a compact rail of icons with a short word under each.
 *
 * It replaced a list that collapsed between 48px of bare icons and 208px of labels (UX-REDESIGN
 * IV.7). The icons-only rail could not be read without hovering, and the open list cost a quarter of
 * a laptop screen to say what the icons already did; one fixed 72px column with a word under each
 * icon is legible and narrow at once, so there is nothing left to toggle.
 *
 * Grouped by what a module is for — Code, Design, Tools (`AppModule.group`) — rather than by the
 * scope it follows. Rules separate the groups and each group has its own colour; the group's name
 * and the project it follows are its accessible name, which the status bar's project pill shows on
 * screen.
 */
export function NavigationSidebar() {
  const t = useT();
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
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
  const agentsWaiting = useAgentsStore(attentionCount);
  const badges = navBadges({ uncommittedChanges: uncommitted, openPrs, agentsWaiting });

  // A plain folder is a supported project (GIT-039), and the history views have nothing to show in
  // one, so they leave the list rather than sitting there disabled.
  const isGitRepo = useRepoStore((s) => s.isGitRepo);

  // Home first and ungrouped, then the three groups in their fixed order.
  const groups = [
    { group: null, modules: availableInGroup(null, isGitRepo) },
    ...NAV_GROUPS.map((group) => ({ group, modules: availableInGroup(group, isGitRepo) })),
  ];

  return (
    <nav
      aria-label={t("nav.title")}
      style={{ width: RAIL_WIDTH }}
      className={`flex shrink-0 flex-col overflow-hidden ${CARD}`}
    >
      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden p-1">
        {groups.map(({ group, modules }) => {
          const followed = group !== null && FOLLOWS_PROJECT.has(group) ? project : null;
          const groupName =
            group === null
              ? undefined
              : followed
                ? `${t(GROUP_LABELS[group])} — ${t("nav.groupFollows", { project: followed.name })}`
                : t(GROUP_LABELS[group]);
          return (
            <div
              key={group ?? "home"}
              role={group === null ? undefined : "group"}
              aria-label={groupName}
              className="mb-1.5 space-y-0.5 border-[var(--cf-border)] pb-1.5 last:mb-0 last:pb-0 [&:not(:last-child)]:border-b"
            >
              {modules.map((module) => (
                <NavItem
                  key={module.id}
                  module={module}
                  color={group === null ? HOME_COLOR : GROUP_COLORS[group]}
                  active={activeView === module.id}
                  badge={badges[module.id]}
                  // Disabled rather than hidden, for the same reason the clone and add buttons are:
                  // a list that changes length as you open a repo moves the other entries under the
                  // pointer, and `ActivePill` needs the group's buttons to stay mounted to animate.
                  disabled={module.scope === "repo" && !project}
                  onSelect={() => setActiveView(module.id)}
                />
              ))}
            </div>
          );
        })}
      </div>
    </nav>
  );
}
