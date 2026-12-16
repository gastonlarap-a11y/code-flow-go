// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { DbPage, DbmlConnection, DbmlSchemaSnapshot } from "../../types/domain";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  dbBrowseRows: vi.fn(),
  dbCountRows: vi.fn(),
  dbApplyChanges: vi.fn(),
  dbReadSchema: vi.fn(),
  dbListSchemas: vi.fn(),
}));
// jsdom measures nothing, so the real virtualizer would draw no row; this one draws them all.
vi.mock("@tanstack/react-virtual", () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 26,
    getVirtualItems: () => Array.from({ length: count }, (_, index) => ({ index, key: index, start: index * 26 })),
  }),
}));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { TableGrid } = await import("./TableGrid");
const { useDbBrowserStore } = await import("../../state/dbBrowserStore");

const t = translate;

const shop: DbmlConnection = {
  id: "c1",
  workspace_id: "w1",
  name: "Shop",
  driver: "postgres",
  host: "db",
  port: 5432,
  database: "shop",
  username: "app",
  file_path: null,
  use_tls: false,
  read_only: false,
  schemas: [],
  created_at: "",
  updated_at: "",
};

const schema: DbmlSchemaSnapshot = {
  tables: [],
  refs: [
    {
      from_schema: "public",
      from_table: "orders",
      from_columns: ["customer_id"],
      to_schema: "public",
      to_table: "customers",
      to_columns: ["id"],
      on_delete: null,
      on_update: null,
    },
  ],
  enums: [],
};

function ordersPage(first: number, count: number, hasMore: boolean): DbPage {
  return {
    columns: [
      { name: "id", type: "integer", editable: true },
      { name: "customer_id", type: "integer", editable: true },
      { name: "note", type: "text", editable: true },
    ],
    rows: Array.from({ length: count }, (_, i) => [String(first + i), i === 1 ? null : "7", `n${first + i}`]),
    has_more: hasMore,
    key_columns: ["id"],
    read_only: false,
    read_only_reason: null,
  };
}

/** Opens `orders` in a tab through the store, as the explorer does, and renders it. */
function renderOrders(connection: DbmlConnection = shop, snapshot: DbmlSchemaSnapshot = schema) {
  useDbBrowserStore.setState({ tabs: [], activeId: null, schemas: {} });
  useDbBrowserStore.getState().openTable(connection.id, { schema: "public", name: "orders" });
  const Grid = () => {
    const tab = useDbBrowserStore((s) => s.tabs[0]);
    if (tab?.kind !== "table") return null;
    return <TableGrid tab={tab} connection={connection} schema={snapshot} />;
  };
  return render(<Grid />);
}

const rowHeader = (n: string) => screen.getByRole("rowheader", { name: n });

beforeEach(() => {
  vi.clearAllMocks();
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("TableGrid", () => {
  it("numbers rows by their place in the table, across pages", async () => {
    api.dbBrowseRows.mockResolvedValueOnce(ordersPage(1, 200, true)).mockResolvedValueOnce(ordersPage(201, 3, false));
    renderOrders();

    expect(await screen.findByRole("rowheader", { name: "1" })).toBeTruthy();
    expect(screen.getByText(t("dbb.grid.range", { from: 1, to: 200 }))).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: t("dbb.grid.next") }));
    expect(await screen.findByRole("rowheader", { name: "201" })).toBeTruthy();
    expect(api.dbBrowseRows).toHaveBeenLastCalledWith("c1", expect.objectContaining({ offset: 200, limit: 200 }), false);
    expect(screen.getByRole("button", { name: t("dbb.grid.next") }).hasAttribute("disabled")).toBe(true);
  });

  it("follows a foreign key to the row it names, and comes back", async () => {
    api.dbBrowseRows.mockResolvedValue(ordersPage(1, 3, false));
    renderOrders();
    await screen.findByRole("rowheader", { name: "1" });

    // Row 2's key is null: a null key references nothing, so only rows 1 and 3 link.
    const links = screen.getAllByRole("button", { name: t("dbb.grid.follow", { column: "customer_id" }) });
    expect(links).toHaveLength(2);

    await userEvent.click(links[0]!);
    expect(api.dbBrowseRows).toHaveBeenLastCalledWith(
      "c1",
      expect.objectContaining({ table: { schema: "public", name: "customers" }, filters: [{ column: "id", value: "7" }] }),
      false,
    );
    expect(await screen.findByText("id = 7")).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: t("dbb.grid.back") }));
    expect(api.dbBrowseRows).toHaveBeenLastCalledWith(
      "c1",
      expect.objectContaining({ table: { schema: "public", name: "orders" }, filters: [] }),
      false,
    );
  });

  it("follows a key with ⌘+click on the cell, as DBeaver does", async () => {
    api.dbBrowseRows.mockResolvedValue(ordersPage(1, 3, false));
    renderOrders();
    await screen.findByRole("rowheader", { name: "1" });

    const cells = within(rowHeader("1").parentElement!).getAllByRole("gridcell");
    fireEvent.click(cells[1]!, { metaKey: true });
    expect(api.dbBrowseRows).toHaveBeenLastCalledWith(
      "c1",
      expect.objectContaining({ table: { schema: "public", name: "customers" } }),
      false,
    );
  });

  it("keeps an edit pending, shows the SQL, and saves it only when confirmed", async () => {
    api.dbBrowseRows.mockResolvedValue(ordersPage(1, 3, false));
    api.dbApplyChanges.mockResolvedValueOnce({
      statements: [`UPDATE "public"."orders" SET "note" = 'hola' WHERE "id" = '1'`],
      updated: 0,
      inserted: 0,
      deleted: 0,
    });
    api.dbApplyChanges.mockResolvedValueOnce({ statements: [], updated: 1, inserted: 0, deleted: 0 });
    renderOrders();
    await screen.findByRole("rowheader", { name: "1" });

    const note = within(rowHeader("1").parentElement!).getAllByRole("gridcell")[2]!;
    await userEvent.dblClick(note);
    const field = screen.getByRole("textbox", { name: t("dbb.grid.editing", { column: "note" }) });
    await userEvent.clear(field);
    await userEvent.type(field, "hola{Enter}");

    expect(screen.getByText(t("dbb.grid.pending", { count: 1 }))).toBeTruthy();
    expect(api.dbApplyChanges).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole("button", { name: t("dbb.grid.save") }));
    expect(api.dbApplyChanges).toHaveBeenCalledWith(
      "c1",
      { schema: "public", name: "orders" },
      { updates: [{ key: { id: "1" }, set: { note: "hola" } }], inserts: [], deletes: [] },
      true,
    );
    expect(await screen.findByText(`UPDATE "public"."orders" SET "note" = 'hola' WHERE "id" = '1'`)).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: t("dbb.preview.run") }));
    expect(api.dbApplyChanges).toHaveBeenLastCalledWith("c1", { schema: "public", name: "orders" }, expect.anything(), false);
  });

  it("offers no way to edit a read-only connection", async () => {
    api.dbBrowseRows.mockResolvedValue(ordersPage(1, 3, false));
    renderOrders({ ...shop, read_only: true });
    await screen.findByRole("rowheader", { name: "1" });

    expect(screen.getByText(t("dbb.grid.readOnly"))).toBeTruthy();
    expect(screen.queryByRole("button", { name: t("dbb.grid.addRow") })).toBeNull();
    await userEvent.dblClick(within(rowHeader("1").parentElement!).getAllByRole("gridcell")[2]!);
    expect(screen.queryByRole("textbox", { name: t("dbb.grid.editing", { column: "note" }) })).toBeNull();
  });

  it("says why a table without a key cannot be edited", async () => {
    api.dbBrowseRows.mockResolvedValue({ ...ordersPage(1, 1, false), key_columns: [], read_only_reason: "no_key" });
    renderOrders();
    expect(await screen.findByText(t("dbb.grid.noKey"))).toBeTruthy();
  });

  it("names what an IRIS foreign table reads, follows its keys, and offers no edit", async () => {
    api.dbBrowseRows.mockResolvedValue({ ...ordersPage(1, 3, false), read_only_reason: "foreign_table" });
    const foreign = { server: "SQLUSER.MSSQL", table: "dbo.orders" };
    renderOrders(shop, {
      ...schema,
      tables: [{ schema: "public", name: "orders", columns: [], indexes: [], foreign }],
    });
    await screen.findByRole("rowheader", { name: "1" });

    expect(screen.getByText(t("dbb.grid.foreignTable", foreign))).toBeTruthy();
    expect(screen.queryByRole("button", { name: t("dbb.grid.addRow") })).toBeNull();
    await userEvent.dblClick(within(rowHeader("1").parentElement!).getAllByRole("gridcell")[2]!);
    expect(screen.queryByRole("textbox", { name: t("dbb.grid.editing", { column: "note" }) })).toBeNull();
    // Its references, read from the server behind it, still link.
    expect(screen.getAllByRole("button", { name: t("dbb.grid.follow", { column: "customer_id" }) })).toHaveLength(2);
  });
});
