import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronRight, CircleCheck, CircleDashed, CircleSlash, CircleX, ExternalLink, RefreshCw, Stethoscope } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import type { CiFailureAnalysis, PrCheck } from "../../types/domain";
import { analyzePrCiFailure, listPrChecks } from "../../lib/ipc/commands";
import { CHECK_STATE_COLOR, CHECK_STATE_LABEL, orderChecks, tallyChecks } from "../../lib/prChecks";
import { renderMarkdown } from "../../lib/markdown";
import { isCancellation, newRunId, useAiRunStore } from "../../state/aiRunStore";
import { useT } from "../../state/languageStore";
import { Button } from "../common/Button";
import { IconButton } from "../common/IconButton";
import { AiRunLog } from "./AiRunLog";

const STATE_ICON: Record<PrCheck["state"], LucideIcon> = {
  passed: CircleCheck,
  failed: CircleX,
  running: CircleDashed,
  skipped: CircleSlash,
  cancelled: CircleSlash,
};

type Diagnosis =
  | { phase: "idle" }
  | { phase: "running"; runId: string }
  | { phase: "done"; analysis: CiFailureAnalysis }
  | { phase: "failed"; message: string };

/**
 * What CI says about a pull request, and — when it failed — why (REVIEW-054).
 *
 * Renders nothing for a pull request with no checks at all, and nothing when they cannot be read:
 * the list is context for a review, not something a review waits on, and a token without the scope
 * to read checks should cost this block and no more.
 */
export function PrChecks({ projectId, prId }: { projectId: string; prId: number }) {
  const t = useT();
  const [checks, setChecks] = useState<PrCheck[]>([]);
  const [open, setOpen] = useState(false);
  const [diagnosis, setDiagnosis] = useState<Diagnosis>({ phase: "idle" });
  const [logExpanded, setLogExpanded] = useState(false);
  // Only the newest request writes: switching pull requests mid-flight must not show the last
  // one's checks under this one's title.
  const request = useRef(0);

  const load = useCallback(() => {
    const token = ++request.current;
    return listPrChecks(projectId, prId)
      .then((found) => {
        if (request.current === token) setChecks(orderChecks(found));
      })
      .catch(() => {
        if (request.current === token) setChecks([]);
      });
  }, [projectId, prId]);

  // The caller keys this component by pull request, so there is no earlier one's state to reset.
  useEffect(() => {
    void load();
  }, [load]);

  const analyze = async () => {
    const runId = newRunId("ci");
    useAiRunStore.getState().start(runId);
    setDiagnosis({ phase: "running", runId });
    setOpen(true);
    try {
      const analysis = await analyzePrCiFailure(projectId, prId, runId);
      setDiagnosis({ phase: "done", analysis });
    } catch (error) {
      // Stopping is a decision, not a failure.
      setDiagnosis(isCancellation(error) ? { phase: "idle" } : { phase: "failed", message: String(error) });
    } finally {
      useAiRunStore.getState().finish(runId);
    }
  };

  if (checks.length === 0) return null;
  const tally = tallyChecks(checks);
  const summary = [
    tally.failed > 0 ? t("pr.checks.failed", { n: tally.failed }) : null,
    tally.running > 0 ? t("pr.checks.running", { n: tally.running }) : null,
    tally.passed > 0 ? t("pr.checks.passed", { n: tally.passed }) : null,
    tally.other > 0 ? t("pr.checks.other", { n: tally.other }) : null,
  ]
    .filter((part) => part !== null)
    .join(" · ");
  const headline: PrCheck["state"] = tally.failed > 0 ? "failed" : tally.running > 0 ? "running" : "passed";
  const HeadlineIcon = STATE_ICON[headline];

  return (
    <div className="mb-4 overflow-hidden rounded-lg border border-[var(--cf-border)]">
      <div className="flex items-center gap-1 pr-1.5">
        <button
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          className="cf-focusable flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left hover:bg-overlay-hover"
        >
          <HeadlineIcon size={14} className="shrink-0" style={{ color: CHECK_STATE_COLOR[headline] }} aria-hidden />
          <span className="text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">{t("pr.checks.title")}</span>
          <span className="min-w-0 flex-1 truncate text-ui text-[var(--cf-text)]">{summary}</span>
          {open ? (
            <ChevronDown size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
          ) : (
            <ChevronRight size={13} className="shrink-0 text-[var(--cf-text-muted)]" />
          )}
        </button>
        {tally.failed > 0 && (
          <Button variant="secondary" size="sm" icon={Stethoscope} pending={diagnosis.phase === "running"} onClick={() => void analyze()}>
            {diagnosis.phase === "running"
              ? t("pr.checks.analyzing")
              : diagnosis.phase === "done"
                ? t("pr.checks.analyzeAgain")
                : t("pr.checks.analyze")}
          </Button>
        )}
        <IconButton label="pr.checks.refresh" icon={RefreshCw} onClick={() => void load()} />
      </div>

      {open && (
        <div className="space-y-2 border-t border-[var(--cf-border)] px-3 py-2.5">
          <ul className="space-y-1">
            {checks.map((check, index) => {
              const Icon = STATE_ICON[check.state];
              return (
                <li key={`${check.name}:${index}`} className="flex items-start gap-2 text-ui">
                  <Icon size={13} className="mt-0.5 shrink-0" style={{ color: CHECK_STATE_COLOR[check.state] }} aria-hidden />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-[var(--cf-text)]">
                      {check.name}
                      <span className="ml-1.5 text-badge text-[var(--cf-text-muted)]">{t(CHECK_STATE_LABEL[check.state])}</span>
                    </p>
                    {check.detail && <p className="truncate text-badge text-[var(--cf-text-muted)]">{check.detail}</p>}
                  </div>
                  {check.url && (
                    <a
                      href={check.url}
                      target="_blank"
                      rel="noreferrer"
                      aria-label={t("pr.checks.open", { name: check.name })}
                      className="cf-focusable mt-0.5 shrink-0 text-[var(--cf-accent)]"
                    >
                      <ExternalLink size={12} />
                    </a>
                  )}
                </li>
              );
            })}
          </ul>

          {diagnosis.phase === "running" && (
            <AiRunLog runId={diagnosis.runId} running expanded={logExpanded} onToggle={() => setLogExpanded((v) => !v)} />
          )}
          {diagnosis.phase === "failed" && (
            <p role="alert" className="select-text text-ui text-[var(--cf-danger)]">
              {diagnosis.message}
            </p>
          )}
          {diagnosis.phase === "done" && <Analysis analysis={diagnosis.analysis} />}
        </div>
      )}
    </div>
  );
}

/** The diagnosis in its three parts, or as it came when the model did not keep to them. */
function Analysis({ analysis }: { analysis: CiFailureAnalysis }) {
  const t = useT();
  const parts =
    analysis.failed && analysis.cause && analysis.fix
      ? [
          { title: t("pr.checks.whatFailed"), body: analysis.failed },
          { title: t("pr.checks.cause"), body: analysis.cause },
          { title: t("pr.checks.fix"), body: analysis.fix },
        ]
      : [{ title: t("pr.checks.analysis"), body: analysis.raw }];

  return (
    <div className="space-y-2 rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-3 py-2.5">
      {parts.map((part) => (
        <section key={part.title}>
          <h4 className="mb-0.5 text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">{part.title}</h4>
          <div className="cf-markdown-preview select-text text-ui" dangerouslySetInnerHTML={{ __html: renderMarkdown(part.body) }} />
        </section>
      ))}
    </div>
  );
}
