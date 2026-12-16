// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { chooseOption } from "../common/selectTesting";
import type { DbmlConnection, Workspace } from "../../types/domain";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  dbmlListConnections: vi.fn(),
  dbmlSaveConnection: vi.fn(),
  dbmlTestConnection: vi.fn(() => Promise.resolve()),
  dbmlDeleteConnection: vi.fn(() => Promise.resolve()),
  dbmlIntrospectDatabase: vi.fn(),
  dbBrowseRows: vi.fn(),
  dbCountRows: vi.fn(),
  dbApplyChanges: vi.fn(),
  dbRunSql: vi.fn(),
}));
// The console's editor; Monaco itself does not run under jsdom.
vi.mock("../../lib/monacoEditor", () => ({ Editor: () => null, monaco: {} }));
vi.mock("../../lib/ipc/apiCommands", () => ({ apiPickFile: vi.fn(() => Promise.resolve(null)) }));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { DbConnectionsView } = await import("./DbConnectionsView");
const { whereOf } = await import("../../lib/dbml/drivers");
const { useDbBrowserStore } = await import("../../state/dbBrowserStore");
const { useWorkspaceStore } = await import("../../state/workspaceStore");

const t = translate;

const workspace = (id: string, name: string): Workspace => ({
  id, name, icon: "", color: "#123456", sort_order: 0, created_at: "", git_name: null, git_email: null,
});

const staging: DbmlConnection = {
  id: "c1",
  workspace_id: "w1",
  name: "Staging",
  driver: "postgres",
  host: "db.internal",
  port: 5432,
  database: "shop",
  username: "reader",
  file_path: null,
  use_tls: true,
  read_only: false,
  created_at: "",
  updated_at: "",
};

beforeEach(() => {
  vi.clearAllMocks();
  // The store outlives a render: one test's tabs and schemas must not reach the next.
  useDbBrowserStore.setState({ tabs: [], activeId: null, schemas: {} });
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", workspaces: [workspace("w1", "Flow"), workspace("w2", "achs")] });
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

/** The first "New connection": the header's. With nothing saved the empty panel offers a second. */
const openNew = async () => userEvent.click((await screen.findAllByRole("button", { name: t("dbml.db.add") }))[0]!);

describe("DbConnectionsView", () => {
  it("starts on an empty panel, and creates a connection in a dialog that closes on save", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([]).mockResolvedValueOnce([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    // No form until one is asked for: the empty panel says what to do and offers the button.
    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
    expect(screen.queryByPlaceholderText(t("dbml.db.namePlaceholder"))).toBeNull();
    expect(api.dbmlListConnections).toHaveBeenCalledWith("w1");

    await openNew();
    expect(await screen.findByRole("dialog", { name: t("dbconn.newTitle") })).toBeTruthy();
    await userEvent.type(screen.getByPlaceholderText(t("dbml.db.namePlaceholder")), "Staging");
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(
      expect.objectContaining({ id: null, workspace_id: "w1", name: "Staging", driver: "postgres", password: null, read_only: false }),
    );
    expect(await screen.findByRole("button", { name: /Staging/ })).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByText(t("dbb.tabs.emptyTitle"))).toBeTruthy();
  });

  it("offers InterSystems IRIS on its superserver port, by namespace, and without TLS", async () => {
    api.dbmlListConnections.mockResolvedValue([]);
    api.dbmlSaveConnection.mockResolvedValue({ ...staging, driver: "iris", use_tls: false });
    render(<DbConnectionsView />);

    await openNew();
    const tls = await screen.findByRole("checkbox", { name: t("dbml.db.tls") });
    await userEvent.click(tls);
    expect(tls.getAttribute("aria-checked")).toBe("true");

    await chooseOption(screen.getByRole("combobox", { name: t("dbml.db.engine") }), t("dbml.db.iris"));

    expect(screen.getByDisplayValue("1972")).toBeTruthy();
    expect(screen.getByText(t("dbml.db.namespace"))).toBeTruthy();
    expect(screen.getByText(t("dbml.db.irisKitHint"))).toBeTruthy();
    const irisTls = screen.getByRole("checkbox", { name: t("dbml.db.tls") });
    expect(irisTls.getAttribute("aria-checked")).toBe("false");
    expect(irisTls.hasAttribute("disabled") || irisTls.getAttribute("aria-disabled") === "true").toBe(true);

    await userEvent.type(screen.getByPlaceholderText(t("dbml.db.namePlaceholder")), "Health Connect");
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));
    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(
      expect.objectContaining({ driver: "iris", port: 1972, use_tls: false }),
    );
  });

  it("deletes the open connection after asking", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([staging]).mockResolvedValueOnce([]);
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.edit") }));
    await userEvent.click(await screen.findByRole("button", { name: t("dbml.db.delete") }));

    expect(confirmAction).toHaveBeenCalled();
    expect(api.dbmlDeleteConnection).toHaveBeenCalledWith("c1");
    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("saves before testing, because the password is looked up by id, and stays open", async () => {
    api.dbmlListConnections.mockResolvedValue([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.edit") }));
    await userEvent.click(await screen.findByRole("button", { name: t("dbml.db.test") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(expect.objectContaining({ id: "c1" }));
    expect(api.dbmlTestConnection).toHaveBeenCalledWith("c1");
    expect(screen.getByRole("dialog", { name: t("dbconn.editTitle", { name: "Staging" }) })).toBeTruthy();
  });

  it("moves a saved connection to another workspace, out of this one's list", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([staging]).mockResolvedValueOnce([]);
    api.dbmlSaveConnection.mockResolvedValue({ ...staging, workspace_id: "w2" });
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.edit") }));
    await chooseOption(await screen.findByRole("combobox", { name: t("dbconn.workspace") }), "achs");
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(expect.objectContaining({ id: "c1", workspace_id: "w2" }));
    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
  });

  it("does not offer moving a connection that is not saved yet", async () => {
    api.dbmlListConnections.mockResolvedValue([]);
    render(<DbConnectionsView />);

    await openNew();
    await screen.findByRole("dialog");
    expect(screen.queryByRole("combobox", { name: t("dbconn.workspace") })).toBeNull();
  });

  it("lists the active workspace's connections, and another's when the workspace changes", async () => {
    api.dbmlListConnections.mockImplementation((id) =>
      Promise.resolve(id === "w1" ? [staging] : [{ ...staging, id: "c2", workspace_id: "w2", name: "QA" }]),
    );
    useDbBrowserStore.getState().openConsole("c1");
    render(<DbConnectionsView />);

    expect(await screen.findByRole("button", { name: /^Staging/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: t("dbb.console.tab", { name: "Staging" }) })).toBeTruthy();

    act(() => useWorkspaceStore.setState({ activeWorkspaceId: "w2" }));
    expect(await screen.findByRole("button", { name: /^QA/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Staging/ })).toBeNull();
    // The other workspace's console is hidden, not closed.
    expect(screen.queryByRole("tab")).toBeNull();
    expect(useDbBrowserStore.getState().tabs).toHaveLength(1);
  });
});

describe("the explorer", () => {
  it("reads a connection's schema when it is expanded and opens a table in a tab", async () => {
    api.dbmlListConnections.mockResolvedValue([staging]);
    api.dbmlIntrospectDatabase.mockResolvedValue({
      tables: [
        { schema: "public", name: "orders", columns: [], indexes: [] },
        { schema: "public", name: "customers", columns: [], indexes: [] },
      ],
      refs: [],
      enums: [],
    });
    api.dbBrowseRows.mockResolvedValue({
      columns: [{ name: "id", type: "integer", editable: true }],
      rows: [["1"]],
      has_more: false,
      key_columns: ["id"],
      read_only: false,
    });
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: /^Staging/ }));
    expect(api.dbmlIntrospectDatabase).toHaveBeenCalledWith("c1");
    // In name order, and one schema needs no level of its own.
    const tables = await screen.findAllByRole("button", { name: /customers|orders/ });
    expect(tables.map((b) => b.textContent)).toEqual(["customers", "orders"]);

    await userEvent.click(tables[0]!);
    expect(await screen.findByRole("tab", { name: /public\.customers/ })).toBeTruthy();
    expect(api.dbBrowseRows).toHaveBeenCalledWith(
      "c1",
      expect.objectContaining({ table: { schema: "public", name: "customers" }, offset: 0, limit: 200 }),
      false,
    );
  });

  it("shows the console's tab when it is opened right after a connection was saved", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([]).mockResolvedValue([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    await openNew();
    await userEvent.type(await screen.findByPlaceholderText(t("dbml.db.namePlaceholder")), "Staging");
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));
    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.console") }));

    expect(await screen.findByRole("tab", { name: t("dbb.console.tab", { name: "Staging" }) })).toBeTruthy();
  });

  it("lists a connection's schemas collapsed, and opens one when asked", async () => {
    api.dbmlListConnections.mockResolvedValue([staging]);
    api.dbmlIntrospectDatabase.mockResolvedValue({
      tables: [
        { schema: "public", name: "orders", columns: [], indexes: [] },
        { schema: "audit", name: "events", columns: [], indexes: [] },
      ],
      refs: [],
      enums: [],
    });
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: /Staging/ }));
    const audit = await screen.findByRole("button", { name: /audit/ });
    expect(screen.queryByRole("button", { name: "events" })).toBeNull();
    expect(screen.queryByRole("button", { name: "orders" })).toBeNull();

    await userEvent.click(audit);
    expect(screen.getByRole("button", { name: "events" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "orders" })).toBeNull();
  });

  it("keeps the read-only mark of a saved connection when it is edited", async () => {
    api.dbmlListConnections.mockResolvedValue([{ ...staging, read_only: true }]);
    api.dbmlSaveConnection.mockResolvedValue({ ...staging, read_only: true });
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.edit") }));
    await userEvent.click(await screen.findByRole("button", { name: t("dbml.db.save") }));
    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(expect.objectContaining({ id: "c1", read_only: true }));
  });
});

describe("whereOf", () => {
  it("names the file for SQLite and host:port/database for a server", () => {
    expect(whereOf(staging)).toBe("db.internal:5432/shop");
    expect(whereOf({ ...staging, driver: "sqlite", file_path: "/data/app.db" })).toBe("/data/app.db");
  });
});
