import type { DbTableRef, DbmlDriver } from "../../types/domain";

/**
 * "Copy as" for the grid's rows (26-db-browser.md DBB-012), the formats DataGrip offers by name.
 * Pure: the grid hands over columns and rows, and these return the text.
 */
export type CopyFormat = "tsv" | "csv" | "json" | "insert";

export const COPY_FORMATS: CopyFormat[] = ["tsv", "csv", "json", "insert"];

type Rows = (string | null)[][];

/** Tab-separated, with a header row: what a spreadsheet takes on paste. Null is empty. */
export function toTsv(columns: string[], rows: Rows, header = true): string {
  const clean = (v: string | null) => (v ?? "").replace(/[\t\r\n]+/g, " ");
  const lines = rows.map((row) => row.map(clean).join("\t"));
  return (header ? [columns.map(clean).join("\t"), ...lines] : lines).join("\n");
}

/** RFC 4180: a field with a comma, a quote or a line break is quoted, quotes doubled. Null is empty. */
export function toCsv(columns: string[], rows: Rows): string {
  const field = (v: string | null) => {
    if (v === null) return "";
    return /[",\r\n]/.test(v) ? `"${v.replaceAll('"', '""')}"` : v;
  };
  return [columns, ...rows].map((row) => row.map(field).join(",")).join("\r\n");
}

/** An array of objects by column name. Values stay text, as the grid holds them; null stays null. */
export function toJson(columns: string[], rows: Rows): string {
  const objects = rows.map((row) => Object.fromEntries(columns.map((column, i) => [column, row[i] ?? null])));
  return JSON.stringify(objects, null, 2);
}

function quoteIdentifier(name: string, driver: DbmlDriver): string {
  switch (driver) {
    case "mysql":
      return "`" + name.replaceAll("`", "``") + "`";
    case "sqlserver":
      return "[" + name.replaceAll("]", "]]") + "]";
    default:
      return `"${name.replaceAll('"', '""')}"`;
  }
}

/** One `INSERT` per row, in the engine's quoting. Every value is a string literal or NULL. */
export function toInserts(table: DbTableRef, columns: string[], rows: Rows, driver: DbmlDriver): string {
  const target =
    table.schema === "" || driver === "sqlite"
      ? quoteIdentifier(table.name, driver)
      : `${quoteIdentifier(table.schema, driver)}.${quoteIdentifier(table.name, driver)}`;
  const names = columns.map((c) => quoteIdentifier(c, driver)).join(", ");
  return rows
    .map((row) => {
      const values = row.map((v) => (v === null ? "NULL" : `'${v.replaceAll("'", "''")}'`)).join(", ");
      return `INSERT INTO ${target} (${names}) VALUES (${values});`;
    })
    .join("\n");
}

export function copyAs(format: CopyFormat, table: DbTableRef, columns: string[], rows: Rows, driver: DbmlDriver): string {
  switch (format) {
    case "csv":
      return toCsv(columns, rows);
    case "json":
      return toJson(columns, rows);
    case "insert":
      return toInserts(table, columns, rows, driver);
    default:
      return toTsv(columns, rows);
  }
}
