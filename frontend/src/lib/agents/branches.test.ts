import { describe, expect, it } from "vitest";
import type { BranchInfo } from "../../types/domain";
import { branchChoices, cleanupAfterMerge, defaultMergeTarget, mergeChoices } from "./branches";

const branch = (name: string, opts: Partial<BranchInfo> = {}): BranchInfo => ({
  name,
  is_head: false,
  is_remote: false,
  upstream: null,
  ahead: 0,
  behind: 0,
  target: null,
  ...opts,
});

const choices = branchChoices([
  branch("main"),
  branch("develop", { is_head: true }),
  branch("feature/x"),
  branch("origin/HEAD", { is_remote: true }),
  branch("origin/release", { is_remote: true }),
  branch("origin/develop", { is_remote: true }),
]);

describe("branchChoices", () => {
  it("puts the checked-out branch first and leaves origin/HEAD out", () => {
    expect(choices).toEqual({
      local: ["develop", "feature/x", "main"],
      remote: ["origin/develop", "origin/release"],
      current: "develop",
    });
  });

  it("has no current branch on a detached HEAD", () => {
    expect(branchChoices([branch("main")]).current).toBeNull();
  });
});

describe("mergeChoices", () => {
  it("never offers the worktree's own branch as its merge target", () => {
    const withAgent = branchChoices([branch("main", { is_head: true }), branch("agent/fix")]);
    expect(mergeChoices(withAgent, "agent/fix").local).toEqual(["main"]);
  });
});

describe("cleanupAfterMerge", () => {
  it("removes a merged worktree only when asked, settled and fully committed", () => {
    expect(cleanupAfterMerge(true, "merged", 0)).toBe("remove");
    expect(cleanupAfterMerge(true, "fast_forward", 0)).toBe("remove");
    expect(cleanupAfterMerge(true, "up_to_date", 0)).toBe("remove");
    expect(cleanupAfterMerge(true, "merged", 2)).toBe("keep_uncommitted");
    expect(cleanupAfterMerge(true, "conflicts", 0)).toBe("keep");
    expect(cleanupAfterMerge(false, "merged", 0)).toBe("keep");
  });
});

describe("defaultMergeTarget", () => {
  it.each([
    ["the local base", "main", "main"],
    ["a remote base's local namesake", "origin/develop", "develop"],
    ["the checked-out branch for a remote base with no namesake", "origin/release", "develop"],
    ["the checked-out branch for a base that is gone", "deleted", "develop"],
    ["the checked-out branch for a worktree made before bases were kept", null, "develop"],
  ])("offers %s", (_, base, want) => {
    expect(defaultMergeTarget(base, choices)).toBe(want);
  });
});
