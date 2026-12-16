// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { DbConsoleResult, DbPage, DbmlConnection, DbmlSchemaSnapshot } from "../../types/domain";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  dbRunSql: vi.fn(),
  dbBrowseRows: vi.fn(),
  dbCountRows: vi.fn(),
  dbApplyChanges: vi.fn(),
  dbReadSchema: vi.fn(),
  dbListSchemas: vi.fn(),
}));
// Monaco does not run under jsdom; with no editor, Run runs the console's whole text.
vi.mock("../../lib/monacoEditor", () => ({ Editor: () => null, monaco: {}, OVERFLOW_SAFE_OPTIONS: {} }));
vi.mock("./sqlCompletion", () => ({ attachCompletion: () => () => {} }));
// jsdom measures nothing, so the real virtualizer would draw no row; this one draws them all.
vi.mock("@tanstack/react-virtual", () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 26,
    getVirtualItems: () => Array.from({ length: count }, (_, index) => ({ index, key: index, start: index * 26 })),
  }),
}));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { SqlConsole } = await import("./SqlConsole");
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

const SQL = "SELECT * FROM orders";

/** A read of `orders`, as Go answers it: the table named, its key, its columns editable. */
function ordersResult(overrides: Partial<DbConsoleResult> = {}): DbConsoleResult {
  return {
    needs_confirmation: false,
    refused: null,
    statements: [{ text: SQL, writes: false }],
    columns: [
      { name: "id", type: "integer", editable: true },
      { name: "customer_id", type: "integer", editable: true },
      { name: "note", type: "text", editable: true },
    ],
    rows: [
      ["1", "7", "n1"],
      ["2", null, "n2"],
    ],
    truncated: false,
    affected: 0,
    executed: 1,
    elapsed_ms: 3,
    source: { schema: "public", name: "orders" },
    key_columns: ["id"],
    read_only_reason: null,
    ...overrides,
  };
}

const customersPage: DbPage = {
  columns: [
    { name: "id", type: "integer", editable: true },
    { name: "name", type: "text", editable: true },
  ],
  rows: [["7", "Ana"]],
  has_more: false,
  key_columns: ["id"],
  read_only: false,
  read_only_reason: null,
};

function renderConsole(connection: DbmlConnection = shop, snapshot: DbmlSchemaSnapshot = schema) {
  useDbBrowserStore.setState({ tabs: [], activeId: null, schemas: { c1: { status: "ready", snapshot } } });
  useDbBrowserStore.getState().openConsole(connection.id, SQL);
  const tab = useDbBrowserStore.getState().tabs[0];
  if (tab?.kind !== "console") throw new Error("no console");
  return render(<SqlConsole tab={tab} connection={connection} />);
}

const runButton = () => screen.getByRole("button", { name: new RegExp(`^${t("dbb.console.run")}(?! ${t("dbb.console.runAll").split(" ")[1]})`) });
const cellsOf = (row: string) => within(screen.getByRole("rowheader", { name: row }).parentElement!).getAllByRole("gridcell");

beforeEach(() => {
  vi.clearAllMocks();
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("a console result read from one table (DBB-006)", () => {
  it("is edited as the table's rows are, saved through the table, and read again", async () => {
    api.dbRunSql.mockResolvedValue(ordersResult());
    api.dbApplyChanges
      .mockResolvedValueOnce({ statements: [`UPDATE "public"."orders" SET "note" = 'hola' WHERE "id" = '1'`], updated: 0, inserted: 0, deleted: 0 })
      .mockResolvedValueOnce({ statements: [], updated: 1, inserted: 0, deleted: 0 });
    renderConsole();

    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });
    expect(screen.getByRole("button", { name: t("dbb.grid.addRow") })).toBeTruthy();

    await userEvent.dblClick(cellsOf("1")[2]!);
    const field = screen.getByRole("textbox", { name: t("dbb.grid.editing", { column: "note" }) });
    await userEvent.clear(field);
    await userEvent.type(field, "hola{Enter}");
    expect(screen.getByText(t("dbb.grid.pending", { count: 1 }))).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: t("dbb.grid.save") }));
    expect(api.dbApplyChanges).toHaveBeenCalledWith(
      "c1",
      { schema: "public", name: "orders" },
      { updates: [{ key: { id: "1" }, set: { note: "hola" } }], inserts: [], deletes: [] },
      true,
    );
    await userEvent.click(await screen.findByRole("button", { name: t("dbb.preview.run") }));
    expect(api.dbApplyChanges).toHaveBeenLastCalledWith("c1", { schema: "public", name: "orders" }, expect.anything(), false);

    // Read again, without asking about edits the save already wrote.
    await vi.waitFor(() => expect(api.dbRunSql).toHaveBeenCalledTimes(2));
    expect(api.dbRunSql).toHaveBeenLastCalledWith("c1", SQL, false);
    expect(confirmAction).not.toHaveBeenCalled();
  });

  it("asks before a new run drops pending edits", async () => {
    api.dbRunSql.mockResolvedValue(ordersResult());
    confirmAction.mockResolvedValueOnce(false);
    renderConsole();
    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });

    await userEvent.dblClick(cellsOf("1")[2]!);
    await userEvent.type(screen.getByRole("textbox", { name: t("dbb.grid.editing", { column: "note" }) }), "x{Enter}");
    await userEvent.click(runButton());

    expect(confirmAction).toHaveBeenCalledTimes(1);
    expect(api.dbRunSql).toHaveBeenCalledTimes(1);
    expect(screen.getByText(t("dbb.grid.pending", { count: 1 }))).toBeTruthy();
  });

  it("follows a key in place with ⌘+click, and Back shows the same result without running it again", async () => {
    api.dbRunSql.mockResolvedValue(ordersResult());
    api.dbBrowseRows.mockResolvedValue(customersPage);
    renderConsole();
    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });

    // Row 2's key is null: it references nothing.
    expect(screen.getAllByRole("button", { name: t("dbb.grid.follow", { column: "customer_id" }) })).toHaveLength(1);

    fireEvent.click(cellsOf("1")[1]!, { metaKey: true });
    expect(await screen.findByText("id = 7")).toBeTruthy();
    expect(api.dbBrowseRows).toHaveBeenLastCalledWith(
      "c1",
      expect.objectContaining({ table: { schema: "public", name: "customers" }, filters: [{ column: "id", value: "7" }] }),
      false,
    );
    expect(await screen.findByText("Ana")).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: t("dbb.grid.back") }));
    expect(await screen.findByText("n1")).toBeTruthy();
    expect(api.dbRunSql).toHaveBeenCalledTimes(1);

    // And forward again, to the table it led to.
    await userEvent.click(screen.getByRole("button", { name: t("dbb.grid.forward") }));
    expect(await screen.findByText("id = 7")).toBeTruthy();
  });

  it("opens a key's row in a new tab from the menu", async () => {
    api.dbRunSql.mockResolvedValue(ordersResult());
    renderConsole();
    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });

    fireEvent.contextMenu(cellsOf("1")[1]!);
    await userEvent.click(await screen.findByRole("menuitem", { name: t("dbb.grid.goToNewTab", { table: "public.customers" }) }));

    const tabs = useDbBrowserStore.getState().tabs;
    const opened = tabs.find((tab) => tab.kind === "table");
    expect(opened?.kind === "table" && opened.history.entries[0]).toEqual({
      table: { schema: "public", name: "customers" },
      filters: [{ column: "id", value: "7" }],
      where: "",
      orderBy: [],
    });
  });

  it("stays read-only and says why when the result is not one table's rows", async () => {
    api.dbRunSql.mockResolvedValue(
      ordersResult({ source: null, key_columns: [], read_only_reason: "query", columns: ordersResult().columns.map((c) => ({ ...c, editable: false })) }),
    );
    renderConsole();
    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });

    expect(screen.getByText(t("dbb.console.notEditable.query"))).toBeTruthy();
    expect(screen.queryByRole("button", { name: t("dbb.grid.addRow") })).toBeNull();
    expect(screen.queryByRole("button", { name: t("dbb.grid.follow", { column: "customer_id" }) })).toBeNull();
    await userEvent.dblClick(cellsOf("1")[2]!);
    expect(screen.queryByRole("textbox", { name: t("dbb.grid.editing", { column: "note" }) })).toBeNull();
  });

  it("still follows keys from a result that leaves out the key", async () => {
    api.dbRunSql.mockResolvedValue(ordersResult({ key_columns: [], read_only_reason: "key_missing" }));
    renderConsole();
    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });

    expect(screen.getByText(t("dbb.console.notEditable.keyMissing"))).toBeTruthy();
    expect(screen.getAllByRole("button", { name: t("dbb.grid.follow", { column: "customer_id" }) })).toHaveLength(1);
  });

  it("names what an IRIS foreign table reads, and follows its keys without editing", async () => {
    api.dbRunSql.mockResolvedValue(
      ordersResult({ key_columns: [], read_only_reason: "foreign_table", columns: ordersResult().columns.map((c) => ({ ...c, editable: false })) }),
    );
    const foreign = { server: "SQLUSER.MSSQL", table: "dbo.orders" };
    renderConsole(shop, { ...schema, tables: [{ schema: "public", name: "orders", columns: [], indexes: [], foreign }] });
    await userEvent.click(runButton());
    await screen.findByRole("rowheader", { name: "1" });

    expect(screen.getByText(t("dbb.grid.foreignTable", foreign))).toBeTruthy();
    expect(screen.queryByRole("button", { name: t("dbb.grid.addRow") })).toBeNull();
    expect(screen.getAllByRole("button", { name: t("dbb.grid.follow", { column: "customer_id" }) })).toHaveLength(1);
  });
});
