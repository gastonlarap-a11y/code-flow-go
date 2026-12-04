// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { compareAgentRace, getAgentRace, keepAgentRaceContender } from "../../lib/ipc/commands";
import type * as commands from "../../lib/ipc/commands";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { useConfirmStore } from "../../state/confirmStore";
import { translate } from "../../state/languageStore";
import { draftTask } from "../../lib/agents/tasks";
import { RaceDialog } from "./RaceDialog";
import type { AgentRace, AgentRaceStanding, AgentTask } from "../../types/domain";

// The dialog and the store behind it reach Go through this module; the three calls a race makes
// are stubs, the rest is never called here.
vi.mock("../../lib/ipc/commands", async (original) => ({
  ...(await original<typeof commands>()),
  getAgentRace: vi.fn(),
  compareAgentRace: vi.fn(),
  keepAgentRaceContender: vi.fn(),
}));

const stored = vi.mocked(getAgentRace);
const compare = vi.mocked(compareAgentRace);
const keep = vi.mocked(keepAgentRaceContender);

const contender = (id: string, title: string): AgentTask => ({ ...draftTask("w1", "p1"), id, title, status: "review", group_id: "g1" });

const standing = (fields: Partial<AgentRaceStanding>): AgentRaceStanding => ({
  task_id: "a",
  title: "Export · claude",
  finished: true,
  check_ran: true,
  check_passed: true,
  size: { files: 2, added: 30, removed: 4 },
  spent_usd: 1.1,
  rank: 0,
  reason: "",
  label: "",
  ...fields,
});

const race = (fields: Partial<AgentRace>): AgentRace => ({
  group_id: "g1",
  standings: [standing({ rank: 2, reason: "Rewrites the writer." }), standing({ task_id: "b", title: "Export · codex", rank: 1, reason: "Smaller." })],
  winner: "b",
  summary: "B does the same with less.",
  judge_note: "",
  compared_at: "2026-12-04T10:00:00Z",
  ...fields,
});

beforeEach(() => {
  // jsdom has no Popover API, and the modal's close button shows its tooltip on focus.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  stored.mockReset();
  compare.mockReset();
  keep.mockReset();
  useAgentTasksStore.setState({ workspaceId: "w1", tasks: [contender("a", "Export · claude"), contender("b", "Export · codex")] });
});
afterEach(cleanup);

describe("RaceDialog", () => {
  it("compares only when asked, and shows the contenders best first", async () => {
    stored.mockResolvedValue(null);
    compare.mockResolvedValue(race({}));
    render(<RaceDialog groupId="g1" onClose={vi.fn()} />);

    const button = await screen.findByRole("button", { name: translate("tasks.race.compare") });
    expect(compare).not.toHaveBeenCalled();
    fireEvent.click(button);

    await screen.findByText("B does the same with less.");
    expect(compare).toHaveBeenCalledExactlyOnceWith("g1");
    const titles = screen.getAllByText(/^Export · /).map((el) => el.textContent);
    expect(titles).toEqual(["Export · codex", "Export · claude"]);
    expect(screen.getByText("Smaller.")).toBeTruthy();
  });

  it("shows the comparison already made, and why there is no ranking when there is none", async () => {
    stored.mockResolvedValue(race({ winner: "", summary: "", judge_note: "the judge could not be asked", standings: [standing({}), standing({ task_id: "b", title: "Export · codex", finished: false, check_ran: false })] }));
    render(<RaceDialog groupId="g1" onClose={vi.fn()} />);

    await screen.findByText(translate("tasks.race.unranked", { note: "the judge could not be asked" }));
    expect(screen.getByText(translate("tasks.race.unfinished"))).toBeTruthy();
    // Only a contender that finished can be kept.
    expect(screen.getAllByRole("button", { name: translate("tasks.race.keep") })).toHaveLength(1);
  });

  it("keeps one contender after asking, and drops the others from the board", async () => {
    stored.mockResolvedValue(race({}));
    keep.mockResolvedValue({ ...contender("b", "Export · codex"), group_id: "" });
    const onClose = vi.fn();
    render(<RaceDialog groupId="g1" onClose={onClose} />);

    fireEvent.click((await screen.findAllByRole("button", { name: translate("tasks.race.keep") }))[0]!);
    await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    useConfirmStore.getState().respond("confirm");

    await waitFor(() => expect(onClose).toHaveBeenCalledOnce());
    expect(keep).toHaveBeenCalledExactlyOnceWith("b");
    expect(useAgentTasksStore.getState().tasks.map((t) => t.id)).toEqual(["b"]);
    expect(useAgentTasksStore.getState().tasks[0]?.group_id).toBe("");
  });

  it("does not keep anything when the person says no", async () => {
    stored.mockResolvedValue(race({}));
    render(<RaceDialog groupId="g1" onClose={vi.fn()} />);

    fireEvent.click((await screen.findAllByRole("button", { name: translate("tasks.race.keep") }))[0]!);
    await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    useConfirmStore.getState().respond(null);

    await waitFor(() => expect(useConfirmStore.getState().request).toBeNull());
    expect(keep).not.toHaveBeenCalled();
    expect(useAgentTasksStore.getState().tasks).toHaveLength(2);
  });
});
