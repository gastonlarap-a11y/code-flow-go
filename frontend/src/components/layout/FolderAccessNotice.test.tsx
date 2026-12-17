// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useRepoStore } from "../../state/repoStore";
import { FolderAccessNotice } from "./FolderAccessNotice";

// The store reaches Go through this module; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({}));

const setRepoPath = vi.fn(() => Promise.resolve());

function show(accessDeniedPath: string | null) {
  useRepoStore.setState({ accessDeniedPath, setRepoPath });
  return render(<FolderAccessNotice />);
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("FolderAccessNotice", () => {
  it("is absent while the folder opens", () => {
    show(null);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("names the folder and says where the permission is", () => {
    show("/Users/me/Documents/repo");
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain(translate("folderAccess.title"));
    expect(alert.textContent).toContain("/Users/me/Documents/repo");
  });

  it("opens the project afresh on Try again", async () => {
    show("/Users/me/Documents/repo");
    await userEvent.click(screen.getByRole("button", { name: translate("folderAccess.retry") }));
    expect(setRepoPath).toHaveBeenCalledWith("/Users/me/Documents/repo");
  });
});
