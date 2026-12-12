// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { listContextFolders, pickFolder, planAgentCommand } from "../../lib/ipc/commands";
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
  pickFolder: vi.fn(),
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

  it("hands the console folders of its own, read-only unless said otherwise (AGT-044)", async () => {
    const pick = vi.mocked(pickFolder);
    pick.mockResolvedValueOnce("/other/api").mockResolvedValueOnce("/other/notes").mockResolvedValueOnce("/other/api");
    render(<NewAgentDialog onClose={() => {}} />);

    const add = screen.getByRole("button", { name: t("settings.contextFolderAdd") });
    fireEvent.click(add);
    await screen.findByText("/other/api");
    fireEvent.click(add);
    await screen.findByText("/other/notes");
    // The same folder twice is one folder.
    fireEvent.click(add);
    await waitFor(() => expect(pick).toHaveBeenCalledTimes(3));
    expect(screen.getAllByText("/other/api")).toHaveLength(1);

    fireEvent.click(screen.getAllByRole("checkbox", { name: t("agents.extraFolderWritable") })[1]!);
    // The preview is asked about them too.
    await waitFor(() =>
      expect(vi.mocked(planAgentCommand).mock.calls.at(-1)?.[3]).toMatchObject({
        extraFolders: [
          { path: "/other/api", writable: false },
          { path: "/other/notes", writable: true },
        ],
      }),
    );

    fireEvent.click(screen.getAllByRole("button", { name: t("agents.extraFolderRemove") })[0]!);
    pressLaunch();

    await waitFor(() =>
      expect(launch).toHaveBeenCalledWith(expect.objectContaining({ extraFolders: [{ path: "/other/notes", writable: true }] })),
    );
  });

  it("starts the agent in plan mode unless unchecked, and the preview is asked so (AGT-046)", async () => {
    render(<NewAgentDialog onClose={() => {}} />);

    const plan = screen.getByRole("checkbox", { name: t("agents.planMode") });
    expect(plan.getAttribute("aria-checked")).toBe("true");
    await waitFor(() => expect(vi.mocked(planAgentCommand).mock.calls.at(-1)?.[3]).toMatchObject({ planMode: true }));
    pressLaunch();
    await waitFor(() => expect(launch).toHaveBeenLastCalledWith(expect.objectContaining({ planMode: true })));

    fireEvent.click(plan);
    pressLaunch();
    await waitFor(() => expect(launch).toHaveBeenLastCalledWith(expect.objectContaining({ planMode: false })));
  });

  it("does not offer plan mode to Codex, which cannot be started in it", () => {
    render(<NewAgentDialog initialPresetId="codex" onClose={() => {}} />);

    expect(screen.queryByRole("checkbox", { name: t("agents.planMode") })).toBeNull();
  });

  it("offers no folders to a program that takes none", () => {
    render(<NewAgentDialog initialPresetId="shell" onClose={() => {}} />);

    expect(screen.queryByRole("button", { name: t("settings.contextFolderAdd") })).toBeNull();
  });
});
