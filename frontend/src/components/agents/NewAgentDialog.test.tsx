// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { listContextFolders } from "../../lib/ipc/commands";
import type * as commands from "../../lib/ipc/commands";
import { useAgentsStore } from "../../state/agentsStore";
import { translate } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { NewAgentDialog } from "./NewAgentDialog";
import type { ContextFolder, Project } from "../../types/domain";

// The dialog reaches Go for the workspace's context folders; nothing else is called here.
vi.mock("../../lib/ipc/commands", async (original) => ({
  ...(await original<typeof commands>()),
  listContextFolders: vi.fn(),
  planAgentCommand: vi.fn(() => new Promise(() => {})),
}));

const folders = vi.mocked(listContextFolders);
const t = translate;

const folder = (path: string, enabled = true): ContextFolder => ({
  id: path,
  workspace_id: "w1",
  closing_only: false,
  path,
  purpose: "",
  writable: true,
  enabled,
  created_at: "2026-12-05T00:00:00Z",
});
const project = { id: "p1", workspace_id: "w1", name: "shop", local_path: "/repo" } as Project; // only what the dialog reads

const launch = vi.fn(() => Promise.resolve("key-1"));

beforeEach(() => {
  // jsdom has no Popover API, and the modal's close button shows its tooltip on focus.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  folders.mockReset();
  folders.mockResolvedValue([folder("/work/docs"), folder("/work/off", false)]);
  launch.mockClear();
  useAgentsStore.setState({ userPresets: [], launch });
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", activeProjectId: "p1", projectsByWorkspace: { w1: [project] } });
});

afterEach(() => {
  cleanup();
});

const pressLaunch = () => fireEvent.click(screen.getByRole("button", { name: t("agents.launch") }));

describe("NewAgentDialog", () => {
  it("launches in the active project, in a worktree, as before", async () => {
    render(<NewAgentDialog onClose={() => {}} />);

    pressLaunch();

    await waitFor(() =>
      expect(launch).toHaveBeenCalledWith(
        expect.objectContaining({ cwd: "/repo", projectId: "p1", worktree: expect.objectContaining({ repoPath: "/repo" }) }),
      ),
    );
  });

  it("opened on a context folder, runs there with the task written and no worktree (AGT-029)", async () => {
    const onClose = vi.fn();
    render(<NewAgentDialog initialFolder="/work/docs" initialTask="Record the decision." onClose={onClose} />);

    expect(screen.getByText(t("agents.whereFolderHint"))).toBeTruthy();
    expect(screen.queryByText(t("agents.useWorktree"))).toBeNull();
    expect(screen.getByDisplayValue("Record the decision.")).toBeTruthy();

    pressLaunch();

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(launch).toHaveBeenCalledWith(
      expect.objectContaining({
        cwd: "/work/docs",
        projectId: null,
        worktree: undefined,
        initialTask: "Record the decision.",
        title: "Claude Code · docs",
        workspaceId: "w1",
      }),
    );
  });

  it("can be opened on a folder the list does not hold", async () => {
    folders.mockResolvedValue([]);
    render(<NewAgentDialog initialFolder="/elsewhere/notes" onClose={() => {}} />);
    await waitFor(() => expect(folders).toHaveBeenCalledWith("w1"));

    pressLaunch();

    await waitFor(() => expect(launch).toHaveBeenCalledWith(expect.objectContaining({ cwd: "/elsewhere/notes", projectId: null })));
  });
});
