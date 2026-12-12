import { buttonVariants, dialogContentVariants, inputVariants, selectTriggerVariants, textareaVariants } from "@galarap/ui";
import controlStylesSource from "./controlStyles.ts?raw";
import kitControlsSource from "./kitControls.ts?raw";
import { describe, expect, test } from "vitest";
import { buttonStyle, CONTROL_SIZES, CONTROL_VARIANTS, iconButtonStyle } from "./controlStyles";
import {
  CONTEXT_MENU_CLASS,
  CONTEXT_MENU_POSITIONER_CLASS,
  CONTEXT_MENU_SEPARATOR_CLASS,
  contextMenuItemClass,
  FIELD_LOOKS,
  fitListAlign,
  kitButtonStyle,
  MODAL_BACKDROP_CLASS,
  MODAL_PORTAL_CLASS,
  MODAL_VIEWPORT_CLASS,
  modalPanelClass,
  type ModalSize,
  SELECT_GROUP_LABEL_CLASS,
  SELECT_TRIGGER_CLASS,
  SELECT_TRIGGER_SIZE,
  selectItemClass,
  selectPopupClass,
  textAreaClass,
  textFieldClass,
} from "./kitControls";

/**
 * The kit's classes that survive the merge and change nothing on screen, each for a stated reason.
 * Anything else the kit's button keeps is a visible difference from CodeFlow's, and fails below.
 */
const ACCOUNTED_FOR = new Set([
  // `.cf-interactive` declares `transition` and `.cf-focusable:focus-visible` declares `outline`
  // and `box-shadow` outside any `@layer` in `index.css`, so they win over every utility.
  // `scripts/kit-controls-css.test.mjs` keeps them there.
  "transition-[color,background-color,box-shadow,translate]",
  "duration-(--ui-duration-fast)",
  "ease-(--ui-ease-out)",
  "outline-none",
  "focus-visible:outline-2",
  "focus-visible:outline-offset-(--ui-focus-ring-offset)",
  "focus-visible:outline-ring",
  "focus-visible:outline-solid",
  // Overridden by `[&]:[white-space:inherit]`, which Tailwind emits after every plain utility.
  "whitespace-nowrap",
]);
/** The kit's square sizes keep a `gap-2`; an icon button holds one child, so there is no gap. */
const ICON_ONLY = new Set(["gap-2"]);

const classes = (s: string) => s.split(/\s+/).filter(Boolean);

describe("CodeFlow's controls drawn on the kit's Button", () => {
  const every = CONTROL_VARIANTS.flatMap((variant) =>
    CONTROL_SIZES.flatMap((size) =>
      (["text", "icon"] as const).map((shape) => ({ variant, size, shape, label: `${shape}/${variant}/${size}` })),
    ),
  );

  test.each(every)("$label: the merge keeps every CodeFlow class", ({ variant, size, shape }) => {
    const style = kitButtonStyle(variant, size, shape);
    const merged = new Set(classes(buttonVariants({ variant: style.variant, size: style.size, className: style.className })));
    expect(classes(style.className).filter((c) => !merged.has(c))).toEqual([]);
  });

  test.each(every)("$label: no kit class survives that would show", ({ variant, size, shape }) => {
    const style = kitButtonStyle(variant, size, shape);
    const ours = new Set(classes(style.className));
    const leftover = classes(buttonVariants({ variant: style.variant, size: style.size, className: style.className }))
      .filter((c) => !ours.has(c))
      .filter((c) => !ACCOUNTED_FOR.has(c) && !(shape === "icon" && ICON_ONLY.has(c)));
    expect(leftover).toEqual([]);
  });

  test.each(every)("$label: CodeFlow's own classes are the ones in controlStyles", ({ variant, size, shape }) => {
    const own = shape === "icon" ? iconButtonStyle(variant, size) : buttonStyle(variant, size);
    const ours = classes(kitButtonStyle(variant, size, shape).className);
    // Every class, bar the type step, which is spelled out for tailwind-merge.
    for (const c of classes(own.className).filter((c) => !/^text-(badge|ui|body|relaxed|title)$/.test(c))) {
      expect(ours).toContain(c);
    }
  });

  // Tailwind generates only the classes it finds written in the source; one assembled at run time
  // has no CSS behind it. That is how the first draft of this file lost `text-body`.
  test.each(every)("$label: every class is spelled out in the source", ({ variant, size, shape }) => {
    const source = `${controlStylesSource}\n${kitControlsSource}`;
    for (const c of classes(kitButtonStyle(variant, size, shape).className)) {
      expect(source).toContain(c);
    }
  });

  test("the type step reaches the kit as a font size, not a colour", () => {
    const style = kitButtonStyle("primary", "sm", "text");
    const merged = classes(buttonVariants({ variant: style.variant, size: style.size, className: style.className }));
    expect(merged).toContain("text-(length:--text-ui)/(--text-ui--line-height)");
    expect(merged).toContain("text-[var(--cf-accent-on-solid)]");
    expect(merged.some((c) => c.includes("--ui-text-sm"))).toBe(false);
  });

  test("a caller's class replaces the button's class of the same group, and only that", () => {
    const style = kitButtonStyle("ghost", "sm", "icon", "shrink-0 ml-auto");
    const merged = classes(buttonVariants({ variant: style.variant, size: style.size, className: style.className }));
    expect(merged).toContain("shrink-0");
    expect(merged).not.toContain("shrink");
    expect(merged).toContain("ml-auto");
  });

  test("white-space is inherited unless the caller sets it", () => {
    expect(kitButtonStyle("ghost", "md", "text").className).toContain("[&]:[white-space:inherit]");
    const own = kitButtonStyle("ghost", "md", "text", "whitespace-nowrap").className;
    expect(own).not.toContain("[&]:[white-space:inherit]");
    expect(own).toContain("whitespace-nowrap");
  });

  test("a pressed button does not move, and keeps a caller's own translate", () => {
    const plain = kitButtonStyle("primary", "md", "text");
    expect(classes(buttonVariants({ variant: plain.variant, size: plain.size, className: plain.className }))).toContain(
      "active:translate-none",
    );
    const placed = kitButtonStyle("secondary", "md", "icon", "absolute left-1/2 -translate-x-1/2");
    const merged = classes(buttonVariants({ variant: placed.variant, size: placed.size, className: placed.className }));
    expect(merged).toContain("active:translate-y-0");
    expect(merged).toContain("-translate-x-1/2");
    expect(merged).not.toContain("active:translate-none");
    expect(merged).not.toContain("active:translate-y-px");
  });
});

/**
 * The kit trigger's classes that survive the merge and change nothing on screen. CodeFlow's own
 * trigger carried the same layout, border width, `outline-none` and disabled look; the rest is
 * stated one by one.
 */
const SELECT_ACCOUNTED_FOR = new Set([
  // CodeFlow's trigger had these very classes.
  "flex",
  "w-full",
  "items-center",
  "justify-between",
  "gap-2",
  "border",
  "outline-none",
  "data-disabled:cursor-not-allowed",
  "data-disabled:opacity-50",
  // `transition-none` leaves nothing for a duration or an easing to time.
  "duration-(--ui-duration-fast)",
  "ease-(--ui-ease-out)",
  // An outline of width 2 and style none: CodeFlow's `focus-visible:outline-none` displaces the
  // kit's `focus-visible:outline-solid` (0.10.0), and the accent border marks focus instead.
  "focus-visible:outline-2",
  "focus-visible:outline-offset-(--ui-focus-ring-offset)",
  "focus-visible:outline-ring",
  // Base UI sets `data-invalid` only inside a field that failed validation; CodeFlow has none.
  "data-invalid:border-danger",
]);

describe("CodeFlow's select drawn on the kit's Select", () => {
  const sizes = Object.keys(SELECT_TRIGGER_SIZE) as Array<keyof typeof SELECT_TRIGGER_SIZE>;
  const triggerClass = (size: keyof typeof SELECT_TRIGGER_SIZE) => `${SELECT_TRIGGER_CLASS} ${SELECT_TRIGGER_SIZE[size]}`;

  test.each(sizes)("%s trigger: the merge keeps every CodeFlow class", (size) => {
    const merged = new Set(classes(selectTriggerVariants({ size, className: triggerClass(size) })));
    expect(classes(triggerClass(size)).filter((c) => !merged.has(c))).toEqual([]);
  });

  test.each(sizes)("%s trigger: no kit class survives that would show", (size) => {
    const ours = new Set(classes(triggerClass(size)));
    const leftover = classes(selectTriggerVariants({ size, className: triggerClass(size) }))
      .filter((c) => !ours.has(c))
      .filter((c) => !SELECT_ACCOUNTED_FOR.has(c));
    expect(leftover).toEqual([]);
  });

  test("the trigger's type step reaches the kit as a font size", () => {
    const merged = classes(selectTriggerVariants({ size: "md", className: triggerClass("md") }));
    expect(merged).toContain("text-(length:--text-body)/(--text-body--line-height)");
    expect(merged.some((c) => c.includes("--ui-text-sm"))).toBe(false);
  });

  // The same reason as the buttons': a class assembled at run time has no CSS behind it.
  test("every class is spelled out in the source", () => {
    const all = [
      ...sizes.map(triggerClass),
      selectPopupClass(true),
      selectPopupClass(false),
      ...[true, false].flatMap((selected) => [true, false].map((disabled) => selectItemClass(selected, disabled))),
      SELECT_GROUP_LABEL_CLASS,
    ];
    for (const c of all.flatMap(classes)) expect(kitControlsSource).toContain(c);
  });

  test("a fitted list grows away from the nearer edge of the window", () => {
    expect(fitListAlign({ left: 16, width: 80 }, 1440)).toBe("start");
    expect(fitListAlign({ left: 1340, width: 80 }, 1440)).toBe("end");
    // Centred exactly: the left half wins, as it did before.
    expect(fitListAlign({ left: 680, width: 80 }, 1440)).toBe("start");
  });

  test("a selected option keeps the accent while highlighted; a disabled one keeps its pointer", () => {
    expect(classes(selectItemClass(true, false))).toContain("data-highlighted:text-[var(--cf-accent)]");
    expect(classes(selectItemClass(false, false))).toContain("data-highlighted:text-[var(--cf-text)]");
    expect(classes(selectItemClass(false, true))).toContain("data-disabled:pointer-events-auto");
  });
});

/**
 * The kit's dialog-panel classes that survive the merge and change nothing on screen, each for a
 * stated reason.
 */
const MODAL_ACCOUNTED_FOR = new Set<string>([
  // `.cf-dialog-enter` declares `transition` outside any `@layer` in `index.css`, so it wins over
  // both. `scripts/kit-controls-css.test.mjs` keeps it there.
  "duration-(--ui-duration-base)",
  "ease-(--ui-ease-out)",
  // Room for the kit's corner close button, which `Modal` does not render: it matches nothing.
  "[&:has(>[data-slot=dialog-close-button])>[data-slot=dialog-header]]:pe-8",
]);

describe("CodeFlow's modal drawn on the kit's Dialog", () => {
  const SIZES: ModalSize[] = ["sm", "md", "lg", "xl", "2xl", "3xl"];
  const shapes = SIZES.flatMap((size) =>
    [false, true].flatMap((scroll) => [false, true].map((fill) => ({ size, scroll, fill }))),
  );

  test.each(shapes)("$size, scroll $scroll, fill $fill: the merge keeps every CodeFlow class", ({ size, scroll, fill }) => {
    const ours = modalPanelClass(size, scroll, fill);
    const merged = new Set(classes(dialogContentVariants({ className: ours })));
    expect(classes(ours).filter((c) => !merged.has(c))).toEqual([]);
  });

  test.each(shapes)("$size, scroll $scroll, fill $fill: no kit class survives that would show", ({ size, scroll, fill }) => {
    const ours = new Set(classes(modalPanelClass(size, scroll, fill)));
    const leftover = classes(dialogContentVariants({ className: modalPanelClass(size, scroll, fill) }))
      .filter((c) => !ours.has(c))
      .filter((c) => !MODAL_ACCOUNTED_FOR.has(c));
    expect(leftover).toEqual([]);
  });

  test("every class is spelled out in the source", () => {
    const all = [
      ...shapes.map(({ size, scroll, fill }) => modalPanelClass(size, scroll, fill)),
      MODAL_VIEWPORT_CLASS,
      MODAL_BACKDROP_CLASS,
      MODAL_PORTAL_CLASS,
    ];
    for (const c of all.flatMap(classes)) expect(kitControlsSource).toContain(c);
  });

  test("the panel is held to its width, its height only when it scrolls", () => {
    expect(classes(modalPanelClass("md", false, false))).toContain("w-[460px]");
    expect(classes(modalPanelClass("3xl", false, false))).toContain("w-[1024px]");
    expect(classes(modalPanelClass("md", false, true))).not.toContain("h-[80vh]");
    expect(classes(modalPanelClass("md", true, false))).toContain("max-h-[80vh]");
    expect(classes(modalPanelClass("md", true, true))).toContain("h-[80vh]");
  });
});

describe("CodeFlow's floating menu drawn on the kit's menu", () => {
  test("every class is spelled out in the source", () => {
    const all = [
      CONTEXT_MENU_CLASS,
      CONTEXT_MENU_POSITIONER_CLASS,
      CONTEXT_MENU_SEPARATOR_CLASS,
      contextMenuItemClass(false),
      contextMenuItemClass(true),
    ];
    for (const c of all.flatMap(classes)) expect(kitControlsSource).toContain(c);
  });

  test("the highlight paints nothing of its own; the pointer washes, the keyboard rings", () => {
    for (const danger of [false, true]) {
      const item = classes(contextMenuItemClass(danger));
      expect(item).toContain("data-highlighted:bg-transparent");
      expect(item).toContain("hover:bg-[color-mix(in_oklab,var(--cf-accent)_16%,transparent)]");
      expect(item).toContain("cf-focusable");
      expect(item).toContain("hover:shadow-none!");
    }
    expect(classes(contextMenuItemClass(true))).toContain("data-highlighted:text-[var(--cf-danger)]");
    expect(classes(contextMenuItemClass(false))).toContain("data-highlighted:text-[var(--cf-text)]");
  });
});

/**
 * The kit field box's classes that survive the merge and change nothing on screen. CodeFlow's
 * fields carried the same width and border width; the rest is stated one by one.
 */
const FIELD_ACCOUNTED_FOR = new Set([
  // CodeFlow's fields had these very classes.
  "w-full",
  "border",
  // `transition-none` leaves nothing for a duration or an easing to time.
  "duration-(--ui-duration-fast)",
  "ease-(--ui-ease-out)",
  // An outline of width 2 and style none: `focus-within:outline-none` / `focus-visible:outline-none`
  // displaces the kit's `outline-solid`, and the accent border (or `card`'s ring) marks focus.
  "focus-within:outline-2",
  "focus-within:outline-offset-(--ui-focus-ring-offset)",
  "focus-within:outline-ring",
  "focus-visible:outline-2",
  "focus-visible:outline-offset-(--ui-focus-ring-offset)",
  "focus-visible:outline-ring",
  // The `<textarea>`'s own `outline-none`, which CodeFlow's fields carried too.
  "outline-none",
  // The wrapper lays out the `<input>` and the clear button, which `TextField` never renders: one child.
  "items-center",
  "gap-1",
  // Base UI sets `data-invalid` only inside a field that failed validation, and the kit's textarea
  // reads `aria-invalid`; CodeFlow sets neither on these fields.
  "has-data-invalid:border-danger",
  "has-data-invalid:focus-within:outline-danger",
  "aria-invalid:border-danger",
  "aria-invalid:focus-visible:outline-danger",
]);

describe("CodeFlow's text fields drawn on the kit's Input and Textarea", () => {
  const merged = {
    input: (look: (typeof FIELD_LOOKS)[number]) => inputVariants({ size: "md", className: textFieldClass(look) }),
    textarea: (look: (typeof FIELD_LOOKS)[number]) => textareaVariants({ size: "md", className: textAreaClass(look) }),
  };
  const ours = {
    input: textFieldClass,
    textarea: textAreaClass,
  };
  const cases = FIELD_LOOKS.flatMap((look) => (["input", "textarea"] as const).map((kind) => [look, kind] as const));

  test.each(cases)("%s %s: the merge keeps every CodeFlow class", (look, kind) => {
    const kept = new Set(classes(merged[kind](look)));
    expect(classes(ours[kind](look)).filter((c) => !kept.has(c))).toEqual([]);
  });

  test.each(cases)("%s %s: no kit class survives that would show", (look, kind) => {
    const own = new Set(classes(ours[kind](look)));
    const leftover = classes(merged[kind](look))
      .filter((c) => !own.has(c))
      .filter((c) => !FIELD_ACCOUNTED_FOR.has(c));
    expect(leftover).toEqual([]);
  });

  test("a caller's layout class goes after the look's and replaces the one it conflicts with", () => {
    const box = classes(inputVariants({ size: "md", className: textFieldClass("dialog", "flex-1 font-mono") }));
    expect(box).toContain("flex-1");
    expect(box).toContain("font-mono");
    expect(classes(textAreaClass("panel", "resize-y")).at(-1)).toBe("resize-y");
  });

  test("the type step reaches the <input>, and the box keeps no fixed height", () => {
    const box = classes(inputVariants({ size: "md", className: textFieldClass("settings") }));
    expect(box).toContain("[&_[data-slot=input]]:text-(length:--text-body)/(--text-body--line-height)");
    expect(box).toContain("h-auto");
    expect(box.some((c) => c.startsWith("h-(--ui-control-height"))).toBe(false);
  });

  test("focus shows as the accent border, or as the ring on the card look", () => {
    expect(classes(textFieldClass("dialog"))).toContain("focus-within:border-[var(--cf-accent)]");
    expect(classes(textFieldClass("card"))).toContain("has-focus-visible:shadow-(--cf-focus-ring)");
    expect(classes(textAreaClass("card"))).toContain("cf-focusable");
  });

  test("every class is spelled out in the source", () => {
    const all = FIELD_LOOKS.flatMap((look) => [textFieldClass(look), textAreaClass(look)]);
    for (const c of all.flatMap(classes)) expect(kitControlsSource).toContain(c);
  });
});
