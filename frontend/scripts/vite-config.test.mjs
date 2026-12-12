import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { test } from "vitest";
import { inlineAsset } from "../vite.config.ts";

/**
 * The production CSP allows fonts from `'self'` only, so a font Vite inlines as a `data:` URL is
 * blocked in every build — silently, as a fallback font. JetBrains Mono's cyrillic-ext subset was,
 * being under Vite's 4 KB inline limit.
 */

const here = (path) => fileURLToPath(new URL(path, import.meta.url));

test("the CSP's font-src does not allow data: URLs", () => {
  const config = readFileSync(here("../vite.config.ts"), "utf8");
  const fontSrc = /"font-src ([^"]*)"/.exec(config)?.[1];
  assert.ok(fontSrc, "could not find font-src in vite.config.ts");
  assert.ok(!fontSrc.includes("data:"), "font-src allows data: — then inlining fonts would be fine");
});

test("no font file the app imports is inlined, however small", () => {
  const fonts = ["inter", "jetbrains-mono"].flatMap((name) => {
    const dir = here(`../node_modules/@fontsource-variable/${name}/files/`);
    return readdirSync(dir).map((file) => `${dir}${file}`);
  });
  const small = fonts.filter((file) => statSync(file).size < 4096);
  assert.ok(small.length > 0, "no font is under the inline limit any more — this test lost its case");

  for (const file of fonts) assert.equal(inlineAsset(file), false, file);
});

test("every other asset keeps Vite's default", () => {
  for (const file of ["/a/logo.svg", "/a/icon.png", "/a/worker.js"]) assert.equal(inlineAsset(file), undefined);
});
