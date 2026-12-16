/** How a cell or a row stands against what was loaded (26-db-browser.md DBB-007). */
export type CellState = "normal" | "changed" | "inserted" | "deleted";

export interface ResultColumn {
  name: string;
  type: string;
  /** The column holds a foreign key: its header carries the link mark. */
  link?: boolean;
}

/** A value that belongs to one page: when the page changes, it reads as its default again. */
export interface Keyed<T> {
  key: string;
  value: T;
}

export function keyed<T>(state: Keyed<T> | null, key: string, fallback: T): T {
  return state !== null && state.key === key ? state.value : fallback;
}

/** Which rows are picked (on the row numbers) and which cell has the focus. */
export interface GridSelection {
  rows: Set<number>;
  anchor: number | null;
  cell: { row: number; column: number } | null;
}
