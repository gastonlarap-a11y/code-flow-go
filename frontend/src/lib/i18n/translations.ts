import { en } from "./en";
import { es } from "./es";

// One file per locale, so a review diff shows one language at a time. English is the reference:
// `TranslationKey` comes from it, and `es.ts` is checked against it by `satisfies`.
export const translations = { en, es } as const;

export type Language = keyof typeof translations;
export type TranslationKey = keyof typeof en;
