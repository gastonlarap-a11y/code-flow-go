import { useCallback, useEffect, useState } from "react";
import { getReviewRun, markReviewFinding } from "../../lib/ipc/commands";
import { pushErrorToast } from "../../state/toastStore";

/** What a person can say about a finding from its card. `abierto` takes a mark back. */
export type FindingMark = "falso_positivo" | "ignorado" | "abierto";

/** The stored state of each finding of one saved review, by finding id. */
export type FindingStates = Readonly<Record<string, string>>;

const NO_STATES: FindingStates = {};

/** Reads `review_runs.findings` — a JSON array of rows carrying at least `id` and `estado`. A
 * column that does not parse is "nothing is marked", which is what the card shows anyway. */
export function statesOf(findingsJson: string): FindingStates {
  let rows: unknown;
  try {
    rows = JSON.parse(findingsJson);
  } catch {
    return NO_STATES;
  }
  if (!Array.isArray(rows)) return NO_STATES;

  const states: Record<string, string> = {};
  for (const row of rows) {
    if (typeof row !== "object" || row === null) continue;
    const { id, estado } = row as { id?: unknown; estado?: unknown }; // narrowed field by field below
    if (typeof id === "string" && typeof estado === "string") states[id] = estado;
  }
  return states;
}

/**
 * The marks on one saved review's findings, and the way to change one from the review itself
 * (REVIEW-046).
 *
 * `runId` is the review job's id — a saved run reuses it — or `null` for a review that was never
 * saved (one reached by a pasted link), which then has nothing to mark and offers nothing.
 *
 * A mark is written first and shown second: the next review reads it (REVIEW-043), so a card that
 * said "false positive" over a write that failed would be promising something that will not happen.
 */
export function useFindingMarks(runId: string | null) {
  const [loaded, setLoaded] = useState<{ runId: string; states: FindingStates } | null>(null);

  useEffect(() => {
    if (!runId) return;
    let cancelled = false;
    void getReviewRun(runId)
      // A run that cannot be read is a review with nothing marked — not worth an error banner
      // over a review the person is in the middle of reading.
      .catch(() => null)
      .then((run) => {
        if (!cancelled) setLoaded({ runId, states: run ? statesOf(run.findings) : NO_STATES });
      });
    return () => {
      cancelled = true;
    };
  }, [runId]);

  // States loaded for another run are not this run's: nothing is shown until its own arrive.
  const states = runId && loaded?.runId === runId ? loaded.states : NO_STATES;
  const saved = Boolean(runId && loaded?.runId === runId && Object.keys(loaded.states).length > 0);

  const mark = useCallback(
    async (findingId: string, estado: FindingMark) => {
      if (!runId) return;
      try {
        await markReviewFinding(runId, findingId, estado);
      } catch (error) {
        pushErrorToast(String(error));
        return;
      }
      setLoaded((current) =>
        current?.runId === runId ? { runId, states: { ...current.states, [findingId]: estado } } : current,
      );
    },
    [runId],
  );

  return { states, mark, canMark: saved };
}

/**
 * The findings that will be posted: the ticked ones a person has not set aside.
 *
 * The stored mark decides, not only the tick. The ticks are the panel's own state and start over
 * every time it mounts — switching to the chat and back is enough — while a mark is saved with the
 * review. Found by publishing for real: a finding ignored a minute earlier was posted.
 */
export function postable<T extends { id: string }>(
  findings: readonly T[],
  ticked: ReadonlySet<string>,
  states: FindingStates,
): T[] {
  return findings.filter((finding) => ticked.has(finding.id) && !isDismissed(states[finding.id]));
}

/** Whether a stored state means "a person set this finding aside". */
export function isDismissed(estado: string | undefined): estado is "falso_positivo" | "ignorado" {
  return estado === "falso_positivo" || estado === "ignorado";
}
