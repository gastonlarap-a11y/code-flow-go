import { useState } from "react";
import { ShieldCheck, Sparkles } from "lucide-react";
import { Button } from "../common/Button";
import { ElapsedTime } from "../common/ElapsedTime";
import { ThinkingOrb } from "../common/ThinkingOrb";
import { AiErrorBanner } from "../ai/AiErrorBanner";
import { AiRunLog } from "../ai/AiRunLog";
import { FindingCard } from "../ai/FindingCard";
import { StoryUrlField } from "../ai/StoryUrlField";
import { reviewAgentWork } from "../../lib/ipc/commands";
import { NOTHING_TO_ANALYZE_PREFIX } from "../../lib/analyzeRefusal";
import { parseClaudeError, type ClaudeErrorInfo } from "../../lib/claudeError";
import { renderMarkdown } from "../../lib/markdown";
import { isStoryUrl } from "../../lib/storyUrl";
import { parseAnalysis, type ParsedAnalysis } from "../../lib/parseAnalysis";
import { isCancellation, newRunId, useAiRunStore } from "../../state/aiRunStore";
import { useT } from "../../state/languageStore";
import type { AgentSession } from "../../state/agentsStore";

type Run =
  | { kind: "idle" }
  | { kind: "running"; runId: string; since: number }
  | { kind: "stopped" }
  /** The worktree holds nothing the target does not: a state, not a failure. */
  | { kind: "nothing" }
  | { kind: "failed"; error: ClaudeErrorInfo };

/**
 * The AI's review of an agent's work (AGT-025): the analysis of local changes, run over what the
 * worktree changed against the branch it would be merged into. The answer lives as long as the
 * dialog — it is about a worktree that is still being worked on, not a record of the project.
 */
export function WorkReviewPanel({
  session,
  target,
  review,
  onReview,
}: {
  session: AgentSession;
  target: string;
  /** The last review made against this target, parsed. */
  review: ParsedAnalysis | null;
  onReview: (review: ParsedAnalysis | null) => void;
}) {
  const t = useT();
  const worktree = session.worktree;
  const projectId = session.projectId;
  const [run, setRun] = useState<Run>({ kind: "idle" });
  const [logExpanded, setLogExpanded] = useState(false);
  // The user story the agent's task was written for, when the person attaches one (STORY-004).
  const [storyUrl, setStoryUrl] = useState("");

  // A review reads its methodology and its engine from the project's workspace: no project, no
  // review to offer.
  if (!worktree || !projectId) return null;

  const start = async () => {
    const runId = newRunId("agent-review");
    setRun({ kind: "running", runId, since: Date.now() });
    onReview(null);
    // Before the call: the listener has to be attached before the engine prints its first line.
    useAiRunStore.getState().start(runId);
    try {
      const answer = await reviewAgentWork({
        repoPath: worktree.repoPath,
        branch: worktree.branch,
        target,
        projectId,
        runId,
        storyUrl,
      });
      onReview(parseAnalysis(answer));
      setRun({ kind: "idle" });
    } catch (e) {
      // The error's own message: `String(e)` would put "Error: " before a sentinel matched at 0.
      const message = e instanceof Error ? e.message : String(e);
      if (isCancellation(message)) setRun({ kind: "stopped" });
      else if (message.startsWith(NOTHING_TO_ANALYZE_PREFIX)) setRun({ kind: "nothing" });
      else setRun({ kind: "failed", error: parseClaudeError(message) });
    } finally {
      useAiRunStore.getState().finish(runId);
    }
  };

  const running = run.kind === "running";
  const storyUrlUsable = !storyUrl.trim() || isStoryUrl(storyUrl);
  const findings = review?.findings ?? [];

  return (
    <section className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
      <div className="flex items-center gap-2">
        <h3 className="flex-1 font-semibold">{t("agents.review.title")}</h3>
        <Button size="sm" icon={Sparkles} disabled={running || !storyUrlUsable} onClick={() => void start()}>
          {t(review ? "agents.review.again" : "agents.review.run")}
        </Button>
      </div>
      <StoryUrlField value={storyUrl} onChange={setStoryUrl} disabled={running} />
      {run.kind === "idle" && !review && <p className="text-badge text-[var(--cf-text-muted)]">{t("agents.review.hint", { target })}</p>}

      {run.kind === "running" && (
        <div className="flex flex-col gap-2">
          <p role="status" className="flex items-center gap-2 text-[var(--cf-text-muted)]">
            <ThinkingOrb size="sm" />
            {t("ai.working")}
            <ElapsedTime since={run.since} className="text-badge" />
          </p>
          <AiRunLog runId={run.runId} running expanded={logExpanded} onToggle={() => setLogExpanded((v) => !v)} />
        </div>
      )}
      {run.kind === "stopped" && <p className="text-[var(--cf-text-muted)]">{t("ai.runStopped")}</p>}
      {run.kind === "nothing" && <p className="text-[var(--cf-text-muted)]">{t("agents.review.nothing", { target })}</p>}
      {run.kind === "failed" && <AiErrorBanner error={run.error} task="analyze" compact />}

      {review && !running && (
        <div role="status" className="flex flex-col gap-2">
          {findings.length === 0 ? (
            <p className="flex items-center gap-2 text-[var(--cf-success)]">
              <ShieldCheck size={15} aria-hidden />
              {t("analyze.noFindings")}
            </p>
          ) : (
            <p className="text-[var(--cf-warning)]">{t("agents.review.found", { n: findings.length })}</p>
          )}
          {review.summary && (
            <div
              className="cf-markdown-preview rounded-lg border border-[var(--cf-border)] bg-[var(--cf-surface)] px-3.5 py-2.5"
              dangerouslySetInnerHTML={{ __html: renderMarkdown(review.summary) }}
            />
          )}
          {findings.map((finding) => (
            // No project: "Fix with AI" would write into the user's checkout, and these are
            // findings about the agent's — they go back to the agent instead.
            <FindingCard key={finding.id} finding={finding} defaultOpen={finding.severity === "critical"} />
          ))}
        </div>
      )}
    </section>
  );
}
