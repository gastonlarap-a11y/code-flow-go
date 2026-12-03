import type { LucideIcon } from "lucide-react";
import type { TranslationKey } from "../../lib/i18n/translations";

/** One button on a Changes row — a file's, a folder's or the selection bar's. */
export interface FileAction {
  icon: LucideIcon;
  /** Names the control for both the tooltip and the `aria-label` — `IconButton` requires it. */
  labelKey: TranslationKey;
  /** Interpolation for `labelKey`, when it carries a count or a name — `IconButton`'s `labelParams`. */
  labelParams?: Record<string, string | number>;
  onClick: () => void;
  danger?: boolean;
  /** This specific action is the one currently in flight — swaps its icon for a spinner. */
  pending?: boolean;
  /** A *different* action (on this row or another) is in flight — dims and blocks clicks
   * so two git-index-mutating actions can never race each other. */
  disabled?: boolean;
}
