import type { WorktreeFix } from "./ipc/commands";
import type { TranslationKey } from "./i18n/translations";

type Translate = (key: TranslationKey, params?: Record<string, string | number>) => string;

/**
 * What the card says after a fix made in a worktree (AI-062): the engine's own words, then where
 * the change is and how the project's command judged it.
 *
 * Where it is comes first among the facts, because that is what the person has to act on — the
 * change is not in their working tree, and a card that only said "fixed" would send them looking
 * for an edit that is not there.
 */
export function describeWorktreeFix(fix: WorktreeFix, t: Translate): string {
  const lines = [fix.text.trim()];

  if (!fix.path) {
    lines.push(t("finding.worktreeNothing"));
    return lines.filter(Boolean).join("\n\n");
  }
  lines.push(
    fix.committed
      ? t("finding.worktreeCommitted", { branch: fix.branch })
      : t("finding.worktreeUncommitted", { branch: fix.branch, error: fix.commit_error }),
  );

  const check = fix.verification;
  if (check) {
    if (check.passed) {
      lines.push(t(check.repaired ? "finding.verifyPassedRepaired" : "finding.verifyPassed", { command: check.command }));
    } else {
      lines.push(t("finding.verifyFailed", { command: check.command }) + (check.output ? `\n${check.output}` : ""));
    }
  }
  return lines.filter(Boolean).join("\n\n");
}
