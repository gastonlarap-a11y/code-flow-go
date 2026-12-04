// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import type { AnalysisFinding } from "../../lib/parseAnalysis";
import { getReviewRunDiff } from "../../lib/ipc/commands";
import { translate } from "../../state/languageStore";
import type { FileDiffInfo } from "../../types/domain";
import { ReviewDiffModal } from "./ReviewDiffModal";

// The one module that reaches Go.
vi.mock("../../lib/ipc/commands", () => ({ getReviewRunDiff: vi.fn() }));

const diff: FileDiffInfo[] = [
  {
    old_path: "src/price.ts",
    new_path: "src/price.ts",
    status: "modified",
    hunks: [
      {
        header: "@@ -1,2 +1,2 @@",
        lines: [
          { origin: " ", content: "first line", old_lineno: 1, new_lineno: 1 },
          { origin: "+", content: "second line", old_lineno: null, new_lineno: 2 },
          { origin: " ", content: "third line", old_lineno: 2, new_lineno: 3 },
        ],
      },
    ],
  },
];

function finding(id: string, location: AnalysisFinding["location"]): AnalysisFinding {
  return {
    id,
    severity: "warning",
    severityLabel: "Mayor",
    type: "Bug",
    category: "off-by-one",
    subtitle: `title of ${id}`,
    location,
    why: "",
    suggestion: "",
    exampleLang: "",
    exampleCode: "",
    confidence: 90,
  };
}

function open(findings: AnalysisFinding[]) {
  render(
    <ReviewDiffModal
      runId="run-1"
      title="PR #7"
      findings={findings}
      renderFinding={(f) => <p data-testid="note">{f.id}</p>}
      onClose={() => {}}
    />,
  );
}

beforeEach(() => {
  // jsdom has no Popover API, which the modal's own controls reach for.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
  vi.mocked(getReviewRunDiff).mockReset();
});

// REVIEW-049
describe("a review's findings in the change it judged", () => {
  it("writes each finding right after the line it is about", async () => {
    vi.mocked(getReviewRunDiff).mockResolvedValue(diff);

    open([finding("F-001", { file: "src/price.ts", startLine: 2, endLine: 2 })]);

    const note = await screen.findByTestId("note");
    expect(getReviewRunDiff).toHaveBeenCalledWith("run-1");
    // In document order: the line, the note, the next line.
    const text = document.body.textContent ?? "";
    expect(text.indexOf("second line")).toBeLessThan(text.indexOf("F-001"));
    expect(text.indexOf("F-001")).toBeLessThan(text.indexOf("third line"));
    expect(note.textContent).toBe("F-001");
  });

  it("says where a finding is when the diff does not show its line, and keeps one with no line apart", async () => {
    vi.mocked(getReviewRunDiff).mockResolvedValue(diff);

    open([finding("F-001", { file: "src/price.ts", startLine: 90, endLine: 90 }), finding("F-002", null)]);

    await screen.findAllByTestId("note");
    expect(screen.getByText(translate("review.diffOffscreen"))).toBeTruthy();
    expect(screen.getByText(translate("review.diffElsewhere"))).toBeTruthy();
  });

  it("explains a run that cannot say what it judged instead of showing an empty diff", async () => {
    vi.mocked(getReviewRunDiff).mockResolvedValue(null);

    open([finding("F-001", null)]);

    expect(await screen.findByText(translate("review.diffUnknown"))).toBeTruthy();
    expect(screen.queryByTestId("note")).toBeNull();
  });

  it("shows the reason a diff could not be read", async () => {
    vi.mocked(getReviewRunDiff).mockRejectedValue(new Error("branch 'main' not found"));

    open([]);

    expect(await screen.findByText(/branch 'main' not found/)).toBeTruthy();
  });
});
