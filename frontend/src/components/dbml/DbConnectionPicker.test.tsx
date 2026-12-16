// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";

vi.mock("../../lib/ipc/commands", () => ({ dbmlListConnections: vi.fn() }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { DbConnectionPicker } = await import("./DbConnectionPicker");
const { useWorkspaceStore } = await import("../../state/workspaceStore");

const t = translate;

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({ activeWorkspaceId: "w1" });
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("DbConnectionPicker", () => {
  it("chooses the first saved connection", async () => {
    api.dbmlListConnections.mockResolvedValue([
      {
        id: "c1",
        workspace_id: "w1",
        name: "Staging",
        driver: "postgres",
        host: "db",
        port: 5432,
        database: "shop",
        username: null,
        file_path: null,
        use_tls: false,
        read_only: false,
        schemas: [],
        created_at: "",
        updated_at: "",
      },
    ]);
    const onReady = vi.fn();
    render(<DbConnectionPicker onReady={onReady} onManage={vi.fn()} disabled={false} />);

    await vi.waitFor(() => expect(onReady).toHaveBeenCalledWith("c1"));
    // The connections of the workspace the repository is in, not every one saved.
    expect(api.dbmlListConnections).toHaveBeenCalledWith("w1");
  });

  it("sends the user to Tools when there is nothing to choose", async () => {
    api.dbmlListConnections.mockResolvedValue([]);
    const onReady = vi.fn();
    const onManage = vi.fn();
    render(<DbConnectionPicker onReady={onReady} onManage={onManage} disabled={false} />);

    expect(await screen.findByText(t("dbml.db.none"))).toBeTruthy();
    expect(onReady).toHaveBeenCalledWith(null);
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.manage") }));
    expect(onManage).toHaveBeenCalled();
  });
});
