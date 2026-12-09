import { create } from "zustand";

/** The three things the AI panel can be showing. */
export type AiTab = "chat" | "analyze" | "pr";

/** Which code a review looks at: the uncommitted tree, or the branch's whole contribution. */
export type ReviewScope = "working" | "branch";

/** What a caller wants the review controls set to before the panel appears. */
export interface ReviewIntent {
  scope?: ReviewScope;
  /**
   * The caller is a button that says "analyze": the run starts as soon as the section shows. Opening
   * the tab never starts one — a review spends money, so it takes a click that asks for it.
   */
  run?: boolean;
}

interface AiPanelState {
  tab: AiTab;
  /** The specific analysis run currently shown, pinned by job id when opened from the Activity
   * list. `null` means "show the project's most recent analysis" (a fresh open or a new run).
   * Without this, every analyze activity resolved to the newest run and aliased onto one result. */
  selectedJobId: string | null;
  /**
   * Which diff the review reads. Shared state rather than the section's own, because two places
   * set it: the panel's controls and the buttons in `ChangesPanel`.
   */
  scope: ReviewScope;
  /**
   * The user story the next review reads, as typed (STORY-004). Kept here rather than in the
   * section so switching tabs does not lose what was pasted; blank means none.
   */
  storyUrl: string;
  /** A button asked for a run that the section has not started yet (`ReviewIntent.run`). */
  runRequested: boolean;
  /** Read the pending request and clear it, so one click is one run even under StrictMode. */
  takeRunRequest: () => boolean;

  /** The user picked a tab. Only moves the tab — a pinned analysis stays pinned. */
  setTab: (tab: AiTab) => void;
  setScope: (scope: ReviewScope) => void;
  setStoryUrl: (storyUrl: string) => void;
  /**
   * Show the review panel, optionally saying which combination is meant.
   *
   * An omitted field is left as it was: the tab's own controls call this with nothing, so switching
   * back to a review does not silently undo what the user last chose. A caller that means a specific
   * combination says so, and both `ChangesPanel` entry points do.
   */
  showAnalyze: (intent?: ReviewIntent) => void;
  /** Show a specific past run by its job id (from the Activity list). */
  showAnalyzeJob: (jobId: string) => void;
  showChat: () => void;
  showPr: () => void;

  /**
   * Text waiting to be put in the chat's input, and which request it was (REVIEW-047).
   *
   * A request rather than a string, because asking twice about the same finding is two requests
   * with the same text, and the chat has to notice the second one. Never sent on its own: the
   * person finishes the question and presses Enter.
   */
  chatDraft: { request: number; text: string } | null;
  /** Open the chat with `text` in its input, for the person to finish and send. */
  askInChat: (text: string) => void;
}

/**
 * Which section the AI panel is showing, and what a review is about to look at.
 *
 * This replaces `analyzeUiStore`, and the change is not only cosmetic. What the panel displayed used
 * to be *derived* from three independent pieces of state — `prStore.linkPr`, `prStore.selectedPr`
 * and an `analyzeOpen` boolean — resolved by a chain of ternaries. Nothing named the result, so
 * every action that wanted to show one thing had to remember to switch the others off:
 * `useAnalyzeUiStore.getState().hide()` appeared in eleven places across eight files, and the code
 * said why out loud — *"Clear whatever else the panel might currently be showing — otherwise the
 * chat switches underneath a still-visible PR review"*. Forgetting one was a silent bug.
 *
 * One field replaces that. Opening a PR or starting an analysis sets the tab, the user can move it
 * with the tabs, and nothing has to be switched off.
 *
 * The analysis jobs themselves live in `jobsStore` and keep running regardless of what is shown.
 */
export const useAiPanelStore = create<AiPanelState>((set, get) => ({
  tab: "chat",
  selectedJobId: null,
  scope: "working",
  storyUrl: "",
  runRequested: false,
  takeRunRequest: () => {
    const requested = get().runRequested;
    if (requested) set({ runRequested: false });
    return requested;
  },
  setTab: (tab) => set({ tab }),
  setScope: (scope) => set({ scope }),
  setStoryUrl: (storyUrl) => set({ storyUrl }),
  showAnalyze: (intent) =>
    set({
      tab: "analyze",
      selectedJobId: null,
      runRequested: intent?.run === true,
      ...(intent?.scope === undefined ? {} : { scope: intent.scope }),
    }),
  showAnalyzeJob: (jobId) => set({ tab: "analyze", selectedJobId: jobId }),
  showChat: () => set({ tab: "chat", selectedJobId: null }),
  showPr: () => set({ tab: "pr" }),
  chatDraft: null,
  askInChat: (text) =>
    set((state) => ({
      tab: "chat",
      selectedJobId: null,
      chatDraft: { request: (state.chatDraft?.request ?? 0) + 1, text },
    })),
}));
