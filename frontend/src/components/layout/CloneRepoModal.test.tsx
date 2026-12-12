// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  defaultCloneDir: vi.fn(() => Promise.resolve("/Users/me/CodeFlow/repos")),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  pickFolder: vi.fn(() => Promise.resolve("/Users/me/Documents/Git/achs")),
  gitClone: vi.fn(() => Promise.reject(new Error("fatal: could not read Username for 'https://achsdev.visualstudio.com': Device not configured"))),
}));
vi.mock("../../lib/ipc/events", () => ({ onGitProgress: vi.fn(() => Promise.resolve(() => undefined)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { ToastContainer } = await import("../common/Toast");
const { CloneRepoModal } = await import("./CloneRepoModal");

const t = translate;
const URL_ = "https://achsdev.visualstudio.com/Ficha%20Clinica/_git/AI.Harness.Informes";

beforeEach(() => vi.clearAllMocks());
afterEach(() => cleanup());

describe("CloneRepoModal", () => {
  it("clones into the folder chosen for this workspace and remembers it", async () => {
    render(<CloneRepoModal workspaceId="ws-achs" onClose={() => undefined} />);
    // Shown twice: in the field and in its tooltip.
    await screen.findAllByText("/Users/me/CodeFlow/repos");

    fireEvent.click(screen.getByRole("button", { name: t("clone.chooseFolder") }));
    await screen.findAllByText("/Users/me/Documents/Git/achs");
    expect(api.setSetting).toHaveBeenCalledWith("clone_dir:ws-achs", "/Users/me/Documents/Git/achs");

    fireEvent.change(screen.getByPlaceholderText("https://github.com/user/repo.git"), { target: { value: URL_ } });
    fireEvent.click(screen.getByRole("button", { name: t("clone.clone") }));
    await vi.waitFor(() => expect(api.gitClone).toHaveBeenCalledWith(URL_, "/Users/me/Documents/Git/achs/AI.Harness.Informes"));
  });

  it("says what to do when git has no credentials for the host", async () => {
    render(
      <>
        <CloneRepoModal workspaceId="ws-achs" initialUrl={URL_} onClose={() => undefined} />
        <ToastContainer />
      </>,
    );
    await screen.findAllByText("/Users/me/CodeFlow/repos");
    fireEvent.click(screen.getByRole("button", { name: t("clone.clone") }));

    const hint = t("git.missingCredentialsHint");
    await vi.waitFor(() => expect(screen.getAllByText((text) => text.includes(hint)).length).toBeGreaterThan(0));
  });
});
