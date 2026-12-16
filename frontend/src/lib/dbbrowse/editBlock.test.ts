import { describe, expect, it } from "vitest";
import { translate as t } from "../../state/languageStore";
import type { DbmlSchemaSnapshot } from "../../types/domain";
import { editBlockNote, foreignSourceOf } from "./editBlock";

const foreign = { server: "SQLUSER.MSSQL_SINIESTROSERVER", table: "siniestro.Siniestro" };
const schema: DbmlSchemaSnapshot = {
  tables: [
    { schema: "Siniestro_Remote", name: "Siniestro", columns: [], indexes: [], foreign },
    { schema: "SQLUser", name: "Local", columns: [], indexes: [], foreign: null },
  ],
  refs: [],
  enums: [],
};

describe("why rows cannot be edited (DBB-007)", () => {
  it("finds where a foreign table reads from, and nothing for any other", () => {
    expect(foreignSourceOf(schema, { schema: "Siniestro_Remote", name: "Siniestro" })).toEqual(foreign);
    expect(foreignSourceOf(schema, { schema: "SQLUser", name: "Local" })).toBeNull();
    expect(foreignSourceOf(null, { schema: "SQLUser", name: "Local" })).toBeNull();
    expect(foreignSourceOf(schema, null)).toBeNull();
  });

  it("names the remote table and its server, so the person knows where to connect", () => {
    const note = editBlockNote(t, "foreign_table", foreign);
    expect(note).toContain("siniestro.Siniestro");
    expect(note).toContain("SQLUSER.MSSQL_SINIESTROSERVER");
    expect(editBlockNote(t, "foreign_table", null)).toBe(t("dbb.grid.foreignTableUnnamed"));
  });

  it("has a line for every other reason, and none when rows can be edited", () => {
    expect(editBlockNote(t, "no_key", null)).toBe(t("dbb.grid.noKey"));
    expect(editBlockNote(t, "read_only", null)).toBe(t("dbb.grid.readOnly"));
    expect(editBlockNote(t, "query", null)).toBe(t("dbb.console.notEditable.query"));
    expect(editBlockNote(t, "key_missing", null)).toBe(t("dbb.console.notEditable.keyMissing"));
    expect(editBlockNote(t, null, foreign)).toBeNull();
  });
});
