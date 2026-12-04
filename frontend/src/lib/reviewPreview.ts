import { previewPrReview, type ReviewNotice, type ReviewPreview } from "./ipc/commands";
import type { TranslationKey } from "./i18n/translations";
import { confirmAction } from "../state/confirmStore";
import { translate } from "../state/languageStore";

type Translate = (key: TranslationKey, params?: Record<string, string | number>) => string;

const NOTICE_KEYS: Record<ReviewNotice, TranslationKey> = {
  nothing_to_review: "review.noticeNothing",
  docs_only: "review.noticeDocsOnly",
  large: "review.noticeLarge",
  draft: "review.noticeDraft",
  closed: "review.noticeClosed",
};

/**
 * What to ask before a review starts, or `null` when there is nothing to ask (REVIEW-052).
 *
 * The ordinary pull request is not asked about: one reviewer, no reason for doubt, and a dialog
 * in front of every review would be clicked through without being read. It is asked when the
 * review will cost several calls, or when there is a reason it may not be worth running at all.
 */
export function reviewPreviewQuestion(preview: ReviewPreview, t: Translate): string | null {
  // Running it again answers "nothing changed" and calls no model.
  if (preview.unchanged) return null;
  const inParts = preview.parts.length > 1;
  if (!inParts && preview.notices.length === 0) return null;

  const lines = [t("review.previewSize", { files: preview.reviewable_files, lines: preview.lines })];
  for (const notice of preview.notices) lines.push(t(NOTICE_KEYS[notice]));
  if (inParts) {
    lines.push(
      t(preview.cross_file ? "review.previewPartsCrossFile" : "review.previewParts", {
        parts: preview.parts.length,
        calls: preview.calls,
      }),
    );
  }
  lines.push(t("review.previewAsk"));
  return lines.join("\n");
}

/**
 * Asks, when there is something to ask, and answers whether to go on.
 *
 * A preview that fails never stands in the way: the review has its own errors, and they say more
 * than "the preview failed" would.
 */
export async function confirmReviewPlan(projectId: string, prId: number, level: string): Promise<boolean> {
  let preview: ReviewPreview;
  try {
    preview = await previewPrReview(projectId, prId, level);
  } catch {
    return true;
  }
  const question = reviewPreviewQuestion(preview, translate);
  return question === null || confirmAction(question, false, translate("review.previewConfirm"));
}
