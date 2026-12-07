import type { AgentTask, AgentTaskRefusal, AgentTaskRun } from "../../types/domain";
import { isAlwaysRefused, rulesFor, standingOf, type RefusalStanding } from "./allowed";

/**
 * What a task's turns were refused, read as one list (TASK-044): each thing once however many
 * turns asked for it, with where it stands now against the workspace's lists — so the person
 * decides once, in one place, and is not asked again about what they already allowed.
 */

/** One thing the task was refused, as the list shows it. */
export interface RefusalRow {
  /** Its identity in the list: the tool and what it was called with. */
  key: string;
  refusal: AgentTaskRefusal;
  standing: RefusalStanding;
  /** The lines that would allow it, for the person to change; empty unless it is `open`. */
  lines: string[];
  /** Whether the task's latest turn was refused it: what a run halted for a decision is halted on. */
  latest: boolean;
}

const keyOf = (refusal: Pick<AgentTaskRefusal, "tool" | "what">): string => `${refusal.tool}\n${refusal.what}`;

/** What a turn was refused that is the person's to decide on: everything but a commit and a push. */
export const decidable = (run: Pick<AgentTaskRun, "activity"> | null | undefined): AgentTaskRefusal[] =>
  (run?.activity?.refused ?? []).filter((refusal) => !isAlwaysRefused(refusal));

/** How many things the task's latest turn was refused that are the person's to decide on. */
export const refusedCount = (task: Pick<AgentTask, "run">): number => decidable(task.run).length;

/**
 * The list for a task: what its latest turn was refused, whatever its standing — that is what
 * stopped it, and a line no rule can allow still has to be read — then what earlier turns were
 * refused and nothing allows yet. Each once; one refused inside the sandbox in a turn and outside
 * it in another is the one that asked to leave.
 */
export function refusalRows(runs: readonly Pick<AgentTaskRun, "activity">[], rules: readonly string[], patterns: readonly string[]): RefusalRow[] {
  const rows = new Map<string, RefusalRow>();
  const last = runs.length - 1;
  // Newest first, so the latest turn's lines lead and an older turn only adds what is not there.
  for (let at = last; at >= 0; at--) {
    for (const refusal of decidable(runs[at])) {
      const key = keyOf(refusal);
      const held = rows.get(key);
      if (held) {
        if (refusal.outside && !held.refusal.outside) held.refusal = { ...held.refusal, outside: true };
        continue;
      }
      const standing = standingOf(refusal, rules, patterns);
      if (at !== last && standing !== "open") continue;
      rows.set(key, { key, refusal, standing, lines: standing === "open" ? rulesFor(refusal) : [], latest: at === last });
    }
  }
  return [...rows.values()];
}

/** The rules a set of edited fields holds: one a line, each once, in the order they were written. */
export function linesOf(fields: readonly string[]): string[] {
  const lines: string[] = [];
  for (const field of fields) {
    for (const raw of field.split("\n")) {
      const line = raw.trim();
      if (line !== "" && !lines.includes(line)) lines.push(line);
    }
  }
  return lines;
}
