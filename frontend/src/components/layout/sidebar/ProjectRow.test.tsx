// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../../state/languageStore";
import { useConfirmStore } from "../../../state/confirmStore";
import { useWorkspaceStore } from "../../../state/workspaceStore";
import { deleteProject } from "../../../lib/ipc/commands";
import type { Project } from "../../../types/domain";
import { ProjectRow } from "./ProjectRow";

// The only module that reaches Go; removing a project is the call under test.
vi.mock("../../../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  revealInFileManager: vi.fn(() => Promise.resolve()),
  openInVsCode: vi.fn(() => Promise.resolve()),
  deleteProject: vi.fn(() => Promise.resolve()),
}));

const t = translate;

const gone: Project = {
  id: "p1",
  workspace_id: "w1",
  name: "setup-project",
  local_path: "/repos/setup-project",
  remote_url: null,
  color: "#000",
  icon: "",
  ado_org: null,
  ado_project: null,
  ado_repo_id: null,
  github_owner: null,
  github_repo: null,
  github_host: null,
  sort_order: 0,
  created_at: "",
  fetch_on_open: null,
};

beforeEach(() => {
  vi.mocked(deleteProject).mockClear();
  useConfirmStore.setState({ request: null });
  useWorkspaceStore.setState({
    workspaces: [],
    activeWorkspaceId: "w1",
    activeProjectId: "p1",
    projectsByWorkspace: { w1: [gone] },
  });
  // jsdom has no Popover API; the tooltip and the row's menu call it.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

/** Opens the row's menu and picks "Remove project"; returns the question the dialog asks. */
async function chooseRemove() {
  const user = userEvent.setup();
  render(<ProjectRow project={gone} />);
  await user.click(screen.getByRole("button", { name: t("common.moreActions") }));
  // The menu is a popover jsdom never opens, so its items count as hidden (as in TaskBoard's test).
  await user.click(screen.getByRole("menuitem", { name: t("settings.removeProject"), hidden: true }));
  await waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
  return useConfirmStore.getState().request?.message;
}

describe("ProjectRow", () => {
  it("removes the repository from CodeFlow once the person confirms", async () => {
    const question = await chooseRemove();
    expect(question).toBe(t("settings.removeProjectConfirm", { name: "setup-project" }));

    useConfirmStore.getState().respond("confirm");

    await waitFor(() => expect(deleteProject).toHaveBeenCalledWith("p1"));
    await waitFor(() => expect(useWorkspaceStore.getState().projectsByWorkspace.w1).toEqual([]));
    expect(useWorkspaceStore.getState().activeProjectId).toBeNull();
  });

  it("keeps it when the person cancels", async () => {
    await chooseRemove();

    useConfirmStore.getState().respond(null);

    await waitFor(() => expect(useConfirmStore.getState().request).toBeNull());
    expect(deleteProject).not.toHaveBeenCalled();
    expect(useWorkspaceStore.getState().projectsByWorkspace.w1).toEqual([gone]);
  });
});
