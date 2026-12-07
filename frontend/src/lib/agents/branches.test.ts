import { describe, expect, it } from "vitest";
import type { BranchInfo } from "../../types/domain";
import { branchChoices, checkoutOf, cleanupAfterMerge, defaultMergeTarget, fateOnClose, holdsWork, mergeChoices } from "./branches";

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

describe("where work can be brought in (GIT-057)", () => {
  const worktrees = [
    { branch: "main", prunable: false, path: "/repo" },
    { branch: "feat/x", prunable: false, path: "/wt/x" },
    { branch: "feat/gone", prunable: true, path: "/wt/gone" },
    { branch: "", prunable: false, path: "/wt/detached" },
  ];

  it.each([
    { name: "the main checkout's branch", branch: "main", path: "/repo" },
    { name: "a branch checked out in another worktree", branch: "feat/x", path: "/wt/x" },
    { name: "a branch whose worktree is gone from disk", branch: "feat/gone", path: null },
    { name: "a branch nothing has checked out", branch: "develop", path: null },
    { name: "no branch", branch: null, path: null },
    { name: "a detached worktree is no branch's checkout", branch: "", path: null },
  ])("$name", ({ branch: name, path }) => {
    expect(checkoutOf(worktrees, name)?.path ?? null).toBe(path);
  });
});

describe("holdsWork", () => {
  it.each([
    { ahead: 0, changed: 0, holds: false },
    { ahead: 1, changed: 0, holds: true },
    { ahead: 0, changed: 3, holds: true },
  ])("ahead $ahead, uncommitted $changed", ({ ahead, changed, holds }) => {
    expect(holdsWork({ ahead, changed })).toBe(holds);
  });
});

describe("a console's worktree when the console is closed (AGT-038)", () => {
  it.each([
    { name: "no work: it goes with the console", worktree: { ahead: 0, changed: 0, prunable: false }, fate: "remove" },
    { name: "commits of its own: the person decides", worktree: { ahead: 2, changed: 0, prunable: false }, fate: "ask" },
    { name: "uncommitted files: the person decides", worktree: { ahead: 0, changed: 1, prunable: false }, fate: "ask" },
    { name: "its directory is gone, so its commits were not counted: left", worktree: { ahead: 0, changed: 0, prunable: true }, fate: "leave" },
    { name: "git does not list it: left", worktree: null, fate: "leave" },
  ])("$name", ({ worktree, fate }) => {
    expect(fateOnClose(worktree)).toBe(fate);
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
