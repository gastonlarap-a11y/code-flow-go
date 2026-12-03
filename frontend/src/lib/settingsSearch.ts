import { SETTINGS_SECTIONS, type SettingsSectionId } from "./settingsSections";
import type { TranslationKey } from "./i18n/translations";

/**
 * The search in Settings: which sections hold what was typed, and which of their settings matched.
 *
 * It searches the translated text, not the keys, so it answers in the language on screen — and
 * folds case and accents, so "configuracion" finds "Configuración" and "credenciales" finds
 * "Credenciales". Every word typed has to appear in the same label: "proxy url" narrows, it does not
 * widen.
 */
export interface SettingsMatch {
  id: SettingsSectionId;
  /** The section's own label matched: every setting in it is a hit, none is singled out. */
  sectionMatched: boolean;
  /** The settings whose label matched, translated, in the order the section declares them. */
  settings: string[];
}

/** Lower case, accents stripped — what both sides of a comparison are reduced to. */
export function foldForSearch(text: string): string {
  return text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
}

function matchesAll(text: string, words: readonly string[]): boolean {
  const folded = foldForSearch(text);
  return words.every((word) => folded.includes(word));
}

/** Every section, in registry order, with what in it matches `query`. A blank query matches all. */
export function searchSettings(query: string, t: (key: TranslationKey) => string): SettingsMatch[] {
  const words = foldForSearch(query).split(/\s+/).filter(Boolean);
  if (words.length === 0) {
    return SETTINGS_SECTIONS.map((section) => ({ id: section.id, sectionMatched: true, settings: [] }));
  }
  const out: SettingsMatch[] = [];
  for (const section of SETTINGS_SECTIONS) {
    const sectionMatched = matchesAll(t(section.labelKey), words);
    const settings = section.keywords.map((key) => t(key)).filter((label) => matchesAll(label, words));
    if (sectionMatched || settings.length > 0) out.push({ id: section.id, sectionMatched, settings });
  }
  return out;
}
