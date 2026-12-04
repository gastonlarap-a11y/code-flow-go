// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { listAgentTurns, restoreAgentTurn } from "../../lib/ipc/commands";
import { useConfirmStore } from "../../state/confirmStore";
import { translate } from "../../state/languageStore";
import { TurnsPanel } from "./TurnsPanel";
import type { AgentTurn } from "../../types/domain";

// The panel reaches Go through this module; every call is a stub.
vi.mock("../../lib/ipc/commands", () => ({ listAgentTurns: vi.fn(), restoreAgentTurn: vi.fn() }));

const list = vi.mocked(listAgentTurns);
const restore = vi.mocked(restoreAgentTurn);

const turn = (id: string, paths: string[]): AgentTurn => ({ id, created_at: 1_800_000_000, changed_paths: paths });

/** Answers the confirmation the panel asks before writing. */
const answer = async (yes: boolean) => {
  await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
  useConfirmStore.getState().respond(yes ? "confirm" : null);
};

beforeEach(() => {
  list.mockReset();
  restore.mockReset();
  restore.mockResolvedValue(["a.go"]);
});
afterEach(cleanup);

describe("TurnsPanel", () => {
  it("shows nothing when no turn has anything to go back to", async () => {
    list.mockResolvedValue([turn("2", [])]);
    const { container } = render(<TurnsPanel path="/wt" onRestored={vi.fn()} />);
    await waitFor(() => expect(list).toHaveBeenCalledWith("/wt"));
    expect(container.innerHTML).toBe("");
  });

  it("puts one file back, after asking, and says so to whoever shows the worktree", async () => {
    list.mockResolvedValue([turn("2", ["a.go", "b.go"]), turn("1", [])]);
    const onRestored = vi.fn();
    render(<TurnsPanel path="/wt" onRestored={onRestored} />);

    fireEvent.click(await screen.findByRole("button", { expanded: false }));
    fireEvent.click(screen.getAllByRole("button", { name: translate("agents.turns.restore") })[0]!);
    await answer(true);

    await waitFor(() => expect(restore).toHaveBeenCalledExactlyOnceWith("/wt", "2", ["a.go"]));
    await waitFor(() => expect(onRestored).toHaveBeenCalledOnce());
    // And the list is read again: what going back would change is no longer what it was.
    await waitFor(() => expect(list).toHaveBeenCalledTimes(2));
  });

  it("puts every file back with no path named, and writes nothing when the person says no", async () => {
    list.mockResolvedValue([turn("2", ["a.go", "b.go"])]);
    render(<TurnsPanel path="/wt" onRestored={vi.fn()} />);
    const all = await screen.findByRole("button", { name: translate("agents.turns.restoreAll") });

    fireEvent.click(all);
    await answer(false);
    expect(restore).not.toHaveBeenCalled();

    fireEvent.click(all);
    await answer(true);
    await waitFor(() => expect(restore).toHaveBeenCalledExactlyOnceWith("/wt", "2", []));
  });
});
