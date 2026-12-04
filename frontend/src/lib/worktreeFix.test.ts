import { describe, expect, it } from "vitest";
import type { WorktreeFix } from "./ipc/commands";
import { translate } from "../state/languageStore";
import { describeWorktreeFix } from "./worktreeFix";
import { fixVerifyCommandKey } from "./reviewStandard";

const done: WorktreeFix = {
  text: "Añadí la comprobación.",
  branch: "agent/fix-feat-price-abc",
  path: "/worktrees/fix-feat-price-abc",
  committed: true,
  commit_error: "",
  verification: null,
};

// AI-062
describe("what the card says after a fix made in a worktree", () => {
  it("says where the change is, because it is not in the working tree", () => {
    expect(describeWorktreeFix(done, translate)).toBe(
      `Añadí la comprobación.\n\n${translate("finding.worktreeCommitted", { branch: done.branch })}`,
    );
  });

  it("says how the project's command judged it", () => {
    const check = { command: "pnpm test", passed: true, repaired: false, output: "" };

    expect(describeWorktreeFix({ ...done, verification: check }, translate)).toContain(
      translate("finding.verifyPassed", { command: "pnpm test" }),
    );
    expect(describeWorktreeFix({ ...done, verification: { ...check, repaired: true } }, translate)).toContain(
      translate("finding.verifyPassedRepaired", { command: "pnpm test" }),
    );
    const failed = describeWorktreeFix(
      { ...done, verification: { ...check, passed: false, repaired: true, output: "FAIL price.test.ts" } },
      translate,
    );
    expect(failed).toContain(translate("finding.verifyFailed", { command: "pnpm test" }));
    expect(failed.endsWith("FAIL price.test.ts")).toBe(true);
  });

  it("says so when nothing was changed or the commit failed", () => {
    expect(describeWorktreeFix({ ...done, branch: "", path: "", committed: false }, translate)).toContain(
      translate("finding.worktreeNothing"),
    );
    expect(
      describeWorktreeFix({ ...done, committed: false, commit_error: "Author identity unknown" }, translate),
    ).toContain("Author identity unknown");
  });

  it("keeps the verification command under the key the backend reads", () => {
    expect(fixVerifyCommandKey("p1")).toBe("fix_verify_command:p1");
  });
});
