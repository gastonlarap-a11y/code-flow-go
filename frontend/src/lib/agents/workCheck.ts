import type { TranslationKey } from "../i18n/translations";
import type { AnalysisFinding } from "../parseAnalysis";
import type { AgentWorkFlag, AgentWorkReport } from "../../types/domain";

/** What each kind of flag is called (AGT-023). */
export const FLAG_LABEL: Record<AgentWorkFlag["kind"], TranslationKey> = {
  test_deleted: "agents.check.flag.testDeleted",
  test_removed: "agents.check.flag.testRemoved",
  test_skipped: "agents.check.flag.testSkipped",
  check_silenced: "agents.check.flag.checkSilenced",
  hook_changed: "agents.check.flag.hookChanged",
  agent_config_changed: "agents.check.flag.agentConfigChanged",
  dependencies_changed: "agents.check.flag.dependenciesChanged",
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
  hook_changed: "git hook changed",
  agent_config_changed: "agent configuration changed",
  dependencies_changed: "dependencies changed",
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

/** How many of the AI review's findings go back to the agent, the gravest first (AGT-025). */
const REVIEW_FINDINGS_FOR_AGENT = 12;

const SEVERITY_RANK: Record<AnalysisFinding["severity"], number> = { critical: 0, warning: 1, info: 2 };

/**
 * The AI review's findings as the agent is told about them: where, how grave, and what — the
 * card's title, not its whole argument, which the agent can ask for.
 */
export function reviewFindingsForAgent(findings: readonly AnalysisFinding[]): string {
  if (findings.length === 0) return "";
  const gravest = [...findings].sort((a, b) => SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity]);
  const listed = gravest.slice(0, REVIEW_FINDINGS_FOR_AGENT).map((finding) => {
    const at = finding.location ? `${inert(finding.location.file)}:${finding.location.startLine}` : "";
    const what = inert(finding.subtitle || finding.why || finding.category);
    return `${at ? `${at} ` : ""}(${finding.severityLabel ?? finding.severity}) ${what}`;
  });
  const left = findings.length - listed.length;
  return `A code review found: ${listed.join(", ")}${left > 0 ? `, and ${left} more` : ""}.`;
}

/**
 * What is typed into the agent's console as its next turn: the person's note, what they said
 * about particular lines, what the AI review found, then — when asked for — what the check found.
 *
 * One line. It is written into a terminal, where a line break would submit the first line alone
 * and leave the rest as a second prompt. "" when there is nothing to send.
 */
export function feedbackMessage(
  note: string,
  report: AgentWorkReport | null,
  withFindings: boolean,
  comments: readonly LineComment[] = [],
  reviewFindings: readonly AnalysisFinding[] = [],
): string {
  const parts: string[] = [];
  const said = oneLine(note);
  if (said) parts.push(said);

  const onLines = comments.filter((c) => oneLine(c.text));
  if (onLines.length > 0) {
    parts.push(`Review comments: ${onLines.map((c) => `${c.path}:${c.line} — ${oneLine(c.text)}`).join("; ")}`);
  }

  const reviewed = reviewFindingsForAgent(reviewFindings);
  if (reviewed) parts.push(reviewed);

  if (report && withFindings) {
    const verification = report.verification;
    if (verification && !verification.passed) {
      const output = inert(verification.output.slice(-OUTPUT_FOR_AGENT));
      parts.push(`The verification command '${inert(verification.command)}' fails${output ? `. Its output ends with: ${output}` : "."}`);
    }
    if (report.flags.length > 0) {
      const listed = report.flags.map((flag) => `${FLAG_FOR_AGENT[flag.kind]} (${inert(where(flag))})`).join(", ");
      parts.push(`Do not make checks pass by removing or silencing them — restore or justify each of these: ${listed}.`);
    }
  }
  return parts.join(" — ");
}

const oneLine = (text: string) => text.trim().replace(/\s*\n+\s*/g, " ");

/**
 * Text nobody typed — a model's finding, a command's output, a line of the diff — made safe to
 * write into a console (AGT-025).
 *
 * The console may be a plain shell, or an agent that has exited back to one, and there a backtick
 * or `$(…)` runs what it holds, `;` `|` `&` start another command, `<` `>` redirect and `!` replays
 * history. The person's own note is theirs to type; this is not. Backticks become quotes, so code
 * still reads as code, and the rest become spaces.
 */
const inert = (text: string) =>
  oneLine(text)
    .replace(/`/g, "'")
    .replace(/[$;|&<>\\!]+/g, " ")
    .replace(/ {2,}/g, " ")
    .trim();
