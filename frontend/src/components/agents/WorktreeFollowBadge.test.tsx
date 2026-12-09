// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useConfirmStore } from "../../state/confirmStore";
import { mergeBranch, worktreeSync } from "../../lib/ipc/commands";
import type { WorktreeSync } from "../../types/domain";
import { WorktreeFollowBadge } from "./WorktreeFollowBadge";

// The only module that reaches Go.
vi.mock("../../lib/ipc/commands", () => ({
  worktreeSync: vi.fn(),
  mergeBranch: vi.fn(() => Promise.resolve({ status: "merged", conflicts: [] })),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
}));

const t = translate;
const session = {
  key: "k1",
  presetId: "codex",
  command: "codex",
  title: "Codex · b",
  cwd: "/wt/b",
  projectId: null,
  sessionId: null,
  worktree: { path: "/wt/b", branch: "agent/b", repoPath: "/w/repo", base: "main" },
} as AgentSession;

const sync = (status: WorktreeSync["status"], behind: number, files: string[] = []): WorktreeSync => ({
  status,
  base: "main",
  target: "origin/main",
  behind,
  ahead: status === "diverged" ? 1 : 0,
  files,
  commits: [],
  message: null,
});

beforeEach(() => {
  vi.mocked(worktreeSync).mockReset();
  vi.mocked(mergeBranch).mockClear();
  useConfirmStore.setState({ request: null });
  useAgentsStore.setState({ sessions: [session], statuses: {}, worktreeSyncs: {} });
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("WorktreeFollowBadge (AGT-041)", () => {
  it("shows nothing while the worktree holds everything its base does", async () => {
    vi.mocked(worktreeSync).mockResolvedValue(sync("current", 0));
    const { container } = render(<WorktreeFollowBadge session={session} />);
    await waitFor(() => expect(worktreeSync).toHaveBeenCalledWith("/wt/b", "main", true));
    expect(container.textContent).toBe("");
  });

  it("says how far behind and why, without acting, when it catches up on its own", async () => {
    vi.mocked(worktreeSync).mockResolvedValue(sync("blocked", 2, ["app.ts"]));
    render(<WorktreeFollowBadge session={session} />);
    const tip = t("agents.followBlockedTip", { base: "main", count: 2, files: "app.ts" });
    expect(await screen.findByLabelText(tip)).toBeTruthy();
    expect(screen.getByText(t("agents.followBadge", { count: 2, base: "main" }))).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("merges the base in only once the person confirms, when the branch has commits of its own", async () => {
    vi.mocked(worktreeSync).mockResolvedValue(sync("diverged", 3, ["a.ts"]));
    const user = userEvent.setup();
    render(<WorktreeFollowBadge session={session} />);
    const button = await screen.findByRole("button", {
      name: t("agents.followDivergedTip", { base: "main", count: 3, files: "a.ts" }),
    });

    await user.click(button);
    await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    useConfirmStore.getState().respond(null);
    await waitFor(() => expect(useConfirmStore.getState().request).toBeNull());
    expect(mergeBranch).not.toHaveBeenCalled();

    await user.click(button);
    await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    useConfirmStore.getState().respond("confirm");
    await waitFor(() => expect(mergeBranch).toHaveBeenCalledWith("/wt/b", "origin/main"));
  });
});
