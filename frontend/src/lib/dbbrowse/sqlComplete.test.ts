import { describe, expect, it } from "vitest";
import { complete, indexOf } from "./sqlComplete";
import type { DbmlSchemaSnapshot, DbmlSnapshotColumn, DbmlSnapshotTable } from "../../types/domain";

const column = (name: string, type = "integer", pk = false): DbmlSnapshotColumn => ({
  name, type, pk, not_null: pk, unique: false, increment: false, default_value: null,
});
const table = (schema: string, name: string, columns: DbmlSnapshotColumn[]): DbmlSnapshotTable => ({
  schema, name, columns, indexes: [], foreign: null,
});

const shop: DbmlSchemaSnapshot = {
  tables: [
    table("public", "orders", [column("id", "integer", true), column("customer_id"), column("total", "numeric(10,2)")]),
    table("public", "customers", [column("id", "integer", true), column("name", "text"), column("email", "text")]),
    table("audit", "events", [column("id", "bigint", true), column("payload", "jsonb")]),
  ],
  refs: [],
  enums: [],
};

/** What `complete` offers at the `|` of a template, as labels. */
function labels(template: string, snapshot: DbmlSchemaSnapshot | null = shop, driver: Parameters<typeof complete>[3] = "postgres") {
  const offset = template.indexOf("|");
  const text = template.slice(0, offset) + template.slice(offset + 1);
  return complete(snapshot === null ? null : indexOf(snapshot), text, offset, driver).items.map((i) => i.label);
}

describe("complete", () => {
  it("offers tables and schemas after FROM and JOIN, filtered by what is typed", () => {
    expect(labels("SELECT * FROM |")).toEqual(expect.arrayContaining(["orders", "customers", "events", "audit"]));
    expect(labels("SELECT * FROM cu|")).toEqual(["customers"]);
    expect(labels("SELECT * FROM orders o JOIN cu|")).toEqual(["customers"]);
    expect(labels("UPDATE ord|")).toEqual(["orders"]);
  });

  it("offers a schema's tables after its name and a dot", () => {
    expect(labels("SELECT * FROM audit.|")).toEqual(["events"]);
  });

  it("offers a table's columns after its alias, declared before or after the caret", () => {
    expect(labels("SELECT o.| FROM orders o")).toEqual(["id", "customer_id", "total"]);
    expect(labels("SELECT * FROM orders AS o WHERE o.cu|")).toEqual(["customer_id"]);
    expect(labels("SELECT c.na| FROM public.customers c")).toEqual(["name"]);
    expect(labels("SELECT customers.| FROM customers")).toEqual(["id", "name", "email"]);
  });

  it("offers the columns of every table in the statement where a column goes", () => {
    const offered = labels("SELECT * FROM orders o JOIN customers c ON c.id = o.customer_id WHERE |");
    expect(offered).toEqual(expect.arrayContaining(["customer_id", "total", "name", "email", "AND", "NOT"]));
    expect(offered).not.toContain("payload");
  });

  it("keeps to the statement the caret is in", () => {
    expect(labels("SELECT * FROM customers;\nSELECT | FROM orders")).not.toContain("email");
  });

  it("offers nothing inside a string or a comment", () => {
    expect(labels("SELECT * FROM orders WHERE name = 'cu|")).toEqual([]);
    expect(labels("SELECT * FROM orders -- cu|")).toEqual([]);
  });

  it("offers keywords where nothing else fits, and works with no schema read yet", () => {
    expect(labels("SEL|", null)).toContain("SELECT");
    expect(labels("SELECT * FROM |", null)).toEqual([]);
  });

  it("quotes what the engine would not read bare, in that engine's quotes", () => {
    const odd: DbmlSchemaSnapshot = { tables: [table("dbo", "Order Lines", [column("Line No")])], refs: [], enums: [] };
    const index = indexOf(odd);
    expect(complete(index, "SELECT * FROM ", 14, "sqlserver").items[0]?.insert).toBe("[Order Lines]");
    expect(complete(index, "SELECT * FROM ", 14, "mysql").items[0]?.insert).toBe("`Order Lines`");
    expect(complete(index, "SELECT * FROM ", 14, "postgres").items[0]?.insert).toBe('"Order Lines"');
  });

  it("qualifies a table outside the engine's default schema", () => {
    const items = complete(indexOf(shop), "SELECT * FROM ev", 16, "postgres").items;
    expect(items[0]).toMatchObject({ label: "events", insert: "audit.events" });
    expect(complete(indexOf(shop), "SELECT * FROM ord", 17, "postgres").items[0]).toMatchObject({ insert: "orders" });
  });

  it("caps a long list and says it is incomplete", () => {
    const many: DbmlSchemaSnapshot = {
      tables: Array.from({ length: 1000 }, (_, i) => table("public", `t${i}`, [column("id")])),
      refs: [],
      enums: [],
    };
    const answer = complete(indexOf(many), "SELECT * FROM t", 15, "postgres");
    expect(answer.items.length).toBeLessThanOrEqual(200);
    expect(answer.incomplete).toBe(true);
  });
});

describe("speed", () => {
  it("answers in milliseconds on a catalogue far larger than a real one", () => {
    const big: DbmlSchemaSnapshot = {
      tables: Array.from({ length: 5000 }, (_, i) =>
        table(`schema_${i % 50}`, `table_${i}`, Array.from({ length: 40 }, (_, c) => column(`column_${c}`))),
      ),
      refs: [],
      enums: [],
    };
    const script = "SELECT 1;\n".repeat(200) + "SELECT t.| FROM schema_7.table_57 t JOIN schema_8.table_58 u ON u.column_1 = t.column_1";

    const built = performance.now();
    const index = indexOf(big);
    const buildMs = performance.now() - built;

    const cases = ["SELECT * FROM tab", "SELECT * FROM schema_3.", script.replace("|", ""), "SELECT * FROM schema_7.table_57 t WHERE "];
    const offsets = [17, 23, script.indexOf("|"), 41];
    const times: number[] = [];
    for (let round = 0; round < 50; round++) {
      cases.forEach((text, i) => {
        const started = performance.now();
        complete(index, text, offsets[i]!, "postgres");
        times.push(performance.now() - started);
      });
    }
    times.sort((a, b) => a - b);
    const median = times[Math.floor(times.length / 2)]!;
    const p95 = times[Math.floor(times.length * 0.95)]!;
    console.info(`sqlComplete: index of 5000 tables x 40 columns in ${buildMs.toFixed(1)} ms; per request median ${median.toFixed(3)} ms, p95 ${p95.toFixed(3)} ms`);

    // Bounds loose enough for a loaded CI machine, tight enough to fail on a per-keystroke rebuild.
    expect(buildMs).toBeLessThan(500);
    expect(p95).toBeLessThan(20);
    // Built once per snapshot, not per request.
    expect(indexOf(big)).toBe(index);
  });
});
