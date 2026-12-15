/** How a cell or a row stands against what was loaded (26-db-browser.md DBB-007). */
export type CellState = "normal" | "changed" | "inserted" | "deleted";

export interface ResultColumn {
  name: string;
  type: string;
  /** The column holds a foreign key: its header carries the link mark. */
  link?: boolean;
}
