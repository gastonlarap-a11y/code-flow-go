// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

// The store reaches Go through this module; nothing here needs it to answer.
vi.mock("../../lib/ipc/commands", () => ({}));

const { useRepoStore } = await import("../../state/repoStore");
const { translate: t } = await import("../../state/languageStore");
const { StaleRemoteNotice } = await import("./StaleRemoteNotice");

const hoursAgo = (n: number) => new Date(Date.now() - n * 3_600_000).toISOString();
const origin = [{ name: "origin", url: "https://example.com/repo.git" }];
const fetch = vi.fn(() => Promise.resolve());

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  fetch.mockClear();
  useRepoStore.setState({ remotes: origin, lastFetchAt: null, fetchOnOpenError: null, remoteOp: null, fetch });
});

afterEach(() => {
  cleanup();
});

// GIT-056: the graph says when what it shows of the remote is old.
describe("StaleRemoteNotice", () => {
  it("is not there for a repository fetched within the day, one with no record, or one with no remote", () => {
    useRepoStore.setState({ lastFetchAt: hoursAgo(2) });
    expect(render(<StaleRemoteNotice />).container.firstChild).toBeNull();

    cleanup();
    useRepoStore.setState({ lastFetchAt: null });
    expect(render(<StaleRemoteNotice />).container.firstChild).toBeNull();

    cleanup();
    useRepoStore.setState({ lastFetchAt: hoursAgo(72), remotes: [] });
    expect(render(<StaleRemoteNotice />).container.firstChild).toBeNull();
  });

  it("says how old the remote's picture is, and fetches on a click", () => {
    useRepoStore.setState({ lastFetchAt: hoursAgo(48) });
    render(<StaleRemoteNotice />);

    const strip = screen.getByRole("status");
    expect(strip.textContent).toContain(t("graph.staleRemote", { ago: t("ai.daysAgo", { n: 2 }) }));
    expect(strip.textContent).toContain(t("graph.staleRemoteHint"));

    fireEvent.click(screen.getByRole("button", { name: t("statusbar.fetch") }));
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("says why the fetch made on opening failed, even when the last fetch is recent", () => {
    useRepoStore.setState({ lastFetchAt: hoursAgo(1), fetchOnOpenError: "could not read from remote" });
    render(<StaleRemoteNotice />);

    const strip = screen.getByRole("status");
    expect(strip.textContent).toContain(t("graph.fetchOnOpenFailed", { why: "could not read from remote" }));
    expect(strip.textContent).not.toContain(t("graph.staleRemoteHint"));
  });

  it("does not offer a second fetch while one is under way", () => {
    useRepoStore.setState({ lastFetchAt: hoursAgo(48), remoteOp: "fetch" });
    render(<StaleRemoteNotice />);

    expect(screen.getByRole("button").hasAttribute("disabled")).toBe(true);
  });
});
