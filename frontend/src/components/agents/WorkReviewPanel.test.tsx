// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { reviewAgentWork } from "../../lib/ipc/commands";
import { translate } from "../../state/languageStore";
import { WorkReviewPanel } from "./WorkReviewPanel";
import type { AgentSession } from "../../state/agentsStore";
import type { ParsedAnalysis } from "../../lib/parseAnalysis";

// The panel reaches Go through this module; every call is a stub.
vi.mock("../../lib/ipc/commands", () => ({
  reviewAgentWork: vi.fn(),
  cancelAiRun: vi.fn(() => Promise.resolve(true)),
}));
vi.mock("../../lib/ipc/events", () => ({ onAiOutput: vi.fn(() => Promise.resolve(() => {})) }));

// Only what the panel reads: the cast stands in for a whole console's state.
const session = (fields: Partial<AgentSession> = {}) =>
  ({
    projectId: "p1",
    worktree: { repoPath: "/repo", path: "/root/repo/task", branch: "agent/task", base: "main" },
    ...fields,
  }) as AgentSession;

const review = vi.mocked(reviewAgentWork);
const run = () => userEvent.click(screen.getByRole("button", { name: translate("agents.review.run") }));

beforeEach(() => review.mockReset());
afterEach(cleanup);

describe("WorkReviewPanel", () => {
  it("asks for a review of the worktree over the target and hands back what was parsed", async () => {
    review.mockResolvedValue("Se ve bien ✅");
    const onReview = vi.fn();
    render(<WorkReviewPanel session={session()} target="main" review={null} onReview={onReview} />);

    await run();

    expect(review).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ repoPath: "/repo", branch: "agent/task", target: "main", projectId: "p1", storyUrl: "" }),
    );
    const parsed = onReview.mock.lastCall?.[0] as ParsedAnalysis;
    expect(parsed.findings).toEqual([]);
    expect(parsed.summary).toContain("Se ve bien");
  });

  it("says a worktree with nothing over the target has nothing to review, calmly", async () => {
    review.mockRejectedValueOnce(new Error("NOTHING_TO_ANALYZE: No hay cambios"));
    render(<WorkReviewPanel session={session()} target="main" review={null} onReview={vi.fn()} />);

    await run();

    expect(screen.getByText(translate("agents.review.nothing", { target: "main" }))).toBeTruthy();
    expect(screen.queryByText(/NOTHING_TO_ANALYZE/)).toBeNull();
  });

  it("shows a failure as one, and a stopped run as stopped", async () => {
    review.mockRejectedValueOnce(new Error("the engine is not installed"));
    render(<WorkReviewPanel session={session()} target="main" review={null} onReview={vi.fn()} />);
    await run();
    expect(screen.getByText(/the engine is not installed/)).toBeTruthy();

    review.mockRejectedValueOnce(new Error("RUN_CANCELLED::stopped"));
    await run();
    expect(screen.getByText(translate("ai.runStopped"))).toBeTruthy();
  });

  it("sends the user story the person attached (STORY-004)", async () => {
    review.mockResolvedValue("Se ve bien ✅");
    render(<WorkReviewPanel session={session()} target="main" review={null} onReview={vi.fn()} />);

    await userEvent.type(screen.getByLabelText(translate("story.label")), "https://example.com/hu/42");
    await run();

    expect(review).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ storyUrl: "https://example.com/hu/42" }));
  });

  it("does not start a review with an address that is not one", async () => {
    render(<WorkReviewPanel session={session()} target="main" review={null} onReview={vi.fn()} />);

    await userEvent.type(screen.getByLabelText(translate("story.label")), "AB#1234");

    expect(screen.getByText(translate("story.invalid"))).toBeTruthy();
    const button = screen.getByRole("button", { name: translate("agents.review.run") });
    expect((button as HTMLButtonElement).disabled).toBe(true);
    expect(review).not.toHaveBeenCalled();
  });

  it("offers nothing for a console with no project", () => {
    const { container } = render(<WorkReviewPanel session={session({ projectId: null })} target="main" review={null} onReview={vi.fn()} />);
    expect(container.innerHTML).toBe("");
  });
});
