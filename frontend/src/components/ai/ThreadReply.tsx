import { useState } from "react";
import { MessageSquareReply, Send, Sparkles } from "lucide-react";
import { draftPrThreadReply, replyPrThread } from "../../lib/ipc/commands";
import { isCancellation, newRunId, useAiRunStore } from "../../state/aiRunStore";
import { confirmAction } from "../../state/confirmStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import { Button } from "../common/Button";
import { AiRunLog } from "./AiRunLog";

/**
 * Answering a pull request thread from its card (REVIEW-055).
 *
 * The model only ever drafts: its text lands in the box, where it is the user's to rewrite, and
 * nothing reaches the host until they press the button that says so and confirm it. A draft that
 * replaced what the user had already typed would be the tool overruling them, so asking for one
 * over a non-empty box asks first.
 */
export function ThreadReply({
  projectId,
  prId,
  threadId,
  onReplied,
}: {
  projectId: string;
  prId: number;
  threadId: number;
  /** Called once the reply is on the host, so the caller can read the thread again. */
  onReplied?: (() => void) | undefined;
}) {
  const t = useT();
  const [writing, setWriting] = useState(false);
  const [text, setText] = useState("");
  const [draftRun, setDraftRun] = useState<string | null>(null);
  const [posting, setPosting] = useState(false);
  const [logExpanded, setLogExpanded] = useState(false);

  if (!writing) {
    return (
      <div className="pt-1">
        <Button variant="ghost" size="sm" icon={MessageSquareReply} onClick={() => setWriting(true)}>
          {t("pr.reply.open")}
        </Button>
      </div>
    );
  }

  const draft = async () => {
    if (text.trim() && !(await confirmAction(t("pr.reply.confirmReplace"), false))) return;
    const runId = newRunId("reply");
    useAiRunStore.getState().start(runId);
    setDraftRun(runId);
    try {
      setText(await draftPrThreadReply(projectId, prId, threadId, runId));
    } catch (error) {
      // Stopping is a decision, not a failure.
      if (!isCancellation(error)) pushErrorToast(String(error));
    } finally {
      useAiRunStore.getState().finish(runId);
      setDraftRun(null);
    }
  };

  const post = async () => {
    if (!(await confirmAction(t("pr.reply.confirmPost", { id: prId }), false, t("pr.reply.post")))) return;
    setPosting(true);
    try {
      await replyPrThread(projectId, prId, threadId, text);
      setText("");
      setWriting(false);
      onReplied?.();
    } catch (error) {
      pushErrorToast(String(error));
    } finally {
      setPosting(false);
    }
  };

  const busy = draftRun !== null || posting;
  return (
    <div className="space-y-1.5 pt-1">
      <textarea
        value={text}
        onChange={(event) => setText(event.target.value)}
        disabled={busy}
        rows={4}
        aria-label={t("pr.reply.label")}
        placeholder={t("pr.reply.placeholder")}
        className="cf-focusable w-full resize-y rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2.5 py-1.5 text-ui text-[var(--cf-text)] placeholder:text-[var(--cf-text-muted)] disabled:opacity-60"
      />
      {draftRun && <AiRunLog runId={draftRun} running expanded={logExpanded} onToggle={() => setLogExpanded((v) => !v)} />}
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="secondary" size="sm" icon={Sparkles} pending={draftRun !== null} disabled={posting} onClick={() => void draft()}>
          {draftRun ? t("pr.reply.drafting") : t("pr.reply.draft")}
        </Button>
        <Button variant="primary" size="sm" icon={Send} pending={posting} disabled={draftRun !== null || !text.trim()} onClick={() => void post()}>
          {t("pr.reply.post")}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          disabled={busy}
          onClick={() => {
            setText("");
            setWriting(false);
          }}
        >
          {t("pr.reply.cancel")}
        </Button>
      </div>
    </div>
  );
}
