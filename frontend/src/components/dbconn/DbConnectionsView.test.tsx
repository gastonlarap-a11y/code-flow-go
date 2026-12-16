// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { chooseOption } from "../common/selectTesting";
import type { DbmlConnection } from "../../types/domain";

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

const t = translate;

const staging: DbmlConnection = {
  id: "c1",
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
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("DbConnectionsView", () => {
  it("opens straight into a new connection when none is saved, and saves it", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([]).mockResolvedValueOnce([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
    const name = screen.getByPlaceholderText(t("dbml.db.namePlaceholder"));
    await userEvent.type(name, "Staging");
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(
      expect.objectContaining({ id: null, name: "Staging", driver: "postgres", password: null, read_only: false }),
    );
    // The saved connection is listed and stays open for editing, now with its id.
    expect(await screen.findByRole("button", { name: /Staging/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: t("dbml.db.delete") })).toBeTruthy();
  });

  it("offers InterSystems IRIS on its superserver port, by namespace, and without TLS", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([]).mockResolvedValueOnce([]);
    api.dbmlSaveConnection.mockResolvedValue({ ...staging, driver: "iris", use_tls: false });
    render(<DbConnectionsView />);

    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
    const tls = screen.getByRole("checkbox", { name: t("dbml.db.tls") });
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
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.delete") }));

    expect(confirmAction).toHaveBeenCalled();
    expect(api.dbmlDeleteConnection).toHaveBeenCalledWith("c1");
    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
  });

  it("saves before testing, because the password is looked up by id", async () => {
    api.dbmlListConnections.mockResolvedValue([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.edit") }));
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.test") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(expect.objectContaining({ id: "c1" }));
    expect(api.dbmlTestConnection).toHaveBeenCalledWith("c1");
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

    await userEvent.click(await screen.findByRole("button", { name: /Staging/ }));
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

  it("keeps the read-only mark of a saved connection when it is edited", async () => {
    api.dbmlListConnections.mockResolvedValue([{ ...staging, read_only: true }]);
    api.dbmlSaveConnection.mockResolvedValue({ ...staging, read_only: true });
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: t("dbb.explorer.edit") }));
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));
    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(expect.objectContaining({ id: "c1", read_only: true }));
  });
});

describe("whereOf", () => {
  it("names the file for SQLite and host:port/database for a server", () => {
    expect(whereOf(staging)).toBe("db.internal:5432/shop");
    expect(whereOf({ ...staging, driver: "sqlite", file_path: "/data/app.db" })).toBe("/data/app.db");
  });
});
