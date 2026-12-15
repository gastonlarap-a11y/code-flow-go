import { describe, expect, it } from "vitest";
import type { DbmlSchemaSnapshot, DbmlSnapshotRef } from "../../types/domain";
import { follow, incomingRefs, outgoingRefs, referencing, tableLabel } from "./fkNav";

const orderToCustomer: DbmlSnapshotRef = {
  from_schema: "public", from_table: "orders", from_columns: ["customer_id"],
  to_schema: "public", to_table: "customers", to_columns: ["id"], on_delete: null, on_update: null,
};
const lineToOrder: DbmlSnapshotRef = {
  from_schema: "public", from_table: "lines", from_columns: ["order_id", "shop"],
  to_schema: "public", to_table: "orders", to_columns: ["id", "shop"], on_delete: null, on_update: null,
};
const schema: DbmlSchemaSnapshot = { tables: [], refs: [orderToCustomer, lineToOrder], enums: [] };
const orders = { schema: "public", name: "orders" };

describe("fkNav", () => {
  it("finds the keys a table declares, by column", () => {
    const refs = outgoingRefs(schema, orders);
    expect([...refs.keys()]).toEqual(["customer_id"]);
    expect(outgoingRefs(schema, { schema: "public", name: "lines" }).get("shop")).toBe(lineToOrder);
  });

  it("finds the keys elsewhere that point at a table", () => {
    expect(incomingRefs(schema, orders)).toEqual([lineToOrder]);
    expect(incomingRefs(schema, { schema: "other", name: "orders" })).toEqual([]);
  });

  it("follows a key to the row it names", () => {
    expect(follow(orderToCustomer, { id: "10", customer_id: "3" })).toEqual({
      table: { schema: "public", name: "customers" }, filters: [{ column: "id", value: "3" }], where: "", orderBy: [],
    });
  });

  it("follows a composite key on every member", () => {
    expect(follow(lineToOrder, { order_id: "10", shop: "sur" })?.filters).toEqual([
      { column: "id", value: "10" },
      { column: "shop", value: "sur" },
    ]);
  });

  it("does not follow a null key", () => {
    expect(follow(orderToCustomer, { customer_id: null })).toBeNull();
    expect(follow(lineToOrder, { order_id: "10", shop: null })).toBeNull();
  });

  it("finds the rows that point at a row", () => {
    expect(referencing(lineToOrder, { id: "10", shop: "sur" })).toEqual({
      table: { schema: "public", name: "lines" },
      filters: [{ column: "order_id", value: "10" }, { column: "shop", value: "sur" }],
      where: "",
      orderBy: [],
    });
    expect(referencing(orderToCustomer, { id: null })).toBeNull();
  });

  it("labels a table with its schema when it has one", () => {
    expect(tableLabel(orders)).toBe("public.orders");
    expect(tableLabel({ schema: "", name: "t" })).toBe("t");
  });
});
