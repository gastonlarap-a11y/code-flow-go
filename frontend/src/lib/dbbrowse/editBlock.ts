import type { TranslationKey } from "../i18n/translations";
import type { DbConsoleResult, DbTableRef, DbmlForeignSource, DbmlSchemaSnapshot } from "../../types/domain";
import { sameTable } from "./fkNav";

type Translate = (key: TranslationKey, params?: Record<string, string | number>) => string;

/** Where a table reads its rows from when it is an IRIS foreign table; null otherwise. */
export function foreignSourceOf(schema: DbmlSchemaSnapshot | null, table: DbTableRef | null): DbmlForeignSource | null {
  if (schema === null || table === null) return null;
  return schema.tables.find((t) => sameTable(t, table))?.foreign ?? null;
}

/**
 * The line a grid shows over rows it cannot edit, for the reason a page or a console result gives
 * (DBB-006, DBB-007); null when they can be edited. A foreign table names what it reads, so the
 * person knows which server to connect to instead.
 */
export function editBlockNote(
  t: Translate,
  reason: DbConsoleResult["read_only_reason"],
  foreign: DbmlForeignSource | null,
): string | null {
  switch (reason) {
    case "query":
      return t("dbb.console.notEditable.query");
    case "read_only":
      return t("dbb.grid.readOnly");
    case "no_key":
      return t("dbb.grid.noKey");
    case "key_missing":
      return t("dbb.console.notEditable.keyMissing");
    case "foreign_table":
      return foreign
        ? t("dbb.grid.foreignTable", { table: foreign.table, server: foreign.server })
        : t("dbb.grid.foreignTableUnnamed");
    case null:
      return null;
  }
}
