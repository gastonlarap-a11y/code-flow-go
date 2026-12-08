// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { WorkspaceConfigReport } from "../../lib/ipc/commands";
import { translate } from "../../state/languageStore";
import type { Workspace } from "../../types/domain";

const report: WorkspaceConfigReport = {
  prompts: ["instructions", "allowed"],
  agents_created: 2,
  agents_updated: 1,
  pipelines_created: 1,
  pipelines_updated: 0,
  folders_created: 0,
  folders_updated: 1,
  skills_installed: ["research"],
  skipped: [],
};

vi.mock("../../lib/ipc/commands", () => ({
  exportWorkspaceConfig: vi.fn((_workspaceId: string, path: string) =>
    Promise.resolve({ path, agents: 3, pipelines: 1, context_folders: 2, skills: 4 }),
  ),
  importWorkspaceConfig: vi.fn(() => Promise.resolve(report)),
}));
vi.mock("../../lib/bridge/dialog", () => ({
  save: vi.fn(() => Promise.resolve("/work/flow.json")),
  open: vi.fn(() => Promise.resolve("/work/flow.json")),
}));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const dialog = vi.mocked(await import("../../lib/bridge/dialog"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { WorkspaceConfigTransfer } = await import("./WorkspaceConfigTransfer");

const t = translate;
const onImported = vi.fn();
const press = (label: "settings.workspaceConfigExport" | "settings.workspaceConfigImport") =>
  userEvent.click(screen.getByRole("button", { name: t(label) }));

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({
    activeWorkspaceId: "w1",
    // Only the two fields the panel reads: the rest of a workspace is not its business.
    workspaces: [{ id: "w1", name: "Mi trabajo / 2026" } as Workspace],
  });
});

afterEach(() => {
  cleanup();
});

describe("WorkspaceConfigTransfer", () => {
  it("exports to the file the person chose, offered under the workspace's name", async () => {
    render(<WorkspaceConfigTransfer onImported={onImported} />);
    await press("settings.workspaceConfigExport");

    expect(dialog.save).toHaveBeenCalledWith(expect.objectContaining({ defaultPath: "Mi-trabajo-2026.codeflow.json" }));
    expect(api.exportWorkspaceConfig).toHaveBeenCalledWith("w1", "/work/flow.json");
    const said = await screen.findByRole("status");
    expect(said.textContent).toBe(
      t("settings.workspaceConfigExported", { path: "/work/flow.json", agents: 3, pipelines: 1, folders: 2, skills: 4 }),
    );
    expect(onImported).not.toHaveBeenCalled();
  });

  it("imports after asking, says what changed and tells the panel around it", async () => {
    render(<WorkspaceConfigTransfer onImported={onImported} />);
    await press("settings.workspaceConfigImport");

    expect(confirmAction).toHaveBeenCalledWith(t("settings.workspaceConfigImportConfirm"), false, t("settings.workspaceConfigImport"));
    expect(api.importWorkspaceConfig).toHaveBeenCalledWith("w1", "/work/flow.json");
    const said = await screen.findByRole("status");
    expect(said.textContent).toBe(
      t("settings.workspaceConfigImported", { texts: 2, agents: 3, pipelines: 1, folders: 1, skills: 1 }),
    );
    expect(onImported).toHaveBeenCalledTimes(1);
  });

  it("lists what the file asked for and this machine could not take", async () => {
    api.importWorkspaceConfig.mockResolvedValueOnce({
      ...report,
      skipped: [{ kind: "context_folder", name: "~/code/docs", reason: "a context folder must be an existing folder" }],
    });
    render(<WorkspaceConfigTransfer onImported={onImported} />);
    await press("settings.workspaceConfigImport");

    expect(await screen.findByText(t("settings.workspaceConfigSkipped"))).toBeTruthy();
    const item = screen.getByRole("listitem");
    expect(item.textContent).toContain(t("settings.workspaceConfigKindFolder"));
    expect(item.textContent).toContain("~/code/docs");
    expect(item.textContent).toContain("a context folder must be an existing folder");
  });

  it("does nothing when the person backs out, at the picker or at the question", async () => {
    dialog.save.mockResolvedValueOnce(null);
    dialog.open.mockResolvedValueOnce(null);
    render(<WorkspaceConfigTransfer onImported={onImported} />);
    await press("settings.workspaceConfigExport");
    await press("settings.workspaceConfigImport");

    confirmAction.mockResolvedValueOnce(false);
    await press("settings.workspaceConfigImport");

    expect(api.exportWorkspaceConfig).not.toHaveBeenCalled();
    expect(api.importWorkspaceConfig).not.toHaveBeenCalled();
    expect(screen.queryByRole("status")).toBeNull();
    expect(onImported).not.toHaveBeenCalled();
  });

  it("says why a file was refused, where it shows", async () => {
    api.importWorkspaceConfig.mockRejectedValueOnce(new Error("that file is not a CodeFlow workspace configuration"));
    render(<WorkspaceConfigTransfer onImported={onImported} />);
    await press("settings.workspaceConfigImport");

    expect((await screen.findByRole("alert")).textContent).toBe("that file is not a CodeFlow workspace configuration");
    expect(onImported).not.toHaveBeenCalled();
  });

  it("is not there without a workspace", () => {
    useWorkspaceStore.setState({ activeWorkspaceId: null });
    const { container } = render(<WorkspaceConfigTransfer onImported={onImported} />);
    expect(container.textContent).toBe("");
  });
});
