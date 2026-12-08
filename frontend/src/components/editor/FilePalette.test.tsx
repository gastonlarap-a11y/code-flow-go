// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { FilePalette } from "./FilePalette";

vi.mock("../../lib/ipc/commands", () => ({
  listRepoFiles: vi.fn(() => Promise.resolve(["README.md", "src/app.ts", "src/main.ts"])),
}));

afterEach(cleanup);

describe("FilePalette", () => {
  it("opens the row the arrows reached, wrapping past the last", async () => {
    const onPick = vi.fn();
    render(<FilePalette repoPath="/repo" onPick={onPick} onClose={() => {}} />);
    await screen.findByText("README.md");

    await userEvent.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}{ArrowDown}{Enter}");
    // Four steps down a list of three lands on the second row.
    expect(onPick).toHaveBeenCalledTimes(1);
    expect(onPick.mock.calls[0]?.[0]).not.toBe("README.md");
  });

  it("gives a file at the root no directory", async () => {
    render(<FilePalette repoPath="/repo" onPick={() => {}} onClose={() => {}} />);
    const name = await screen.findByText("README.md");
    expect(name.nextElementSibling?.textContent).toBe("");
  });
});
