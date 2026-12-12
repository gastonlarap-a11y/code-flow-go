import { readFileSync, readdirSync } from "node:fs";
import { join, relative } from "node:path";

/**
 * The two conventions this repo can check mechanically, and the walk that finds them.
 *
 * Kept apart from the test so the same scan can be run by hand while migrating an area — see
 * `ui-conventions.test.mjs` for what it is for and why the exemption list is allowed to exist.
 */

/** Every `.tsx` under a directory (or every file with one of `extensions`), as repo-relative paths. */
export function componentFiles(root, extensions = [".tsx"]) {
  const out = [];
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) walk(path);
      else if (extensions.some((extension) => entry.name.endsWith(extension))) out.push(path);
    }
  };
  walk(root);
  // Code-unit order, spelled out: it does not move with the machine's locale, so a failure lists
  // files in the same order everywhere.
  return out
    .map((path) => relative(root, path).replaceAll("\\", "/"))
    .sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
}

/**
 * A size picked per component instead of from the scale.
 *
 * Two shapes, because closing only the first left the door open: `text-[13px]` is the arbitrary
 * value, and `text-sm` is Tailwind's own step, which is 14px — a sixth size the scale does not have.
 * Twenty-one of the app's twenty-five `text-sm` were in Settings, i.e. the loophole was being used.
 */
const PIXEL_TEXT = /text-\[\d+(?:\.\d+)?px\]|\btext-(?:xs|sm|base|lg|xl|2xl)\b/g;

/** Where a JSX tag opens. Lowercase names are DOM elements; capitalised ones are components. */
const TAG_OPEN = /<([A-Za-z][\w.]*)/g;

/** A `title` attribute — the native tooltip when it sits on a DOM element. */
const TITLE_ATTR = /\btitle=/g;

/**
 * Native `title` attributes on DOM elements.
 *
 * An attribute belongs to the nearest tag opened before it, so the owner is the last `<tag` at a
 * lower offset. `title` on a capitalised tag is a component's own prop (`Modal`, `EmptyState`,
 * `CollapsibleSection` all take one) and is not a tooltip at all.
 *
 * `<iframe title>` is exempt because it is not a tooltip either: the HTML spec makes it the frame's
 * accessible name, and taking it away would leave the frame unnamed.
 */
export function nativeTitles(source) {
  const opens = [...source.matchAll(TAG_OPEN)];
  const hits = [];
  for (const match of source.matchAll(TITLE_ATTR)) {
    const at = match.index;
    let owner = null;
    for (const open of opens) {
      if (open.index > at) break;
      owner = open[1];
    }
    if (owner && owner !== "iframe" && owner[0] === owner[0].toLowerCase()) {
      hits.push({ tag: owner, line: source.slice(0, at).split("\n").length });
    }
  }
  return hits;
}

/**
 * A hover wash picked per component — `hover:bg-black/[0.03]`, `dark:hover:bg-white/[0.06]` and the
 * rest — instead of `hover:bg-overlay-hover`, the utility over the one overlay scale in `index.css`.
 */
const HAND_PICKED_HOVER = /(?:dark:)?(?:group-)?hover:bg-(?:black|white)\/\[0?\.\d+\]/g;

export function handPickedHovers(source) {
  return [...source.matchAll(HAND_PICKED_HOVER)].map((match) => ({
    value: match[0],
    line: source.slice(0, match.index).split("\n").length,
  }));
}

/**
 * An overlay step used as a colour — `bg-[var(--cf-overlay-hover)]`. The steps in `index.css` are
 * opacities (`0.05`), so a background set to one is invalid CSS and paints nothing; the utilities
 * over them (`bg-overlay-hover`) mix the opacity into a colour.
 */
const OVERLAY_AS_COLOUR = /(?:[a-z-]+:)*bg-\[var\(--cf-overlay-[a-z]+\)\]/g;

export function overlaysAsColour(source) {
  return [...source.matchAll(OVERLAY_AS_COLOUR)].map((match) => ({
    value: match[0],
    line: source.slice(0, match.index).split("\n").length,
  }));
}

export function pixelTextSizes(source) {
  return [...source.matchAll(PIXEL_TEXT)].map((match) => ({
    value: match[0],
    line: source.slice(0, match.index).split("\n").length,
  }));
}

export function readSource(root, file) {
  return readFileSync(join(root, file), "utf8");
}

/** Where a DOM text field opens: `<input` or `<textarea`, not `<TextField`. */
const FIELD_OPEN = /<(input|textarea)(?=[\s/>])/g;

/** `type`s of `<input>` that are not a text box: they have no box to draw. */
const NOT_A_BOX = /\btype=["'](?:checkbox|radio|range|file|color|hidden)["']/;

/** The 1px box itself, as a class among others; `border-b` and the colours alone do not draw one. */
const BOX_BORDER = /(?:^|[\s"'`{}])border(?=[\s"'`{}]|$)/;

/**
 * The offset just past a JSX tag's closing `>` (or `/>`), skipping braces and quoted strings, so an
 * arrow (`=>`) or a placeholder like `'{"token":…}'` does not end it early.
 */
function tagEnd(source, from) {
  let depth = 0;
  for (let i = from; i < source.length; i++) {
    const c = source[i];
    if (c === '"' || c === "'" || c === "`") {
      const close = source.indexOf(c, i + 1);
      if (close === -1) return source.length;
      i = close;
    } else if (c === "{") depth++;
    else if (c === "}") depth--;
    else if (c === ">" && depth === 0) return i + 1;
  }
  return source.length;
}

/** The string constants a file declares (`const FIELD = "…" + "…";`, exported or not), by name. */
export function stringConstants(source) {
  const out = new Map();
  for (const match of source.matchAll(/\bconst ([A-Z][A-Z0-9_]*)\s*=\s*((?:"[^"\n]*"\s*\+?\s*)+);/g)) {
    out.set(match[1], [...match[2].matchAll(/"([^"\n]*)"/g)].map((m) => m[1]).join(""));
  }
  return out;
}

/**
 * Text fields drawn by hand: a DOM `<input>` or `<textarea>` that draws its own bordered box, with
 * the classes written on the tag or in a string constant — of the same file, or one of `shared`,
 * the constants of every other file, since the boxes W5 replaced were imported from a sibling
 * (`fieldStyles.ts`, `streamHelpers.ts`). Since W5 a field's box is `TextField` / `TextArea` with one
 * of the looks in `lib/ui/kitControls.ts`.
 */
export function handDrawnFields(source, shared = new Map()) {
  const constants = new Map([...shared, ...stringConstants(source)]);
  const hits = [];
  for (const match of source.matchAll(FIELD_OPEN)) {
    const tag = source.slice(match.index, tagEnd(source, match.index));
    if (NOT_A_BOX.test(tag)) continue;
    const resolved = tag.replace(/\b[A-Z][A-Z0-9_]*\b/g, (name) => constants.get(name) ?? name);
    if (BOX_BORDER.test(resolved)) {
      hits.push({ tag: match[1], line: source.slice(0, match.index).split("\n").length });
    }
  }
  return hits;
}
