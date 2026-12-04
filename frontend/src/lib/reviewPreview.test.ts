import { describe, expect, it } from "vitest";
import type { ReviewPreview } from "./ipc/commands";
import { translate } from "../state/languageStore";
import { reviewPreviewQuestion } from "./reviewPreview";

const small: ReviewPreview = {
  files: 3,
  reviewable_files: 3,
  lines: 40,
  parts: [],
  cross_file: false,
  calls: 2,
  notices: [],
  unchanged: false,
};

const split: ReviewPreview = {
  ...small,
  files: 13,
  reviewable_files: 12,
  lines: 900,
  parts: [
    { label: "1/3 backend", files: ["a.go"] },
    { label: "2/3 backend", files: ["b.go"] },
    { label: "3/3 frontend", files: ["c.ts"] },
  ],
  cross_file: true,
  calls: 5,
};

// REVIEW-052
describe("what is asked before a review starts", () => {
  it("asks nothing about an ordinary pull request", () => {
    expect(reviewPreviewQuestion(small, translate)).toBeNull();
  });

  it("says how a large one will be read and what it costs", () => {
    expect(reviewPreviewQuestion(split, translate)).toBe(
      [
        translate("review.previewSize", { files: 12, lines: 900 }),
        translate("review.previewPartsCrossFile", { parts: 3, calls: 5 }),
        translate("review.previewAsk"),
      ].join("\n"),
    );
  });

  it("does not promise a reviewer across the parts when there is no index", () => {
    const question = reviewPreviewQuestion({ ...split, cross_file: false, calls: 4 }, translate);
    expect(question).toContain(translate("review.previewParts", { parts: 3, calls: 4 }));
  });

  it("says why a review may not be worth running", () => {
    const question = reviewPreviewQuestion({ ...small, notices: ["docs_only", "draft"] }, translate);
    expect(question).toContain(translate("review.noticeDocsOnly"));
    expect(question).toContain(translate("review.noticeDraft"));
  });

  it("asks nothing when the pull request has not moved: running again calls no model", () => {
    expect(reviewPreviewQuestion({ ...split, notices: ["large"], unchanged: true }, translate)).toBeNull();
  });
});
