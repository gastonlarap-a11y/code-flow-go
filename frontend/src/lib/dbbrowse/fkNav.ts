import type { DbFilter, DbTableRef, DbmlSchemaSnapshot, DbmlSnapshotRef } from "../../types/domain";

/**
 * Following foreign keys through a database's schema, both ways (26-db-browser.md DBB-010, DBB-011).
 *
 * Pure over the snapshot `dbml_introspect_database` returns, so the whole of it is testable without a
 * database: which columns link, where a value leads, and which rows elsewhere point at this one.
 */

/** What a grid tab shows: a table, filtered and sorted. One entry of its history. */
export interface TableView {
  table: DbTableRef;
  filters: DbFilter[];
  where: string;
  orderBy: { column: string; desc: boolean }[];
}

export function tableView(table: DbTableRef, filters: DbFilter[] = []): TableView {
  return { table, filters, where: "", orderBy: [] };
}

export function sameTable(a: DbTableRef, b: DbTableRef): boolean {
  return a.schema === b.schema && a.name === b.name;
}

/** The keys this table declares, by the column that holds them. A column in two keys keeps the first. */
export function outgoingRefs(schema: DbmlSchemaSnapshot, table: DbTableRef): Map<string, DbmlSnapshotRef> {
  const byColumn = new Map<string, DbmlSnapshotRef>();
  for (const ref of schema.refs) {
    if (ref.from_schema !== table.schema || ref.from_table !== table.name) continue;
    for (const column of ref.from_columns) {
      if (!byColumn.has(column)) byColumn.set(column, ref);
    }
  }
  return byColumn;
}

/** The keys elsewhere that point at this table. */
export function incomingRefs(schema: DbmlSchemaSnapshot, table: DbTableRef): DbmlSnapshotRef[] {
  return schema.refs.filter((ref) => ref.to_schema === table.schema && ref.to_table === table.name);
}

/**
 * Where a row's key leads: the referenced table, filtered to the row it names. Null when any member
 * of the key is null — a null foreign key references nothing.
 */
export function follow(ref: DbmlSnapshotRef, row: Record<string, string | null>): TableView | null {
  const filters: DbFilter[] = [];
  for (const [i, from] of ref.from_columns.entries()) {
    const to = ref.to_columns[i];
    const value = row[from];
    if (to === undefined || value === undefined || value === null) return null;
    filters.push({ column: to, value });
  }
  return tableView({ schema: ref.to_schema, name: ref.to_table }, filters);
}

/** The rows of the referencing table that point at this row (DBeaver's "references"). */
export function referencing(ref: DbmlSnapshotRef, row: Record<string, string | null>): TableView | null {
  const filters: DbFilter[] = [];
  for (const [i, to] of ref.to_columns.entries()) {
    const from = ref.from_columns[i];
    const value = row[to];
    if (from === undefined || value === undefined || value === null) return null;
    filters.push({ column: from, value });
  }
  return tableView({ schema: ref.from_schema, name: ref.from_table }, filters);
}

/** `schema.table`, or the bare name where there is no schema. */
export function tableLabel(table: DbTableRef): string {
  return table.schema === "" ? table.name : `${table.schema}.${table.name}`;
}
