import type { NavGroup } from "../../lib/modules";
import type { TranslationKey } from "../../lib/i18n/translations";

/**
 * What the two halves of the navigation share: the column on the left (`NavigationSidebar`) and the
 * row of a repository's sections above the view (`ModuleTabs`). In a `.ts` of its own because a
 * `.tsx` exports only components.
 */

export const GROUP_LABELS: Record<NavGroup, TranslationKey> = {
  code: "nav.groupCode",
  design: "nav.groupDesign",
  tools: "nav.groupTools",
};

/**
 * Each group's colour, from `index.css` — the icons and the active pill wear it, so the three kinds
 * of place read apart before a single label is read. Home belongs to none and takes the accent.
 */
export const GROUP_COLORS: Record<NavGroup, string> = {
  code: "var(--cf-group-code)",
  design: "var(--cf-group-design)",
  tools: "var(--cf-group-tools)",
};
export const HOME_COLOR = "var(--cf-accent)";

/** The count beside a navigation entry: uncommitted files, open pull requests, consoles waiting. */
export const NAV_BADGE =
  "relative min-w-4 shrink-0 rounded-full bg-[var(--cf-accent-solid)] px-1 text-center text-badge font-semibold leading-4 tabular-nums text-[var(--cf-accent-on-solid)]";

/** What a badge shows: the count, capped so three digits never widen the row. */
export function badgeText(count: number): string {
  return count > 99 ? "99+" : String(count);
}
