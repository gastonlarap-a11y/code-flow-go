import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { test } from "vitest";
import { materialIconFor, materialIconsLoaded } from "../src/lib/materialIcons.ts";
import { isMaterialIconName } from "../vite.config.ts";

/**
 * The file icons are served as files (`materialIcons()` in `vite.config.ts`), so a name the lookup
 * returns that the package does not ship is a broken image in the tree, not a failed import. Every
 * name the manifest can lead to is checked against the directory the build copies.
 */

const require = createRequire(import.meta.url);
const root = dirname(require.resolve("material-icon-theme/package.json"));
const icons = join(root, "icons");
const manifest = JSON.parse(readFileSync(join(root, "dist", "material-icons.json"), "utf8"));

test("every icon the lookup can return is a file the build serves", async () => {
  await materialIconsLoaded;
  const paths = [
    ...Object.keys(manifest.folderNames).map((name) => [name, { dir: true }]),
    ...Object.keys(manifest.folderNamesExpanded).map((name) => [name, { dir: true, expanded: true }]),
    ...Object.keys(manifest.fileNames).map((name) => [name, {}]),
    ...Object.keys(manifest.fileExtensions).map((ext) => [`x.${ext}`, {}]),
    ["x.dbml", {}],
    ["unknown.zzz", {}],
    ["plain", { dir: true }],
    ["plain", { dir: true, expanded: true }],
  ];
  assert.ok(paths.length > 10_000, "the manifest is smaller than expected — did its shape change?");

  const missing = new Set();
  for (const [path, options] of paths) {
    for (const light of [false, true]) {
      const file = materialIconFor(path, { ...options, light });
      if (!isMaterialIconName(file) || !existsSync(join(icons, file))) missing.add(file);
    }
  }
  assert.deepEqual([...missing], []);
});

test("the served names cannot leave the icons directory", () => {
  assert.ok(isMaterialIconName("folder-src-open.svg"));
  assert.ok(isMaterialIconName("advpl-include.clone.svg"));
  for (const name of ["../package.json", "..svg", "a/b.svg", "%2e%2e.svg", "x.png", ".svg", ""]) {
    assert.equal(isMaterialIconName(name), false, name);
  }
});
