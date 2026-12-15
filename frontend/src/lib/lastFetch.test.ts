import { describe, expect, it } from "vitest";
import { fetchAge, fetchOnOpenAllowed, hasOrigin, isRemoteStale, wantsFetchOnOpen } from "./lastFetch";

// GIT-056: how old the picture of a remote is.

const now = Date.parse("2026-12-05T12:00:00Z");
const ago = (ms: number) => new Date(now - ms).toISOString();
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;

describe("the age of the last fetch", () => {
  it("asks for a fetch on opening when there was none, or not for ten minutes", () => {
    expect(wantsFetchOnOpen(null, now)).toBe(true);
    expect(wantsFetchOnOpen("not a time", now)).toBe(true);
    expect(wantsFetchOnOpen(ago(11 * MINUTE), now)).toBe(true);
    expect(wantsFetchOnOpen(ago(9 * MINUTE), now)).toBe(false);
  });

  it("lets a project's own answer win over the setting, in both directions", () => {
    expect(fetchOnOpenAllowed(true, null)).toBe(true);
    expect(fetchOnOpenAllowed(false, null)).toBe(false);
    expect(fetchOnOpenAllowed(true, undefined)).toBe(true);
    expect(fetchOnOpenAllowed(true, "never")).toBe(false);
    expect(fetchOnOpenAllowed(false, "always")).toBe(true);
    expect(fetchOnOpenAllowed(false, "never")).toBe(false);
    expect(fetchOnOpenAllowed(true, "always")).toBe(true);
  });

  it("calls the remote stale after a day, and never when there is no record", () => {
    expect(isRemoteStale(ago(25 * HOUR), now)).toBe(true);
    expect(isRemoteStale(ago(23 * HOUR), now)).toBe(false);
    expect(isRemoteStale(null, now)).toBe(false);
  });

  it("says how long ago in the largest unit that fits", () => {
    expect(fetchAge(null, now)).toBeNull();
    expect(fetchAge(ago(20_000), now)).toEqual({ key: "ai.justNow", n: 0 });
    expect(fetchAge(ago(5 * MINUTE), now)).toEqual({ key: "ai.minutesAgo", n: 5 });
    expect(fetchAge(ago(3 * HOUR), now)).toEqual({ key: "ai.hoursAgo", n: 3 });
    expect(fetchAge(ago(49 * HOUR), now)).toEqual({ key: "ai.daysAgo", n: 2 });
    // A clock that is behind the file's does not make a negative age.
    expect(fetchAge(ago(-5 * MINUTE), now)).toEqual({ key: "ai.justNow", n: 0 });
  });
});

describe("whether an unasked fetch has a remote to talk to", () => {
  it.each([
    { name: "a fresh git init, with no remote", remotes: [], want: false },
    { name: "a remote that is not origin", remotes: [{ name: "upstream", url: "https://example.com/u.git" }], want: false },
    {
      name: "origin among others",
      remotes: [
        { name: "upstream", url: "https://example.com/u.git" },
        { name: "origin", url: "https://example.com/o.git" },
      ],
      want: true,
    },
  ])("$name", ({ remotes, want }) => {
    expect(hasOrigin(remotes)).toBe(want);
  });
});
