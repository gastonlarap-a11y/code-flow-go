import type { TranslationKey } from "../i18n/translations";

/**
 * How hard a model is asked to think (AI-064): its reasoning effort.
 *
 * The levels are the ones each CLI takes, measured in Go (`backend/ai/effort.go`), where a test
 * holds this copy to them. An engine that is not here takes none: the choice is not offered for
 * it, and an effort kept from another engine is dropped when the turn starts — never an error.
 */
export const EFFORT_LEVELS: Record<string, readonly string[]> = {
  claude: ["low", "medium", "high", "xhigh", "max"],
  codex: ["low", "medium", "high", "xhigh", "max"],
  // The three every Antigravity model family that has an effort shares.
  gemini: ["low", "medium", "high"],
};

/** The efforts an engine takes, lowest first; none for one that takes none. */
export function effortLevels(provider: string): readonly string[] {
  return EFFORT_LEVELS[provider.trim().toLowerCase()] ?? [];
}

/** Whether `effort` is one `provider` takes; "" — the engine's own default — always is. */
export function takesEffort(provider: string, effort: string): boolean {
  return effort === "" || effortLevels(provider).includes(effort);
}

/** `effort` when `provider` takes it, "" otherwise: what the turn will really be started with. */
export function effortFor(provider: string, effort: string): string {
  return takesEffort(provider, effort) ? effort : "";
}

/** A level's name in the person's language; one that has none is shown as the engine spells it. */
export const EFFORT_LABEL: Record<string, TranslationKey> = {
  low: "effort.low",
  medium: "effort.medium",
  high: "effort.high",
  xhigh: "effort.xhigh",
  max: "effort.max",
};

/** "opus · high", "opus", "high" or "": a model and an effort, as one reads them together. */
export function modelAndEffort(model: string, effort: string): string {
  return [model, effort].filter((part) => part !== "").join(" · ");
}
