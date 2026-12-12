import { Tooltip as KitTooltip, TooltipContent as KitTooltipContent, TooltipTrigger as KitTooltipTrigger } from "@galarap/ui";
import type { ReactElement } from "react";
import { TOOLTIP_CLASS, TOOLTIP_POSITIONER_CLASS, TOOLTIP_SHORTCUT_CLASS } from "../../lib/ui/kitControls";

/**
 * The app's tooltip, replacing the native `title` attribute.
 *
 * `title` was doing all the labelling in this app — 236 uses of it — and it is the wrong tool: it
 * appears after a delay the OS picks, in a style the OS picks, never on keyboard focus, and never
 * at all on a touch screen. This shows on hover after 300ms *and* at once on `focus-visible`, so
 * tabbing through a toolbar explains it the same way pointing at it does. A click or a press hides
 * it; Escape does too.
 *
 * It stands on the kit's `Tooltip` (Base UI): the trigger is the child itself, through `render`, and
 * the bubble is portalled to `<body>` and placed by Base UI, flipping to the other side near a
 * window edge. Its layer is above every one of CodeFlow's (`z-[9999]`, as the context menu's), so an
 * ancestor's `overflow: hidden` or a modal never covers it.
 *
 * **The tooltip is never the only label.** `IconButton` puts the same string in `aria-label`, and
 * the bubble is `aria-hidden`: announcing the string twice is worse than announcing it once. If
 * this component fails to render for any reason, the control is still named.
 */
export function Tooltip({
  label,
  shortcut,
  placement = "top",
  disabled = false,
  children,
}: {
  /** Already translated — this component does no i18n of its own. */
  label: string;
  /** Rendered as a keycap chip, e.g. `"⌘B"`. `null` is "this action has no binding right now". */
  shortcut?: string | null | undefined;
  placement?: "top" | "bottom" | "left" | "right";
  /** Suppresses the bubble without unmounting, for a control whose label is already visible. */
  disabled?: boolean;
  /**
   * A single element that can hold a ref and take pointer/focus handlers. It becomes the trigger
   * through Base UI's `render`, which merges its handlers into the child's rather than wrapping it
   * in a `<span>`: a wrapper would break the flex and grid layouts every toolbar in this app is
   * built from.
   */
  children: ReactElement<Record<string, unknown>>;
}) {
  return (
    <KitTooltip disabled={disabled || !label} disableHoverablePopup>
      <KitTooltipTrigger render={children} delay={HOVER_DELAY_MS} />
      <KitTooltipContent
        aria-hidden
        side={placement}
        // Flush against the trigger and allowed up to the window's edge, as the CSS-anchored bubble
        // before it was: its `[margin:6px]` lost to `m-0` in the cascade, so there never was a gap.
        sideOffset={0}
        positionerProps={{ className: TOOLTIP_POSITIONER_CLASS, collisionPadding: 0 }}
        className={TOOLTIP_CLASS}
      >
        {label}
        {shortcut && <span className={TOOLTIP_SHORTCUT_CLASS}>{shortcut}</span>}
      </KitTooltipContent>
    </KitTooltip>
  );
}

/** How long the pointer rests on a control before its tooltip shows. Keyboard focus shows it at once. */
const HOVER_DELAY_MS = 300;
