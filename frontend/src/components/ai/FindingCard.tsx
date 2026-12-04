import { useMemo, useState } from "react";
import {
  AlertOctagon,
  AlertTriangle,
  Ban,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  EyeOff,
  Info,
  MapPin,
  MessageSquare,
  Undo2,
  Wand2,
  X,
} from "lucide-react";
import { Button } from "../common/Button";
import { Chip } from "../common/Chip";
import { IconButton } from "../common/IconButton";
import { Tooltip } from "../common/Tooltip";
import {
  computeQualityGatePassed,
  findingSeverityLabel,
  formatFindingAsComment,
  formatFindingAsFixPrompt,
  isReplacement,
  locationLabel,
  type AnalysisFinding,
  type QualityGrades,
  type SeverityLabel,
} from "../../lib/parseAnalysis";
import type { TranslationKey } from "../../lib/i18n/translations";
import { useCopy } from "../../lib/ui/useCopy";
import { renderInlineMarkdown } from "../../lib/markdown";
import { AiRunLog } from "./AiRunLog";
import { useResolveWithAi } from "./useResolveWithAi";
import { isDismissed, type FindingMark } from "./useFindingMarks";
import { useT } from "../../state/languageStore";
import { useTaskProvider } from "../../state/aiProviderStore";
import { isAgenticProvider } from "../../lib/aiProviders";

const SEVERITY_STYLE: Record<AnalysisFinding["severity"], { icon: typeof AlertOctagon; color: string }> = {
  critical: { icon: AlertOctagon, color: "var(--cf-danger)" },
  warning: { icon: AlertTriangle, color: "var(--cf-warning)" },
  info: { icon: Info, color: "var(--cf-accent)" },
};

/** Inline markdown (bold, `code`, links) inside a single short field — the finding's own
 * fields are one line each, not a full document, so this renders without `marked` wrapping
 * the result in a block-level `<p>`. */
export function InlineMarkdown({ text, className }: { text: string; className?: string }) {
  const html = useMemo(() => renderInlineMarkdown(text), [text]);
  return <span className={className} dangerouslySetInnerHTML={{ __html: html }} />;
}

/** The button + result text for `useResolveWithAi` — identical markup in `FindingCard` and
 * `PrCommentCard`, just pulled out so the two don't drift. Once resolved the button flips to
 * "resolve again" and the outcome is shown in a persistent, dismissable "resolved" card. */
export function ResolveWithAiButton({
  resolving,
  resolution,
  runId,
  onClick,
  onClear,
}: {
  resolving: boolean;
  resolution: string | null;
  /** The in-flight (or last) run, so the live log and its stop button can be shown here. */
  runId?: string | null;
  onClick: () => void;
  onClear?: () => void;
}) {
  const t = useT();
  const [logExpanded, setLogExpanded] = useState(false);
  // "Fix with AI" needs a write-capable agentic engine — hidden entirely for local models (Ollama)
  // so there's no dead button, unless there's already a resolution to show from an earlier run.
  // Keyed on the *fix* task's provider, which routing may point somewhere other than the default.
  const providerId = useTaskProvider("fix");
  if (!isAgenticProvider(providerId) && !resolution) return null;
  return (
    <>
      <div className="flex items-center gap-2 pt-1">
        <Button variant="secondary" size="sm" icon={Wand2} pending={resolving} onClick={onClick}>
          {resolving ? t("finding.resolving") : resolution ? t("finding.resolveAgain") : t("finding.resolve")}
        </Button>
      </div>
      {resolving && runId && (
        <AiRunLog runId={runId} running expanded={logExpanded} onToggle={() => setLogExpanded((v) => !v)} />
      )}
      {resolution && (
        <div className="relative rounded-md border border-[color-mix(in_oklab,var(--cf-success)_35%,transparent)] bg-[color-mix(in_oklab,var(--cf-success)_9%,transparent)] px-2.5 py-1.5 pr-6">
          <span className="mb-0.5 flex items-center gap-1 text-badge font-semibold uppercase tracking-wide text-[var(--cf-success)]">
            <Check size={11} />
            {t("finding.resolved")}
          </span>
          {/* `pre-line`: a fix made in a worktree answers in paragraphs — what was done, where it
              is, what the project's command said. */}
          <p className="select-text whitespace-pre-line text-ui leading-relaxed text-[var(--cf-text)]">{resolution}</p>
          {onClear && (
            <IconButton
              label="finding.dismissResolution"
              icon={X}
              className="absolute right-1 top-1"
              onClick={onClear}
            />
          )}
        </div>
      )}
    </>
  );
}

/** Small green "resolved" pill shown in a collapsed finding/comment header so the user can see at
 * a glance which items have already been handled without expanding each one. */
export function ResolvedChip() {
  const t = useT();
  return (
    <Tooltip label={t("finding.resolved")}>
      <span className="flex shrink-0 items-center gap-0.5 rounded-full bg-[color-mix(in_oklab,var(--cf-success)_16%,transparent)] px-1.5 py-0.5 text-badge font-semibold text-[var(--cf-success)]">
        <Check size={10} aria-label={t("finding.resolved")} />
      </span>
    </Tooltip>
  );
}

/** The five SonarQube severities, in the order the standard reports them, with the display key and
 * the bucket colour each maps to. `severity` (three buckets) still drives the colour; the label is
 * the fine-grained one the model wrote. */
const SEVERITY_LABEL_META: Record<SeverityLabel, { key: TranslationKey; color: string }> = {
  Blocker: { key: "sev.blocker", color: "var(--cf-danger)" },
  Crítico: { key: "sev.critical", color: "var(--cf-danger)" },
  Mayor: { key: "sev.major", color: "var(--cf-warning)" },
  Menor: { key: "sev.minor", color: "var(--cf-accent)" },
  Info: { key: "sev.info", color: "var(--cf-accent)" },
};
const SEVERITY_LABEL_ORDER = Object.keys(SEVERITY_LABEL_META) as SeverityLabel[];

/** Severity tally pills (`1 Blocker · 3 Mayor · …`) — a scannable summary of a findings list,
 * shown in the PR-review findings header and the pre-commit analysis header so the two read the
 * same. Renders nothing when there are no findings. */
export function SeverityCountBadges({ findings }: { findings: AnalysisFinding[] }) {
  const t = useT();
  const items = SEVERITY_LABEL_ORDER.map((label) => ({
    label,
    ...SEVERITY_LABEL_META[label],
    n: findings.filter((f) => findingSeverityLabel(f) === label).length,
  })).filter((i) => i.n > 0);
  if (items.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-badge">
      {items.map((i) => (
        <span
          key={i.label}
          className="rounded-full px-1.5 py-0.5 font-medium"
          style={{ background: `color-mix(in oklab, ${i.color} 16%, transparent)`, color: i.color }}
        >
          {i.n} {t(i.key)}
        </span>
      ))}
    </div>
  );
}

/** Quality Gate pill + the model's own A–E grades — shown once per review, above the
 * findings list, in both the pre-commit analysis view and the PR review view.
 *
 * `selfReportedGate` is the model's own "🚦 Quality Gate:" line. `computeQualityGatePassed` stays
 * the gate of record (the pill), so this only surfaces a note when the two disagree (`XLANG-001`). */
export function QualityGateBadges({
  grades,
  findings,
  selfReportedGate,
}: {
  grades: QualityGrades | null;
  findings: AnalysisFinding[];
  selfReportedGate?: "PASSED" | "FAILED" | null;
}) {
  const t = useT();
  const passed = computeQualityGatePassed(findings);
  const computed = passed ? "PASSED" : "FAILED";
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-badge">
      <span
        className="rounded-full px-1.5 py-0.5 font-medium"
        style={{
          background: `color-mix(in oklab, ${passed ? "var(--cf-success)" : "var(--cf-danger)"} 16%, transparent)`,
          color: passed ? "var(--cf-success)" : "var(--cf-danger)",
        }}
      >
        🚦 {passed ? "✅" : "❌"} {t(passed ? "analyze.qualityGatePassed" : "analyze.qualityGateFailed")}
      </span>
      {grades && (
        <span className="text-[var(--cf-text-muted)]">
          🛡️ {t("analyze.reliability")} <strong className="text-[var(--cf-text)]">{grades.reliability}</strong> ·{" "}
          🔒 {t("analyze.security")} <strong className="text-[var(--cf-text)]">{grades.security}</strong> ·{" "}
          🧹 {t("analyze.maintainability")} <strong className="text-[var(--cf-text)]">{grades.maintainability}</strong>
        </span>
      )}
      {selfReportedGate && selfReportedGate !== computed && (
        <span className="text-[var(--cf-text-muted)] italic">{t("review.selfGateDiffers", { gate: selfReportedGate })}</span>
      )}
    </div>
  );
}

/** "## 👍 Lo que está bien" / "## 🗒️ Notas" — the two prose sections the standard appends after
 * the findings. Rendered after the findings list in both review views; nothing when both empty. */
export function ReviewAfterword({ strengths, notes }: { strengths: string[]; notes: string[] }) {
  const t = useT();
  if (strengths.length === 0 && notes.length === 0) return null;
  return (
    <div className="space-y-2">
      {([
        { emoji: "👍", title: t("review.strengths"), items: strengths },
        { emoji: "🗒️", title: t("review.notes"), items: notes },
      ] as const)
        .filter((s) => s.items.length > 0)
        .map((s) => (
          <div key={s.title} className="rounded-lg border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] px-3 py-2.5">
            <p className="mb-1 text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]">
              {s.emoji} {s.title}
            </p>
            <ul className="list-disc space-y-1 pl-4 text-ui text-[var(--cf-text)]">
              {s.items.map((item, idx) => (
                <li key={idx}>
                  <InlineMarkdown text={item} className="cf-markdown-inline" />
                </li>
              ))}
            </ul>
          </div>
        ))}
    </div>
  );
}

export function FindingCard({
  finding,
  defaultOpen,
  projectId,
  prSourceBranch,
  resolutionKey,
  estado,
  onMark,
  onAsk,
}: {
  /** Opens the chat with this finding quoted, for a question about it (REVIEW-047). Omit where
   * there is no project for a chat to be about. */
  onAsk?: (() => void) | undefined;
  finding: AnalysisFinding;
  defaultOpen: boolean;
  /** The finding's stored state in the saved review it belongs to, when it has been set aside. */
  estado?: string | undefined;
  /** Marks the finding from the card (REVIEW-046). Omit where there is no saved review to mark —
   * a pre-commit analysis, a review reached by a link — and the card offers nothing. */
  onMark?: ((estado: FindingMark) => void) | undefined;
  /** Omit for a pre-commit finding (there's no PR/branch involved, no fix button shown
   * without a project to apply it to). */
  projectId?: string | undefined;
  /** Only set for a PR-review finding — the PR's source branch, so the fix flow can offer to
   * switch to it first if the local checkout doesn't already match. */
  prSourceBranch?: string | undefined;
  /** Stable id under which this finding's "resolve with AI" outcome is persisted (see
   * [`useResolveWithAi`]). Omit to keep the outcome session-only. */
  resolutionKey?: string | undefined;
}) {
  const t = useT();
  const [open, setOpen] = useState(defaultOpen);
  const { icon: Icon, color } = SEVERITY_STYLE[finding.severity];
  const [copied, copy] = useCopy();
  const { resolving, resolution, resolve, clearResolution, runId } = useResolveWithAi(
    projectId,
    prSourceBranch,
    resolutionKey,
  );

  const dismissed = isDismissed(estado);

  return (
    // A finding somebody set aside is dimmed as well as labelled, so the chip is not the only cue.
    <div className={`group overflow-hidden rounded-lg border border-[var(--cf-border)] ${dismissed ? "opacity-60" : ""}`}>
      <button
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        className="cf-focusable flex w-full items-start gap-2 px-3 py-2 text-left hover:bg-overlay-hover"
        style={{ borderLeft: `3px solid ${color}` }}
      >
        <Icon size={14} className="mt-0.5 shrink-0" style={{ color }} />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5 text-badge text-[var(--cf-text-muted)]">
            <span className="font-semibold uppercase tracking-wide" style={{ color }}>
              {findingSeverityLabel(finding)}
            </span>
            <span>·</span>
            <span>{finding.type}</span>
            <span>·</span>
            <span>{finding.category}</span>
            <span>·</span>
            <span className="font-mono">{finding.id}</span>
          </div>
          <p className="mt-0.5 text-body font-medium text-[var(--cf-text)]">
            <InlineMarkdown text={finding.subtitle} className="cf-markdown-inline" />
          </p>
          {finding.location && (
            /* Deliberately not `select-text`: this sits inside the disclosure button, where a drag
               to select would fight the click that opens the card. The copy button below carries
               this line along with the rest of the finding. */
            <p className="mt-0.5 flex items-center gap-1 truncate font-mono text-badge text-[var(--cf-text-muted)]">
              <MapPin size={10} className="shrink-0" />
              {locationLabel(finding.location)}
            </p>
          )}
        </div>
        {resolution && <ResolvedChip />}
        {dismissed && (
          <Chip icon={estado === "falso_positivo" ? Ban : EyeOff} className="shrink-0">
            {t(estado === "falso_positivo" ? "finding.markedFalse" : "finding.markedIgnored")}
          </Chip>
        )}
        {finding.confidence !== null && (
          <span
            className="shrink-0 rounded-full px-1.5 py-0.5 text-badge font-semibold"
            style={{ background: `color-mix(in oklab, ${color} 16%, transparent)`, color }}
          >
            {finding.confidence}%
          </span>
        )}
        {open ? (
          <ChevronDown size={13} className="mt-0.5 shrink-0 text-[var(--cf-text-muted)]" />
        ) : (
          <ChevronRight size={13} className="mt-0.5 shrink-0 text-[var(--cf-text-muted)]" />
        )}
      </button>

      {open && (
        <div className="space-y-2 border-t border-[var(--cf-border)] px-3 py-2.5 text-ui">
          {finding.why && (
            <p>
              <span className="font-medium text-[var(--cf-text)]">💭 {t("analyze.why")}: </span>
              <InlineMarkdown text={finding.why} className="cf-markdown-inline text-[var(--cf-text-muted)]" />
            </p>
          )}
          {finding.suggestion && (
            <p>
              <span className="font-medium text-[var(--cf-text)]">💡 {t("analyze.suggestion")}: </span>
              <InlineMarkdown text={finding.suggestion} className="cf-markdown-inline text-[var(--cf-text-muted)]" />
            </p>
          )}
          {isReplacement(finding) && finding.location && (
            <p className="font-medium text-[var(--cf-text)]">
              🛠️ {t("finding.replacement", { where: locationLabel(finding.location) })}
            </p>
          )}
          {finding.exampleCode && (
            /* Selectable: it is a code fragment meant to be lifted into an editor, and the
               markdown classes that carry `user-select` do not reach a bare `<pre>`. */
            <pre className="select-text overflow-x-auto rounded-md bg-black/[0.04] p-2 font-mono text-badge leading-relaxed dark:bg-white/[0.06]">
              {finding.exampleCode}
            </pre>
          )}

          <div className="flex items-center gap-1.5">
            {projectId && (
              <ResolveWithAiButton
                resolving={resolving}
                resolution={resolution}
                runId={runId}
                onClick={() => void resolve(formatFindingAsFixPrompt(finding), `${finding.id} ${finding.category}`)}
                onClear={clearResolution}
              />
            )}
            {onAsk && (
              <Tooltip label={t("finding.askHint")}>
                <Button variant="ghost" size="sm" icon={MessageSquare} onClick={onAsk}>
                  {t("finding.ask")}
                </Button>
              </Tooltip>
            )}
            {onMark &&
              (dismissed ? (
                <Button variant="ghost" size="sm" icon={Undo2} onClick={() => onMark("abierto")}>
                  {t("finding.unmark")}
                </Button>
              ) : (
                <>
                  {/* Said on the button, not left to be discovered: this is the mark the next
                      review of the repository reads, and what makes it worth pressing. */}
                  <Tooltip label={t("finding.markFalseHint")}>
                    <Button variant="ghost" size="sm" icon={Ban} onClick={() => onMark("falso_positivo")}>
                      {t("finding.markFalse")}
                    </Button>
                  </Tooltip>
                  <Tooltip label={t("finding.markIgnoredHint")}>
                    <Button variant="ghost" size="sm" icon={EyeOff} onClick={() => onMark("ignorado")}>
                      {t("finding.markIgnored")}
                    </Button>
                  </Tooltip>
                </>
              ))}
            {/* The whole finding as one block — the same text the PR comment would carry, so what
                gets pasted into a ticket reads exactly like what gets posted to the pull request.
                Selecting it by hand means dragging across four separately styled fields. */}
            <IconButton
              label={copied ? "finding.copied" : "finding.copy"}
              icon={copied ? Check : Copy}
              className="ml-auto shrink-0 opacity-55 group-hover:opacity-100 group-focus-within:opacity-100"
              onClick={() => copy(formatFindingAsComment(finding))}
            />
          </div>
        </div>
      )}
    </div>
  );
}
