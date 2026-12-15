import type { TranslationKey } from "./i18n/translations";
import type { RemoteInfo } from "../types/domain";

/**
 * How old the picture of a remote is (GIT-056). What the graph and the branch list show of a
 * remote is what the last fetch brought; these say when that was, and when it is old enough to
 * matter. Pure: the moment "now" is passed in.
 */

/** A repository opened with a fetch older than this is fetched once, unasked. */
export const FETCH_ON_OPEN_AFTER_MS = 10 * 60 * 1000;

/** Past this, what is shown of the remote is said to be old. */
export const STALE_AFTER_MS = 24 * 60 * 60 * 1000;

/** Milliseconds since `at`; null when there is no such moment or it cannot be read. */
function ageOf(at: string | null, now: number): number | null {
  if (!at) return null;
  const then = Date.parse(at);
  return Number.isNaN(then) ? null : Math.max(0, now - then);
}

/**
 * Whether the repository has the remote an unasked fetch talks to. Both of them — the one on
 * opening and the periodic one — fetch `origin`, and on a repository without it (a fresh
 * `git init`) each would only fail, the periodic one on every turn of its timer.
 */
export function hasOrigin(remotes: readonly RemoteInfo[]): boolean {
  return remotes.some((remote) => remote.name === "origin");
}

/** Whether opening the repository should fetch: never heard from a remote, or not for a while. */
export function wantsFetchOnOpen(at: string | null, now: number): boolean {
  const age = ageOf(at, now);
  return age === null || age > FETCH_ON_OPEN_AFTER_MS;
}

/**
 * Whether a project is fetched on opening at all: its own answer when it has one, the setting when
 * it has none. `never` holds with the setting on, `always` with it off — the project's answer is
 * the more specific of the two, in both directions.
 */
export function fetchOnOpenAllowed(settingOn: boolean, projectMode: "always" | "never" | null | undefined): boolean {
  if (projectMode === "never") return false;
  if (projectMode === "always") return true;
  return settingOn;
}

/**
 * The three answers a project can give, in the order every picker lists them. `null` is "whatever
 * the setting says"; the menu and the settings list read this one list.
 */
export const FETCH_ON_OPEN_CHOICES: readonly { mode: "always" | "never" | null; labelKey: TranslationKey }[] = [
  { mode: null, labelKey: "fetchOnOpen.default" },
  { mode: "always", labelKey: "fetchOnOpen.always" },
  { mode: "never", labelKey: "fetchOnOpen.never" },
];

/** Whether the remote is shown as it was more than a day ago. A repository with no record is not
 * called stale: one made with `git init` has no remote picture to be old. */
export function isRemoteStale(at: string | null, now: number): boolean {
  const age = ageOf(at, now);
  return age !== null && age > STALE_AFTER_MS;
}

/** "3m ago", "2d ago" — as a key and its number, for the caller's `t`. Null with no moment. */
export function fetchAge(at: string | null, now: number): { key: TranslationKey; n: number } | null {
  const age = ageOf(at, now);
  if (age === null) return null;
  const minutes = Math.round(age / 60_000);
  if (minutes < 1) return { key: "ai.justNow", n: 0 };
  if (minutes < 60) return { key: "ai.minutesAgo", n: minutes };
  const hours = Math.round(minutes / 60);
  if (hours < 24) return { key: "ai.hoursAgo", n: hours };
  return { key: "ai.daysAgo", n: Math.round(hours / 24) };
}
