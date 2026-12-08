import { describe, expect, it } from "vitest";
import type { TerminalStatus, WorktreeSync } from "../../types/domain";
import { followBadge, mayAdvance, startAdvanced } from "./worktreeFollow";

const status = (state: TerminalStatus["state"], exact = false) => ({ state, exact }) as TerminalStatus;
const sync = (s: WorktreeSync["status"], behind: number): WorktreeSync => ({
  status: s,
  base: "main",
  target: "main",
  behind,
  ahead: 0,
  files: [],
  commits: [],
  message: null,
});

describe("worktreeFollow (AGT-041)", () => {
  it("catches a worktree up only between turns of an agent no hook follows", () => {
    expect(mayAdvance(status("idle"))).toBe(true);
    expect(mayAdvance(status("waiting_input"))).toBe(true);
    expect(mayAdvance(status("running"))).toBe(false); // files would change under it
    expect(mayAdvance(status("idle", true))).toBe(false); // its hook does it, and tells it
    expect(mayAdvance(status("exited"))).toBe(false);
    expect(mayAdvance(undefined)).toBe(false); // stopped: Go does it at the start
  });

  it("shows a badge only while the worktree lacks something", () => {
    expect(followBadge(undefined)).toBeNull();
    expect(followBadge(sync("current", 0))).toBeNull();
    expect(followBadge(sync("advanced", 2))).toBeNull();
    expect(followBadge(sync("untracked", 0))).toBeNull();
    expect(followBadge(sync("behind", 2))).toBe("behind");
    expect(followBadge(sync("diverged", 1))).toBe("diverged");
    expect(followBadge(sync("blocked", 1))).toBe("blocked");
  });

  it("knows a start caught the worktree up", () => {
    expect(startAdvanced(sync("behind", 2), sync("current", 0))).toBe(true);
    expect(startAdvanced(sync("current", 0), sync("current", 0))).toBe(false);
    expect(startAdvanced(sync("diverged", 2), sync("diverged", 2))).toBe(false);
    expect(startAdvanced(null, sync("current", 0))).toBe(false);
  });
});
