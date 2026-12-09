import { beforeEach, describe, expect, test } from "vitest";
import { useAiPanelStore } from "./aiPanelStore";

const initial = useAiPanelStore.getState();

beforeEach(() => {
  useAiPanelStore.setState(initial, true);
});

describe("the review controls", () => {
  test("start on the cheapest combination, with no run asked for", () => {
    const state = useAiPanelStore.getState();

    expect(state.scope).toBe("working");
    expect(state.storyUrl).toBe("");
    expect(state.runRequested).toBe(false);
  });

  test("showing the tab asks for no run; a button that means analyze does, once", () => {
    useAiPanelStore.getState().showAnalyze();
    expect(useAiPanelStore.getState().takeRunRequest()).toBe(false);

    useAiPanelStore.getState().showAnalyze({ scope: "working", run: true });
    expect(useAiPanelStore.getState().takeRunRequest()).toBe(true);
    // Read once: StrictMode's second effect, or a re-render, finds nothing left to start.
    expect(useAiPanelStore.getState().takeRunRequest()).toBe(false);
  });

  test("a caller that means a scope says so, and gets it", () => {
    useAiPanelStore.getState().showAnalyze({ scope: "branch" });

    const state = useAiPanelStore.getState();
    expect(state.tab).toBe("analyze");
    expect(state.scope).toBe("branch");
  });

  test("switching to the tab with no intent leaves the user's own choice alone", () => {
    // The tab strip calls this with nothing. Resetting here would silently undo what was last
    // picked every time the panel was revisited — a pasted story included.
    useAiPanelStore.setState({ scope: "branch", storyUrl: "https://example.com/hu/42" });

    useAiPanelStore.getState().showAnalyze();

    expect(useAiPanelStore.getState().scope).toBe("branch");
    expect(useAiPanelStore.getState().storyUrl).toBe("https://example.com/hu/42");
  });

  test("showing a past run pins it without disturbing the controls", () => {
    // A stored answer is read, not re-run: the controls describe the *next* review, and moving them
    // to match an old one would misreport what is about to happen.
    useAiPanelStore.setState({ scope: "branch", storyUrl: "https://example.com/hu/42" });

    useAiPanelStore.getState().showAnalyzeJob("job-7");

    const state = useAiPanelStore.getState();
    expect(state.selectedJobId).toBe("job-7");
    expect(state.scope).toBe("branch");
    expect(state.storyUrl).toBe("https://example.com/hu/42");
  });

  test("a fresh review clears any pinned run", () => {
    useAiPanelStore.setState({ selectedJobId: "job-7" });

    useAiPanelStore.getState().showAnalyze({ scope: "working" });

    expect(useAiPanelStore.getState().selectedJobId).toBeNull();
  });
});
