// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";

// The store reaches Go through this module; nothing here needs it to answer.
vi.mock("../../lib/ipc/commands", () => ({}));

const { useRepoStore } = await import("../../state/repoStore");
const { translate: t } = await import("../../state/languageStore");
const { ConflictsBanner } = await import("./ConflictsBanner");

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  useRepoStore.setState({ conflicts: [{ path: "README.md" }], merging: false, landedFrom: null, busy: false });
});

afterEach(() => {
  cleanup();
});

// The same conflicts arrive by three roads, and what the footer offers is only true for one.
describe("ConflictsBanner", () => {
  it("offers to complete or abort a merge in progress", () => {
    useRepoStore.setState({ merging: true });
    render(<ConflictsBanner />);

    expect(screen.getByText(t("conflicts.title"))).toBeTruthy();
    expect(screen.getByRole("button", { name: t("conflicts.completeMerge") })).toBeTruthy();
    expect(screen.getByRole("button", { name: t("conflicts.abortMerge") })).toBeTruthy();
  });

  it("offers to discard what a stash still holds", () => {
    render(<ConflictsBanner />);

    expect(screen.getByText(t("conflicts.titleFromStash"))).toBeTruthy();
    expect(screen.getByText(t("conflicts.stashStillThere"))).toBeTruthy();
    expect(screen.getByRole("button", { name: t("conflicts.discardCarried") })).toBeTruthy();
  });

  // GIT-057: no stash holds an agent's work, so the discard — a hard reset — is not offered.
  it("names the branch whose work was brought in, says the way back, and offers no discard", () => {
    useRepoStore.setState({ landedFrom: "agent/two" });
    render(<ConflictsBanner />);

    expect(screen.getByText(t("conflicts.titleFromLanding", { branch: "agent/two" }))).toBeTruthy();
    expect(screen.getByText(t("conflicts.landingWayBack"))).toBeTruthy();
    expect(screen.queryByText(t("conflicts.stashStillThere"))).toBeNull();
    expect(screen.queryByRole("button", { name: t("conflicts.discardCarried") })).toBeNull();
    expect(screen.queryByRole("button", { name: t("conflicts.abortMerge") })).toBeNull();
    // Each file is still resolved as in any other conflict.
    expect(screen.getByRole("button", { name: t("conflicts.keepOurs") })).toBeTruthy();
    expect(screen.getByRole("button", { name: t("conflicts.keepTheirs") })).toBeTruthy();
  });
});
