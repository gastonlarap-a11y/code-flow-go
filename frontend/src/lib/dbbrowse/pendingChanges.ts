import type { DbChanges, DbPage, DbRowValues } from "../../types/domain";

/**
 * A grid's edits before they are saved (26-db-browser.md DBB-007), as DBeaver holds them: a changed
 * cell is marked, a new row sits at the bottom, a row to delete is struck through, and nothing
 * reaches the database until Save.
 *
 * Immutable: every function returns a new value, so React sees each edit.
 */
export interface Pending {
  /** Changed cells of loaded rows, by the row's index in the page. */
  edits: Record<number, DbRowValues>;
  /** New rows, by the columns given a value. */
  inserts: DbRowValues[];
  /** Loaded rows to delete, by index. */
  deletes: number[];
}

export const NO_CHANGES: Pending = { edits: {}, inserts: [], deletes: [] };

export function isEmpty(p: Pending): boolean {
  return Object.keys(p.edits).length === 0 && p.inserts.length === 0 && p.deletes.length === 0;
}

export function changeCount(p: Pending): number {
  return Object.keys(p.edits).length + p.inserts.length + p.deletes.length;
}

/** Sets one cell of a loaded row. Setting it back to what was loaded forgets the edit. */
export function setCell(p: Pending, row: number, column: string, value: string | null, original: string | null): Pending {
  const edits = { ...p.edits };
  const rowEdits = { ...edits[row] };
  if (value === original) delete rowEdits[column];
  else rowEdits[column] = value;
  if (Object.keys(rowEdits).length === 0) delete edits[row];
  else edits[row] = rowEdits;
  return { ...p, edits };
}

export function addInsert(p: Pending): Pending {
  return { ...p, inserts: [...p.inserts, {}] };
}

export function setInsertCell(p: Pending, index: number, column: string, value: string | null): Pending {
  return { ...p, inserts: p.inserts.map((row, i) => (i === index ? { ...row, [column]: value } : row)) };
}

export function removeInsert(p: Pending, index: number): Pending {
  return { ...p, inserts: p.inserts.filter((_, i) => i !== index) };
}

/** Marks a loaded row for deletion, or unmarks it. A row marked for deletion loses its edits. */
export function toggleDelete(p: Pending, row: number): Pending {
  if (p.deletes.includes(row)) return { ...p, deletes: p.deletes.filter((r) => r !== row) };
  const edits = { ...p.edits };
  delete edits[row];
  return { ...p, edits, deletes: [...p.deletes, row] };
}

/** A loaded row as a record, by column name. */
export function rowRecord(page: DbPage, row: number): DbRowValues {
  const values = page.rows[row] ?? [];
  const record: DbRowValues = {};
  for (const [i, column] of page.columns.entries()) record[column.name] = values[i] ?? null;
  return record;
}

/** The value a cell shows: the pending edit if there is one, else what was loaded. */
export function shownValue(p: Pending, page: DbPage, row: number, column: string): string | null {
  const edit = p.edits[row];
  if (edit && column in edit) return edit[column] ?? null;
  return rowRecord(page, row)[column] ?? null;
}

/** What the backend is sent. Each loaded row is picked out by its key columns, as loaded. */
export function toChanges(p: Pending, page: DbPage): DbChanges {
  const keyOf = (row: number): DbRowValues => {
    const record = rowRecord(page, row);
    const key: DbRowValues = {};
    for (const column of page.key_columns) key[column] = record[column] ?? null;
    return key;
  };
  return {
    updates: Object.entries(p.edits).map(([row, set]) => ({ key: keyOf(Number(row)), set })),
    inserts: p.inserts,
    deletes: [...p.deletes].sort((a, b) => a - b).map((row) => ({ key: keyOf(row) })),
  };
}
