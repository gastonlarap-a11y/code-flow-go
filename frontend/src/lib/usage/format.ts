import type { UsageProvider, UsageSnapshot, UsageWindow } from "../../types/domain";

/**
 * Turning measurements into what the pill says (USAGE-010).
 *
 * Pure, so the decisions that matter — which number is the urgent one, when amber becomes red, what
 * is shown when nothing can be measured — are testable without a canvas.
 */

/** How close to a learned ceiling counts as worth noticing, and as nearly out. */
export const WARN_AT = 75;
export const DANGER_AT = 90;

/** The tone a share of a ceiling deserves, matching `Chip`'s own vocabulary. */
export type UsageTone = "success" | "warning" | "danger" | "neutral";

export function toneFor(percent: number | null): UsageTone {
  if (percent === null) return "neutral";
  if (percent >= DANGER_AT) return "danger";
  if (percent >= WARN_AT) return "warning";
  return "success";
}

/** Which window of a provider a number belongs to. */
export type HeadlineWindow = "session" | "week";

/**
 * What the person asked the collapsed pill to show (the `usage_headline` setting): one provider's
 * window, or the highest of several. `any` is every provider, `highest` either window.
 */
export interface HeadlineChoice {
  provider: string;
  window: HeadlineWindow | "highest";
}

/** Claude's open session: the limit that is spent and given back within a working day. */
export const DEFAULT_HEADLINE: HeadlineChoice = { provider: "claude", window: "session" };

export const HEADLINE_KEY = "usage_headline";
export const ANY_PROVIDER = "any";
const HEADLINE_WINDOWS: readonly HeadlineChoice["window"][] = ["session", "week", "highest"];

/** Reads the stored `provider:window`; anything else is the default. */
export function parseHeadline(stored: string | null | undefined): HeadlineChoice {
  const [provider = "", window = ""] = (stored ?? "").trim().toLowerCase().split(":");
  // A cast only to ask the list whether it holds the word; the answer narrows it.
  const known = HEADLINE_WINDOWS.find((w) => w === window);
  if (!/^[a-z0-9_-]+$/.test(provider) || !known) return DEFAULT_HEADLINE;
  return { provider, window: known };
}

export const serializeHeadline = (choice: HeadlineChoice) => `${choice.provider}:${choice.window}`;

/** What the pill's number is a share of, so it can say so: null when it shows none. */
export interface HeadlineSource {
  provider: string;
  window: HeadlineWindow;
}

function highestOf(
  providers: readonly UsageProvider[],
  windows: readonly HeadlineWindow[],
): { percent: number; source: HeadlineSource } | null {
  let highest: { percent: number; source: HeadlineSource } | null = null;
  for (const provider of providers) {
    for (const window of windows) {
      const percent = provider[window]?.percent;
      if (percent == null) continue;
      if (highest === null || percent > highest.percent) highest = { percent, source: { provider: provider.provider, window } };
    }
  }
  return highest;
}

/**
 * What the collapsed pill shows: the window the person chose — Claude's open session unless they
 * say otherwise.
 *
 * When that window has no percentage — the provider is not installed, or reports none — the pill
 * falls back to the highest share of any ceiling, the number that decides whether somebody is
 * about to be cut off mid-task, rather than going blank beside limits that are being spent. When
 * nothing has a ceiling at all there is no percentage to show, and the pill rests rather than
 * inventing one. `source` says which window the number is, since it may not be the one asked for.
 */
export function headline(
  snapshot: UsageSnapshot | null,
  choice: HeadlineChoice = DEFAULT_HEADLINE,
): { percent: number | null; tone: UsageTone; source: HeadlineSource | null } {
  if (snapshot === null) return { percent: null, tone: "neutral", source: null };

  const both: readonly HeadlineWindow[] = ["session", "week"];
  const chosen = highestOf(
    snapshot.providers.filter((p) => choice.provider === ANY_PROVIDER || p.provider === choice.provider),
    choice.window === "highest" ? both : [choice.window],
  );
  const shown = chosen ?? highestOf(snapshot.providers, both);

  return { percent: shown?.percent ?? null, tone: toneFor(shown?.percent ?? null), source: shown?.source ?? null };
}

/** Whether a provider has anything at all to draw, so an empty row is never rendered. */
export function hasSomethingToShow(provider: UsageProvider): boolean {
  return provider.session !== null || provider.week !== null;
}

/**
 * How long until a window resets, in whole minutes.
 *
 * Negative is clamped to zero: a window whose reset passed between the poll and the render has
 * reset, and counting backwards from it would be nonsense on screen.
 */
export function minutesUntil(resetsAt: string, now: number): number {
  const at = Date.parse(resetsAt);
  if (Number.isNaN(at)) return 0;
  return Math.max(0, Math.round((at - now) / 60_000));
}

/** "2 h 15 min", "45 min" — the reset, said the way somebody would say it. */
export function formatDuration(minutes: number): string {
  if (minutes < 60) return `${minutes} min`;

  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest === 0 ? `${hours} h` : `${hours} h ${rest} min`;
}

/** Tokens, shortened: 1 234 → "1.2k", 1 234 567 → "1.2M". */
export function formatTokens(tokens: number): string {
  if (tokens < 1_000) return String(tokens);
  if (tokens < 1_000_000) return `${(tokens / 1_000).toFixed(1)}k`;
  return `${(tokens / 1_000_000).toFixed(1)}M`;
}

/** Bytes as somebody reads them: "3.4 GB". */
export function formatBytes(bytes: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
}

/**
 * When a window will run out at the rate it is going, in minutes, or null when that cannot be said.
 *
 * Needs a learned ceiling and a rate; without either, a projection would be a guess dressed as a
 * warning. Capped at the window's own reset, because a window that resets first never runs out.
 */
export function minutesUntilExhausted(window: UsageWindow, now: number): number | null {
  if (window.ceiling === null || window.burn_per_hour <= 0) return null;

  const left = window.ceiling - window.tokens;
  if (left <= 0) return 0;

  const minutes = Math.round((left / window.burn_per_hour) * 60);
  const untilReset = minutesUntil(window.resets_at, now);
  return minutes >= untilReset ? null : minutes;
}
