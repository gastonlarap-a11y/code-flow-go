import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "vitest";
import { componentFiles, handPickedHovers, nativeTitles, overlaysAsColour, pixelTextSizes, readSource } from "./ui-conventions.mjs";

/**
 * The design-system rules that can be checked without a DOM, checked.
 *
 * No `text-[Npx]` outside the type scale; an icon-only control is an `IconButton` (whose label feeds
 * a real tooltip, not a native `title`); and a hover wash comes from the overlay scale
 * (`hover:bg-overlay-hover`), not a per-component `bg-black/[0.0N]`. The UX redesign migrated the app
 * onto them one area at a time rather than by find-and-replace. A rule enforced only by review is a
 * rule that comes back: this makes a migrated file stay migrated, and CI is where that is noticed.
 *
 * **There is no backlog any more.** Each phase deleted its own entries: phase D emptied the type
 * scale's, and the change after 3.11 emptied the hover wash's. The title rule keeps one allowlist
 * entry, which is not a backlog — see below.
 *
 * This lives in `scripts/` and reads the files as text, like `i18n-parity` and `density-css` do:
 * `node:fs` has no place in `src/`, which is compiled without Node types on purpose.
 */

const ROOT = fileURLToPath(new URL("../src/components", import.meta.url));

/**
 * The one place a native `title` is correct, and it is not a migration that never happened.
 *
 * `layout/WindowControls.tsx`'s three Windows caption buttons imitate the OS's own chrome, down to
 * keeping the OS's own tooltip; the app's bubble is an app affordance and these three are the
 * window's. The i18n'd `aria-label` beside each one is what accessibility depends on, and the file
 * says so.
 *
 * It named `layout/TitleBar.tsx` until the 2.0 command header replaced that file. The buttons moved
 * out into their own module rather than into the new header: the exemption is about the window's
 * chrome specifically, and keeping it that narrow is what stops it becoming a general licence for
 * whichever component happens to hold them.
 *
 * A second entry here needs the same standard: a reason written in the file it names.
 */
const NATIVE_TITLE_ALLOWED = new Set(["layout/WindowControls.tsx"]);

const files = componentFiles(ROOT);

test("no component picks its own text size outside the scale", () => {
  const offenders = [];
  for (const file of files) {
    const hits = pixelTextSizes(readSource(ROOT, file));
    for (const hit of hits) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(
    offenders,
    [],
    "use the type scale (text-badge / text-ui / text-body / text-relaxed / text-title):\n" +
      offenders.join("\n"),
  );
});

test("no control is labelled with a native title attribute", () => {
  const offenders = [];
  for (const file of files) {
    if (NATIVE_TITLE_ALLOWED.has(file)) continue;
    const hits = nativeTitles(readSource(ROOT, file));
    for (const hit of hits) offenders.push(`${file}:${hit.line} <${hit.tag} title=…>`);
  }
  assert.deepEqual(
    offenders,
    [],
    "use Tooltip, or IconButton's required label, instead of the native title:\n" +
      offenders.join("\n"),
  );
});

/**
 * The hover wash. It had drifted to five black/white pairs (0.02/0.03 up to 0.05/0.08) across 39
 * files; 3.11 introduced `hover:bg-overlay-hover` with a backlog of the 33 files it had not reached,
 * and the next change emptied it. Like the type scale, it now holds everywhere with no exceptions.
 *
 * `layout/WindowControls.tsx`'s `hover:bg-black/10` is not this pattern and is left alone on
 * purpose: those are the Windows caption buttons, which imitate the OS's own chrome (see
 * `NATIVE_TITLE_ALLOWED` above for the same reasoning).
 */
test("no component picks its own hover wash", () => {
  const offenders = [];
  for (const file of files) {
    for (const hit of handPickedHovers(readSource(ROOT, file))) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(offenders, [], "use hover:bg-overlay-hover (index.css):\n" + offenders.join("\n"));
});

/**
 * An overlay step is an opacity, not a colour: the TaskBoard's columns were set to
 * `bg-[var(--cf-overlay-hover)]`, which is `background-color: 0.05` and painted nothing.
 */
test("no component paints with an overlay step as if it were a colour", () => {
  const offenders = [];
  for (const file of files) {
    for (const hit of overlaysAsColour(readSource(ROOT, file))) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(offenders, [], "use bg-overlay-hover (index.css):\n" + offenders.join("\n"));
});

/** An allowlist naming a file that no longer exists is an exception nobody is taking any more. */
test("the allowlist names files that exist", () => {
  const present = new Set(files);
  const stale = [...NATIVE_TITLE_ALLOWED].filter((f) => !present.has(f));
  assert.deepEqual(stale, [], `allowed files that no longer exist: ${stale.join(", ")}`);
});
