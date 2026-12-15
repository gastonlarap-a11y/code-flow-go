import { useRef, type MouseEvent, type ReactNode } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowDown, ArrowUp, Link2 } from "lucide-react";
import { useT } from "../../state/languageStore";
import type { CellState, ResultColumn } from "./resultTableModel";

const ROW_HEIGHT = 26;
const NUMBER_WIDTH = 64;
const COLUMN_WIDTH = 180;

const CELL_TINT: Record<CellState, string> = {
  normal: "",
  changed: "bg-[var(--cf-warning)]/15",
  inserted: "bg-[var(--cf-success)]/12",
  deleted: "bg-[var(--cf-danger)]/12 line-through opacity-70",
};

/**
 * The rows of a table or of a query, as DataGrip and DBeaver draw them (26-db-browser.md DBB-001):
 * a row-number column pinned on the left that is not part of the data, a header pinned on top, and
 * only the rows in view in the DOM.
 *
 * Presentational: what a cell holds, whether it links, and what a click does all come from the
 * caller, so the editable grid and the console's read-only result share one drawing.
 */
export function ResultTable({
  columns,
  rowCount,
  rowNumber,
  cell,
  rowState,
  linkable,
  selectedRows,
  selectedCell,
  sort,
  editor,
  onSort,
  onSelectRow,
  onSelectCell,
  onFollow,
  onEdit,
  onContextMenu,
  label,
}: {
  columns: ResultColumn[];
  rowCount: number;
  /** What the number column shows for a row: its place in the whole table, not in the page. */
  rowNumber: (row: number) => string;
  /** `placeholder` stands in for a value not given at all — a new row's column left to its default. */
  cell: (row: number, column: number) => { value: string | null; state: CellState; placeholder?: string };
  rowState?: (row: number) => CellState;
  /** Whether this cell's value leads somewhere (a foreign key with a value). */
  linkable?: (row: number, column: number) => boolean;
  selectedRows: ReadonlySet<number>;
  selectedCell: { row: number; column: number } | null;
  sort?: { column: string; desc: boolean } | null;
  /** Drawn in place of the cell being edited. */
  editor?: { row: number; column: number; node: ReactNode } | null;
  onSort?: (column: string) => void;
  onSelectRow: (row: number, event: MouseEvent) => void;
  onSelectCell: (row: number, column: number) => void;
  onFollow?: (row: number, column: number) => void;
  onEdit?: (row: number, column: number) => void;
  onContextMenu?: (row: number, column: number | null, x: number, y: number) => void;
  label: string;
}) {
  const t = useT();
  const scrollRef = useRef<HTMLDivElement>(null);
  // The warning is for the React Compiler, which this renderer does not run (see useTreeVirtualizer).
  // eslint-disable-next-line react/incompatible-library
  const virtualizer = useVirtualizer({
    count: rowCount,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 12,
  });
  const width = NUMBER_WIDTH + columns.length * COLUMN_WIDTH;

  return (
    <div ref={scrollRef} role="grid" aria-label={label} aria-rowcount={rowCount + 1} className="relative min-h-0 flex-1 overflow-auto font-mono text-ui">
      <div role="row" className="sticky top-0 z-20 flex border-b border-[var(--cf-border)] bg-[var(--cf-surface-raised)]" style={{ width }}>
        <div
          role="columnheader"
          className="sticky left-0 z-10 shrink-0 border-r border-[var(--cf-border)] bg-[var(--cf-surface-raised)] px-2 py-1 text-right text-[var(--cf-text-muted)]"
          style={{ width: NUMBER_WIDTH }}
        >
          #
        </div>
        {columns.map((column) => {
          const sorted = sort?.column === column.name ? sort : null;
          return (
            <div
              key={column.name}
              role="columnheader"
              aria-sort={sorted ? (sorted.desc ? "descending" : "ascending") : undefined}
              className="shrink-0 border-r border-[var(--cf-border)]"
              style={{ width: COLUMN_WIDTH }}
            >
              <button
                type="button"
                disabled={!onSort}
                onClick={() => onSort?.(column.name)}
                className="cf-focusable flex w-full items-center gap-1 px-2 py-1 text-left hover:bg-overlay-hover disabled:cursor-default disabled:hover:bg-transparent"
              >
                <span className="truncate font-sans font-medium text-[var(--cf-text)]">{column.name}</span>
                {column.link && <Link2 size={11} className="shrink-0 text-[var(--cf-accent)]" aria-label={t("dbb.grid.fk")} />}
                <span className="ml-auto truncate font-sans text-badge text-[var(--cf-text-muted)]">{column.type}</span>
                {sorted && (sorted.desc ? <ArrowDown size={12} aria-hidden /> : <ArrowUp size={12} aria-hidden />)}
              </button>
            </div>
          );
        })}
      </div>

      <div className="relative" style={{ height: virtualizer.getTotalSize(), width }}>
        {virtualizer.getVirtualItems().map((item) => {
          const row = item.index;
          const selected = selectedRows.has(row);
          const state = rowState?.(row) ?? "normal";
          return (
            <div
              key={item.key}
              role="row"
              aria-rowindex={row + 2}
              aria-selected={selected || undefined}
              className={`absolute left-0 flex border-b border-[var(--cf-border)]/60 ${selected ? "bg-[var(--cf-accent-soft)]" : ""}`}
              style={{ top: 0, height: ROW_HEIGHT, width, transform: `translateY(${item.start}px)` }}
            >
              <button
                type="button"
                role="rowheader"
                onClick={(e) => onSelectRow(row, e)}
                onContextMenu={(e) => {
                  e.preventDefault();
                  onContextMenu?.(row, null, e.clientX, e.clientY);
                }}
                className={`sticky left-0 z-10 shrink-0 border-r border-[var(--cf-border)] px-2 text-right tabular-nums text-[var(--cf-text-muted)] ${
                  selected ? "bg-[var(--cf-accent-soft)]" : "bg-[var(--cf-surface-raised)]"
                } ${CELL_TINT[state]}`}
                style={{ width: NUMBER_WIDTH }}
              >
                {rowNumber(row)}
              </button>
              {columns.map((column, c) => {
                if (editor && editor.row === row && editor.column === c) {
                  return (
                    <div key={column.name} role="gridcell" className="shrink-0 border-r border-[var(--cf-border)]" style={{ width: COLUMN_WIDTH }}>
                      {editor.node}
                    </div>
                  );
                }
                const { value, state: cellState, placeholder } = cell(row, c);
                const focused = selectedCell?.row === row && selectedCell.column === c;
                const links = value !== null && (linkable?.(row, c) ?? false);
                return (
                  <div
                    key={column.name}
                    role="gridcell"
                    aria-selected={focused || undefined}
                    onClick={(e) => {
                      // ⌘+click (Ctrl elsewhere) follows a key, as DBeaver does (DBB-010).
                      if (links && (e.metaKey || e.ctrlKey)) onFollow?.(row, c);
                      else onSelectCell(row, c);
                    }}
                    onDoubleClick={() => onEdit?.(row, c)}
                    onContextMenu={(e) => {
                      e.preventDefault();
                      onSelectCell(row, c);
                      onContextMenu?.(row, c, e.clientX, e.clientY);
                    }}
                    className={`group flex shrink-0 cursor-default items-center gap-1 border-r border-[var(--cf-border)]/60 px-2 ${
                      focused ? "outline outline-1 -outline-offset-1 outline-[var(--cf-accent)]" : ""
                    } ${CELL_TINT[cellState === "normal" ? state : cellState]}`}
                    style={{ width: COLUMN_WIDTH }}
                  >
                    {value === null ? (
                      <span className="truncate italic text-[var(--cf-text-muted)]">{placeholder ?? "NULL"}</span>
                    ) : (
                      <span className="truncate text-[var(--cf-text)]">{value}</span>
                    )}
                    {links && (
                      <button
                        type="button"
                        aria-label={t("dbb.grid.follow", { column: column.name })}
                        onClick={(e) => {
                          e.stopPropagation();
                          onFollow?.(row, c);
                        }}
                        className="cf-focusable ml-auto shrink-0 rounded text-[var(--cf-accent)] opacity-70 hover:opacity-100"
                      >
                        <Link2 size={12} aria-hidden />
                      </button>
                    )}
                  </div>
                );
              })}
            </div>
          );
        })}
      </div>

      {rowCount === 0 && <p className="px-3 py-4 font-sans text-body text-[var(--cf-text-muted)]">{t("dbb.grid.noRows")}</p>}
    </div>
  );
}
