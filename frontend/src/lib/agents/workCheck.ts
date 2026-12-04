import type { TranslationKey } from "../i18n/translations";
import type { AgentWorkFlag, AgentWorkReport } from "../../types/domain";

/** What each kind of flag is called (AGT-023). */
export const FLAG_LABEL: Record<AgentWorkFlag["kind"], TranslationKey> = {
  test_deleted: "agents.check.flag.testDeleted",
  test_removed: "agents.check.flag.testRemoved",
  test_skipped: "agents.check.flag.testSkipped",
  check_silenced: "agents.check.flag.checkSilenced",
};

/** How a check came out, for the one line that sums it up. */
export type CheckOutcome = "passed" | "failed" | "flagged" | "clean";

/** A failing command outranks flags; flags outrank a pass, because a pass they explain is not one. */
export function outcomeOf(report: AgentWorkReport): CheckOutcome {
  if (report.verification && !report.verification.passed) return "failed";
  if (report.flags.length > 0) return "flagged";
  return report.verification ? "passed" : "clean";
}

/** The flags on one line of the new side of a file, for writing them into the diff. */
export function flagsAt(report: AgentWorkReport | null, path: string, newLine: number): AgentWorkFlag[] {
  if (!report) return [];
  return report.flags.filter((flag) => flag.line > 0 && flag.line === newLine && flag.file === path);
}

const where = (flag: AgentWorkFlag) => (flag.line > 0 ? `${flag.file}:${flag.line}` : flag.file);

/** In English whatever the app's language: this is read by the agent, not by the person. */
const FLAG_FOR_AGENT: Record<AgentWorkFlag["kind"], string> = {
  test_deleted: "test file deleted",
  test_removed: "test removed",
  test_skipped: "test skipped",
  check_silenced: "check silenced",
};

/** How much of a failing command's output goes back to the agent, from its end. */
const OUTPUT_FOR_AGENT = 1500;

/** Something the person said about one line of the agent's changes (AGT-024). */
export interface LineComment {
  path: string;
  /** On the new side of the file. */
  line: number;
  text: string;
}

/** The comment on a line, if it has one: a line holds one, edited in place. */
export const commentAt = (comments: readonly LineComment[], path: string, line: number) =>
  comments.find((c) => c.path === path && c.line === line);

/** Sets a line's comment; blank text removes it. The order is the files' and lines' own. */
export function withComment(comments: readonly LineComment[], comment: LineComment): LineComment[] {
  const rest = comments.filter((c) => !(c.path === comment.path && c.line === comment.line));
  const next = comment.text.trim() ? [...rest, comment] : rest;
  return next.sort((a, b) => a.path.localeCompare(b.path) || a.line - b.line);
}

/**
 * What is typed into the agent's console as its next turn: the person's note, what they said
 * about particular lines, then — when asked for — what the check found.
 *
 * One line. It is written into a terminal, where a line break would submit the first line alone
 * and leave the rest as a second prompt. "" when there is nothing to send.
 */
export function feedbackMessage(
  note: string,
  report: AgentWorkReport | null,
  withFindings: boolean,
  comments: readonly LineComment[] = [],
): string {
  const parts: string[] = [];
  const said = oneLine(note);
  if (said) parts.push(said);

  const onLines = comments.filter((c) => oneLine(c.text));
  if (onLines.length > 0) {
    parts.push(`Review comments: ${onLines.map((c) => `${c.path}:${c.line} — ${oneLine(c.text)}`).join("; ")}`);
  }

  if (report && withFindings) {
    const verification = report.verification;
    if (verification && !verification.passed) {
      const output = oneLine(verification.output.slice(-OUTPUT_FOR_AGENT));
      parts.push(`The verification command \`${verification.command}\` fails${output ? `. Its output ends with: ${output}` : "."}`);
    }
    if (report.flags.length > 0) {
      const listed = report.flags.map((flag) => `${FLAG_FOR_AGENT[flag.kind]} (${where(flag)})`).join("; ");
      parts.push(`Do not make checks pass by removing or silencing them — restore or justify each of these: ${listed}.`);
    }
  }
  return parts.join(" — ");
}

const oneLine = (text: string) => text.trim().replace(/\s*\n+\s*/g, " ");
