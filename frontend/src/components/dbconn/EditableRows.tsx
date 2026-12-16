import { useState, type KeyboardEvent, type MouseEvent } from "react";
import { Ban, Copy, CornerDownRight, ExternalLink, Link2, Lock, Pencil, Plus, RotateCcw, Save, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { TextField } from "../common/TextField";
import { ResultTable } from "./ResultTable";
import { ChangesPreviewModal } from "./ChangesPreviewModal";
import { keyed, type CellState, type GridSelection, type Keyed, type ResultColumn } from "./resultTableModel";
import { dbApplyChanges } from "../../lib/ipc/commands";
import { failureText } from "../../lib/dbbrowse/failureText";
import { COPY_FORMATS, copyAs, type CopyFormat } from "../../lib/dbbrowse/copyAs";
import { follow, incomingRefs, outgoingRefs, referencing, tableLabel, type TableView } from "../../lib/dbbrowse/fkNav";
import {
  NO_CHANGES,
  addInsert,
  changeCount,
  isEmpty,
  removeInsert,
  rowRecord,
  setCell,
  setInsertCell,
  shownValue,
  toChanges,
  toggleDelete,
  type Pending,
} from "../../lib/dbbrowse/pendingChanges";
import { eventToChord } from "../../lib/keys";
import { copyText } from "../../lib/ui/useCopy";
import { useT } from "../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import type { DbPage, DbTableRef, DbmlConnection, DbmlSchemaSnapshot, DbmlSnapshotRef } from "../../types/domain";

const NO_SELECTION: GridSelection = { rows: new Set<number>(), anchor: null, cell: null };

/**
 * Rows of one table that can be edited and followed, as DBeaver's data editor works them
 * (26-db-browser.md DBB-007, DBB-008, DBB-010, DBB-011, DBB-012): a table tab's page, or a console
 * result read from one table (DBB-006).
 *
 * - Edits stay pending — marked, not written — until Save shows the SQL and runs it.
 * - A key's value is a link: its icon, or ⌘+click on the cell, follows it through `onGo`; the menu
 *   also opens it in a tab of its own.
 * - The rows that point at a row are one menu entry away.
 *
 * The pending edits belong to the caller, which asks before anything that would lose them; what
 * belongs to one page here (the selection, the cell being edited, the menu) is kept with `pageKey`,
 * so another page drops it without an effect to reset it.
 */
export function EditableRows({
  connection,
  schema,
  table,
  label,
  shown,
  drawn,
  dimmed,
  pageKey,
  pending,
  onPendingChange,
  rowNumber,
  readOnlyNote,
  sort,
  onSort,
  onGo,
  onOpenInNewTab,
  onSaved,
}: {
  connection: DbmlConnection;
  schema: DbmlSchemaSnapshot | null;
  /** The table the rows are, which edits write to and keys lead from; null when they are no table's. */
  table: DbTableRef | null;
  label: string;
  /** The rows as loaded, which edits apply to; null while the next page loads. */
  shown: DbPage | null;
  /** What is drawn: `shown`, or while the next page loads the last one. */
  drawn: DbPage;
  dimmed: boolean;
  pageKey: string;
  pending: Pending;
  onPendingChange: (next: Pending) => void;
  /** What the number column shows for a loaded row. A new row shows `+`. */
  rowNumber: (row: number) => string;
  /** Why these rows cannot be edited, shown in place of the edit buttons; null when they can, or say nothing. */
  readOnlyNote: string | null;
  sort: { column: string; desc: boolean } | null;
  onSort?: (column: string) => void;
  /** Shows where a key leads, in place: a step of the caller's history. */
  onGo: (view: TableView) => void;
  onOpenInNewTab: (view: TableView) => void;
  /** After a save: the caller reads the rows again. */
  onSaved: () => void;
}) {
  const t = useT();
  const pushToast = useToastStore((s) => s.pushToast);

  const [selectionState, setSelectionState] = useState<Keyed<GridSelection> | null>(null);
  const selection = keyed(selectionState, pageKey, NO_SELECTION);
  const setSelection = (next: GridSelection) => setSelectionState({ key: pageKey, value: next });

  const [editingState, setEditingState] = useState<Keyed<{ row: number; column: number; text: string }> | null>(null);
  const editing = keyed(editingState, pageKey, null);

  const [menu, setMenu] = useState<{ x: number; y: number; row: number; column: number | null } | null>(null);
  const [preview, setPreview] = useState<string[] | null>(null);
  const [saving, setSaving] = useState(false);

  const loadedRows = shown?.rows.length ?? 0;
  const rowCount = shown ? loadedRows + pending.inserts.length : drawn.rows.length;
  const refs = schema && table ? outgoingRefs(schema, table) : new Map<string, DbmlSnapshotRef>();
  const incoming = schema && table ? incomingRefs(schema, table) : [];

  // A note over the rows says why they cannot be edited, whatever else holds.
  const editable =
    readOnlyNote === null &&
    shown !== null &&
    table !== null &&
    !connection.read_only &&
    !shown.read_only &&
    shown.key_columns.length > 0;

  const columns: ResultColumn[] = drawn.columns.map((c) => ({ name: c.name, type: c.type, link: refs.has(c.name) }));
  const columnName = (c: number) => drawn.columns[c]?.name ?? "";

  // ---- cells ----------------------------------------------------------------------------------

  const cellOf = (row: number, c: number): { value: string | null; state: CellState; placeholder?: string } => {
    if (!shown) return { value: drawn.rows[row]?.[c] ?? null, state: "normal" };
    const name = columnName(c);
    if (row < loadedRows) {
      const changed = pending.edits[row] !== undefined && name in (pending.edits[row] ?? {});
      return { value: shownValue(pending, shown, row, name), state: changed ? "changed" : "normal" };
    }
    const insert = pending.inserts[row - loadedRows] ?? {};
    return name in insert ? { value: insert[name] ?? null, state: "inserted" } : { value: null, state: "inserted", placeholder: "DEFAULT" };
  };

  const rowStateOf = (row: number): CellState => {
    if (row >= loadedRows) return shown ? "inserted" : "normal";
    return pending.deletes.includes(row) ? "deleted" : "normal";
  };

  const canEdit = (row: number, c: number) =>
    editable && (shown?.columns[c]?.editable ?? false) && !(row < loadedRows && pending.deletes.includes(row));

  const startEdit = (row: number, c: number) => {
    if (!canEdit(row, c)) return;
    setEditingState({ key: pageKey, value: { row, column: c, text: cellOf(row, c).value ?? "" } });
  };

  const writeCell = (row: number, c: number, value: string | null) => {
    if (!shown) return;
    const name = columnName(c);
    if (row < loadedRows) onPendingChange(setCell(pending, row, name, value, rowRecord(shown, row)[name] ?? null));
    else onPendingChange(setInsertCell(pending, row - loadedRows, name, value));
  };

  const commitEdit = () => {
    if (!editing) return;
    writeCell(editing.row, editing.column, editing.text);
    setEditingState(null);
  };

  /** Where a key cell leads, or null: a null key references nothing (DBB-010). */
  const leadsTo = (row: number, c: number): TableView | null => {
    if (!shown || row >= loadedRows) return null;
    const ref = refs.get(columnName(c));
    return ref ? follow(ref, rowRecord(shown, row)) : null;
  };

  const followCell = (row: number, c: number) => {
    const next = leadsTo(row, c);
    if (next) onGo(next);
  };

  // ---- selection and copying ------------------------------------------------------------------

  const selectRow = (row: number, e: MouseEvent) => {
    const rows = new Set(e.metaKey || e.ctrlKey ? selection.rows : []);
    if (e.shiftKey && selection.anchor !== null) {
      const [from, to] = [Math.min(selection.anchor, row), Math.max(selection.anchor, row)];
      for (let r = from; r <= to; r++) rows.add(r);
    } else if (rows.has(row)) rows.delete(row);
    else rows.add(row);
    setSelection({ rows, anchor: e.shiftKey ? selection.anchor : row, cell: null });
  };

  const rowValues = (row: number) => columns.map((_, c) => cellOf(row, c).value);

  /** The rows a copy takes: the selection, else the row the menu was opened on. */
  const copyRows = (fallback: number | null) => {
    const rows = selection.rows.size > 0 ? [...selection.rows].sort((a, b) => a - b) : fallback === null ? [] : [fallback];
    return rows.map(rowValues);
  };

  const copy = (format: CopyFormat, fallback: number | null) => {
    const names = columns.map((c) => c.name);
    void copyText(copyAs(format, table ?? { schema: "", name: "result" }, names, copyRows(fallback), connection.driver)).then(
      () => pushToast(t("dbb.copied"), "success"),
      (e: unknown) => pushErrorToast(String(e)),
    );
  };

  /** ⌘C: the selected rows as TSV, or the one selected cell's value. */
  const copySelection = () => {
    if (selection.rows.size > 0) return copy("tsv", null);
    if (selection.cell) {
      const value = cellOf(selection.cell.row, selection.cell.column).value;
      void copyText(value ?? "").then(() => pushToast(t("dbb.copied"), "success"), (e: unknown) => pushErrorToast(String(e)));
    }
  };

  // ---- saving ---------------------------------------------------------------------------------

  const save = async () => {
    if (!shown || !table || isEmpty(pending) || saving) return;
    setSaving(true);
    try {
      const dry = await dbApplyChanges(connection.id, table, toChanges(pending, shown), true);
      setPreview(dry.statements);
    } catch (e) {
      pushErrorToast(failureText(e));
    } finally {
      setSaving(false);
    }
  };

  const confirmSave = async () => {
    if (!shown || !table) return;
    setSaving(true);
    try {
      const done = await dbApplyChanges(connection.id, table, toChanges(pending, shown), false);
      setPreview(null);
      pushToast(t("dbb.grid.saved", { updated: done.updated, inserted: done.inserted, deleted: done.deleted }), "success");
      onPendingChange(NO_CHANGES);
      onSaved();
    } catch (e) {
      pushErrorToast(failureText(e));
    } finally {
      setSaving(false);
    }
  };

  const deleteSelected = () => {
    let next = pending;
    const rows = selection.rows.size > 0 ? [...selection.rows] : selection.cell ? [selection.cell.row] : [];
    // New rows are dropped from the highest index down, so the lower indexes stay valid.
    for (const row of rows.sort((a, b) => b - a)) {
      next = row >= loadedRows ? removeInsert(next, row - loadedRows) : toggleDelete(next, row);
    }
    onPendingChange(next);
    setSelection(NO_SELECTION);
  };

  // ---- keys -----------------------------------------------------------------------------------

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const chord = eventToChord(e.nativeEvent);
    const typing = e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement;
    const handled = (() => {
      switch (chord) {
        case "Mod+S":
          void save();
          return true;
        case "Mod+C":
          if (typing) return false;
          copySelection();
          return true;
        case "Enter":
          if (typing || !selection.cell) return false;
          startEdit(selection.cell.row, selection.cell.column);
          return true;
        default:
          return false;
      }
    })();
    if (handled) {
      e.preventDefault();
      // The app's global shortcuts listen on the window; ⌘S here is this grid's save, not the editor's.
      e.stopPropagation();
    }
  };

  // ---- the context menu -----------------------------------------------------------------------

  const menuItems = (row: number, c: number | null): MenuItem[] => {
    const items: MenuItem[] = COPY_FORMATS.map((format) => ({
      label: t(`dbb.copy.${format}`),
      icon: Copy,
      onClick: () => copy(format, row),
    }));
    if (!shown) return items;
    const record = row < loadedRows ? rowRecord(shown, row) : null;

    if (c !== null && canEdit(row, c)) {
      items.push(
        { label: t("dbb.grid.edit"), icon: Pencil, onClick: () => startEdit(row, c), separated: true },
        { label: t("dbb.grid.setNull"), icon: Ban, onClick: () => writeCell(row, c, null) },
      );
    }
    if (c !== null) {
      const ref = refs.get(columnName(c));
      const next = leadsTo(row, c);
      if (ref && next) {
        const target = tableLabel({ schema: ref.to_schema, name: ref.to_table });
        items.push(
          { label: t("dbb.grid.goTo", { table: target }), icon: Link2, onClick: () => onGo(next), separated: true },
          { label: t("dbb.grid.goToNewTab", { table: target }), icon: ExternalLink, onClick: () => onOpenInNewTab(next) },
        );
      }
    }
    if (record) {
      for (const [i, ref] of incoming.entries()) {
        const next = referencing(ref, record);
        items.push({
          label: t("dbb.grid.referencedBy", {
            table: tableLabel({ schema: ref.from_schema, name: ref.from_table }),
            columns: ref.from_columns.join(", "),
          }),
          icon: CornerDownRight,
          disabled: next === null,
          onClick: () => next && onGo(next),
          separated: i === 0,
        });
      }
    }
    if (editable) {
      const deleted = row < loadedRows && pending.deletes.includes(row);
      items.push({
        label: t(deleted ? "dbb.grid.undelete" : "dbb.grid.deleteRow"),
        icon: deleted ? RotateCcw : Trash2,
        danger: !deleted,
        separated: true,
        onClick: () => onPendingChange(row < loadedRows ? toggleDelete(pending, row) : removeInsert(pending, row - loadedRows)),
      });
    }
    return items;
  };

  // ---- drawing --------------------------------------------------------------------------------

  return (
    <div className="flex min-h-0 flex-1 flex-col outline-none" onKeyDown={onKeyDown}>
      {(readOnlyNote !== null || !isEmpty(pending) || editable) && (
        <div className="flex items-center gap-2 border-b border-[var(--cf-border)] px-2 py-1">
          {editable ? (
            <>
              <Button size="sm" variant="ghost" icon={Plus} onClick={() => onPendingChange(addInsert(pending))}>
                {t("dbb.grid.addRow")}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={Trash2}
                disabled={selection.rows.size === 0 && selection.cell === null}
                onClick={deleteSelected}
              >
                {t("dbb.grid.deleteRow")}
              </Button>
            </>
          ) : (
            readOnlyNote !== null && (
              <span className="flex items-center gap-1 text-badge text-[var(--cf-text-muted)]">
                <Lock size={12} aria-hidden />
                {readOnlyNote}
              </span>
            )
          )}
          {!isEmpty(pending) && (
            <div className="ml-auto flex items-center gap-2">
              <span className="text-badge text-[var(--cf-warning)]">{t("dbb.grid.pending", { count: changeCount(pending) })}</span>
              <Button size="sm" variant="secondary" onClick={() => onPendingChange(NO_CHANGES)}>
                {t("dbconn.discard")}
              </Button>
              <Button size="sm" variant="primary" icon={Save} pending={saving} onClick={() => void save()}>
                {t("dbb.grid.save")}
              </Button>
            </div>
          )}
        </div>
      )}

      <div className={`flex min-h-0 flex-1 flex-col ${dimmed ? "opacity-60" : ""}`}>
        <ResultTable
          label={label}
          columns={columns}
          rowCount={rowCount}
          rowNumber={(row) => (row < loadedRows || !shown ? rowNumber(row) : "+")}
          cell={cellOf}
          rowState={rowStateOf}
          linkable={(row, c) => row < loadedRows && refs.has(columnName(c)) && !pending.deletes.includes(row)}
          selectedRows={selection.rows}
          selectedCell={selection.cell}
          sort={sort}
          editor={
            editing
              ? {
                  row: editing.row,
                  column: editing.column,
                  node: (
                    <TextField
                      look="compact"
                      autoFocus
                      className="h-full w-full rounded-none font-mono"
                      aria-label={t("dbb.grid.editing", { column: columnName(editing.column) })}
                      value={editing.text}
                      onChange={(e) => setEditingState({ key: pageKey, value: { ...editing, text: e.target.value } })}
                      onBlur={commitEdit}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault();
                          e.stopPropagation();
                          commitEdit();
                        } else if (e.key === "Escape") {
                          e.preventDefault();
                          e.stopPropagation();
                          setEditingState(null);
                        }
                      }}
                    />
                  ),
                }
              : null
          }
          {...(onSort ? { onSort } : {})}
          onSelectRow={selectRow}
          onSelectCell={(row, column) => setSelection({ rows: new Set(), anchor: null, cell: { row, column } })}
          onFollow={followCell}
          onEdit={startEdit}
          onContextMenu={(row, column, x, y) => setMenu({ x, y, row, column })}
        />
      </div>

      {menu && <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.row, menu.column)} onClose={() => setMenu(null)} />}
      {preview && (
        <ChangesPreviewModal
          statements={preview}
          pending={saving}
          onCancel={() => setPreview(null)}
          onConfirm={() => void confirmSave()}
        />
      )}
    </div>
  );
}
