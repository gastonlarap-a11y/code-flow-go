import { describe, expect, test } from "vitest";
import { foldForSearch, searchSettings } from "./settingsSearch";
import { SETTINGS_SECTIONS, type SettingsSection } from "./settingsSections";
import { en } from "./i18n/en";
import { es } from "./i18n/es";
import type { TranslationKey } from "./i18n/translations";

const english = (key: TranslationKey) => en[key];
const spanish = (key: TranslationKey) => es[key];

describe("searchSettings", () => {
  test("a blank query lists every section, none singled out", () => {
    const all = searchSettings("   ", english);

    expect(all.map((m) => m.id)).toEqual(SETTINGS_SECTIONS.map((s) => s.id));
    expect(all.every((m) => m.sectionMatched && m.settings.length === 0)).toBe(true);
  });

  test("finds a setting by its label and names it under its section", () => {
    expect(searchSettings("proxy", english)).toEqual([{ id: "api", sectionMatched: false, settings: ["Proxy"] }]);
  });

  test("searches the language on screen, ignoring case and accents", () => {
    const hits = searchSettings("CREDENCIALES", spanish);

    expect(hits).toEqual([{ id: "git", sectionMatched: false, settings: [es["settings.secretScanLabel"]] }]);
    // Two settings are about a language: the app's own, and the one reviews are written in.
    expect(searchSettings("idióma", spanish).map((m) => m.id)).toEqual(["general", "review"]);
  });

  test("every word has to be in the same label", () => {
    expect(searchSettings("access token", english).map((m) => m.id)).toEqual(["integrations"]);
    expect(searchSettings("proxy token", english)).toEqual([]);
  });

  test("a section whose own name matches is a hit even with no setting matching", () => {
    expect(searchSettings("mcps", english)).toContainEqual(expect.objectContaining({ id: "mcps", sectionMatched: true }));
  });
});

describe("the registry's keywords", () => {
  test("are labels with no placeholder left to fill", () => {
    const withPlaceholders = SETTINGS_SECTIONS.flatMap((s) => s.keywords).filter(
      (key) => en[key].includes("{") || es[key].includes("{"),
    );

    expect(withPlaceholders).toEqual([]);
  });

  test("give every section something to be found by beyond its name", () => {
    // Widened on purpose: the literal tuple's lengths are known today, and the test is for tomorrow's
    // section declared with `keywords: []`.
    const sections: readonly SettingsSection[] = SETTINGS_SECTIONS;

    expect(sections.filter((s) => s.keywords.length === 0).map((s) => s.id)).toEqual([]);
  });
});

test("foldForSearch drops case and accents only", () => {
  expect(foldForSearch("Configuración Ñandú")).toBe("configuracion nandu");
});
