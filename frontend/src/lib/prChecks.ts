import type { PrCheck } from "../types/domain";
import type { TranslationKey } from "./i18n/translations";

/** How many checks are in each state, for the one line that sums a pull request's CI up. */
export interface CheckTally {
  failed: number;
  running: number;
  passed: number;
  /** Skipped and cancelled: neither a pass nor a failure, and not worth a word each. */
  other: number;
}

export function tallyChecks(checks: PrCheck[]): CheckTally {
  const tally: CheckTally = { failed: 0, running: 0, passed: 0, other: 0 };
  for (const check of checks) {
    if (check.state === "failed") tally.failed++;
    else if (check.state === "running") tally.running++;
    else if (check.state === "passed") tally.passed++;
    else tally.other++;
  }
  return tally;
}

/** Failed first, then running, then the rest — the order a person reads a red CI in. Stable within
 * a state, so the host's own order survives. */
export function orderChecks(checks: PrCheck[]): PrCheck[] {
  const rank: Record<PrCheck["state"], number> = { failed: 0, running: 1, cancelled: 2, skipped: 3, passed: 4 };
  return checks.map((check, index) => ({ check, index })).sort((a, b) => rank[a.check.state] - rank[b.check.state] || a.index - b.index).map((entry) => entry.check);
}

export const CHECK_STATE_LABEL: Record<PrCheck["state"], TranslationKey> = {
  passed: "pr.checks.state.passed",
  failed: "pr.checks.state.failed",
  running: "pr.checks.state.running",
  skipped: "pr.checks.state.skipped",
  cancelled: "pr.checks.state.cancelled",
};

export const CHECK_STATE_COLOR: Record<PrCheck["state"], string> = {
  passed: "var(--cf-success)",
  failed: "var(--cf-danger)",
  running: "var(--cf-warning)",
  skipped: "var(--cf-text-muted)",
  cancelled: "var(--cf-text-muted)",
};
