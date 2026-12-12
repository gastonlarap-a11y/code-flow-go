import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { test } from "vitest";

/**
 * Primitives drawn on `@galarap/ui` keep CodeFlow's look partly because a CodeFlow class sits
 * outside any `@layer` in `index.css`, which makes it win over every Tailwind utility the kit's
 * component carries. Moved into a layer, the kit's styling shows:
 *
 * - `.cf-interactive`, `.cf-focusable:focus-visible`: the kit `Button`'s transition and focus
 *   outline (`src/lib/ui/kitControls.ts`) on every button.
 * - `.cf-skeleton`: the kit `Skeleton`'s `animate-pulse`, `bg-muted` and radius in place of the
 *   shimmer (`src/components/common/Skeleton.tsx`).
 * - `[data-slot="select-positioner"]`: the kit select list's `z-50`, the layer of CodeFlow's modal
 *   scrim, in place of the 9999 that keeps it above every overlay (`src/components/common/Select.tsx`).
 * - `.cf-dialog-enter`, `.cf-scrim`: the kit `Dialog`'s panel transition, and the viewport's own
 *   classes, in place of CodeFlow's entrance and its blurred scrim (`src/components/common/Modal.tsx`).
 *
 * Read as text, like `density-css.test.mjs`: Vitest hands a component test an empty stylesheet.
 */

const css = readFileSync(fileURLToPath(new URL("../src/index.css", import.meta.url)), "utf8");

test.each([
  ".cf-focusable:focus-visible {",
  ".cf-interactive {",
  ".cf-skeleton {",
  '[data-slot="select-positioner"] {',
  ".cf-dialog-enter {",
  ".cf-scrim {",
])("%s is declared outside any @layer", (selector) => {
  const at = css.indexOf(selector);
  assert.ok(at > -1, `${selector} not found in index.css`);
  const before = css.slice(0, at).replace(/\/\*[\s\S]*?\*\//g, "");
  const depth = [...before].reduce((d, ch) => d + (ch === "{" ? 1 : ch === "}" ? -1 : 0), 0);
  assert.equal(depth, 0);
});
