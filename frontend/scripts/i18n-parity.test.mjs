import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { test } from "vitest";

/**
 * The two locales carry the same keys.
 *
 * `es.ts` is declared `satisfies Record<keyof typeof en, string>`, so `pnpm typecheck` already
 * refuses a key missing from Spanish or one English does not have. This test says the same thing
 * from the test runner — which is where someone running only `pnpm test` looks — and is the only
 * check against a key declared twice: a duplicate is the later one silently winning, which is how
 * a translation gets "fixed" in a place nobody reads again.
 *
 * Parsed as text rather than imported: it needs no module resolution at all, which is why it was
 * the one renderer test that predated Vitest, and why it is still plain `.mjs`.
 */

const read = (file) =>
  readFileSync(fileURLToPath(new URL(`../src/lib/i18n/${file}`, import.meta.url)), "utf8");

/** Keys are the lines indented exactly two spaces inside the locale's object, in file order. */
const keysOf = (source) => [...source.matchAll(/^ {2}"([^"]+)":/gm)].map((match) => match[1]);

const englishKeys = keysOf(read("en.ts"));
const spanishKeys = keysOf(read("es.ts"));

test("both locale files parse into a full key list", () => {
  // If either file is ever reformatted, the checks below would silently compare two empty lists
  // and pass. This is what stops that.
  assert.ok(englishKeys.length > 1000, `only ${englishKeys.length} English keys parsed — the format changed`);
  assert.ok(spanishKeys.length > 1000, `only ${spanishKeys.length} Spanish keys parsed — the format changed`);
});

test("every English key has a Spanish translation", () => {
  const spanish = new Set(spanishKeys);

  assert.deepEqual(englishKeys.filter((key) => !spanish.has(key)), []);
});

test("Spanish carries no key English does not", () => {
  const english = new Set(englishKeys);

  // A key only in `es` is unreachable: `TranslationKey` is derived from `en`, so nothing can ask
  // for it. It is dead weight, and usually a rename that only landed on one side.
  assert.deepEqual(spanishKeys.filter((key) => !english.has(key)), []);
});

test("no key is declared twice in the same locale", () => {
  const duplicatesIn = (all) => all.filter((key, index) => all.indexOf(key) !== index);

  assert.deepEqual(duplicatesIn(englishKeys), [], "duplicate keys in en.ts");
  assert.deepEqual(duplicatesIn(spanishKeys), [], "duplicate keys in es.ts");
});
