import { useState } from "react";
import { CircleAlert, CircleCheck, ListChecks, Send, TriangleAlert } from "lucide-react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { checkAgentWork, writeTerminal } from "../../lib/ipc/commands";
import { feedbackMessage, FLAG_LABEL, outcomeOf, type CheckOutcome, type LineComment } from "../../lib/agents/workCheck";
import { useToastStore } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import type { AgentSession } from "../../state/agentsStore";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { AnalysisFinding } from "../../lib/parseAnalysis";
import type { AgentWorkReport } from "../../types/domain";
import type { LucideIcon } from "lucide-react";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

const OUTCOME: Record<CheckOutcome, { icon: LucideIcon; color: string; label: TranslationKey }> = {
  passed: { icon: CircleCheck, color: "var(--cf-success)", label: "agents.check.passed" },
  clean: { icon: CircleCheck, color: "var(--cf-text-muted)", label: "agents.check.clean" },
  flagged: { icon: TriangleAlert, color: "var(--cf-warning)", label: "agents.check.flagged" },
  failed: { icon: CircleAlert, color: "var(--cf-danger)", label: "agents.check.failed" },
};

/**
 * Checking an agent's work before taking it, and sending it back (AGT-023): the project's own
 * verification command run in the worktree, the changes that would make such a command pass
 * without the work being right, and a note typed into the agent's console as its next turn.
 */
export function WorkCheckPanel({
  session,
  target,
  report,
  onReport,
  comments,
  reviewFindings,
  onSent,
}: {
  session: AgentSession;
  /** The branch the work is compared with: the one it would be merged into. */
  target: string;
  report: AgentWorkReport | null;
  onReport: (report: AgentWorkReport | null) => void;
  /** What the person wrote on lines of the diff; sent along with the note (AGT-024). */
  comments: readonly LineComment[];
  /** What the AI's review of the worktree found; sent along when asked for (AGT-025). */
  reviewFindings: readonly AnalysisFinding[];
  /** Called once the note is in the agent's console. */
  onSent: () => void;
}) {
  const t = useT();
  const worktree = session.worktree;
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState("");
  const [withFindings, setWithFindings] = useState(true);
  const [withReview, setWithReview] = useState(true);
  const [sending, setSending] = useState(false);

  if (!worktree) return null;

  const check = async () => {
    setChecking(true);
    setError(null);
    try {
      onReport(await checkAgentWork(worktree.repoPath, worktree.branch, target, session.projectId));
    } catch (e) {
      onReport(null);
      setError(String(e));
    } finally {
      setChecking(false);
    }
  };

  const hasFindings = !!report && outcomeOf(report) !== "passed" && outcomeOf(report) !== "clean";
  const message = feedbackMessage(note, report, withFindings && hasFindings, comments, withReview ? reviewFindings : []);
  const sessionId = session.sessionId;

  const send = async () => {
    if (!sessionId || !message) return;
    setSending(true);
    try {
      // The text, then Enter on its own: typed together, the agent's prompt takes the line break as
      // part of a paste and waits for another.
      await writeTerminal(sessionId, message);
      await writeTerminal(sessionId, "\r");
      onSent();
    } catch (e) {
      useToastStore.getState().pushToast(String(e), "error");
    } finally {
      setSending(false);
    }
  };

  const outcome = report ? OUTCOME[outcomeOf(report)] : null;

  return (
    <section className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
      <div className="flex items-center gap-2">
        <h3 className="flex-1 font-semibold">{t("agents.check.title")}</h3>
        <Button size="sm" icon={ListChecks} pending={checking} onClick={() => void check()}>
          {t(report ? "agents.check.again" : "agents.check.run")}
        </Button>
      </div>
      {!report && !error && <p className="text-badge text-[var(--cf-text-muted)]">{t("agents.check.hint")}</p>}
      {error && (
        <p role="alert" className="text-[var(--cf-danger)]">
          {error}
        </p>
      )}

      {report && outcome && (
        <div role="status" className="flex flex-col gap-2">
          <p className="flex items-center gap-2" style={{ color: outcome.color }}>
            <outcome.icon size={15} aria-hidden />
            {t(outcome.label, { n: report.flags.length })}
          </p>
          {report.verification ? (
            <p className="font-mono text-badge text-[var(--cf-text-muted)]">{report.verification.command}</p>
          ) : (
            <p className="text-badge text-[var(--cf-text-muted)]">{t("agents.check.noCommand")}</p>
          )}
          {report.verification && !report.verification.passed && report.verification.output && (
            <pre className="max-h-48 overflow-auto rounded-md bg-[var(--cf-bg)] p-2 font-mono text-badge whitespace-pre-wrap">
              {report.verification.output}
            </pre>
          )}
          {report.flags.length > 0 && (
            <ul className="flex max-h-48 flex-col gap-1 overflow-auto">
              {report.flags.map((flag, index) => (
                // The same test can be flagged twice on one line; the position tells them apart.
                // eslint-disable-next-line react/no-array-index-key
                <li key={`${flag.file}:${flag.line}:${index}`} className="flex flex-col">
                  <span>
                    <span className="text-[var(--cf-warning)]">{t(FLAG_LABEL[flag.kind])}</span>
                    <span className="ml-2 font-mono text-badge text-[var(--cf-text-muted)]">
                      {flag.line > 0 ? `${flag.file}:${flag.line}` : flag.file}
                    </span>
                  </span>
                  {flag.detail && <code className="truncate font-mono text-badge">{flag.detail}</code>}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      <label className="mt-1 flex flex-col gap-1 text-[var(--cf-text-muted)]">
        {t("agents.check.note")}
        <textarea
          value={note}
          onChange={(e) => setNote(e.target.value)}
          rows={2}
          placeholder={t("agents.check.notePlaceholder")}
          className={`${FIELD} resize-y`}
        />
      </label>
      <div className="flex flex-wrap items-center gap-3">
        {hasFindings && (
          <label className="flex items-center gap-2 text-[var(--cf-text)]">
            <Checkbox checked={withFindings} onChange={setWithFindings} />
            {t("agents.check.includeFindings")}
          </label>
        )}
        {reviewFindings.length > 0 && (
          <label className="flex items-center gap-2 text-[var(--cf-text)]">
            <Checkbox checked={withReview} onChange={setWithReview} />
            {t("agents.review.include", { n: reviewFindings.length })}
          </label>
        )}
        {comments.length > 0 && (
          <span className="text-badge text-[var(--cf-text-muted)]">{t("agents.check.withComments", { n: comments.length })}</span>
        )}
        <div className="flex-1" />
        {!sessionId &&<span className="text-badge text-[var(--cf-text-muted)]">{t("agents.check.consoleStopped")}</span>}
        <Button size="sm" icon={Send} pending={sending} disabled={!sessionId || !message} onClick={() => void send()}>
          {t("agents.check.send")}
        </Button>
      </div>
    </section>
  );
}
