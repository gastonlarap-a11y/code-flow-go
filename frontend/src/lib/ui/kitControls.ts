import type { ButtonProps } from "@galarap/ui";
import { buttonStyle, iconButtonStyle, type ControlSize, type ControlVariant } from "./controlStyles";

/**
 * How `Button`, `IconButton`, `Checkbox`, `Select`, `Modal`, `ContextMenu`, `Toast`, `Tooltip`,
 * `TextField` and `TextArea` stand on `@galarap/ui` without looking any different.
 *
 * The kit renders the element: the native `<button>`, `type="button"` by default, Base UI's
 * checkbox and select. CodeFlow keeps its look: `controlStyles.ts` still decides every visible value, and
 * those classes go in as `className`. The kit merges `className` with tailwind-merge, so a CodeFlow
 * class replaces the kit's class of the same group. What the kit adds that CodeFlow has no class
 * for is listed here and replaced by a class that paints what CodeFlow paints. `kitControls.test.ts`
 * merges every variant and size through the kit's own `buttonVariants` and fails on any kit class
 * that survives and is not accounted for, so a kit upgrade that adds one is caught there, not on
 * screen.
 *
 * Waves W1 to W5 of the adoption; the plan lives outside this repository (dev-harness,
 * `adopt-ui-kit.md`). Each CodeFlow variant stands on the kit variant it means rather than on the
 * emptiest one, so that if CodeFlow's look and the kit's are ever made to converge, the reset is
 * what goes, not the mapping.
 */

type KitVariant = NonNullable<ButtonProps["variant"]>;
type KitSize = NonNullable<ButtonProps["size"]>;

const KIT_VARIANT: Record<ControlVariant, { variant: KitVariant; reset: string }> = {
  // The kit's solid button has a drop shadow and its own hover fill; CodeFlow's primary has neither
  // and brightens instead (`hover:brightness-110`, which stays).
  primary: { variant: "solid", reset: "shadow-none hover:bg-[var(--cf-accent-solid)]" },
  secondary: { variant: "outline", reset: "shadow-none" },
  ghost: { variant: "ghost", reset: "" },
  danger: { variant: "danger-ghost", reset: "" },
  // CodeFlow's success and warning are outlined buttons with a coloured label and no fill. The kit's
  // own `success`/`warning` (0.6.0) are filled, so they stand on its outline instead.
  success: { variant: "outline", reset: "shadow-none bg-transparent" },
  warning: { variant: "outline", reset: "shadow-none bg-transparent" },
};

/**
 * The kit button's `shrink-0`: CodeFlow's buttons shrink unless a caller says `shrink-0`, and 47 of
 * them do.
 */
const KIT_RESET = "shrink";

/**
 * The kit button drops 1px while pressed. `active:translate-none` undoes it, and not
 * `active:translate-y-0`: any `translate` other than `none` puts the button on its own compositing
 * layer, and that alone moved pixels of the ambient background under a pressed button (measured on
 * Home, Dracula). A caller that positions the button with a translate of its own (`-translate-x-1/2`)
 * keeps it while pressed, so then only the drop is cancelled.
 */
function pressReset(extra: string): string {
  return /(^|\s)-?translate-/.test(extra) ? "active:translate-y-0" : "active:translate-none";
}

/**
 * The kit's `whitespace-nowrap`, undone. CodeFlow's buttons inherit `white-space` from where they
 * sit, and tailwind-merge has no class for "inherit": `whitespace-normal` would replace the kit's
 * class but wrap a label inside a `nowrap` row. The arbitrary variant `[&]:` matches the same
 * element and is emitted after every plain utility, so it wins over the kit's class. It also wins
 * over a caller's `whitespace-*`, so it is left out when the caller passes one.
 */
const INHERIT_WHITESPACE = "[&]:[white-space:inherit]";

/**
 * CodeFlow's type steps are its own theme keys (`text-ui`, `text-body`). tailwind-merge only knows
 * Tailwind's (`text-sm`…), so it reads `text-body` as a colour: it would drop the button's text
 * colour for it and keep the kit's font size. Spelled with an explicit `length:` the step is a font
 * size to tailwind-merge and replaces the kit's. Same values; the one difference is that a
 * `leading-*` on the button would no longer override the line height, and no caller passes one.
 *
 * Written out in full, not built from the step's name: Tailwind only generates a class it finds
 * spelled in the source.
 */
const TEXT_STEP_FOR_MERGE: Record<string, string> = {
  "text-badge": "text-(length:--text-badge)/(--text-badge--line-height)",
  "text-ui": "text-(length:--text-ui)/(--text-ui--line-height)",
  "text-body": "text-(length:--text-body)/(--text-body--line-height)",
  "text-relaxed": "text-(length:--text-relaxed)/(--text-relaxed--line-height)",
  "text-title": "text-(length:--text-title)/(--text-title--line-height)",
};

function spellTextStep(className: string): string {
  return className
    .split(" ")
    .map((c) => TEXT_STEP_FOR_MERGE[c] ?? c)
    .join(" ");
}

export interface KitButtonStyle {
  variant: KitVariant;
  size: KitSize;
  /** Everything the kit's `Button` gets as `className`, the caller's classes last. */
  className: string;
  /** Pixel size to pass to the lucide icon. */
  iconSize: number;
}

/**
 * The kit `Button` props that draw CodeFlow's button.
 *
 * `extra` is appended after CodeFlow's classes and merged with them, so a class there replaces the
 * button's own class of the same group — the reason callers keep to layout (`w-full`, `ml-auto`).
 */
export function kitButtonStyle(
  variant: ControlVariant,
  size: ControlSize,
  shape: "text" | "icon",
  extra = "",
): KitButtonStyle {
  const own = shape === "icon" ? iconButtonStyle(variant, size) : buttonStyle(variant, size);
  const kit = KIT_VARIANT[variant];
  const whitespace = /(^|\s)!?whitespace-/.test(extra) ? "" : INHERIT_WHITESPACE;
  return {
    variant: kit.variant,
    size: shape === "icon" ? `icon-${size}` : size,
    className: [spellTextStep(own.className), kit.reset, KIT_RESET, pressReset(extra), whitespace, extra]
      .filter(Boolean)
      .join(" "),
    iconSize: own.iconSize,
  };
}

/**
 * CodeFlow's checkbox, drawn on the kit's root: a 16px box with a 4px radius and a hairline edge,
 * filled with the accent when checked, a white check of 11px at stroke 3 (lucide's `Check` and the
 * kit's check are the same path), 40% opacity when disabled, and a 2px accent ring with a 1px gap on
 * keyboard focus.
 *
 * What the kit adds that stays: a 24px invisible pointer target around the box (WCAG 2.2 SC 2.5.8),
 * which changes no pixel.
 */
export const CHECKBOX_CLASS = [
  "inline-flex size-4 cursor-pointer rounded-[4px] border-[var(--cf-border)] bg-transparent",
  "duration-100 ease-(--default-transition-timing-function)",
  "data-checked:border-[var(--cf-accent)] data-checked:bg-[var(--cf-accent)] data-checked:text-white",
  "data-disabled:opacity-40",
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--cf-accent)]",
  "focus-visible:ring-offset-1 focus-visible:ring-offset-[var(--cf-surface)]",
  "[&_svg]:size-[11px] [&_svg]:stroke-3",
].join(" ");

/**
 * CodeFlow's select trigger, drawn on the kit's `SelectTrigger`: padding plus line height instead of
 * the kit's fixed height, CodeFlow's border, turning accent on focus and while open, no shadow and
 * no colour transition, and the text colour of where it sits. The kit's chevron is lucide's path at
 * 16px inside a `<span>`; it is drawn at CodeFlow's 15px, as a flex item so the span adds no line
 * box under it, and turns over while the list is open.
 */
export const SELECT_TRIGGER_CLASS = [
  "h-auto rounded-md border-[var(--cf-border)] bg-[var(--cf-surface)] text-left text-inherit shadow-none transition-none",
  // The accent border is the trigger's focus mark; the kit's outline (visible since 0.10.0) is not drawn.
  "focus:border-[var(--cf-accent)] data-popup-open:border-[var(--cf-accent)] focus-visible:outline-none",
  "[&_[data-slot=select-icon]]:flex [&_[data-slot=select-icon]_svg]:size-[15px]",
  "[&_[data-slot=select-icon]_svg]:transition-transform [&[data-popup-open]_[data-slot=select-icon]_svg]:rotate-180",
].join(" ");

/** The trigger's padding and type step, per CodeFlow size; the kit's `sm`/`md` are the base. */
export const SELECT_TRIGGER_SIZE = {
  sm: `px-1.5 py-0.5 ${spellTextStep("text-ui")}`,
  md: `px-2.5 py-1.5 ${spellTextStep("text-body")}`,
} as const;

/**
 * CodeFlow's list on the kit's popup: CodeFlow's raised surface, border and shadow, at most 288px
 * tall, and no grow-in (CodeFlow's list appears at once). `fit` is the `fitOptions` list: as wide as
 * its longest option and never narrower than the trigger; otherwise exactly the trigger's width.
 */
export function selectPopupClass(fit: boolean): string {
  return [
    "rounded-md border-[var(--cf-border)] bg-[var(--cf-surface-raised)] shadow-[var(--cf-shadow)]",
    "max-h-[min(288px,var(--available-height))] overflow-auto",
    "transition-none data-starting-style:scale-100 data-starting-style:opacity-100",
    "data-ending-style:scale-100 data-ending-style:opacity-100",
    fit ? "w-max max-w-[calc(100vw-16px)]" : "w-(--anchor-width)",
  ].join(" ");
}

/**
 * CodeFlow's option row. The highlight is a soft tint of the accent; the selected option is in the
 * accent, medium weight, highlighted or not, with lucide's check (the kit's is the same path) at
 * 14px; a disabled option is muted and keeps the pointer it says no with.
 */
export function selectItemClass(selected: boolean, disabled: boolean): string {
  const state = disabled
    ? "cursor-not-allowed text-[var(--cf-text-muted)] data-disabled:pointer-events-auto"
    : selected
      ? "cursor-pointer font-medium text-[var(--cf-accent)] data-highlighted:text-[var(--cf-accent)]"
      : "cursor-pointer text-[var(--cf-text)] data-highlighted:text-[var(--cf-text)]";
  return [
    `rounded ${spellTextStep("text-body")}`,
    "data-highlighted:bg-[color-mix(in_oklab,var(--cf-accent)_16%,transparent)]",
    "[&_[data-slot=select-item-text]]:truncate",
    "[&_[data-slot=select-item-indicator]]:flex [&_[data-slot=select-item-indicator]]:shrink-0",
    "[&_[data-slot=select-item-indicator]]:text-[var(--cf-accent)] [&_[data-slot=select-item-indicator]_svg]:size-3.5",
    state,
  ].join(" ");
}

/**
 * Which edge of its trigger a `fitOptions` list lines up with. A list wider than its trigger grows
 * away from the nearer edge of the window, so a trigger on the right half aligns the list's end.
 */
export function fitListAlign(trigger: { left: number; width: number }, windowWidth: number): "start" | "end" {
  return trigger.left + trigger.width / 2 > windowWidth / 2 ? "end" : "start";
}

/** CodeFlow's group heading: the badge step, uppercase, semibold, tracked out, muted. */
export const SELECT_GROUP_LABEL_CLASS = `pt-2 pb-0.5 ${spellTextStep("text-badge")} font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]`;

/**
 * The dialog sizes the app uses, named. The steps come from what the modals were already set to as
 * arbitrary Tailwind classes — `max-w-2xl` through `max-w-5xl` — so the names replace the guessing
 * without changing any panel's width by more than a few pixels.
 */
export type ModalSize = "sm" | "md" | "lg" | "xl" | "2xl" | "3xl";

const MODAL_WIDTH = {
  sm: "w-[380px]",
  md: "w-[460px]",
  lg: "w-[672px]",
  xl: "w-[768px]",
  "2xl": "w-[896px]",
  "3xl": "w-[1024px]",
} as const satisfies Record<ModalSize, string>;

/**
 * The full-window layer `Modal` places its panel in, and the scrim. The kit's dialog viewport
 * centres the panel and pads the window; CodeFlow's holds it 96px from the top and lets a panel
 * taller than the window run off its bottom edge rather than scroll the layer.
 *
 * The scrim is painted here and not on the kit's backdrop, because it has always been the panel's
 * parent: `cf-scrim` blurs what is behind it, and a `backdrop-filter` composites its children on
 * their own layer, which moved every pixel of the panel and its shadow by one or two levels when the
 * scrim was a sibling (measured, both themes). `cf-scrim` is unlayered, so it needs no class to
 * replace a kit one. A nested modal draws its own scrim over its parent's, as before.
 */
export const MODAL_VIEWPORT_CLASS =
  "z-50 cf-scrim flex place-items-start items-start justify-center overflow-y-visible p-0 pt-24";

/**
 * The element the kit's portal renders, inside `Modal`'s own place in the tree: out of the flow,
 * so a flex or grid parent with a `gap` gets no extra item, as the `fixed` scrim it replaces never
 * was one — and `absolute` rather than `fixed`, because a `fixed` element always starts a stacking
 * context and would hold the scrim's `z-50` beneath any sibling with a `z-index` of its own.
 */
export const MODAL_PORTAL_CLASS = "absolute";

/** The kit's backdrop, not drawn: the viewport above paints the scrim. */
export const MODAL_BACKDROP_CLASS = "hidden";

/**
 * CodeFlow's panel on the kit's dialog popup. The kit's padding, gap, colour, radius, border and
 * shadow are replaced; its scale-and-fade entrance gives way to `cf-dialog-enter`, which is
 * unlayered; and `static` undoes its `relative`, so an absolutely placed element inside keeps the
 * containing block it had.
 */
export function modalPanelClass(size: ModalSize, scroll: boolean, fill: boolean): string {
  return [
    `static flex flex-col gap-0 ${MODAL_WIDTH[size]} max-w-[92vw] cf-dialog-enter overflow-hidden`,
    "rounded-[var(--radius-card)] border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-0 text-inherit shadow-(--cf-shadow)",
    "transition-none data-starting-style:scale-100 data-starting-style:opacity-100 data-ending-style:scale-100 data-ending-style:opacity-100",
    scroll ? "max-h-[80vh]" : "",
    scroll && fill ? "h-[80vh]" : "",
  ]
    .filter(Boolean)
    .join(" ");
}

/**
 * CodeFlow's floating menu on the kit's context-menu popup: its border, raised surface, shadow,
 * 172px minimum and inherited colour replace the kit's. The kit's height cap and scroll are undone
 * — the menu has always grown to its items — and so is its scale-and-fade entrance, which the menu
 * never had.
 */
export const CONTEXT_MENU_CLASS = [
  "min-w-[172px] max-h-none overflow-y-visible rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-1 text-inherit shadow-(--cf-shadow) outline-none",
  "transition-none data-starting-style:scale-100 data-starting-style:opacity-100 data-ending-style:scale-100 data-ending-style:opacity-100",
].join(" ");

/** Above every panel and dialog, where the portalled menu has always sat. */
export const CONTEXT_MENU_POSITIONER_CLASS = "z-[9999]";

/**
 * A menu item as CodeFlow draws it: the pointer washes it in the accent (`hover:`), the keyboard
 * rings it (`cf-focusable`, on `:focus-visible`). Base UI highlights an item for both and moves focus
 * to it on hover too, which Chromium counts as `:focus-visible`; so the kit's highlight fill is
 * replaced by nothing, and the ring is dropped while the pointer is on the item — with `!`, because
 * `.cf-focusable` is unlayered. The keyboard still rings the item it reaches, the pointer still
 * washes the one under it.
 */
export function contextMenuItemClass(danger: boolean): string {
  const colour = danger ? "text-[var(--cf-danger)]" : "text-[var(--cf-text)]";
  const highlighted = danger
    ? "data-highlighted:text-[var(--cf-danger)]"
    : "data-highlighted:text-[var(--cf-text)]";
  return `cf-focusable flex w-full items-center gap-2 rounded px-2 py-1 text-left ${spellTextStep("text-ui")} ${colour} data-highlighted:bg-transparent ${highlighted} hover:bg-[color-mix(in_oklab,var(--cf-accent)_16%,transparent)] data-highlighted:hover:bg-[color-mix(in_oklab,var(--cf-accent)_16%,transparent)] hover:shadow-none!`;
}

/** The hairline above an item that starts a group. */
export const CONTEXT_MENU_SEPARATOR_CLASS = "my-1 h-px bg-[var(--cf-border)]";

/**
 * Where CodeFlow's toasts stack: under the header at the top right, newest last, 8px apart. The kit
 * pins its viewport to the bottom end at 320px; this undoes that. The viewport catches no pointer
 * itself, so the gaps between toasts stay clickable, as they were.
 */
export const TOAST_VIEWPORT_CLASS =
  "pointer-events-none fixed inset-e-3 top-14 bottom-auto z-50 flex w-auto max-w-none flex-col gap-2";

/**
 * One toast: CodeFlow's raised surface with a 3px left edge in its type's colour (set inline), 384px
 * wide, fading in over 150ms. The kit's slide-in and its fade are reset, as on the modal.
 */
export const TOAST_CLASS = [
  "cf-fade-in cf-focusable pointer-events-auto w-96 max-w-[calc(100vw-1.5rem)] gap-0",
  "rounded-lg border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-3 text-inherit shadow-(--cf-shadow)",
  "transition-none data-starting-style:translate-x-0 data-starting-style:opacity-100 data-ending-style:opacity-100",
].join(" ");

/** The row inside a toast: icon, message, then its buttons. */
export const TOAST_CONTENT_CLASS = "flex-row items-start gap-2 pe-0";

/**
 * The message. `text-(length:--text-body)` and not `text-body`: tailwind-merge would read the step
 * as a colour and keep the kit's size; the line height comes from `leading-snug`, as it did.
 */
export const TOAST_MESSAGE_CLASS =
  "min-w-0 flex-1 max-h-40 select-text overflow-y-auto whitespace-pre-wrap break-words text-(length:--text-body) leading-snug text-[var(--cf-text)]";

/**
 * CodeFlow's tooltip bubble, drawn on the kit's `TooltipContent`: the raised surface with a hairline
 * edge, the control radius, CodeFlow's `text-ui` step and text colour, at most 260px wide, fading in
 * over 150ms and ignoring the pointer. The kit's dark inverted bubble, its scale-in and its fade are
 * reset.
 */
export const TOOLTIP_CLASS = [
  "cf-fade-in pointer-events-none w-max max-w-[260px] rounded-[var(--radius-control)] border border-[var(--cf-border)]",
  `bg-[var(--cf-surface-raised)] px-2 py-1 ${spellTextStep("text-ui")} text-[var(--cf-text)] shadow-(--cf-shadow)`,
  "transition-none data-starting-style:scale-100 data-starting-style:opacity-100 data-ending-style:scale-100 data-ending-style:opacity-100",
].join(" ");

/** Above every layer of CodeFlow's, ConfirmModal's `z-[60]` included, as the context menu is. */
export const TOOLTIP_POSITIONER_CLASS = "z-[9999]";

/** The keycap chip after the label. */
export const TOOLTIP_SHORTCUT_CLASS =
  "ml-1.5 rounded-[4px] border border-[var(--cf-border)] px-1 text-badge text-[var(--cf-text-muted)]";

/**
 * The five looks a text field has in CodeFlow, each the box one area used to spell for itself (W5):
 * `dialog` is the agent dialogs' `FIELD`, `compact` the refusal list's, `card` the database
 * connection form's, `settings` Settings' `FIELD_INPUT` and `panel` the API panels' `INPUT`. Kept
 * apart on purpose: making them one look would be a visible change, and a decision of its own.
 */
export type FieldLook = "dialog" | "compact" | "card" | "settings" | "panel";

export const FIELD_LOOKS = ["dialog", "compact", "card", "settings", "panel"] as const satisfies readonly FieldLook[];

/**
 * Per look: the box, its text colour, how focus shows, and the disabled opacity it had — none for
 * the dialog boxes, which never dimmed — once for the kit's wrapper (`has-disabled:`) and once for a
 * textarea (`disabled:`), each spelled out for Tailwind.
 */
const FIELD_LOOK: Record<FieldLook, { box: string; color: string; focus: "border" | "ring"; disabledWrapper: string; disabledArea: string }> = {
  dialog: {
    box: "rounded-md border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5",
    color: "text-[var(--cf-text)]",
    focus: "border",
    disabledWrapper: "has-disabled:opacity-100",
    disabledArea: "disabled:opacity-100",
  },
  compact: {
    box: "rounded-md border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1 font-mono",
    color: "text-[var(--cf-text)]",
    focus: "border",
    disabledWrapper: "has-disabled:opacity-100",
    disabledArea: "disabled:opacity-100",
  },
  card: {
    box: "rounded-(--radius-control) border-[var(--cf-border)] bg-[var(--cf-bg)] px-2 py-1.5",
    color: "text-[var(--cf-text)]",
    focus: "ring",
    disabledWrapper: "has-disabled:opacity-60",
    disabledArea: "disabled:opacity-60",
  },
  settings: {
    box: "rounded-md border-[var(--cf-border)] bg-transparent px-2.5 py-1.5",
    color: "text-inherit",
    focus: "border",
    disabledWrapper: "has-disabled:opacity-50",
    disabledArea: "disabled:opacity-50",
  },
  panel: {
    box: "rounded-md border-[var(--cf-border)] bg-transparent px-2 py-1",
    color: "text-inherit",
    focus: "border",
    disabledWrapper: "has-disabled:opacity-50",
    disabledArea: "disabled:opacity-50",
  },
};

/**
 * Each look's type step, for the `<input>` inside the kit's wrapper — the kit sets the field's own
 * size there, so the step has to reach that element — and for a `<textarea>`, which is the element.
 * Written out, not built: Tailwind only generates a class it finds spelled in the source.
 */
const FIELD_INNER_STEP: Record<FieldLook, string> = {
  dialog: "[&_[data-slot=input]]:text-(length:--text-ui)/(--text-ui--line-height)",
  compact: "[&_[data-slot=input]]:text-(length:--text-badge)/(--text-badge--line-height)",
  card: "[&_[data-slot=input]]:text-(length:--text-body)/(--text-body--line-height)",
  settings: "[&_[data-slot=input]]:text-(length:--text-body)/(--text-body--line-height)",
  panel: "[&_[data-slot=input]]:text-(length:--text-ui)/(--text-ui--line-height)",
};
const FIELD_STEP: Record<FieldLook, string> = {
  dialog: spellTextStep("text-ui"),
  compact: spellTextStep("text-badge"),
  card: spellTextStep("text-body"),
  settings: spellTextStep("text-body"),
  panel: spellTextStep("text-ui"),
};

/**
 * CodeFlow's text field on the kit's `Input`, whose `className` styles a wrapper around the
 * `<input>`. The wrapper takes the look's box and loses what the kit adds:
 * - its fixed height (the box is padding plus line height, as before);
 * - its shadow and colour transition;
 * - its `focus-within` outline (`outline-none` displaces the kit's `outline-solid`, as on `Select`).
 *
 * It is `inline-flex`, as the `<input>` was inline: a block wrapper would drop the line box a field
 * sits on. The `<input>` inside takes the look's type step and inherits the wrapper's colour.
 * Its placeholder goes back to Tailwind's base style, half the text colour, from the kit's muted
 * colour. Focus shows as the accent border, or the `card` look's ring, which `.cf-focusable` used
 * to draw on the `<input>`. A disabled field keeps the cursor it inherits and the opacity it had.
 *
 * `card`'s radius is spelled `rounded-(--radius-control)`: tailwind-merge does not know
 * `rounded-control` as a radius, and would keep the kit's beside it.
 */
export function textFieldClass(look: FieldLook, extra = ""): string {
  const l = FIELD_LOOK[look];
  return [
    "inline-flex h-auto shadow-none transition-none focus-within:outline-none",
    l.box,
    l.color,
    l.focus === "border" ? "focus-within:border-[var(--cf-accent)]" : "has-focus-visible:shadow-(--cf-focus-ring)",
    "has-disabled:cursor-[inherit]",
    l.disabledWrapper,
    FIELD_INNER_STEP[look],
    // The kit's `h-full` resolves against a wrapper of no fixed height and shrinks the field to its
    // font's natural line; `h-auto` gives it back the line height of its type step. `w-full`: a form
    // control with a percentage width adds nothing to its container's minimum width, which is how
    // the bare `<input>` could shrink in a row beside a button. With the kit's `flex-1` alone it
    // adds its intrinsic width (twenty characters), and the box could no longer narrow below it.
    "[&_[data-slot=input]]:h-auto [&_[data-slot=input]]:w-full",
    "[&_[data-slot=input]]:text-inherit [&_[data-slot=input]]:placeholder:text-current/50",
    extra,
  ]
    .filter(Boolean)
    .join(" ");
}

/**
 * CodeFlow's textarea on the kit's `Textarea`, which is the element itself. It gets the same box
 * and the same resets as `textFieldClass`, plus three more:
 * - `inline-block` over the kit's `flex`, which would drop the line box under the field;
 * - no minimum height, so `rows` decides it;
 * - the focus mark on the element (`card` keeps `.cf-focusable`).
 */
export function textAreaClass(look: FieldLook, extra = ""): string {
  const l = FIELD_LOOK[look];
  return [
    "inline-block min-h-0 shadow-none transition-none focus-visible:outline-none placeholder:text-current/50",
    l.box,
    FIELD_STEP[look],
    l.color,
    l.focus === "border" ? "focus:border-[var(--cf-accent)]" : "cf-focusable",
    "disabled:cursor-[inherit]",
    l.disabledArea,
    extra,
  ]
    .filter(Boolean)
    .join(" ");
}
