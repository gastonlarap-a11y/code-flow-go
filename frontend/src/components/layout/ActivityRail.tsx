import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";
import { ActivePill } from "../common/ActivePill";
import { IconButton } from "../common/IconButton";
import { CARD } from "../common/panelChrome";
import type { TranslationKey } from "../../lib/i18n/translations";

export interface RailPanel<Id extends string> {
  id: Id;
  icon: LucideIcon;
  labelKey: TranslationKey;
  /** A chord shown in the tooltip, already formatted. */
  shortcutLabel?: string | undefined;
  /** Drawn over the button: a running session's dot. */
  badge?: ReactNode;
}

/**
 * The column of icons that switches what a view's side column shows, VS Code's activity bar (UX-
 * REDESIGN IV.10, IV.14). The editor had it alone; Changes has one too since the repository's
 * contents moved into each view's own column, and two copies of this markup is what it replaces.
 *
 * Pressing the button of the panel on screen folds the column — the caller decides, with
 * `pressRailButton` — so `active` is "this panel, and the column open".
 */
export function ActivityRail<Id extends string>({
  panels,
  panel,
  open,
  onPick,
  pillId,
  footer,
}: {
  panels: readonly RailPanel<Id>[];
  panel: Id;
  open: boolean;
  onPick: (id: Id) => void;
  /** The pill's shared-layout id: one per rail, so two rails never animate into each other. */
  pillId: string;
  /** One-shot actions pinned to the bottom, the way an editor keeps its settings gear there. */
  footer?: ReactNode;
}) {
  return (
    <div className={`flex w-9 shrink-0 flex-col items-center gap-1 py-1.5 ${CARD}`}>
      {panels.map(({ id, icon, labelKey, shortcutLabel, badge }) => (
        // The pill and the badge are positioned against this span rather than the button, so
        // `IconButton` stays the plain primitive it is everywhere else.
        <span key={id} className="relative flex">
          {open && panel === id && <ActivePill layoutId={pillId} />}
          <IconButton
            label={labelKey}
            icon={icon}
            size="md"
            active={open && panel === id}
            {...(shortcutLabel ? { shortcutLabel } : {})}
            className="relative"
            onClick={() => onPick(id)}
          />
          {badge}
        </span>
      ))}
      {footer && <div className="mt-auto flex flex-col items-center gap-1">{footer}</div>}
    </div>
  );
}
